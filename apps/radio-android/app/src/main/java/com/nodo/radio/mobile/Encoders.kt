package com.nodo.radio.mobile

import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat

/** Turns blocks of the air (stereo float at 48 kHz) into packets. One thread uses it. */
interface Encoder {
    /** Samples a player must skip at the start (Opus). */
    val skip: Int get() = 0
    fun encode(pcm: FloatArray): List<Packet>
    fun close()
}

fun encoderFor(shape: Shape): Encoder = when (shape.codec) {
    "opus" -> OpusEncoder(shape)
    "aac" -> AacEncoder(shape)
    else -> Mp3Encoder(shape)
}

internal object Mp3Lib {
    init { System.loadLibrary("nodomp3") }
    @JvmStatic external fun open(rate: Int, channels: Int, kbps: Int): Long
    @JvmStatic external fun encode(h: Long, pcm: FloatArray, frames: Int, channels: Int, out: ByteArray): Int
    @JvmStatic external fun close(h: Long)
}

internal object OpusLib {
    init { System.loadLibrary("nodoopus") }
    @JvmStatic external fun open(channels: Int, kbps: Int): Long
    @JvmStatic external fun skip(h: Long): Int
    @JvmStatic external fun encode(h: Long, pcm: FloatArray, frames: Int, channels: Int, out: ByteArray): Int
    @JvmStatic external fun close(h: Long)
}

private class Mp3Encoder(shape: Shape) : Encoder {
    private val h = Mp3Lib.open(shape.rate, 2, shape.kbps).also { check(it != 0L) { "LAME did not start" } }
    private val fit = Resampler(RATE, shape.rate, 2)
    private val out = ByteArray(32 * 1024)

    override fun encode(pcm: FloatArray): List<Packet> {
        val s = fit.push(pcm, pcm.size / 2)
        val n = Mp3Lib.encode(h, s, s.size / 2, 2, out)
        check(n >= 0) { "LAME failed: $n" }
        return if (n == 0) none else listOf(Packet(out.copyOf(n), BLOCK)) // whole frames, as many as were ready
    }

    override fun close() = Mp3Lib.close(h)
}

private class OpusEncoder(shape: Shape) : Encoder {
    private val h = OpusLib.open(2, shape.kbps).also { check(it != 0L) { "Opus did not start" } }
    private val out = ByteArray(4000)
    override val skip = OpusLib.skip(h)

    override fun encode(pcm: FloatArray): List<Packet> {
        val n = OpusLib.encode(h, pcm, BLOCK, 2, out)
        check(n > 0) { "Opus failed: $n" }
        return listOf(Packet(out.copyOf(n), BLOCK))
    }

    override fun close() = OpusLib.close(h)
}

/** AAC-LC by Android itself, with ADTS headers. */
private class AacEncoder(private val shape: Shape) : Encoder {
    private val fit = Resampler(RATE, shape.rate, 2)
    private val info = MediaCodec.BufferInfo()
    private var fed = 0L
    private val codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_AAC).apply {
        configure(
            MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_AAC, shape.rate, 2).apply {
                setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
                setInteger(MediaFormat.KEY_BIT_RATE, shape.kbps * 1000)
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 16 * 1024)
            },
            null, null, MediaCodec.CONFIGURE_FLAG_ENCODE,
        )
        start()
    }

    override fun encode(pcm: FloatArray): List<Packet> {
        val s = fit.push(pcm, pcm.size / 2)
        val i = codec.dequeueInputBuffer(20_000)
        if (i >= 0) {
            val b = codec.getInputBuffer(i)!!
            b.clear()
            val to = b.asShortBuffer()
            for (v in s) to.put((v * 32767f).coerceIn(-32768f, 32767f).toInt().toShort())
            codec.queueInputBuffer(i, 0, s.size * 2, fed * 1_000_000 / shape.rate, 0)
            fed += s.size / 2
        }
        val out = ArrayList<Packet>(2)
        while (true) {
            val o = codec.dequeueOutputBuffer(info, 0)
            if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) continue
            if (o < 0) break
            if (info.size > 0 && info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0) {
                val frame = ByteArray(info.size)
                codec.getOutputBuffer(o)!!.apply { position(info.offset); get(frame) }
                out += Packet(adts(frame, frame.size, shape.rate, 2), 1024 * RATE / shape.rate)
            }
            codec.releaseOutputBuffer(o, false)
        }
        return out
    }

    override fun close() {
        runCatching { codec.stop() }
        codec.release()
    }
}

private val none = emptyList<Packet>()
