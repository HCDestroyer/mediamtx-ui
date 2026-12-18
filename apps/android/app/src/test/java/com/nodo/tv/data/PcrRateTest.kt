package com.nodo.tv.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PcrRateTest {
    /** A packet of [pid]; with [pcr] (27 MHz ticks) it carries the clock in its adaptation field. */
    private fun packet(pid: Int, pcr: Long? = null): ByteArray {
        val b = ByteArray(188) { 0xff.toByte() }
        b[0] = 0x47
        b[1] = (pid shr 8).toByte()
        b[2] = pid.toByte()
        if (pcr == null) {
            b[3] = 0x10
            return b
        }
        b[3] = 0x30
        b[4] = 7
        b[5] = 0x10
        val base = pcr / 300
        val ext = pcr % 300
        b[6] = (base shr 25).toByte()
        b[7] = (base shr 17).toByte()
        b[8] = (base shr 9).toByte()
        b[9] = (base shr 1).toByte()
        b[10] = (((base and 1) shl 7) or 0x7e or (ext shr 8)).toByte()
        b[11] = ext.toByte()
        return b
    }

    /** One second of a stream of [mbps]: a PCR every 100 packets. */
    private fun stream(mbps: Double, sec: Double): ByteArray {
        val packets = (mbps * 1e6 * sec / 8 / 188).toInt()
        val perSec = packets / sec
        val out = java.io.ByteArrayOutputStream()
        for (i in 0 until packets) {
            val pcr = if (i % 100 == 0) (i / perSec * 27e6).toLong() else null
            out.write(packet(if (pcr != null) 256 else 257, pcr))
        }
        return out.toByteArray()
    }

    @Test fun readsTheRateOfTheStream() {
        val r = PcrRate()
        val s = stream(4.0, 2.0)
        r.feed(s, s.size)
        assertEquals(4.0, r.mbps, 0.1)
    }

    @Test fun piecesCutInsidePacketsGiveTheSame() {
        val r = PcrRate()
        val s = stream(2.0, 2.0)
        var i = 0
        while (i < s.size) {
            val n = minOf(1000, s.size - i)
            r.feed(s.copyOfRange(i, i + n), n)
            i += n
        }
        assertEquals(2.0, r.mbps, 0.1)
    }

    @Test fun tooLittleClockSaysNothing() {
        val r = PcrRate()
        val s = stream(4.0, 0.2)
        r.feed(s, s.size)
        assertEquals(0.0, r.mbps, 0.0)
    }

    @Test fun theVerdictComparesWithWhatTheChannelNeeds() {
        assertEquals("buena", NetResult(20, 5, 1.6, channelOnly = true, needMbps = 1.6).verdict)
        assertEquals("lenta", NetResult(20, 5, 1.2, channelOnly = true, needMbps = 1.6).verdict)
        assertTrue(NetResult(20, 5, 9.0, channelOnly = true, needMbps = 4.0).keepsUp)
        assertEquals("lenta", NetResult(20, 5, 1.2, channelOnly = true).verdict)
    }
}
