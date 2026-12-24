package com.nodo.tv.data

import org.json.JSONObject

/** A station of the node's Radio section. [url] is on the node (with the device's ticket): never the station's own. */
data class RadioStation(val key: String, val name: String, val logo: String, val genre: String, val kids: Boolean, val url: String)

object RadioJson {
    /** GET /nodo/v1/radios: `{"radios":[{"key","name","logo","genre","kids","url"}]}`, addresses resolved on [origin]. */
    fun stations(o: JSONObject, origin: String): List<RadioStation> {
        val a = o.optJSONArray("radios") ?: return emptyList()
        return (0 until a.length()).mapNotNull { i ->
            val r = a.optJSONObject(i) ?: return@mapNotNull null
            val url = r.optString("url")
            if (url.isEmpty()) return@mapNotNull null
            RadioStation(
                key = r.optString("key").ifEmpty { "radio:" + r.optLong("id") },
                name = r.optString("name"),
                logo = resolve(origin, r.optString("logo")),
                genre = r.optString("genre"),
                kids = r.optBoolean("kids"),
                url = resolve(origin, url),
            )
        }
    }

    /** GET /nodo/v1/radios/now: `{"now":{"radio:3":"Artista - Tema"}}`, the song each station plays, by key. */
    fun now(o: JSONObject): Map<String, String> {
        val n = o.optJSONObject("now") ?: return emptyMap()
        return n.keys().asSequence().associateWith { n.optString(it) }.filterValues { it.isNotBlank() }
    }
}
