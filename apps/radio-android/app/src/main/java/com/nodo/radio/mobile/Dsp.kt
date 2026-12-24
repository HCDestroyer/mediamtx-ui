package com.nodo.radio.mobile

import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.log10
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt

// The sound's arithmetic, without anything of Android. Sound is interleaved stereo float at 48 kHz in blocks of 20 ms;
// the microphone is mono.

const val RATE = 48000
const val BLOCK = 960

fun db(v: Float): Float = if (v <= 1e-5f) -100f else 20f * log10(v)
fun gain(db: Float): Float = 10f.pow(db / 20f)

/** Changes the sample rate of a stream of interleaved sound (windowed sinc). */
class Resampler(private val from: Int, private val to: Int, private val channels: Int) {
    private val step = from.toDouble() / to
    private val table: FloatArray
    private var hist = FloatArray(0)
    private var have = 0 // frames in hist
    private var pos = 0.0 // the next output frame, in input frames from the start of hist

    init {
        val cut = minOf(1.0, to.toDouble() / from) * 0.94
        table = FloatArray((PHASES + 1) * TAPS)
        for (p in 0..PHASES) {
            var sum = 0.0
            for (t in 0 until TAPS) {
                val x = t - (HALF - 1) - p.toDouble() / PHASES
                val w = 0.42 + 0.5 * cos(PI * x / HALF) + 0.08 * cos(2 * PI * x / HALF)
                val s = if (abs(x) < 1e-9) cut else sin(PI * x * cut) / (PI * x)
                val v = if (abs(x) >= HALF) 0.0 else s * w
                table[p * TAPS + t] = v.toFloat()
                sum += v
            }
            for (t in 0 until TAPS) table[p * TAPS + t] = (table[p * TAPS + t] / sum).toFloat()
        }
        hist = FloatArray(4096 * channels)
        have = HALF - 1 // silence before the first sample
    }

    /** Takes frames of input and gives the output they make. */
    fun push(input: FloatArray, frames: Int): FloatArray {
        if (from == to) return input.copyOf(frames * channels)
        if ((have + frames) * channels > hist.size) hist = hist.copyOf(maxOf(hist.size * 2, (have + frames) * channels))
        System.arraycopy(input, 0, hist, have * channels, frames * channels)
        have += frames
        val count = maxOf(0, kotlin.math.ceil((have - TAPS + 1 - pos) / step).toInt())
        val out = FloatArray(count * channels)
        var n = 0
        while (n < count) {
            val i = pos.toInt()
            val f = (pos - i) * PHASES
            val p = f.toInt()
            val mix = (f - p).toFloat()
            val a = p * TAPS
            for (c in 0 until channels) {
                var s = 0f
                for (t in 0 until TAPS) {
                    val k = table[a + t] + (table[a + TAPS + t] - table[a + t]) * mix
                    s += k * hist[(i + t) * channels + c]
                }
                out[n * channels + c] = s
            }
            n++
            pos += step
        }
        val gone = minOf(pos.toInt(), have)
        if (gone > 0) {
            System.arraycopy(hist, gone * channels, hist, 0, (have - gone) * channels)
            have -= gone
            pos -= gone
        }
        return out
    }

    private companion object {
        const val TAPS = 32
        const val HALF = TAPS / 2
        const val PHASES = 256
    }
}

/** Any number of channels to stereo. */
fun toStereo(pcm: FloatArray, frames: Int, channels: Int): FloatArray {
    if (channels == 2) return pcm.copyOf(frames * 2)
    val out = FloatArray(frames * 2)
    for (i in 0 until frames) {
        var l = pcm[i * channels]
        var r = if (channels > 1) pcm[i * channels + 1] else l
        if (channels > 2) { // the centre, which has the voices
            val c = pcm[i * channels + 2] * 0.7f
            l = (l + c) * 0.7f
            r = (r + c) * 0.7f
        }
        out[2 * i] = l
        out[2 * i + 1] = r
    }
    return out
}

/** The highest peak since it was last read. */
class Peak {
    @Volatile private var top = 0f
    fun add(pcm: FloatArray, n: Int = pcm.size) {
        var p = top
        for (i in 0 until n) p = maxOf(p, abs(pcm[i]))
        top = p
    }

    fun take(): Float = top.also { top = 0f }
}

/** Keeps a voice at the same level, near or far from the phone, and takes out the rumble of wind and hands. */
class VoiceLevel {
    private val hp = HighPass(90.0)
    private var rms = 0f
    private var up = 0f // dB added now

    fun process(voice: FloatArray, level: Boolean) {
        hp.process(voice)
        var e = 0f
        for (v in voice) e += v * v
        val now = sqrt(e / voice.size)
        rms += (now - rms) * if (now > rms) 0.35f else 0.06f
        val from = up
        if (!level) up = 0f
        else if (db(rms) > GATE) { // nobody speaking: the level stays, or the noise would come up
            val want = (TARGET - db(rms)).coerceIn(-12f, 18f)
            up += (want - up).coerceIn(-0.4f, 0.12f) // per block: 20 dB a second down, 6 up
        }
        val a = gain(from)
        val b = gain(up)
        for (i in voice.indices) voice[i] *= a + (b - a) * i / voice.size
    }

    private companion object {
        const val TARGET = -18f
        const val GATE = -45f
    }
}

private class HighPass(hz: Double) {
    private val b0: Double
    private val b1: Double
    private val a1: Double
    private val a2: Double
    private var x1 = 0.0
    private var x2 = 0.0
    private var y1 = 0.0
    private var y2 = 0.0

    init {
        val w = 2 * PI * hz / RATE
        val alpha = sin(w) / (2 * 0.7071)
        val a0 = 1 + alpha
        b0 = (1 + cos(w)) / 2 / a0
        b1 = -(1 + cos(w)) / a0
        a1 = -2 * cos(w) / a0
        a2 = (1 - alpha) / a0
    }

    fun process(s: FloatArray) {
        for (i in s.indices) {
            val x = s[i].toDouble()
            val y = b0 * x + b1 * x1 + b0 * x2 - a1 * y1 - a2 * y2
            x2 = x1; x1 = x; y2 = y1; y1 = y
            s[i] = y.toFloat()
        }
    }
}

/** Nothing goes out over -1 dBFS. */
class Limiter {
    private var g = 1f
    private val back = 1f - exp(-1f / (0.15f * RATE / STEP))

    fun process(s: FloatArray) {
        var at = 0
        while (at < s.size) {
            val end = minOf(at + STEP * 2, s.size)
            var p = 0f
            for (i in at until end) p = maxOf(p, abs(s[i]))
            val need = if (p > TOP) TOP / p else 1f
            g = if (need < g) need else g + (need - g) * back
            if (g < 0.9999f) for (i in at until end) s[i] *= g
            at = end
        }
    }

    private companion object {
        const val STEP = 48 // a millisecond
        const val TOP = 0.891f
    }
}

/** What the person at the phone has set. */
data class Knobs(val mic: Boolean = false, val music: Float = 1f, val duck: Boolean = true, val level: Boolean = true)

/** The desk: the microphone over the music and the carts. */
class Mixer {
    private val voice = VoiceLevel()
    private val limit = Limiter()
    private var micGain = 0f
    private var musicGain = 1f

    /**
     * Mixes a block. voice is mono (null: no microphone), music and carts stereo. air gets what is sent, and own the
     * same without the voice, for the headphones: one's own voice coming back late is impossible to speak over.
     */
    fun mix(knobs: Knobs, mic: FloatArray?, music: FloatArray, carts: FloatArray, air: FloatArray, own: FloatArray) {
        mic?.let { voice.process(it, knobs.level) }
        val toMic = if (knobs.mic) 1f else 0f
        val toMusic = knobs.music * if (knobs.mic && knobs.duck) DUCK else 1f
        for (i in 0 until BLOCK) {
            micGain = toward(micGain, toMic, 1f / (0.03f * RATE))
            musicGain = toward(musicGain, toMusic, if (toMusic < musicGain) 1f / (0.3f * RATE) else 1f / (0.8f * RATE))
            val v = if (mic == null) 0f else mic[i] * micGain
            for (c in 0..1) {
                val k = 2 * i + c
                val s = music[k] * musicGain + carts[k]
                own[k] = s
                air[k] = s + v
            }
        }
        limit.process(air)
        for (k in own.indices) own[k] = own[k].coerceIn(-1f, 1f)
    }

    private fun toward(at: Float, to: Float, step: Float) = if (at < to) minOf(to, at + step) else maxOf(to, at - step)

    companion object {
        const val DUCK = 0.25f // 12 dB down
    }
}

/** Sound on its way between two threads: who writes waits when it is full, who reads never waits. */
class Ring(frames: Int) {
    private val data = FloatArray(frames * 2)
    private var start = 0
    private var size = 0
    private var closed = false
    private var ended = false
    private val lock = Object()

    /** Waits for room. False when nobody wants it any more. */
    fun write(s: FloatArray): Boolean = synchronized(lock) {
        var at = 0
        while (at < s.size) {
            while (size == data.size && !closed) lock.wait()
            if (closed) return false
            val to = (start + size) % data.size
            val n = minOf(s.size - at, data.size - size, data.size - to)
            System.arraycopy(s, at, data, to, n)
            size += n
            at += n
        }
        true
    }

    /** Adds what there is to dst, up to its size; gives how many frames it had. */
    fun mixInto(dst: FloatArray, gain: Float = 1f): Int = synchronized(lock) {
        val n = minOf(dst.size, size)
        for (i in 0 until n) dst[i] += data[(start + i) % data.size] * gain
        start = (start + n) % data.size
        size -= n
        lock.notifyAll()
        n / 2
    }

    fun end() = synchronized(lock) { ended = true }
    fun close() = synchronized(lock) { closed = true; lock.notifyAll() }
    val done: Boolean get() = synchronized(lock) { ended && size == 0 }
    val ready: Boolean get() = synchronized(lock) { ended || size > data.size / 8 }
}
