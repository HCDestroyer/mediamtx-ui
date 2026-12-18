package com.nodo.tv.data

import android.content.Context
import java.util.UUID

/** What the app remembers between runs. The device token lives here; the subscriber's password never does. */
class Store(context: Context) {
    private val p = context.getSharedPreferences("nodo", Context.MODE_PRIVATE)

    var server: String
        get() = p.getString("server", "") ?: ""
        set(v) = p.edit().putString("server", v).apply()
    var token: String
        get() = p.getString("token", "") ?: ""
        set(v) = p.edit().putString("token", v).apply()
    var lastChannel: String
        get() = p.getString("lastChannel", "") ?: ""
        set(v) = p.edit().putString("lastChannel", v).apply()
    var previousChannel: String
        get() = p.getString("previousChannel", "") ?: ""
        set(v) = p.edit().putString("previousChannel", v).apply()
    var audio: String
        get() = p.getString("audio", "") ?: ""
        set(v) = p.edit().putString("audio", v).apply()
    var subtitles: Boolean
        get() = p.getBoolean("subtitles", false)
        set(v) = p.edit().putBoolean("subtitles", v).apply()
    var fit: String
        get() = p.getString("fit", "fit") ?: "fit"
        set(v) = p.edit().putString("fit", v).apply()
    /** The mode the operator chose last time ("stb" or "app"): the boot receiver opens the app only for "stb". */
    var mode: String
        get() = p.getString("mode", "") ?: ""
        set(v) = p.edit().putString("mode", v).apply()

    /** Kids mode: channels the family added to the operator's, and those it took out. */
    var kidsAdded: Set<String>
        get() = p.getStringSet("kidsAdded", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("kidsAdded", HashSet(v)).apply()
    var kidsRemoved: Set<String>
        get() = p.getStringSet("kidsRemoved", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("kidsRemoved", HashSet(v)).apply()

    /** Favourite channels, by their stable key. */
    var favourites: Set<String>
        get() = p.getStringSet("favourites", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("favourites", HashSet(v)).apply()

    /** A random id for devices whose MAC an app cannot read (Android 10 and later). */
    val installId: String
        get() = p.getString("installId", null) ?: UUID.randomUUID().toString().also { p.edit().putString("installId", it).apply() }
}
