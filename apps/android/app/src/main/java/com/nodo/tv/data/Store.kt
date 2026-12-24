package com.nodo.tv.data

import android.content.Context
import java.util.UUID

/** What the app remembers between runs. The device token lives here; the subscriber's password never does. */
class Store(context: Context) {
    private val p = context.getSharedPreferences("nodo", Context.MODE_PRIVATE)

    var server: String
        get() = p.getString("server", "") ?: ""
        set(v) = p.edit().putString("server", v).apply()
    /** The hidden Xtream mode: the server, user and password of a line; an empty server is Nodo mode. */
    var xtServer: String
        get() = p.getString("xtServer", "") ?: ""
        set(v) = p.edit().putString("xtServer", v).apply()
    var xtUser: String
        get() = p.getString("xtUser", "") ?: ""
        set(v) = p.edit().putString("xtUser", v).apply()
    var xtPass: String
        get() = p.getString("xtPass", "") ?: ""
        set(v) = p.edit().putString("xtPass", v).apply()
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
    /** The station heard last in Radio: it plays first the next time. */
    var radioLast: String
        get() = p.getString("radioLast", "") ?: ""
        set(v) = p.edit().putString("radioLast", v).apply()
    var fit: String
        get() = p.getString("fit", "fit") ?: "fit"
        set(v) = p.edit().putString("fit", v).apply()
    /** What the viewer said this device is, the first time: "tv" (remote, always landscape) or "phone" (touch, turns freely). */
    /** "auto", "device" or "software": which video decoder goes first (Options → Video). */
    var videoMode: String
        get() = p.getString("videoMode", "auto") ?: "auto"
        set(v) = p.edit().putString("videoMode", v).apply()
    /** Channels whose video needed the software decoder on this device (their picture never came with its own). */
    var softwareChannels: Set<String>
        // "swChannels": the list 0.10.6 kept also held channels moved for a slow first picture; it is left behind.
        get() = p.getStringSet("swChannels", emptySet())?.toSet() ?: emptySet()
        set(v) = p.edit().putStringSet("swChannels", v).apply()
    /** The accounts saved on this device (JSON, see Accounts). */
    var accounts: String
        get() = p.getString("accounts", "") ?: ""
        set(v) = p.edit().putString("accounts", v).apply()
    var formFactor: String
        get() = p.getString("formFactor", "") ?: ""
        set(v) = p.edit().putString("formFactor", v).apply()
    /** The mode the operator chose last time ("stb" or "app"): the boot receiver opens the app only for "stb". */
    var mode: String
        get() = p.getString("mode", "") ?: ""
        set(v) = p.edit().putString("mode", v).apply()
    /** The technician's «Abrir al encender»: "si", "no", or "" to follow the operator's mode. */
    var autostart: String
        get() = p.getString("autostart", "") ?: ""
        set(v) = p.edit().putString("autostart", v).apply()
    /** Whether Nodo opens by itself on power-on: the technician's choice, else only on a TV in "stb" mode. */
    val wantsAutostart get() = if (autostart.isEmpty()) mode == "stb" else autostart == "si"

    /** Kids mode: channels the family added to the operator's, and those it took out. */
    var kidsAdded: Set<String>
        get() = p.getStringSet("kidsAdded", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("kidsAdded", HashSet(v)).apply()
    var kidsRemoved: Set<String>
        get() = p.getStringSet("kidsRemoved", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("kidsRemoved", HashSet(v)).apply()

    /** Kids mode: the family's PIN (chosen on this device), bedtime "HH:MM" and until when an adult let it go on. */
    /** The family left this TV in kids mode (Opciones → Dejar en modo niños), even without the operator's. */
    var kidsHere: Boolean
        get() = p.getBoolean("kidsHere", false)
        set(v) = p.edit().putBoolean("kidsHere", v).apply()
    var kidsPin: String
        get() = p.getString("kidsPin", "") ?: ""
        set(v) = p.edit().putString("kidsPin", v).apply()
    var kidsBed: String
        get() = p.getString("kidsBed", "") ?: ""
        set(v) = p.edit().putString("kidsBed", v).apply()
    /** The controls locked: keys and touches do nothing until OK (or the padlock) is held 3 s; kept on power-off. */
    var locked: Boolean
        get() = p.getBoolean("locked", false)
        set(v) = p.edit().putBoolean("locked", v).apply()
    /** The operator's messages shown today ("day|id:n,id:n") and the live events the family asked to be reminded of. */
    var msgSeen: String
        get() = p.getString("msgSeen", "") ?: ""
        set(v) = p.edit().putString("msgSeen", v).apply()
    /** "<versionCode>|<day>": the update the person put off today, not offered again until tomorrow. */
    var updateLater: String
        get() = p.getString("updateLater", "") ?: ""
        set(v) = p.edit().putString("updateLater", v).apply()

    /** The guide's programmes to tell when they begin, as JSON (see Reminders). */
    var guideRemind: String
        get() = p.getString("guideRemind", "") ?: ""
        set(v) = p.edit().putString("guideRemind", v).apply()

    /** Ids of the single-time messages this device already showed (the server keeps them too). */
    var msgOnce: String
        get() = p.getString("msgOnce", "") ?: ""
        set(v) = p.edit().putString("msgOnce", v).apply()
    var msgRemind: String
        get() = p.getString("msgRemind", "") ?: ""
        set(v) = p.edit().putString("msgRemind", v).apply()
    /** Screen time a day in kids mode, in minutes (0: no limit), and today's use: day, seconds, minutes added. */
    var kidsLimit: Int
        get() = p.getInt("kidsLimit", 0)
        set(v) = p.edit().putInt("kidsLimit", v).apply()
    var kidsUsedDay: String
        get() = p.getString("kidsUsedDay", "") ?: ""
        set(v) = p.edit().putString("kidsUsedDay", v).apply()
    var kidsUsedSec: Int
        get() = p.getInt("kidsUsedSec", 0)
        set(v) = p.edit().putInt("kidsUsedSec", v).apply()
    var kidsExtraMin: Int
        get() = p.getInt("kidsExtraMin", 0)
        set(v) = p.edit().putInt("kidsExtraMin", v).apply()
    var bedOkUntil: Long
        get() = p.getLong("bedOkUntil", 0)
        set(v) = p.edit().putLong("bedOkUntil", v).apply()

    /** Favourite channels, by their stable key. */
    var favourites: Set<String>
        get() = p.getStringSet("favourites", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("favourites", HashSet(v)).apply()

    /** A random id for devices whose MAC an app cannot read (Android 10 and later). */
    val installId: String
        get() = p.getString("installId", null) ?: UUID.randomUUID().toString().also { p.edit().putString("installId", it).apply() }
}
