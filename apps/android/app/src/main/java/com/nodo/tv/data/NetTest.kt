package com.nodo.tv.data

/** What the network test measured, as Nodo TV web reports it. */
data class NetResult(val rttMs: Int, val jitterMs: Int, val downMbps: Double, val channelOnly: Boolean = false) {
    /**
     * A channel in HD needs about 5 Mbps with margin; a jumpy link cuts the picture. Measured with a live channel (an
     * Xtream server has no test file), the speed cannot pass the channel's own rate, so only a very low one is slow.
     */
    val verdict: String
        get() = when {
            channelOnly && downMbps < 1.5 -> "lenta"
            channelOnly && (jitterMs > 40 || rttMs > 150) -> "inestable"
            channelOnly -> "buena"
            downMbps < 5 -> "lenta"
            jitterMs > 40 || rttMs > 150 -> "inestable"
            downMbps < 10 -> "justa"
            else -> "buena"
        }
}

/** Live progress of the test, for its screen. */
data class NetProgress(
    /** "nodo" (the server's test file) or "canal" (an Xtream server: the channel being watched). */
    val via: String = "nodo",
    val phase: String = "rtt", // rtt, down, done, error
    val pings: List<Double> = emptyList(),
    val downBytes: Long = 0,
    val downSec: Double = 0.0,
    val result: NetResult? = null,
    val error: String = "",
)

/** What the test measures against: the Nodo server, or an Xtream server and one of its channels. */
interface NetProbe {
    /** One round trip, in milliseconds. */
    suspend fun ping(): Double
    /** Reads about [kb] kilobytes; [progress] gets the bytes read so far. Returns bytes and seconds. */
    suspend fun download(kb: Int, progress: (Long) -> Unit = {}): Pair<Long, Double>
}

/** An Xtream server: round trips to its API, the speed read from a live channel (up to [kb] of it per piece). */
class StreamProbe(private val pingUrl: String, private val streamUrl: String, private val userAgent: String) : NetProbe {
    private fun open(u: String, readMs: Int): java.net.HttpURLConnection =
        (java.net.URL(u).openConnection() as java.net.HttpURLConnection).apply {
            connectTimeout = 5000
            readTimeout = readMs
            useCaches = false
            setRequestProperty("User-Agent", userAgent)
        }

    override suspend fun ping(): Double = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        val c = open(pingUrl, 5000)
        try {
            val t0 = System.nanoTime()
            val code = c.responseCode
            (if (code < 400) c.inputStream else c.errorStream)?.use { it.readBytes() }
            if (code >= 400) throw java.io.IOException("El servidor respondió $code.")
            (System.nanoTime() - t0) / 1e6
        } finally {
            c.disconnect()
        }
    }

    override suspend fun download(kb: Int, progress: (Long) -> Unit): Pair<Long, Double> = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
        val c = open(streamUrl, 8000)
        try {
            val t0 = System.nanoTime()
            if (c.responseCode >= 400) throw java.io.IOException("El canal respondió ${c.responseCode}.")
            val want = kb * 1024L
            var got = 0L
            val buf = ByteArray(64 * 1024)
            c.inputStream.use { s ->
                // A live channel never ends: stop at the piece's size, or after two seconds.
                while (got < want && System.nanoTime() - t0 < 2_000_000_000L) {
                    val n = s.read(buf, 0, minOf(buf.size.toLong(), want - got).toInt())
                    if (n < 0) break
                    got += n
                    progress(got)
                }
            }
            got to (System.nanoTime() - t0) / 1e9
        } finally {
            c.disconnect()
        }
    }
}

object NetTest {
    private const val TEST_SEC = 3.0

    /** Median of the round trips (the first one also opened the connection, so it is left out) and their variation. */
    fun summarize(pings: List<Double>, bytes: Long, sec: Double, channelOnly: Boolean = false): NetResult {
        val t = if (pings.size > 1) pings.drop(1) else pings
        val sorted = t.sorted()
        val median = sorted.getOrNull(sorted.size / 2) ?: 0.0
        val jitter = if (t.size > 1) t.zipWithNext { a, b -> kotlin.math.abs(b - a) }.average() else 0.0
        return NetResult(Math.round(median).toInt(), Math.round(jitter).toInt(), bytes * 8 / maxOf(sec, 0.001) / 1e6, channelOnly)
    }

    /** Nine round trips, then about three seconds of download in pieces of 1 MB (8 MB on a fast link). */
    suspend fun run(api: NetProbe, onProgress: (NetProgress) -> Unit): NetResult {
        val channel = api is StreamProbe
        var p = NetProgress(via = if (channel) "canal" else "nodo")
        onProgress(p)
        val pings = mutableListOf<Double>()
        repeat(9) {
            pings += api.ping()
            p = p.copy(pings = pings.toList())
            onProgress(p)
        }
        p = p.copy(phase = "down")
        onProgress(p)
        var bytes = 0L
        var sec = 0.0
        var kb = 1024
        for (n in 1..8) {
            val before = bytes
            val (b, s) = api.download(kb) { got -> onProgress(p.copy(downBytes = before + got, downSec = sec)) }
            bytes += b
            sec += s
            p = p.copy(downBytes = bytes, downSec = sec)
            onProgress(p)
            if (sec >= TEST_SEC) break
            kb = if (s < 0.4) 8192 else 1024
        }
        val r = summarize(pings, bytes, sec, channel)
        onProgress(p.copy(phase = "done", result = r))
        return r
    }
}
