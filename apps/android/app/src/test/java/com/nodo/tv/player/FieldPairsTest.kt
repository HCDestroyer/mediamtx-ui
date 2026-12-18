package com.nodo.tv.player

import androidx.media3.common.C
import androidx.media3.common.DataReader
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.ParsableByteArray
import androidx.media3.extractor.TrackOutput
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class FieldPairsTest {
    /** Writes H.264 bit fields. */
    private class W {
        private val bits = StringBuilder()
        fun u(n: Int, v: Int) = apply { for (i in n - 1 downTo 0) bits.append(if ((v shr i) and 1 == 1) '1' else '0') }
        fun ue(v: Int) = apply {
            val x = Integer.toBinaryString(v + 1)
            repeat(x.length - 1) { bits.append('0') }
            bits.append(x)
        }
        fun bytes(): ByteArray {
            bits.append('1') // rbsp stop bit
            while (bits.length % 8 != 0) bits.append('0')
            return ByteArray(bits.length / 8) { Integer.parseInt(bits.substring(it * 8, it * 8 + 8), 2).toByte() }
        }
    }

    private fun nal(type: Int, payload: ByteArray) = byteArrayOf(0, 0, 0, 1, (0x60 or type).toByte()) + payload

    /** Main profile, frame_num of 4 bits, interlaced (frame_mbs_only 0) when [fields]. */
    private fun sps(fields: Boolean) = nal(7, W().u(8, 77).u(16, 0).ue(0).ue(0).ue(0).ue(0).ue(1).u(1, 0).ue(44).ue(17).u(1, if (fields) 0 else 1).bytes())
    private val aud = nal(9, byteArrayOf(0xF0.toByte()))
    private fun slice(frameNum: Int, field: Boolean, bottom: Boolean = false): ByteArray {
        val w = W().ue(0).ue(7).ue(0).u(4, frameNum).u(1, if (field) 1 else 0)
        if (field) w.u(1, if (bottom) 1 else 0)
        return nal(1, w.bytes())
    }

    private class Sink : TrackOutput {
        val samples = mutableListOf<Pair<Long, Int>>()
        val sizes = mutableListOf<Int>()
        override fun format(format: Format) {}
        override fun sampleData(input: DataReader, length: Int, allowEndOfInput: Boolean, sampleDataPart: Int) = error("unused")
        override fun sampleData(data: ParsableByteArray, length: Int, sampleDataPart: Int) { data.skipBytes(length) }
        override fun sampleMetadata(timeUs: Long, flags: Int, size: Int, offset: Int, cryptoData: TrackOutput.CryptoData?) {
            samples += timeUs to flags; sizes += size
        }
    }

    private fun write(out: FieldPairTrackOutput, bytes: ByteArray, timeUs: Long, flags: Int) {
        out.sampleData(ParsableByteArray(bytes), bytes.size, C.DATA_TYPE_MEDIA)
        out.sampleMetadata(timeUs, flags, bytes.size, 0, null)
    }

    @Test
    fun theTwoFieldsOfAFrameGoOutAsOneSample() {
        val sink = Sink()
        val out = FieldPairTrackOutput(sink)
        out.format(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).build())
        val top = aud + sps(true) + slice(3, field = true)
        val bottom = aud + slice(3, field = true, bottom = true)
        write(out, top, 1000, C.BUFFER_FLAG_KEY_FRAME)
        write(out, bottom, 21000, 0)
        write(out, aud + slice(4, field = true), 41000, 0)
        write(out, aud + slice(4, field = true, bottom = true), 61000, 0)
        assertEquals(listOf(1000L to C.BUFFER_FLAG_KEY_FRAME, 41000L to 0), sink.samples)
        // The second field's delimiter is dropped: one access unit for both.
        assertEquals(top.size + bottom.size - aud.size, sink.sizes[0])
    }

    @Test
    fun recoversTheFieldTheReaderDropsForWantOfATimestamp() {
        val sink = Sink()
        val out = FieldPairTrackOutput(sink)
        out.format(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).build())
        val top = aud + sps(true) + slice(3, field = true)
        val bottom = aud + slice(3, field = true, bottom = true)
        val next = aud + slice(4, field = true)
        write(out, top, 1000, C.BUFFER_FLAG_KEY_FRAME)
        // The bottom field's PES had no timestamp: its bytes arrive, but no sample is cut for them.
        out.sampleData(ParsableByteArray(bottom), bottom.size, C.DATA_TYPE_MEDIA)
        write(out, next, 41000, 0)
        write(out, aud + slice(4, field = true, bottom = true), 61000, 0)
        assertEquals(listOf(1000L, 41000L), sink.samples.map { it.first })
        assertEquals(top.size + bottom.size - aud.size, sink.sizes[0])
    }

    @Test
    fun piecesCutOffBeforeAPictureGoWithIt() {
        val sink = Sink()
        val out = FieldPairTrackOutput(sink)
        out.format(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).build())
        val head = aud + sps(false)
        val picture = slice(1, field = false)
        write(out, head, 0, 0)
        write(out, picture, 0, C.BUFFER_FLAG_KEY_FRAME)
        write(out, aud + slice(2, field = false), 40000, 0)
        assertEquals(listOf(0L to C.BUFFER_FLAG_KEY_FRAME, 40000L to 0), sink.samples)
        assertEquals(head.size + picture.size, sink.sizes[0])
    }

    @Test
    fun framesAndUnpairedFieldsPassThrough() {
        val sink = Sink()
        val out = FieldPairTrackOutput(sink)
        out.format(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).build())
        write(out, aud + sps(true) + slice(1, field = false), 0, C.BUFFER_FLAG_KEY_FRAME) // a frame in an interlaced stream
        write(out, aud + slice(2, field = true), 40000, 0) // a field whose partner never comes
        write(out, aud + slice(3, field = false), 80000, 0)
        assertEquals(listOf(0L, 40000L, 80000L), sink.samples.map { it.first })
    }

    @Test
    fun readsFieldsOnlyFromInterlacedStreams() {
        val f = H264Fields()
        val progressive = sps(false) + slice(5, field = false)
        assertNull(f.feed(progressive, 0, progressive.size))
        val interlaced = sps(true) + slice(5, field = true, bottom = true)
        val field = f.feed(interlaced, 0, interlaced.size)
        assertNotNull(field)
        assertEquals(H264Fields.Field(5, bottom = true), field)
    }
}
