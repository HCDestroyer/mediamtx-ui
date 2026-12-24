package com.nodo.radio.core

import java.io.IOException
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface

/** The answer of a booth to who asks the network, with the first letters of its certificate. */
fun answersFor(answer: String, finger: String): Boolean =
    finger.length >= 16 && answer == "nodo-cabina " + finger.take(16)

/** Finds a booth again when the router gave its computer another address. Who answers is only a candidate: its
 * certificate is checked before anything is sent to it. */
object Finder {
    private const val ASK = "nodo-cabina?"

    fun find(finger: String, port: Int, ms: Int = 1500): String? = try {
        DatagramSocket(null).use { s ->
            s.broadcast = true
            s.bind(InetSocketAddress(0))
            val ask = ASK.toByteArray()
            for (to in broadcasts()) runCatching { s.send(DatagramPacket(ask, ask.size, to, port)) }
            val end = System.nanoTime() + ms * 1_000_000L
            var found: String? = null
            while (found == null) {
                val left = ((end - System.nanoTime()) / 1_000_000).toInt()
                if (left <= 0) break
                s.soTimeout = left
                val p = DatagramPacket(ByteArray(128), 128)
                s.receive(p)
                if (answersFor(String(p.data, 0, p.length), finger)) found = p.address.hostAddress
            }
            found
        }
    } catch (_: IOException) {
        null
    }

    private fun broadcasts(): List<InetAddress> {
        val out = mutableListOf(InetAddress.getByName("255.255.255.255"))
        runCatching {
            for (n in NetworkInterface.getNetworkInterfaces()) {
                if (n.isUp && !n.isLoopback) n.interfaceAddresses.mapNotNullTo(out) { it.broadcast }
            }
        }
        return out.distinct()
    }

    sealed class Place {
        data class Here(val booth: Booth) : Place()
        data object Gone : Place() // the booth answers, and no longer knows this phone
        data object Lost : Place()
    }

    /** Where the booth is now: its last address, or the one it answers from. */
    fun locate(b: Booth): Place {
        val at = BoothClient(b.address, b.port, b.finger).session(b.token)
        if (at != null) return if (at) Place.Here(b) else Place.Gone
        val ip = find(b.finger, b.port) ?: return Place.Lost
        val moved = b.copy(address = ip)
        return when (BoothClient(ip, b.port, b.finger).session(b.token)) {
            true -> Place.Here(moved)
            false -> Place.Gone
            null -> Place.Lost
        }
    }
}
