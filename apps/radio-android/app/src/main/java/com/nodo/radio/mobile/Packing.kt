package com.nodo.radio.mobile

// How the encoders' packets become a stream. A stream starts at every connection (and at every recording), so each
// has a packing of its own.

/** An encoded piece of sound and how many samples (at 48 kHz for Opus) it lasts. */
class Packet(val data: ByteArray, val samples: Int)

interface Packing {
    /** What a new stream starts with. */
    fun head(): ByteArray
    fun pack(p: Packet): ByteArray
}

/** MP3 frames and AAC with its ADTS headers need nothing around them. */
object Plain : Packing {
    override fun head() = ByteArray(0)
    override fun pack(p: Packet) = p.data
}

fun packingFor(shape: Shape, skip: Int): Packing = if (shape.codec == "opus") OggOpus(2, skip) else Plain

private val ADTS_RATES = intArrayOf(96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000)

/** An AAC-LC frame with its ADTS header. */
fun adts(frame: ByteArray, size: Int, rate: Int, channels: Int): ByteArray {
    val n = size + 7
    val r = ADTS_RATES.indexOf(rate)
    require(r >= 0) { "no ADTS rate $rate" }
    val out = ByteArray(n)
    out[0] = 0xFF.toByte()
    out[1] = 0xF1.toByte() // MPEG-4, no CRC
    out[2] = ((1 shl 6) or (r shl 2) or (channels shr 2)).toByte() // AAC-LC
    out[3] = (((channels and 3) shl 6) or (n shr 11)).toByte()
    out[4] = (n shr 3).toByte()
    out[5] = (((n and 7) shl 5) or 0x1F).toByte()
    out[6] = 0xFC.toByte()
    System.arraycopy(frame, 0, out, 7, size)
    return out
}

/** Opus in Ogg (RFC 7845), a page for every packet: what is spoken leaves at once. */
class OggOpus(private val channels: Int, private val skip: Int) : Packing {
    private val serial = java.security.SecureRandom().nextInt()
    private var seq = 0
    private var granule = 0L

    override fun head(): ByteArray {
        val h = java.io.ByteArrayOutputStream()
        h.write("OpusHead".toByteArray())
        h.write(1)
        h.write(channels)
        h.le(skip.toLong(), 2)
        h.le(48000, 4)
        h.le(0, 2) // gain
        h.write(0) // mapping: mono or stereo
        val t = java.io.ByteArrayOutputStream()
        val vendor = "Nodo Radio".toByteArray()
        t.write("OpusTags".toByteArray())
        t.le(vendor.size.toLong(), 4)
        t.write(vendor)
        t.le(0, 4)
        granule = 0
        return page(h.toByteArray(), 2, 0) + page(t.toByteArray(), 0, 0)
    }

    override fun pack(p: Packet): ByteArray {
        granule += p.samples
        return page(p.data, 0, granule)
    }

    private fun page(body: ByteArray, flags: Int, at: Long): ByteArray {
        val out = java.io.ByteArrayOutputStream(body.size + 40)
        out.write("OggS".toByteArray())
        out.write(0)
        out.write(flags)
        out.le(at, 8)
        out.le(serial.toLong(), 4)
        out.le((seq++).toLong(), 4)
        out.le(0, 4) // the CRC, below
        val laces = body.size / 255 + 1
        out.write(laces)
        repeat(laces - 1) { out.write(255) }
        out.write(body.size % 255)
        out.write(body)
        val b = out.toByteArray()
        val crc = oggCrc(b)
        for (i in 0..3) b[22 + i] = (crc ushr (8 * i)).toByte()
        return b
    }
}

private fun java.io.ByteArrayOutputStream.le(v: Long, bytes: Int) = repeat(bytes) { write((v ushr (8 * it)).toInt() and 0xFF) }

private val CRC = IntArray(256) {
    var r = it shl 24
    repeat(8) { r = if (r < 0) (r shl 1) xor 0x04C11DB7 else r shl 1 }
    r
}

fun oggCrc(b: ByteArray): Int {
    var c = 0
    for (x in b) c = (c shl 8) xor CRC[((c ushr 24) xor (x.toInt() and 0xFF))]
    return c
}
