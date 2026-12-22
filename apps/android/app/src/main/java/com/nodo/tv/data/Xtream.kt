package com.nodo.tv.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/**
 * The hidden Xtream mode: the app plays the live channels of an Xtream Codes server (a Nodo's own Xtream port, or
 * another panel) with the user and password of a line. Only live TV: categories, channels and the short guide of the
 * channel on screen. It is reached from the technician's menu or by typing "xtream" as the server address; the Nodo
 * features (multicast, kids mode from the operator, payment screen, messages) need the Nodo API and stay off.
 */
/**
 * The hidden menu's key combination, like a TV's service menu: up, down, up, down, up with the volume or the channel
 * keys (either), within 5 seconds. The keys keep doing their own job; the combination is only watched.
 */
class SecretCombo(private val windowMs: Long = 5000) {
    private val seq = ArrayDeque<Pair<Char, Long>>()

    /** Feeds a key press ('u' up, 'd' down, anything else breaks the sequence); true when the combination is done. */
    fun feed(dir: Char, atMs: Long): Boolean {
        if (dir != 'u' && dir != 'd') {
            seq.clear()
            return false
        }
        seq.addLast(dir to atMs)
        while (seq.size > PATTERN.length) seq.removeFirst()
        val done = seq.size == PATTERN.length && seq.joinToString("") { it.first.toString() } == PATTERN &&
            atMs - seq.first().second <= windowMs
        if (done) seq.clear()
        return done
    }

    companion object {
        const val PATTERN = "udud" + "u"

        /** The direction of an Android key code for the combination. */
        fun dir(code: Int): Char = when (code) {
            android.view.KeyEvent.KEYCODE_VOLUME_UP, android.view.KeyEvent.KEYCODE_CHANNEL_UP, android.view.KeyEvent.KEYCODE_PAGE_UP -> 'u'
            android.view.KeyEvent.KEYCODE_VOLUME_DOWN, android.view.KeyEvent.KEYCODE_CHANNEL_DOWN, android.view.KeyEvent.KEYCODE_PAGE_DOWN -> 'd'
            else -> '-'
        }
    }
}

class Xtream(val origin: String, val user: String, val password: String) {

    class Refused(message: String) : Exception(message)

    private fun q(v: String) = URLEncoder.encode(v, "UTF-8")
    private fun seg(v: String) = q(v).replace("+", "%20")

    private suspend fun get(action: String = "", extra: String = ""): String = withContext(Dispatchers.IO) {
        val u = "$origin/player_api.php?username=${q(user)}&password=${q(password)}" + (if (action.isNotEmpty()) "&action=$action" else "") + extra
        val c = URL(u).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 6000
            c.readTimeout = 15000
            c.setRequestProperty("Accept", "application/json")
            val status = c.responseCode
            if (status == 401 || status == 403) throw Refused("Usuario o contraseña incorrectos.")
            if (status >= 400) throw Refused("El servidor respondió $status.")
            c.inputStream.bufferedReader().use { it.readText() }
        } finally {
            c.disconnect()
        }
    }

    /** Signs in: the account's name and state, or [Refused] with why. */
    suspend fun login(): Account = parseAuth(get())

    suspend fun lineup(): Lineup {
        val cats = JSONArray(get("get_live_categories").ifBlank { "[]" })
        val streams = JSONArray(get("get_live_streams").ifBlank { "[]" })
        return buildLineup(cats, streams, this)
    }

    /** Now and next of one channel. */
    suspend fun shortEpg(streamId: Int): GuideEntry? = parseShortEpg(JSONObject(get("get_short_epg", "&stream_id=$streamId&limit=2")))

    /** A channel's programmes from now on, as many as the server gives (up to [limit]), for the guide's days. */
    suspend fun programmes(streamId: Int, limit: Int = 60): List<Program> =
        parseListings(JSONObject(get("get_short_epg", "&stream_id=$streamId&limit=$limit")))

    /** The network test against this server, its speed read from [streamUrl]. */
    fun probe(streamUrl: String, userAgent: String) = StreamProbe("$origin/player_api.php?username=${q(user)}&password=${q(password)}", streamUrl, userAgent)

    fun liveUrl(streamId: Int, ext: String) = "$origin/live/${seg(user)}/${seg(password)}/$streamId.$ext"

    companion object {
        const val DEVICE_ID = -1L

        fun parseAuth(body: String): Account {
            val o = runCatching { JSONObject(body) }.getOrNull() ?: throw Refused("Esa dirección no responde como un servidor de canales.")
            val info = o.optJSONObject("user_info") ?: throw Refused("Esa dirección no responde como un servidor de canales.")
            if (info.optString("auth") != "1" && info.optInt("auth") != 1) throw Refused("Usuario o contraseña incorrectos.")
            val status = info.optString("status")
            if (status.isNotEmpty() && !status.equals("Active", ignoreCase = true)) {
                throw Refused(if (status.equals("Expired", true)) "La cuenta venció." else "La cuenta está en pausa ($status).")
            }
            return Account(name = info.optString("username"), user = info.optString("username"), state = "activo")
        }

        private fun JSONObject.int(name: String, def: Int = 0) = optString(name).toIntOrNull() ?: optInt(name, def)

        fun buildLineup(cats: JSONArray, streams: JSONArray, x: Xtream): Lineup {
            val categories = (0 until cats.length()).mapNotNull { cats.optJSONObject(it) }.mapIndexed { i, c ->
                Category(c.int("category_id"), c.optString("category_name"), i + 1)
            }
            var pos = 0
            val channels = (0 until streams.length()).mapNotNull { streams.optJSONObject(it) }
                .filter { it.optString("stream_type", "live") == "live" }
                .map { s ->
                    pos++
                    val id = s.int("stream_id")
                    Channel(
                        num = s.int("num").takeIf { it > 0 } ?: pos, id = id, key = "xt:$id", name = s.optString("name"),
                        category = s.int("category_id"), logo = s.optString("stream_icon"), audio = emptyList(), subtitles = emptyList(),
                        deliveries = listOf(Delivery("http-ts", x.liveUrl(id, "ts"), emptyList()), Delivery("hls", x.liveUrl(id, "m3u8"), emptyList())),
                    )
                }
                .distinctBy { it.num }
                .sortedBy { it.num }
            return Lineup(version = "xtream", watch = true, cut = false, categories = categories, channels = channels)
        }

        private fun b64(s: String): String = runCatching {
            String(android.util.Base64.decode(s, android.util.Base64.DEFAULT))
        }.getOrElse { runCatching { String(java.util.Base64.getMimeDecoder().decode(s)) }.getOrDefault(s) }

        fun parseShortEpg(o: JSONObject): GuideEntry? {
            val progs = parseListings(o)
            if (progs.isEmpty()) return null
            return GuideEntry(progs.getOrNull(0), progs.getOrNull(1))
        }

        /** The epg_listings of get_short_epg (titles and descriptions in base64), in order. */
        fun parseListings(o: JSONObject): List<Program> {
            val list = o.optJSONArray("epg_listings") ?: return emptyList()
            return (0 until list.length()).mapNotNull { list.optJSONObject(it) }.map { e ->
                Program(b64(e.optString("title")), b64(e.optString("description")),
                    e.optString("start_timestamp").toLongOrNull() ?: 0, e.optString("stop_timestamp").toLongOrNull() ?: 0)
            }.filter { it.title.isNotEmpty() }.sortedBy { it.start }
        }
    }
}
