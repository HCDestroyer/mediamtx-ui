package com.nodo.tv.player

import android.net.Uri
import androidx.media3.common.C
import androidx.media3.common.PlaybackException
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.BaseDataSource
import androidx.media3.datasource.DataSourceException
import androidx.media3.datasource.DataSpec
import java.io.IOException
import java.net.DatagramPacket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.MulticastSocket
import java.net.SocketTimeoutException

/**
 * Reads a multicast group ("udp://239.1.1.1:1234" or "rtp://..."): raw MPEG-TS, or RTP whose header it strips
 * packet by packet (Media3's UdpDataSource cannot, it does not keep packet boundaries).
 */
@UnstableApi
class MulticastDataSource(private val timeoutMs: Int = 2500) : BaseDataSource(true) {
    private var socket: MulticastSocket? = null
    private var group: InetAddress? = null
    private var uri: Uri? = null
    private val buffer = ByteArray(65535)
    private val packet = DatagramPacket(buffer, buffer.size)
    private var pos = 0
    private var remaining = 0
    private var opened = false

    override fun open(dataSpec: DataSpec): Long {
        uri = dataSpec.uri
        transferInitializing(dataSpec)
        val host = dataSpec.uri.host ?: throw DataSourceException(PlaybackException.ERROR_CODE_IO_INVALID_HTTP_CONTENT_TYPE)
        val port = dataSpec.uri.port
        try {
            val s = MulticastSocket(null as InetSocketAddress?)
            s.reuseAddress = true
            s.bind(InetSocketAddress(port))
            s.soTimeout = timeoutMs
            runCatching { s.receiveBufferSize = 4 shl 20 }
            val g = InetAddress.getByName(host)
            if (g.isMulticastAddress) {
                @Suppress("DEPRECATION") s.joinGroup(g)
                group = g
            }
            socket = s
        } catch (e: IOException) {
            throw DataSourceException(e, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED)
        }
        opened = true
        transferStarted(dataSpec)
        return C.LENGTH_UNSET.toLong()
    }

    override fun read(target: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        while (remaining == 0) {
            try {
                socket!!.receive(packet)
            } catch (e: SocketTimeoutException) {
                throw DataSourceException(e, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT)
            } catch (e: IOException) {
                throw DataSourceException(e, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED)
            }
            val start = payloadStart(buffer, packet.length)
            if (start < 0) continue
            pos = start
            remaining = packet.length - start - padding(buffer, packet.length, start)
            if (remaining < 0) remaining = 0
            bytesTransferred(remaining)
        }
        val n = minOf(remaining, length)
        System.arraycopy(buffer, pos, target, offset, n)
        pos += n
        remaining -= n
        return n
    }

    override fun getUri(): Uri? = uri

    override fun close() {
        uri = null
        socket?.let { s ->
            group?.let { g -> @Suppress("DEPRECATION") runCatching { s.leaveGroup(g) } }
            s.close()
        }
        socket = null
        group = null
        remaining = 0
        if (opened) {
            opened = false
            transferEnded()
        }
    }

    companion object {
        /** Where the MPEG-TS starts in a datagram: 0 for raw TS, after the header for RTP, -1 to skip it. */
        fun payloadStart(b: ByteArray, len: Int): Int {
            if (len <= 0) return -1
            if (b[0] == 0x47.toByte()) return 0
            if (len < 12 || (b[0].toInt() and 0xC0) != 0x80) return -1
            var h = 12 + (b[0].toInt() and 0x0F) * 4
            if ((b[0].toInt() and 0x10) != 0) {
                if (len < h + 4) return -1
                h += 4 + (((b[h + 2].toInt() and 255) shl 8) or (b[h + 3].toInt() and 255)) * 4
            }
            return if (h < len) h else -1
        }

        private fun padding(b: ByteArray, len: Int, start: Int): Int =
            if (start > 0 && (b[0].toInt() and 0x20) != 0) (b[len - 1].toInt() and 255).coerceAtMost(len - start) else 0
    }
}
