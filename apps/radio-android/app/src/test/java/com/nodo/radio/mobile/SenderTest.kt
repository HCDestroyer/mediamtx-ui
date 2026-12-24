package com.nodo.radio.mobile

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/** The sender against a small Icecast of its own. */
class SenderTest {
    private val server = ServerSocket(0, 5, InetAddress.getByName("127.0.0.1"))
    private val links = CopyOnWriteArrayList<Link>()
    private var sender: Sender? = null

    @After fun close() { sender?.stop(); server.close() }

    private fun start(shape: Shape = Shape("mp3", 128)): Sender {
        val s = Station("1", "x", "127.0.0.1", server.localPort, false, "vivo", "hackme")
        return Sender(s, shape, "test", { packingFor(shape, 312) }) { links += it }.also { sender = it; it.start() }
    }

    /** Takes a connection, reads its head and answers. */
    private fun take(answer: String): Pair<Socket, List<String>> {
        server.soTimeout = 12_000
        val c = server.accept()
        c.soTimeout = 3000
        val head = generateSequence { line(c) }.takeWhile { it.isNotEmpty() }.toList()
        c.getOutputStream().write("HTTP/1.0 $answer\r\nServer: x\r\n\r\n".toByteArray())
        return c to head
    }

    private fun line(c: Socket): String = buildString {
        while (true) { val b = c.getInputStream().read(); if (b < 0 || b == 10) break; if (b != 13) append(b.toChar()) }
    }

    private fun wait(what: String, f: () -> Boolean) {
        val end = System.nanoTime() + 12_000_000_000
        while (!f()) { assertTrue("$what: $links", System.nanoTime() < end); Thread.sleep(10) }
    }

    @Test fun sendsAndComesBack() {
        val s = start()
        val (c, head) = take("200 OK")
        assertEquals("PUT /vivo HTTP/1.1", head[0])
        assertTrue(head.contains("Authorization: Basic c291cmNlOmhhY2ttZQ=="))
        assertTrue(head.contains("Content-Type: audio/mpeg"))
        wait("on") { links.lastOrNull() is Link.On }
        s.offer(Packet("sound".toByteArray(), BLOCK))
        assertEquals("sound", String(c.getInputStream().readN(5)))
        // The phone goes to another network: the old way is left at once, and what was said meanwhile is short.
        s.moved()
        val (d, _) = take("200 OK")
        repeat(300) { s.offer(Packet(byteArrayOf(it.toByte()), BLOCK)) }
        wait("on again") { links.count { it is Link.On } == 2 }
        assertTrue(links.any { it is Link.Retrying })
        s.offer(Packet("late".toByteArray(), BLOCK))
        val got = LinkedBlockingQueue<Int>()
        Thread { runCatching { while (true) got.put(d.getInputStream().read().also { check(it >= 0) }) } }.start() // to its end, not past it
        var n = 0
        var tail = ""
        while (!tail.endsWith("late")) { val b = got.poll(5, TimeUnit.SECONDS) ?: break; n++; tail = (tail + b.toChar()).takeLast(4) }
        assertEquals("late", tail)
        assertTrue("old sound is not sent: $n", n <= 5 * 50 + 4)
    }

    @Test fun aWrongPasswordIsFinal() {
        start()
        take("401 Unauthorized")
        wait("refused") { links.lastOrNull() == Link.Refused(Why.PASSWORD) }
        server.soTimeout = 1500
        assertTrue("it does not insist: the server would ban the phone", runCatching { server.accept() }.isFailure)
    }

    @Test fun aBusyInputIsTriedAgain() {
        start()
        take("403 Forbidden")
        wait("busy") { links.any { it == Link.Retrying(Why.BUSY) } }
        take("200 OK")
        wait("on") { links.lastOrNull() is Link.On }
    }

    @Test fun olderServersGetSource() {
        start(Shape("opus", 64))
        take("405 Method Not Allowed")
        val (c, head) = take("200 OK")
        assertEquals("SOURCE /vivo HTTP/1.0", head[0])
        assertEquals("a stream of its own starts with its head", "OggS", String(c.getInputStream().readN(4)))
    }

    private fun java.io.InputStream.readN(n: Int) = ByteArray(n).also { b -> var at = 0; while (at < n) { val r = read(b, at, n - at); if (r < 0) break; at += r } }
}
