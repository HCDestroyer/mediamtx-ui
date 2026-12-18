package com.nodo.tv.player

import android.net.Uri
import androidx.media3.common.C
import androidx.media3.common.DataReader
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.ParsableByteArray
import androidx.media3.extractor.Extractor
import androidx.media3.extractor.ExtractorInput
import androidx.media3.extractor.ExtractorOutput
import androidx.media3.extractor.ExtractorsFactory
import androidx.media3.extractor.PositionHolder
import androidx.media3.extractor.SeekMap
import androidx.media3.extractor.TrackOutput
import java.io.EOFException

/**
 * Field-coded H.264 (PAFF: interlaced pictures sent one field at a time, common in satellite-fed channels) reaches the
 * decoder one field per buffer from the TS reader. Many phone decoders stall on that: the picture freezes while the
 * audio goes on. Containers such as MP4 always store both fields of a frame as one sample, and every decoder takes
 * that, so this joins each pair of fields into one sample before the decoder sees it. Frames and progressive video
 * pass through untouched.
 */
class FieldPairExtractorsFactory(private val inner: ExtractorsFactory) : ExtractorsFactory {
    override fun createExtractors(): Array<Extractor> = inner.createExtractors().map { FieldPairExtractor(it) }.toTypedArray()
    override fun createExtractors(uri: Uri, responseHeaders: Map<String, List<String>>): Array<Extractor> =
        inner.createExtractors(uri, responseHeaders).map { FieldPairExtractor(it) }.toTypedArray()
}

private class FieldPairExtractor(private val inner: Extractor) : Extractor {
    override fun sniff(input: ExtractorInput): Boolean = inner.sniff(input)
    override fun init(output: ExtractorOutput) = inner.init(object : ExtractorOutput {
        override fun track(id: Int, type: Int): TrackOutput =
            output.track(id, type).let { if (type == C.TRACK_TYPE_VIDEO) FieldPairTrackOutput(it) else it }
        override fun endTracks() = output.endTracks()
        override fun seekMap(seekMap: SeekMap) = output.seekMap(seekMap)
    })
    override fun read(input: ExtractorInput, seekPosition: PositionHolder): Int = inner.read(input, seekPosition)
    override fun seek(position: Long, timeUs: Long) = inner.seek(position, timeUs)
    override fun release() = inner.release()
    override fun getUnderlyingImplementation(): Extractor = inner.getUnderlyingImplementation()
}

/** Holds a first field until its second arrives, then hands both on as one sample. */
class FieldPairTrackOutput(private val out: TrackOutput) : TrackOutput {
    private var avc = false
    /** Bytes written and not yet given out as a sample (the reader may write some of the next one early). */
    private var buf = ByteArray(1 shl 16)
    private var len = 0
    private val parser = H264Fields()
    private var held: ByteArray? = null
    private var heldTime = 0L
    private var heldFlags = 0
    private var heldField: H264Fields.Field? = null
    private var prefix: ByteArray? = null
    private var prefixFlags = 0
    private var started = false
    private var lastTime = 0L

    companion object {
        /** Field pairs joined since the app started, for the player's diagnostics. */
        val joined = java.util.concurrent.atomic.AtomicInteger()
        /** Fields the TS reader would have dropped for want of a timestamp, given back to the decoder. */
        val recovered = java.util.concurrent.atomic.AtomicInteger()
    }

    override fun format(format: Format) {
        avc = format.sampleMimeType == MimeTypes.VIDEO_H264
        format.initializationData.forEach { parser.feed(it, 0, it.size) }
        out.format(format)
    }

    private fun room(n: Int) {
        if (len + n > buf.size) buf = buf.copyOf(maxOf(buf.size * 2, len + n))
    }

    override fun sampleData(input: DataReader, length: Int, allowEndOfInput: Boolean, sampleDataPart: Int): Int {
        room(length)
        val n = input.read(buf, len, length)
        if (n == C.RESULT_END_OF_INPUT) {
            if (allowEndOfInput) return C.RESULT_END_OF_INPUT
            throw EOFException()
        }
        len += n
        return n
    }

    override fun sampleData(data: ParsableByteArray, length: Int, sampleDataPart: Int) {
        room(length)
        data.readBytes(buf, len, length)
        len += length
    }

    override fun sampleMetadata(timeUs: Long, flags: Int, size: Int, offset: Int, cryptoData: TrackOutput.CryptoData?) {
        // Every byte is kept, from before the format is known too (the reader writes some first), so the sample is
        // always the [size] bytes that end [offset] bytes before the last one written.
        val end = (len - offset).coerceIn(0, len)
        val start = (end - size).coerceAtLeast(0)
        // Bytes written before this sample but never given a sample of their own: the reader drops an access unit
        // whose PES has no timestamp, which some encoders do for the second field of every frame. That field is
        // recovered here, under the time of the one before it.
        val gap = if (started && avc && cryptoData == null && start > 0) buf.copyOfRange(0, start) else null
        val sample = buf.copyOfRange(start, end)
        compact(end)
        if (!avc || cryptoData != null) {
            flushHeld()
            emit(sample, timeUs, flags)
            return
        }
        if (gap != null && parser.feed(gap, 0, gap.size) != null) {
            recovered.incrementAndGet()
            take(gap, lastTime, 0)
        }
        take(sample, timeUs, flags)
    }

    /** One access unit, or a piece of one, from the reader. */
    private fun take(piece: ByteArray, timeUs: Long, flags: Int) {
        val field = parser.feed(piece, 0, piece.size)
        if (!parser.sawSlice) {
            // Parameter sets, SEI or a lone delimiter, cut off by the reader's access unit detection: they belong
            // to the picture that follows, so they wait for it rather than reach the decoder as a buffer of their own.
            prefix = prefix?.plus(piece) ?: piece
            prefixFlags = prefixFlags or flags
            return
        }
        val sample = prefix?.plus(piece) ?: piece
        val f = flags or prefixFlags
        prefix = null; prefixFlags = 0
        started = true
        lastTime = timeUs
        val first = heldField
        when {
            field != null && first != null && field.pairs(first) -> {
                // One access unit for both: the second field's delimiter would tell the decoder a new one starts.
                val both = held!! + withoutDelimiter(sample)
                emit(both, minOf(heldTime, timeUs), heldFlags or (f and C.BUFFER_FLAG_KEY_FRAME))
                held = null; heldField = null
                joined.incrementAndGet()
            }
            field != null -> {
                flushHeld()
                held = sample; heldTime = timeUs; heldFlags = f; heldField = field
            }
            else -> {
                flushHeld()
                emit(sample, timeUs, f)
            }
        }
    }

    /** [s] without a leading access unit delimiter (NAL type 9). */
    private fun withoutDelimiter(s: ByteArray): ByteArray {
        val first = startAt(s, 0) ?: return s
        if ((s[first].toInt() and 0x1f) != 9) return s
        var j = first + 1
        while (j + 2 < s.size) {
            if (s[j].toInt() == 0 && s[j + 1].toInt() == 0 && s[j + 2].toInt() == 1) {
                return s.copyOfRange(if (s[j - 1].toInt() == 0) j - 1 else j, s.size) // keep a 4-byte start code whole
            }
            j++
        }
        return s
    }

    /** Index of the NAL header after the first start code at or after [from]. */
    private fun startAt(s: ByteArray, from: Int): Int? {
        var i = from
        while (i + 2 < s.size) {
            if (s[i].toInt() == 0 && s[i + 1].toInt() == 0 && s[i + 2].toInt() == 1) return i + 3
            i++
        }
        return null
    }


    private fun compact(upTo: Int) {
        System.arraycopy(buf, upTo, buf, 0, len - upTo)
        len -= upTo
    }

    private fun flushHeld() {
        val h = held ?: return
        emit(h, heldTime, heldFlags)
        held = null; heldField = null
    }

    private fun emit(bytes: ByteArray, timeUs: Long, flags: Int) {
        out.sampleData(ParsableByteArray(bytes), bytes.size)
        out.sampleMetadata(timeUs, flags, bytes.size, 0, null)
    }
}

/**
 * Just enough of H.264 to tell a field from a frame: the SPS fields the slice header depends on, and the start of
 * the slice header. Fed every sample (and the codec data), it keeps the latest SPS it saw.
 */
class H264Fields {
    data class Field(val frameNum: Int, val bottom: Boolean) {
        /** The other field of the same frame. */
        fun pairs(first: Field) = frameNum == first.frameNum && bottom != first.bottom
    }

    /** Whether the last [feed] met a slice: false for data that holds no picture. */
    var sawSlice = false
        private set

    private var frameNumBits = -1
    private var frameMbsOnly = true
    private var separateColourPlane = false

    /** Reads the NAL units of [data]; returns the field the first slice codes, or null for a frame (or no slice). */
    fun feed(data: ByteArray, from: Int, to: Int): Field? {
        sawSlice = false
        var i = nextStart(data, from, to)
        while (i in 0 until to) {
            val next = nextStart(data, i, to)
            val end = if (next < 0) to else next - 3
            val type = data[i].toInt() and 0x1f
            when (type) {
                7 -> sps(unescape(data, i + 1, end))
                1, 5 -> { sawSlice = true; return slice(unescape(data, i + 1, minOf(end, i + 32))) }
            }
            i = next
        }
        return null
    }

    private fun sps(b: Bits) {
        runCatching {
            val profile = b.u(8); b.u(16); b.ue()
            if (profile in HIGH_PROFILES) {
                val chroma = b.ue()
                separateColourPlane = chroma == 3 && b.u(1) == 1
                b.ue(); b.ue(); b.u(1)
                if (b.u(1) == 1) for (k in 0 until if (chroma == 3) 12 else 8) if (b.u(1) == 1) scalingList(b, if (k < 6) 16 else 64)
            } else separateColourPlane = false
            frameNumBits = b.ue() + 4
            when (b.ue()) {
                0 -> b.ue()
                1 -> { b.u(1); b.se(); b.se(); repeat(b.ue()) { b.se() } }
            }
            b.ue(); b.u(1); b.ue(); b.ue()
            frameMbsOnly = b.u(1) == 1
        }
    }

    private fun scalingList(b: Bits, n: Int) {
        var last = 8
        var next = 8
        repeat(n) {
            if (next != 0) next = (last + b.se() + 256) % 256
            if (next != 0) last = next
        }
    }

    private fun slice(b: Bits): Field? = runCatching {
        if (frameNumBits < 0 || frameMbsOnly) return null
        b.ue(); b.ue(); b.ue() // first_mb_in_slice, slice_type, pic_parameter_set_id
        if (separateColourPlane) b.u(2)
        val frameNum = b.u(frameNumBits)
        if (b.u(1) == 0) null else Field(frameNum, b.u(1) == 1)
    }.getOrNull()

    private class Bits(private val d: ByteArray) {
        private var p = 0
        fun u(n: Int): Int {
            var v = 0
            repeat(n) {
                if (p >= d.size * 8) throw IndexOutOfBoundsException()
                v = (v shl 1) or ((d[p ushr 3].toInt() ushr (7 - (p and 7))) and 1); p++
            }
            return v
        }
        fun ue(): Int {
            var z = 0
            while (u(1) == 0) { z++; if (z > 31) throw IllegalStateException() }
            return (1 shl z) - 1 + if (z > 0) u(z) else 0
        }
        fun se(): Int = ue().let { if (it % 2 == 1) (it + 1) / 2 else -(it / 2) }
    }

    private companion object {
        val HIGH_PROFILES = setOf(100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135)

        /** Index of the first byte after the next 00 00 01 at or after [from], or -1. */
        fun nextStart(d: ByteArray, from: Int, to: Int): Int {
            var i = from
            while (i + 2 < to) {
                if (d[i].toInt() == 0 && d[i + 1].toInt() == 0 && d[i + 2].toInt() == 1) return i + 3
                i++
            }
            return -1
        }

        /** The RBSP: the bytes without the emulation-prevention 03 after 00 00. */
        fun unescape(d: ByteArray, from: Int, to: Int): Bits {
            val o = java.io.ByteArrayOutputStream(maxOf(0, to - from))
            var zeros = 0
            for (k in from until to) {
                val v = d[k].toInt() and 0xff
                if (zeros >= 2 && v == 3) { zeros = 0; continue }
                o.write(v)
                zeros = if (v == 0) zeros + 1 else 0
            }
            return Bits(o.toByteArray())
        }
    }
}
