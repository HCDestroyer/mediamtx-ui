package com.nodo.radio.mobile

import java.io.BufferedInputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.util.ArrayDeque
import javax.net.ssl.SSLParameters
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory

/** How the way to the server is. */
sealed class Link {
    data object Off : Link()
    data object Connecting : Link()
    data class On(val since: Long) : Link()
    /** It failed and tries again by itself. */
    data class Retrying(val why: Why) : Link()
    /** Trying again would not help: the person has to change something. */
    data class Refused(val why: Why) : Link()
}

enum class Why { NETWORK, SLOW, PASSWORD, NO_STATION, BUSY, NOT_ICECAST, WAIT, ENCODER }

private class Refusal(val why: Why, val final: Boolean) : IOException()

/**
 * Sends the encoded sound to an Icecast server (Nodo Radio, or any other), connecting again as many times as it takes.
 * What cannot be sent in time is thrown away: this is live, and late sound is worth nothing.
 */
class Sender(
    private val station: Station,
    private val shape: Shape,
    private val agent: String,
    private val packing: () -> Packing,
    private val onLink: (Link) -> Unit,
) {
    private val lock = Object()
    private val queue = ArrayDeque<Packet>()
    private var queued = 0L // samples waiting
    private var stopped = false
    private var hurry = false
    private var socket: Socket? = null
    private var writing = 0L // when the write under way began
    @Volatile var sent = 0L; private set
    /** When sound was last thrown away because the network did not keep up. */
    @Volatile var droppedAt = 0L; private set
    private val thread = Thread({ run() }, "sender")

    fun start() = thread.start()

    /** Never waits: the sound's own thread calls it. */
    fun offer(p: Packet) {
        var stuck: Socket? = null
        synchronized(lock) {
            queue.add(p)
            queued += p.samples
            if (queued > MOST * RATE) {
                if (socket != null) droppedAt = System.currentTimeMillis()
                keepLast()
            }
            if (writing != 0L && System.nanoTime() - writing > STUCK) stuck = socket
            lock.notifyAll()
        }
        stuck?.let(::shut)
    }

    /** The phone went to another network: the old connection is dead even if nobody has said so. */
    fun moved() {
        val s = synchronized(lock) { hurry = true; lock.notifyAll(); socket }
        s?.let(::shut)
    }

    fun stop() {
        val s = synchronized(lock) { stopped = true; lock.notifyAll(); socket }
        s?.let(::shut)
        thread.interrupt()
    }

    private fun shut(s: Socket) = Thread({ runCatching { s.close() } }, "closer").start() // TLS says goodbye first, and may wait

    private fun keepLast() {
        while (queued > KEEP * RATE && queue.size > 1) queued -= queue.removeFirst().samples
    }

    private fun run() {
        var tries = 0
        while (!isStopped()) {
            onLink(Link.Connecting)
            var up = 0L
            val why = try {
                connect().use { s ->
                    up = System.currentTimeMillis()
                    onLink(Link.On(up))
                    stream(s.getOutputStream())
                }
                Why.NETWORK
            } catch (r: Refusal) {
                if (r.final) {
                    if (!isStopped()) onLink(Link.Refused(r.why))
                    return
                }
                r.why
            } catch (_: IOException) {
                if (synchronized(lock) { writing != 0L }) Why.SLOW else Why.NETWORK
            } catch (_: InterruptedException) {
                Why.NETWORK
            } finally {
                synchronized(lock) { socket = null; writing = 0 }
            }
            if (isStopped()) break
            if (up > 0 && System.currentTimeMillis() - up > 20_000) tries = 0
            onLink(Link.Retrying(why))
            val wait = if (why == Why.WAIT) 30_000L else minOf(8000L, 1000L shl minOf(tries, 3))
            tries++
            pause(wait)
        }
        onLink(Link.Off)
    }

    private fun isStopped() = synchronized(lock) { stopped }

    private fun pause(ms: Long) = synchronized(lock) {
        val end = System.nanoTime() + ms * 1_000_000
        while (!stopped && !hurry) {
            val left = (end - System.nanoTime()) / 1_000_000
            if (left <= 0) break
            try { lock.wait(left) } catch (_: InterruptedException) { }
        }
        hurry = false
    }

    private fun stream(out: OutputStream) {
        val pack = packing()
        synchronized(lock) { keepLast(); hurry = false }
        write(out, pack.head())
        while (true) {
            val p = synchronized(lock) {
                while (queue.isEmpty() && !stopped && !hurry) lock.wait()
                if (stopped) return
                if (hurry) throw IOException("moved")
                queue.removeFirst().also { queued -= it.samples }
            }
            write(out, pack.pack(p))
        }
    }

    private fun write(out: OutputStream, b: ByteArray) {
        if (b.isEmpty()) return
        synchronized(lock) { writing = System.nanoTime() }
        out.write(b)
        out.flush()
        synchronized(lock) { writing = 0 }
        sent += b.size
    }

    private fun connect(): Socket = try {
        open("PUT")
    } catch (r: Refusal) {
        if (r.why != Why.NOT_ICECAST) throw r
        open("SOURCE") // Icecast before 2.4, SHOUTcast 2
    }

    private fun open(method: String): Socket {
        val s = Socket()
        synchronized(lock) { if (stopped) throw IOException("stopped"); socket = s }
        try {
            s.sendBufferSize = 32 * 1024 // more would hide seconds of delay
            s.tcpNoDelay = true
            s.connect(InetSocketAddress(station.host, station.port), 10_000)
            s.soTimeout = 10_000
            val c = if (station.tls) secure(s) else s
            synchronized(lock) { if (stopped) throw IOException("stopped"); socket = c }
            c.getOutputStream().apply { write(request(method)); flush() }
            val status = answer(BufferedInputStream(c.getInputStream(), 512))
            when (status) {
                200 -> return c
                401 -> throw Refusal(Why.PASSWORD, true)
                404 -> throw Refusal(Why.NO_STATION, true)
                403 -> throw Refusal(Why.BUSY, false) // often this phone's own last connection, not yet closed there
                429 -> throw Refusal(Why.WAIT, false)
                400, 405, 501 -> throw Refusal(Why.NOT_ICECAST, method == "SOURCE")
                else -> throw Refusal(if (status in 500..599) Why.NETWORK else Why.NOT_ICECAST, status !in 500..599)
            }
        } catch (e: IOException) {
            runCatching { s.close() }
            throw e
        }
    }

    private fun secure(s: Socket): Socket {
        val t = (SSLSocketFactory.getDefault() as SSLSocketFactory).createSocket(s, station.host, station.port, true) as SSLSocket
        t.sslParameters = SSLParameters().apply { endpointIdentificationAlgorithm = "HTTPS" }
        t.startHandshake()
        return t
    }

    private fun request(method: String): ByteArray {
        val type = when (shape.codec) { "opus" -> "audio/ogg"; "aac" -> "audio/aac"; else -> "audio/mpeg" }
        val key = base64("${station.user}:${station.password}".toByteArray())
        return buildString {
            append("$method /${station.mount} ${if (method == "PUT") "HTTP/1.1" else "HTTP/1.0"}\r\n")
            append("Host: ${station.authority}\r\nAuthorization: Basic $key\r\nUser-Agent: $agent\r\nContent-Type: $type\r\n")
            append("ice-bitrate: ${shape.kbps}\r\nice-audio-info: channels=2;samplerate=${shape.rate};bitrate=${shape.kbps}\r\nice-public: 0\r\n\r\n")
        }.toByteArray()
    }

    /** Reads the answer's head and gives its status; a 100 (Continue) is not it yet. */
    private fun answer(input: InputStream): Int {
        while (true) {
            val first = line(input)
            val status = first.split(' ').getOrNull(1)?.toIntOrNull()
            if (!(first.startsWith("HTTP/") || first.startsWith("ICY")) || status == null) throw Refusal(Why.NOT_ICECAST, true)
            while (line(input).isNotEmpty()) { /* headers */ }
            if (status != 100) return status
        }
    }

    private fun line(input: InputStream): String {
        val b = StringBuilder()
        while (b.length < 8192) {
            val c = input.read()
            if (c < 0) throw IOException("closed")
            if (c == '\n'.code) return b.toString().trimEnd('\r')
            b.append(c.toChar())
        }
        throw IOException("a line too long")
    }

    private companion object {
        const val MOST = 5 // seconds waiting before some are thrown away
        const val KEEP = 1
        const val STUCK = 8_000_000_000L
    }
}
