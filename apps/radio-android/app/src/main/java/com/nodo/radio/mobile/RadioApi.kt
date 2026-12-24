package com.nodo.radio.mobile

import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/** What a Nodo Radio server says of the station. One before this app says less: the rest stays unknown. */
data class ServerView(
    val station: String,
    val input: String,
    /** Whether this phone's input is the one on the air; null when the server does not say. */
    val mine: Boolean?,
    val onAir: String, // the name of who is on the air, "" nobody
    val shape: Shape?,
    val listeners: Int?,
    val listen: String, // the listeners' path
)

fun serverView(body: String): ServerView? = runCatching {
    val o = JSONObject(body)
    if (!o.optBoolean("ok")) return null
    val air = o.optJSONObject("air")
    ServerView(
        o.optString("station"), o.optString("input"), air?.optBoolean("mine"), air?.optString("name").orEmpty(),
        air?.let(::shapeFromJson), air?.takeIf { it.has("listeners") }?.getInt("listeners"), air?.optString("listen").orEmpty(),
    )
}.getOrNull()

sealed class Checked {
    data class Ok(val view: ServerView) : Checked()
    data class No(val why: Why) : Checked()
    /** It answers, but it is not a Nodo Radio: an Icecast has no such question. */
    data object Other : Checked()
}

private const val B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

/** java.util's needs Android 8. */
fun base64(b: ByteArray): String = buildString {
    for (i in b.indices step 3) {
        val v = (b[i].toInt() and 255 shl 16) or ((b.getOrElse(i + 1) { 0 }.toInt() and 255) shl 8) or (b.getOrElse(i + 2) { 0 }.toInt() and 255)
        append(B64[v shr 18]).append(B64[v shr 12 and 63])
        append(if (i + 1 < b.size) B64[v shr 6 and 63] else '=').append(if (i + 2 < b.size) B64[v and 63] else '=')
    }
}

/** The small questions to the server, besides the sound itself. */
class RadioApi(private val station: Station, private val agent: String) {
    private fun open(path: String): HttpURLConnection = (URL(station.origin + path).openConnection() as HttpURLConnection).apply {
        connectTimeout = 6000
        readTimeout = 6000
        instanceFollowRedirects = false
        useCaches = false
        setRequestProperty("User-Agent", agent)
        setRequestProperty("Authorization", "Basic " + base64("${station.user}:${station.password}".toByteArray()))
    }

    /** Checks the password without going on the air, and hears what the station sends. */
    fun check(): Checked {
        val c = open("/nodo/check?mount=" + enc(station.mount))
        return try {
            c.requestMethod = "POST"
            c.doOutput = true
            c.setFixedLengthStreamingMode(0)
            c.outputStream.close()
            when (c.responseCode) {
                200 -> serverView(c.inputStream.use { String(it.readBytes()) })?.let { Checked.Ok(it) } ?: Checked.Other
                401 -> Checked.No(Why.PASSWORD)
                404 -> if (c.getHeaderField("Server") == "Nodo Radio") Checked.No(Why.NO_STATION) else Checked.Other
                429 -> Checked.No(Why.WAIT)
                else -> Checked.Other
            }
        } catch (_: IOException) {
            Checked.No(Why.NETWORK)
        } finally {
            c.disconnect()
        }
    }

    fun title(song: String): Boolean {
        val c = open("/admin/metadata?mode=updinfo&charset=UTF-8&mount=" + enc("/" + station.mount) + "&song=" + enc(song))
        return try {
            c.responseCode == 200
        } catch (_: IOException) {
            false
        } finally {
            c.disconnect()
        }
    }

    private fun enc(s: String) = URLEncoder.encode(s, "UTF-8")
}
