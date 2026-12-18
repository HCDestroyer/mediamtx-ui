package com.nodo.tv.data

/** What the network test measured, as Nodo TV web reports it. */
data class NetResult(val rttMs: Int, val jitterMs: Int, val downMbps: Double) {
    /** A channel in HD needs about 5 Mbps with margin; a jumpy link cuts the picture. */
    val verdict: String
        get() = when {
            downMbps < 5 -> "lenta"
            jitterMs > 40 || rttMs > 150 -> "inestable"
            downMbps < 10 -> "justa"
            else -> "buena"
        }
}

/** Live progress of the test, for its screen. */
data class NetProgress(
    val phase: String = "rtt", // rtt, down, done, error
    val pings: List<Double> = emptyList(),
    val downBytes: Long = 0,
    val downSec: Double = 0.0,
    val result: NetResult? = null,
    val error: String = "",
)

object NetTest {
    private const val TEST_SEC = 3.0

    /** Median of the round trips (the first one also opened the connection, so it is left out) and their variation. */
    fun summarize(pings: List<Double>, bytes: Long, sec: Double): NetResult {
        val t = if (pings.size > 1) pings.drop(1) else pings
        val sorted = t.sorted()
        val median = sorted.getOrNull(sorted.size / 2) ?: 0.0
        val jitter = if (t.size > 1) t.zipWithNext { a, b -> kotlin.math.abs(b - a) }.average() else 0.0
        return NetResult(Math.round(median).toInt(), Math.round(jitter).toInt(), bytes * 8 / maxOf(sec, 0.001) / 1e6)
    }

    /** Nine round trips, then about three seconds of download in pieces of 1 MB (8 MB on a fast link). */
    suspend fun run(api: Api, onProgress: (NetProgress) -> Unit): NetResult {
        var p = NetProgress()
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
        val r = summarize(pings, bytes, sec)
        onProgress(p.copy(phase = "done", result = r))
        return r
    }
}
