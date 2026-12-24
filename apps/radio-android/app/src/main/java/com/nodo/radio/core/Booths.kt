package com.nodo.radio.core

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject

/** A booth this phone knows. One on the network has its address, certificate and this phone's token; one in the cloud,
 * only its web address: its page asks for the password. */
data class Booth(
    val id: String,
    val name: String,
    val address: String = "",
    val port: Int = 0,
    val finger: String = "",
    val token: String = "",
    val cloud: String = "",
    /** The booth inside the tunnel it is in, for when this phone is on another network. */
    val tunnel: String = "",
) {
    val url: String get() = cloud.ifEmpty { "https://$address:$port/" }
}

fun boothsToJson(l: List<Booth>): String = JSONArray(l.map {
    JSONObject().put("id", it.id).put("name", it.name).put("address", it.address).put("port", it.port)
        .put("finger", it.finger).put("token", it.token).put("cloud", it.cloud).put("tunnel", it.tunnel)
}).toString()

fun boothsFromJson(s: String): List<Booth> = runCatching {
    val a = JSONArray(s)
    List(a.length()) { i ->
        a.getJSONObject(i).run {
            Booth(getString("id"), getString("name"), optString("address"), optInt("port"), optString("finger"), optString("token"), optString("cloud"), optString("tunnel"))
        }
    }
}.getOrDefault(emptyList())

/** The same booth paired again takes the place of the old one. */
fun List<Booth>.with(b: Booth): List<Booth> =
    filterNot { it.id == b.id || (b.finger.isNotEmpty() && it.finger == b.finger) || (b.cloud.isNotEmpty() && it.cloud == b.cloud) } + b

/** Kept in the app's private storage, which is left out of every backup (see the manifest). */
class BoothStore(context: Context) {
    private val prefs = context.getSharedPreferences("booths", Context.MODE_PRIVATE)
    fun load(): List<Booth> = boothsFromJson(prefs.getString("list", "") ?: "")
    fun save(l: List<Booth>) = prefs.edit().putString("list", boothsToJson(l)).apply()
}
