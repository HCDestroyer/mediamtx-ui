package com.nodo.tv.data

import org.json.JSONArray
import org.json.JSONObject

/**
 * An account saved on this device: a Nodo server (with this device's token there, so coming back needs no new
 * registration) or an Xtream line. The viewer switches between them without typing anything again.
 */
data class SavedAccount(
    val kind: String, // "nodo" or "xtream"
    val name: String,
    val server: String,
    val user: String = "",
    val pass: String = "",
    val token: String = "",
) {
    val key: String get() = keyOf(kind, server, user)
    val xtream: Boolean get() = kind == "xtream"

    companion object {
        fun keyOf(kind: String, server: String, user: String = ""): String =
            kind + "|" + server.trim().trimEnd('/').lowercase() + "|" + (if (kind == "xtream") user.trim() else "")
    }
}

object Accounts {
    /** At most this many: older ones fall off the end. */
    const val MAX = 12

    fun parse(json: String): List<SavedAccount> = runCatching {
        val a = JSONArray(json)
        (0 until a.length()).mapNotNull { i ->
            val o = a.optJSONObject(i) ?: return@mapNotNull null
            val kind = o.optString("kind")
            val server = o.optString("server")
            if (kind !in setOf("nodo", "xtream") || server.isBlank()) null
            else SavedAccount(kind, o.optString("name").ifBlank { server }, server, o.optString("user"), o.optString("pass"), o.optString("token"))
        }
    }.getOrDefault(emptyList())

    fun encode(list: List<SavedAccount>): String = JSONArray(list.map { a ->
        JSONObject().put("kind", a.kind).put("name", a.name).put("server", a.server)
            .put("user", a.user).put("pass", a.pass).put("token", a.token)
    }).toString()

    /** Saves [a] first in the list (the latest used on top), replacing the same account; keeps its name if [a] has none. */
    fun upsert(list: List<SavedAccount>, a: SavedAccount): List<SavedAccount> {
        val old = list.firstOrNull { it.key == a.key }
        val saved = if (a.name.isBlank() && old != null) a.copy(name = old.name) else a
        return (listOf(saved) + list.filter { it.key != a.key }).take(MAX)
    }

    fun remove(list: List<SavedAccount>, key: String): List<SavedAccount> = list.filter { it.key != key }
}
