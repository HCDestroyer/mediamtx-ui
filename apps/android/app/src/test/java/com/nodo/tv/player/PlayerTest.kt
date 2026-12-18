package com.nodo.tv.player

import com.nodo.tv.data.Channel
import com.nodo.tv.data.Delivery
import com.nodo.tv.data.DeviceConfig
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlayerTest {
    private val ch = Channel(
        2, 17, "local", "Local", 1, "", listOf("spa"), emptyList(),
        listOf(
            Delivery("multicast", "udp://@239.10.0.2:1234", listOf("10.20.0.0/16")),
            Delivery("http-ts", "http://h/17.ts", emptyList()),
            Delivery("hls", "http://h/17.m3u8", emptyList()),
        ),
    )

    private fun order(c: DeviceConfig, home: Boolean) = NodoPlayer.deliveries(ch, c) { home }.map { it.type }

    @Test
    fun theOperatorDecidesTheDeliveryAndItsFallback() {
        val fibre = DeviceConfig(delivery = "multicast", fallback = "http-ts", multicastPermit = "/nodo/v1/equipo/multicast")
        assertEquals(listOf("multicast", "http-ts"), order(fibre, home = true))
        // Away from home multicast cannot arrive: HTTP only.
        assertEquals(listOf("http-ts"), order(fibre, home = false))
        // Without a permit URL the device may not join groups.
        assertEquals(listOf("http-ts"), order(fibre.copy(multicastPermit = ""), home = true))
        // No fallback chosen: only the delivery.
        assertEquals(listOf("hls"), order(DeviceConfig(delivery = "hls"), home = true))
        // Nothing usable from the configuration: the channel's own order.
        assertEquals(listOf("http-ts", "hls"), order(DeviceConfig(delivery = "multicast"), home = true))
        assertEquals(listOf("http-ts", "hls"), order(DeviceConfig(), home = false))
    }

    @Test
    fun rtpHeadersAreStrippedAndRawTsPassesThrough() {
        val ts = ByteArray(188).also { it[0] = 0x47 }
        assertEquals(0, MulticastDataSource.payloadStart(ts, ts.size))
        val rtp = ByteArray(12 + 188).also { it[0] = 0x80.toByte(); it[1] = 33; it[12] = 0x47 }
        assertEquals(12, MulticastDataSource.payloadStart(rtp, rtp.size))
        // Two CSRCs and an extension of one word.
        val ext = ByteArray(12 + 8 + 8 + 188).also { it[0] = (0x80 or 0x10 or 2).toByte(); it[12 + 8 + 3] = 1; it[28] = 0x47 }
        assertEquals(28, MulticastDataSource.payloadStart(ext, ext.size))
        assertEquals(-1, MulticastDataSource.payloadStart(ByteArray(4), 4))
    }

    @Test
    fun softwareDecoderOnlyOnADecoderError() {
        // A slow first picture (no IDR frames) is not a reason: the software decoder garbles and drops frames on phones.
        assertFalse(NodoPlayer.needsSoftwareDecoder(null, videoFound = true, bufferedMs = 4000))
        // Nothing arrived: the network or the server, a software decoder would not help.
        assertFalse(NodoPlayer.needsSoftwareDecoder(null, videoFound = false, bufferedMs = 0))
        assertFalse(NodoPlayer.needsSoftwareDecoder(null, videoFound = true, bufferedMs = 200))
        assertTrue(NodoPlayer.needsSoftwareDecoder(androidx.media3.common.PlaybackException.ERROR_CODE_DECODING_FAILED, false, 0))
        assertFalse(NodoPlayer.needsSoftwareDecoder(androidx.media3.common.PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED, true, 5000))
    }
}
