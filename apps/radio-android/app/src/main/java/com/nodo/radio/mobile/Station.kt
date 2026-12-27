package com.nodo.radio.mobile

import android.content.Context
import com.nodo.radio.core.newNonce
import org.json.JSONArray
import org.json.JSONObject
import java.net.URI
import java.net.URLDecoder

// The phone as a booth of its own: it sends its microphone, music and carts straight to a station's server.

/** How much of the network the phone uses. The codec is always the station's: changing it cuts some players. */
enum class Quality { SAME, HIGH, LIGHT }

/** An input of a station this phone may transmit to. */
data class Station(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val tls: Boolean,
    val mount: String, // without the slash
    val password: String,
    val user: String = "source",
    val quality: Quality = Quality.SAME,
    /** Goes to the server inside the phone's tunnel, wherever host says. */
    val tunnel: Boolean = false,
    /** What the station was last heard to send, to be like it even when nobody is on the air. */
    val shape: Shape? = null,
    /** Which of the station's booths this phone is: its id, from the panel's code, and its name. */
    val input: String = "",
    val booth: String = "",
) {
    val origin: String get() = (if (tls) "https://" else "http://") + authority
    val authority: String get() = (if (':' in host) "[$host]" else host) + ":$port"
    /** The station with its booth: a station may have several, and this phone several of them. */
    val called: String get() = if (booth.isEmpty()) name else "$name · $booth"

    /** The same booth of the same station. Its password may have changed since, so what the server calls it goes first. */
    fun isSame(o: Station): Boolean = host.equals(o.host, true) && port == o.port && mount == o.mount && when {
        input.isNotEmpty() && o.input.isNotEmpty() -> input == o.input
        password == o.password -> true
        else -> booth.isNotEmpty() && booth == o.booth
    }
}

/** What goes out: codec, bitrate and sample rate, always in stereo (a change of channels also cuts some players). */
data class Shape(val codec: String, val kbps: Int, val rate: Int = 48000) {
    companion object {
        val DEFAULT = Shape("mp3", 128)
    }
}

/** What to send to be like the station, or lighter or better with its codec and rate. */
fun shapeFor(quality: Quality, station: Shape?): Shape {
    val s = station ?: Shape.DEFAULT
    val rate = if (s.codec == "opus") 48000 else s.rate.takeIf { it in intArrayOf(32000, 44100, 48000) } ?: 48000
    val same = s.kbps.takeIf { it >= 24 }?.coerceAtMost(320) ?: if (s.codec == "opus") 96 else 128
    val kbps = when (quality) {
        Quality.SAME -> same
        Quality.HIGH -> if (s.codec == "opus") 128 else 192
        Quality.LIGHT -> when (s.codec) { "opus" -> 32; "aac" -> 48; else -> 64 }
    }
    return Shape(s.codec, if (s.codec == "mp3") mp3Rate(kbps) else kbps, rate)
}

/** MP3 only has these bitrates. */
private fun mp3Rate(kbps: Int): Int = intArrayOf(32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320).minBy { kotlin.math.abs(it - kbps) }

/** Reads nodocabina://emisora?v=1&u=http://host:port&m=MOUNT&k=PASSWORD&n=NAME&i=BOOTH&b=BOOTH NAME, the panel's QR. A
 * panel from before does not say the booth. */
fun parseStation(link: String): Station? {
    val u = runCatching { URI(link.trim()) }.getOrNull() ?: return null
    if (u.scheme != "nodocabina" || u.host != "emisora") return null
    val q = (u.rawQuery ?: return null).split('&').mapNotNull {
        val p = it.split('=', limit = 2).takeIf { p -> p.size == 2 } ?: return@mapNotNull null
        p[0] to (runCatching { URLDecoder.decode(p[1], "UTF-8") }.getOrNull() ?: return null)
    }.toMap()
    if (q["v"] != "1") return null
    return typedStation(q["u"].orEmpty(), q["m"].orEmpty(), q["k"].orEmpty(), q["n"].orEmpty())
        ?.copy(input = q["i"].orEmpty().filter { !it.isISOControl() }.take(64), booth = shown(q["b"].orEmpty()))
}

private fun shown(name: String): String = name.filter { !it.isISOControl() }.trim().take(60)

private val MOUNT = Regex("""[A-Za-z0-9._~/-]{1,100}""")

/** A station as people type it: "radio.example:8000", with http:// or https:// or without. */
fun typedStation(address: String, mount: String, password: String, name: String): Station? {
    val at = parseServer(address) ?: return null
    val m = mount.trim().trim('/')
    val k = password.trim()
    if (!MOUNT.matches(m) || k.isEmpty() || k.length > 200 || k.any { it.isISOControl() }) return null
    val n = shown(name).ifEmpty { m }
    return Station(newNonce(), n, at.host, at.port, at.tls, m, k)
}

data class Server(val host: String, val port: Int, val tls: Boolean)

fun parseServer(address: String): Server? {
    val t = address.trim().let { if ("://" in it) it else "http://$it" }.replace(Regex("^icecast", RegexOption.IGNORE_CASE), "http")
    val u = runCatching { URI(t) }.getOrNull() ?: return null
    val tls = when (u.scheme?.lowercase()) { "http" -> false; "https" -> true; else -> return null }
    val host = u.host?.trim('[', ']') ?: return null
    if (host.isEmpty() || u.userInfo != null) return null
    val port = if (u.port > 0) u.port else if (tls) 443 else 8000
    return if (port <= 65535) Server(host, port, tls) else null
}

fun shapeToJson(s: Shape): JSONObject = JSONObject().put("codec", s.codec).put("kbps", s.kbps).put("rate", s.rate)

fun shapeFromJson(o: JSONObject): Shape? =
    o.optString("codec").takeIf { it in CODECS }?.let { Shape(it, o.optInt("kbps"), o.optInt("rate", 48000)) }

val CODECS = setOf("mp3", "aac", "opus")

fun stationsToJson(l: List<Station>): String = JSONArray(l.map { s ->
    JSONObject().put("id", s.id).put("name", s.name).put("host", s.host).put("port", s.port).put("tls", s.tls)
        .put("mount", s.mount).put("password", s.password).put("user", s.user).put("quality", s.quality.name).put("tunnel", s.tunnel)
        .put("input", s.input).put("booth", s.booth)
        .also { o -> s.shape?.let { o.put("shape", shapeToJson(it)) } }
}).toString()

fun stationsFromJson(s: String): List<Station> = runCatching {
    val a = JSONArray(s)
    List(a.length()) { i ->
        a.getJSONObject(i).run {
            Station(
                getString("id"), getString("name"), getString("host"), getInt("port"), getBoolean("tls"), getString("mount"),
                getString("password"), optString("user", "source"),
                Quality.entries.firstOrNull { it.name == optString("quality") } ?: Quality.SAME, optBoolean("tunnel"), optJSONObject("shape")?.let(::shapeFromJson),
                optString("input"), optString("booth"),
            )
        }
    }
}.getOrDefault(emptyList())

/** The same booth added again takes the place of the old one, and keeps what was chosen for it. Another one of the station
 * stays beside it. */
fun List<Station>.withStation(s: Station): List<Station> {
    val old = firstOrNull { it.id == s.id || it.isSame(s) } ?: return this + s
    val next = if (old.id == s.id) s else s.copy(id = old.id, quality = old.quality, tunnel = old.tunnel, shape = old.shape)
    return map { if (it.id == old.id) next else it }
}

/** Kept in the app's private storage, which is left out of every backup (see the manifest): it has the passwords. */
class StationStore(context: Context) {
    private val prefs = context.getSharedPreferences("stations", Context.MODE_PRIVATE)
    fun load(): List<Station> = stationsFromJson(prefs.getString("list", "") ?: "")
    fun save(l: List<Station>) = prefs.edit().putString("list", stationsToJson(l)).apply()
}
