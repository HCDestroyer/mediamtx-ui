package com.nodo.radio.mobile

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.sin
import kotlin.math.sqrt

class SoundTest {
    private fun tone(hz: Double, rate: Int, frames: Int, amp: Double = 0.5, from: Int = 0) =
        FloatArray(frames * 2) { (amp * sin(2 * PI * hz * (from + it / 2) / rate)).toFloat() }

    private fun rms(s: FloatArray) = sqrt(s.fold(0.0) { a, v -> a + v * v } / s.size).toFloat()

    /** How much of the sound is not the tone it should be, in dB under it. */
    private fun noise(s: FloatArray, hz: Double, rate: Int): Float {
        val n = s.size / 2
        var a = 0.0
        var b = 0.0
        for (i in 0 until n) { a += s[2 * i] * sin(2 * PI * hz * i / rate); b += s[2 * i] * kotlin.math.cos(2 * PI * hz * i / rate) }
        a *= 2.0 / n
        b *= 2.0 / n
        var e = 0.0
        for (i in 0 until n) { val d = s[2 * i] - a * sin(2 * PI * hz * i / rate) - b * kotlin.math.cos(2 * PI * hz * i / rate); e += d * d }
        return db(sqrt(e / n).toFloat()) - db(sqrt((a * a + b * b) / 2).toFloat())
    }

    @Test fun resamplesCleanly() {
        for ((from, to) in listOf(44100 to 48000, 48000 to 44100, 22050 to 48000, 48000 to 32000)) {
            val r = Resampler(from, to, 2)
            val out = ArrayList<Float>()
            // Pieces of any size, as decoders give them.
            var at = 0
            for (n in generateSequence(1) { (it * 7 + 3) % 2300 + 1 }.take(200)) {
                for (v in r.push(tone(1000.0, from, n, from = at), n)) out.add(v)
                at += n
            }
            assertEquals("length $from $to", at.toDouble() * to / from, out.size / 2.0, 40.0)
            val steady = out.toFloatArray().copyOfRange(2000, 2000 + 48000)
            assertEquals("level $from $to", rms(tone(1000.0, to, 24000)), rms(steady), 0.005f)
            assertTrue("noise $from $to ${noise(steady, 1000.0, to)}", noise(steady, 1000.0, to) < -70f)
        }
    }

    @Test fun resamplerDropsWhatDoesNotFit() {
        val r = Resampler(48000, 32000, 2)
        val out = r.push(tone(20000.0, 48000, 48000), 48000) // over 16 kHz it would come back as another tone
        assertTrue(db(rms(out.copyOfRange(4000, 40000))) < -45f)
    }

    @Test fun mixes() {
        val m = Mixer()
        val music = tone(440.0, RATE, BLOCK, 0.4)
        val none = FloatArray(BLOCK * 2)
        val air = FloatArray(BLOCK * 2)
        val own = FloatArray(BLOCK * 2)
        fun run(k: Knobs, n: Int, voice: Float, with: FloatArray = music) = repeat(n) { i ->
            m.mix(k, FloatArray(BLOCK) { (voice * sin(2 * PI * 300 * (i * BLOCK + it) / RATE)).toFloat() }, with, none, air, own)
        }
        run(Knobs(), 20, 0.3f)
        assertEquals("closed microphone does not go out", rms(music), rms(air), 0.001f)
        run(Knobs(mic = true, level = false), 60, 0.3f, none)
        assertEquals("the voice goes out", 0.3f / 1.414f, rms(air), 0.02f)
        assertEquals("and is not in the headphones", 0f, rms(own), 0.0001f)
        run(Knobs(mic = true), 60, 0f)
        assertEquals("the music goes down", rms(music) * Mixer.DUCK, rms(air), 0.003f)
        run(Knobs(mic = true, duck = false), 60, 0f)
        assertEquals("unless asked not to", rms(music), rms(air), 0.003f)
        run(Knobs(music = 0f), 60, 0f)
        assertEquals(0f, rms(air), 0.0001f)
        val loud = tone(100.0, RATE, BLOCK, 1.0)
        repeat(60) { m.mix(Knobs(), null, loud, loud, air, own) }
        assertTrue("never over the top", air.maxOf { abs(it) } <= 0.892f)
        assertTrue(own.maxOf { abs(it) } <= 1f)
    }

    @Test fun levelsTheVoice() {
        for (amp in listOf(0.02, 0.6)) {
            val v = VoiceLevel()
            var b = FloatArray(0)
            repeat(400) { i -> b = FloatArray(BLOCK) { (amp * sin(2 * PI * 300 * (i * BLOCK + it) / RATE)).toFloat() }; v.process(b, true) }
            assertEquals("from $amp", if (amp < 0.1) db(0.02f / 1.414f) + 18f else -18f, db(rms(b)), 1.5f)
        }
        val v = VoiceLevel()
        var b = FloatArray(0)
        repeat(400) { i -> b = FloatArray(BLOCK) { (0.001 * sin(2 * PI * 300 * (i * BLOCK + it) / RATE)).toFloat() }; v.process(b, true) }
        assertTrue("the noise of a quiet place stays down", db(rms(b)) < -58f)
        repeat(100) { i -> b = FloatArray(BLOCK) { (0.3 * sin(2 * PI * 20 * (i * BLOCK + it) / RATE)).toFloat() }; v.process(b, false) }
        assertTrue("the wind's rumble goes", db(rms(b)) < db(0.3f / 1.414f) - 20)
    }

    @Test fun ring() {
        val r = Ring(100)
        val got = FloatArray(60)
        val t = Thread { r.write(FloatArray(500) { 1f }); r.end() }.apply { start() }
        var n = 0
        while (!r.done) { got.fill(0f); n += r.mixInto(got) }
        t.join()
        assertEquals(250, n)
        val full = Ring(10)
        val w = Thread { assertFalse(full.write(FloatArray(100))) }.apply { start() }
        Thread.sleep(50)
        full.close()
        w.join(1000)
        assertFalse("closing lets the writer go", w.isAlive)
    }

    @Test fun adtsHeader() {
        val f = adts(ByteArray(300) { 7 }, 300, 44100, 2)
        assertEquals(307, f.size)
        assertArrayEquals(intArrayOf(0xFF, 0xF1, 0x50, 0x80, 0x26, 0x7F, 0xFC), IntArray(7) { f[it].toInt() and 255 })
    }

    @Test fun ogg() {
        assertEquals("the CRC Ogg uses", 0x89A1897F.toInt(), oggCrc("123456789".toByteArray()))
        val o = OggOpus(2, 312)
        val head = o.head()
        assertEquals("OggS", String(head, 0, 4))
        assertEquals("a new stream starts", 2, head[5].toInt())
        assertEquals("OpusHead", String(head, 28, 8))
        val p = o.pack(Packet(ByteArray(510), 960))
        assertEquals("510 bytes are 255, 255 and 0", listOf(3, 255, 255, 0), (26..29).map { p[it].toInt() and 255 })
        assertEquals(960, (p[6].toInt() and 255) or ((p[7].toInt() and 255) shl 8))
        assertEquals("the third page", 2, p[18].toInt())
    }

    @Test fun shapes() {
        assertEquals(Shape("mp3", 128, 48000), shapeFor(Quality.SAME, null))
        assertEquals(Shape("mp3", 128, 44100), shapeFor(Quality.SAME, Shape("mp3", 128, 44100)))
        assertEquals("a bitrate MP3 does not have", Shape("mp3", 128, 44100), shapeFor(Quality.SAME, Shape("mp3", 131, 44100)))
        assertEquals("a rate that is not known", 48000, shapeFor(Quality.SAME, Shape("aac", 96, 0)).rate)
        assertEquals(Shape("opus", 32, 48000), shapeFor(Quality.LIGHT, Shape("opus", 0)))
    }

    @Test fun stations() {
        val s = parseStation("nodocabina://emisora?v=1&u=http%3A%2F%2Fradio.tv.example%3A8000&m=vivo&k=a%2Bb%26c&n=Radio%20Uno")!!
        assertEquals(listOf<Any>("radio.tv.example", 8000, false, "vivo", "a+b&c", "Radio Uno"), listOf(s.host, s.port, s.tls, s.mount, s.password, s.name))
        for (bad in listOf("nodocabina://vincular?v=1&u=http://a:1&m=x&k=y", "nodocabina://emisora?v=2&u=http://a:1&m=x&k=y", "nodocabina://emisora?v=1&u=http://a:1&m=x", "https://tv.example/", "nodocabina://emisora?v=1&u=file:///a&m=x&k=y"))
            assertNull(bad, parseStation(bad))
        assertEquals(Server("10.0.0.1", 8000, false), parseServer("10.0.0.1"))
        assertEquals(Server("tv.example", 443, true), parseServer("https://tv.example/"))
        assertNull(typedStation("tv.example", "a b", "x", ""))
        assertNull("no header can be slipped in", typedStation("tv.example", "a", "x\r\ny", ""))
        val l = listOf(s.copy(shape = Shape("opus", 64), quality = Quality.LIGHT))
        assertEquals(l, stationsFromJson(stationsToJson(l)))
        val again = l.withStation(typedStation("radio.tv.example:8000", "vivo", "a+b&c", "Otra")!!)
        assertEquals("the same booth is not added twice", listOf(Triple("Otra", Quality.LIGHT, s.id)), again.map { Triple(it.name, it.quality, it.id) })
    }

    @Test fun severalBooths() {
        val code = { i: String, b: String, k: String -> parseStation("nodocabina://emisora?v=1&u=http%3A%2F%2Fradio.tv.example%3A8000&m=vivo&k=$k&n=Radio%20Uno&i=$i&b=$b")!! }
        val studio = code("main", "Estudio", "one")
        val mobile = code("cabina2", "M%C3%B3vil", "two")
        assertEquals("Radio Uno · Móvil", mobile.called)
        val both = emptyList<Station>().withStation(studio).withStation(mobile)
        assertEquals("another booth of the station stays beside the first", listOf("Estudio", "Móvil"), both.map { it.booth })
        assertEquals(both, stationsFromJson(stationsToJson(both)))
        val renewed = both.withStation(code("cabina2", "Calle", "three"))
        assertEquals("its code again, with another password: the same one", listOf("one" to studio.id, "three" to mobile.id), renewed.map { it.password to it.id })
        // One added before the codes said the booth: known by its password, and by its name once the server told it.
        val old = listOf(typedStation("radio.tv.example:8000", "vivo", "two", "Radio Uno")!!)
        assertEquals(listOf("cabina2"), old.withStation(mobile).map { it.input })
        assertEquals("typed with another booth's password", 2, old.withStation(typedStation("radio.tv.example:8000", "vivo", "one", "")!!).size)
        val told = listOf(old[0].copy(booth = "Móvil"))
        assertEquals(listOf("new"), told.withStation(typedStation("radio.tv.example:8000", "vivo", "new", "")!!.copy(booth = "Móvil")).map { it.password })
        assertEquals("another station", 3, both.withStation(typedStation("radio.tv.example:8000", "otra", "one", "")!!).size)
    }

    @Test fun names() {
        assertEquals("Ana - Sol", soundName(" Ana", "Sol ", "x.mp3"))
        assertEquals("mi tema", soundName(null, "", "mi_tema.mp3"))
        assertEquals(".mp3", soundName(null, null, ".mp3"))
        assertEquals("dXNlcjpw", base64("user:p".toByteArray()))
        assertEquals("YQ==", base64("a".toByteArray()))
        assertEquals("/+8=", base64(byteArrayOf(-1, -17)))
    }
}
