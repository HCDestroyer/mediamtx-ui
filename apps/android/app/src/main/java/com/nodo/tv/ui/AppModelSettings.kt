package com.nodo.tv.ui

import android.app.Application
import android.content.ComponentName
import android.content.pm.PackageManager
import androidx.media3.common.util.UnstableApi
import com.nodo.tv.data.GuideReminder
import com.nodo.tv.data.Reminders

/** Options → Video: which decoder goes first; the channel starts again with it. */
@UnstableApi
fun AppModel.nextVideoMode(): String {
    val m = when (store.videoMode) { "auto" -> "device"; "device" -> "software"; else -> "auto" }
    store.videoMode = m
    player?.changeVideoMode(m)
    return m
}

// ---- reminders of the guide ----

@UnstableApi
fun AppModel.guideReminders() = Reminders.decode(store.guideRemind, System.currentTimeMillis() / 1000)

/** Sets or takes away the reminder of a programme to come; says whether it is set now. */
@UnstableApi
fun AppModel.toggleReminder(key: String, p: com.nodo.tv.data.Program): Boolean {
    val (list, on) = Reminders.toggle(guideReminders(), GuideReminder(key, p.start, p.title))
    store.guideRemind = Reminders.encode(list)
    return on
}

/** The reminder due now, taken out of the list: it is told once. */
@UnstableApi
fun AppModel.takeDueReminder(hasChannel: (String) -> Boolean): GuideReminder? {
    val list = guideReminders()
    val r = Reminders.due(list, System.currentTimeMillis() / 1000, hasChannel) ?: return null
    store.guideRemind = Reminders.encode(list - r)
    return r
}

/** Bedtime: kids mode rests from the family's hour until 6 in the morning, unless an adult let it go on. */
@UnstableApi
fun AppModel.bedtime(now: java.util.Calendar = java.util.Calendar.getInstance()): Boolean {
    val at = store.kidsBed
    if (at.isEmpty() || !kids || store.bedOkUntil > now.timeInMillis) return false
    val p = at.split(":")
    val bed = (p.getOrNull(0)?.toIntOrNull() ?: return false) * 60 + (p.getOrNull(1)?.toIntOrNull() ?: 0)
    val mins = now.get(java.util.Calendar.HOUR_OF_DAY) * 60 + now.get(java.util.Calendar.MINUTE)
    return mins >= bed || mins < 6 * 60
}

@UnstableApi
private fun AppModel.today(): String {
    val c = java.util.Calendar.getInstance()
    return "${c.get(java.util.Calendar.YEAR)}-${c.get(java.util.Calendar.DAY_OF_YEAR)}"
}

@UnstableApi
private fun AppModel.usageToday() {
    if (store.kidsUsedDay != today()) {
        store.kidsUsedDay = today()
        store.kidsUsedSec = 0
        store.kidsExtraMin = 0
    }
}

/** Screen time left today in kids mode, in seconds; -1 without a limit. */
@UnstableApi
fun AppModel.kidsLeft(): Int {
    if (store.kidsLimit <= 0) return -1
    usageToday()
    return maxOf(0, (store.kidsLimit + store.kidsExtraMin) * 60 - store.kidsUsedSec)
}

@UnstableApi
fun AppModel.timeUp(): Boolean = kids && kidsLeft() == 0

/** Counts seconds of a channel playing in kids mode. */
@UnstableApi
fun AppModel.addKidsUsage(sec: Int) {
    if (!kids || store.kidsLimit <= 0) return
    usageToday()
    store.kidsUsedSec = store.kidsUsedSec + sec
}

/** An adult's PIN adds half an hour to today. */
@UnstableApi
fun AppModel.addKidsTime() {
    usageToday()
    store.kidsExtraMin = store.kidsExtraMin + 30
}

/** An adult's PIN lets kids mode go on until 6 in the morning. */
@UnstableApi
fun AppModel.unlockBedtime() {
    val c = java.util.Calendar.getInstance()
    if (c.get(java.util.Calendar.HOUR_OF_DAY) >= 6) c.add(java.util.Calendar.DAY_OF_MONTH, 1)
    c.set(java.util.Calendar.HOUR_OF_DAY, 6); c.set(java.util.Calendar.MINUTE, 0); c.set(java.util.Calendar.SECOND, 0)
    store.bedOkUntil = c.timeInMillis
}

@UnstableApi
fun AppModel.setAudio(lang: String) {
    store.audio = lang
    player?.setAudio(lang)
    player?.setSubtitles(store.subtitles, lang)
}

@UnstableApi
fun AppModel.setSubtitles(on: Boolean) {
    store.subtitles = on
    player?.setSubtitles(on, store.audio)
}

/**
 * Whether Nodo may open by itself when the box turns on. Since Android 10 an app opens from the background only
 * with "Mostrar sobre otras apps" granted (or as the home screen, [homeMode]); before, it always may.
 */
@UnstableApi
fun AppModel.canAutostart(): Boolean =
    android.os.Build.VERSION.SDK_INT < android.os.Build.VERSION_CODES.Q || android.provider.Settings.canDrawOverlays(getApplication())

/** The technician menu's «Abrir al encender» line: whether it is on, and whether the box lets it work. */
@UnstableApi
/** Leaves this TV in kids mode, from now on and at every power-on, or takes that off (the operator's stays). */
fun AppModel.keepKids(on: Boolean) {
    store.kidsHere = on
    kidsHere.value = on
    if (on) enterKids()
}

fun AppModel.autostartLabel(): String = "Abrir al encender: " + when {
    homeMode() -> "sí (es la pantalla de inicio)"
    !store.wantsAutostart -> "no"
    canAutostart() -> "sí"
    else -> "falta el permiso"
}

/** OK on that line turns it on or off; on, it asks for the permission the box still lacks. Returns what to tell. */
@UnstableApi
fun AppModel.toggleAutostart(): String {
    if (homeMode()) return "Nodo es la pantalla de inicio: abre solo al encender"
    store.autostart = if (store.wantsAutostart) "no" else "si"
    return when {
        !store.wantsAutostart -> "Nodo ya no abre solo al encender"
        canAutostart() -> "Nodo abre solo al encender"
        // The system's screen: "Mostrar sobre otras apps" → Nodo Play → permitir.
        askAutostart() -> "Permita «Mostrar sobre otras apps» a Nodo Play"
        else -> "Este equipo no tiene esa opción: use Pantalla de inicio: Nodo"
    }
}

/** Opens the system screen where the viewer allows Nodo to open on power-on; false when the box has none. */
@UnstableApi
fun AppModel.askAutostart(): Boolean {
    val ctx = getApplication<Application>()
    val pkg = android.net.Uri.parse("package:" + ctx.packageName)
    val tries = listOf(
        android.content.Intent(android.provider.Settings.ACTION_MANAGE_OVERLAY_PERMISSION, pkg),
        android.content.Intent(android.provider.Settings.ACTION_MANAGE_OVERLAY_PERMISSION),
        android.content.Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg),
    )
    for (i in tries) {
        if (runCatching { ctx.startActivity(i.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess) return true
    }
    return false
}

/** Operator mode on a box: Nodo as the home screen, so the box opens straight into TV. */
@UnstableApi
fun AppModel.homeMode(): Boolean {
    val pm = getApplication<Application>().packageManager
    val c = ComponentName(getApplication(), "com.nodo.tv.HomeMode")
    return pm.getComponentEnabledSetting(c) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED
}

@UnstableApi
fun AppModel.setHomeMode(on: Boolean) {
    val pm = getApplication<Application>().packageManager
    val c = ComponentName(getApplication(), "com.nodo.tv.HomeMode")
    pm.setComponentEnabledSetting(
        c,
        if (on) PackageManager.COMPONENT_ENABLED_STATE_ENABLED else PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
        PackageManager.DONT_KILL_APP,
    )
}
