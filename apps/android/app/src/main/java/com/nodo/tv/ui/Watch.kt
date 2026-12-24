package com.nodo.tv.ui

import android.view.KeyEvent as AKey
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.nativeKeyCode
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import com.nodo.tv.BuildConfig
import com.nodo.tv.data.Channel
import com.nodo.tv.data.MessagePick
import com.nodo.tv.data.Messages
import com.nodo.tv.data.Statement
import com.nodo.tv.player.PlayState
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first

private enum class Layer { None, List, Guide, Options, Account, Tech, Net, Kids, KidsEdit, Pin, Bed }

@UnstableApi
@Composable
fun WatchScreen(vm: AppModel, onExit: () -> Unit) {
    val lineup by vm.lineup.collectAsState()
    val current by vm.current.collectAsState()
    val guide by vm.guide.collectAsState()
    val tunes by vm.tunes.collectAsState()
    val cut by vm.cutWatching.collectAsState()
    val favourites by vm.favourites.collectAsState()
    val net by vm.net.collectAsState()
    val radios by vm.radio.list.collectAsState() // Nodo Play's Radio (RadioModel): its door in Opciones and in kids mode
    val kidsOff by vm.kidsOff.collectAsState()
    val dev by vm.dev.collectAsState()
    val kidsHere by vm.kidsHere.collectAsState()
    val kids = (dev?.config?.kids == true || kidsHere && !vm.isXtream) && !kidsOff
    val kidsPick by vm.kidsPick.collectAsState()
    val player = vm.player
    val idle = remember { kotlinx.coroutines.flow.MutableStateFlow<PlayState>(PlayState.Idle) }
    val playState by (player?.state ?: idle).collectAsState()
    val noDecoder = remember { kotlinx.coroutines.flow.MutableStateFlow("") }
    val decoder by (player?.decoder ?: noDecoder).collectAsState()
    var bump by remember { mutableIntStateOf(0) } // redraws the options after a change kept outside Compose state

    var layer by remember {
        mutableStateOf(if (vm.bedtime() || vm.timeUp()) Layer.Bed else if (vm.kids) Layer.Kids else Layer.None)
    }
    var banner by remember { mutableStateOf(true) }
    var touched by remember { mutableLongStateOf(0L) }
    var number by remember { mutableStateOf("") }
    var listIndex by remember { mutableIntStateOf(0) }
    var category by remember { mutableIntStateOf(0) } // 0: all, 1: favourites, then the lineup's
    var guideIndex by remember { mutableIntStateOf(0) }
    var dayFocus by remember { mutableStateOf(false) } // ► moved the remote into the day of the channel picked
    var daySel by remember { mutableIntStateOf(0) }
    var dayOff by remember { mutableIntStateOf(0) } // which day the panel shows: 0 today, 1 tomorrow…
    var reminders by remember { mutableStateOf(vm.guideReminders()) }
    val day by vm.day.collectAsState()
    var kidsIndex by remember { mutableIntStateOf(0) }
    var kidsEditIndex by remember { mutableIntStateOf(0) }
    // The family's PIN: why it is asked (leave, bed, set), what was typed, the first entry when choosing one.
    var pinWhy by remember { mutableStateOf("leave") }
    var pinTyped by remember { mutableStateOf("") }
    var pinFirst by remember { mutableStateOf("") }
    var pinSel by remember { mutableIntStateOf(0) }
    var pinError by remember { mutableStateOf("") }
    var pinBack by remember { mutableStateOf(Layer.Kids) }
    var rest by remember { mutableStateOf("bed") } // why kids mode rests: bed or time
    var msg by remember { mutableStateOf<MessagePick?>(null) } // the operator's message on screen
    var msgDone by remember { mutableStateOf("") } // "Listo: le avisamos…" after Recordarme
    var msgOnClose by remember { mutableStateOf(false) } // the remote is on "Atrás · Cerrar" instead of OK
    LaunchedEffect(msg, msgDone) { msgOnClose = false }
    val update by vm.update.collectAsState() // an update of the app on offer from the node
    var msgBooted by remember { mutableStateOf(false) }
    var okHeld by remember { mutableStateOf(false) }
    var okPending by remember { mutableStateOf(false) }
    var topSel by remember { mutableIntStateOf(-1) } // TV list: -1 on the channels, 0 Favoritos, 1 Opciones
    var netBack by remember { mutableStateOf(false) } // the network test: the remote's ring on Volver, not Repetir
    var accIndex by remember { mutableIntStateOf(0) } // Mi cuenta on a TV: 0 Atrás, 1 Versión, 2 Actualización, 3 Cerrar sesión
    var backDownAt by remember { mutableLongStateOf(0L) }
    var optIndex by remember { mutableIntStateOf(0) }
    var topOkAt by remember { mutableLongStateOf(0L) } // OK went down on ⚙ Opciones: held 3 s, the technician menu
    var exitHint by remember { mutableLongStateOf(0L) }
    var fit by remember { mutableStateOf(vm.store.fit) }
    var toast by remember { mutableStateOf("") }
    val locked by vm.locked.collectAsState()
    val lockHint by vm.lockHint.collectAsState()
    var statement by remember { mutableStateOf<Statement?>(null) }
    var pin by remember { mutableStateOf("") }
    var techIndex by remember { mutableIntStateOf(0) }
    var versionTaps by remember { mutableIntStateOf(0) }
    val focus = remember { FocusRequester() }
    val listState = rememberLazyListState()
    // A phone held upright: the picture on top and the channels below to touch. Menus, messages and full screen need
    // the width, so the phone turns sideways for them (the activity follows vm.wide).
    var full by remember { mutableStateOf(false) }
    var numPad by remember { mutableStateOf(false) }
    val activity = androidx.compose.ui.platform.LocalContext.current as? android.app.Activity
    val portrait = !vm.isTv && androidx.compose.ui.platform.LocalConfiguration.current.orientation ==
        android.content.res.Configuration.ORIENTATION_PORTRAIT
    // Upright, the options open as a sheet and the account and the guide fill the screen; the rest needs the width.
    val upright = layer == Layer.Options || layer == Layer.Account || layer == Layer.Guide || layer == Layer.Net
    val wide = !vm.isTv && (full || (layer != Layer.None && !upright) || cut || (update != null && !kids))
    LaunchedEffect(wide) { vm.wide.value = wide }
    androidx.compose.runtime.DisposableEffect(Unit) { onDispose { vm.wide.value = false } }

    val all = lineup?.channels.orEmpty()
    val categories = lineup?.categories.orEmpty().filter { c -> all.any { it.category == c.id } }
    val chips = listOf("Todos", "★ Favoritos") + categories.map { it.name }
    // On a TV, Favoritos and Opciones sit in a row of their own above the categories (many remotes have no Menu key to
    // open Opciones): ▲ from the first channel reaches it, and ‹ › on the categories never stop on them.
    val catSteps = if (vm.isTv) listOf(0) + (2 until chips.size) else chips.indices.toList()
    fun stepCategory(d: Int) {
        val at = catSteps.indexOf(category)
        category = if (at < 0) catSteps[if (d > 0) 0 else catSteps.size - 1] else catSteps[(at + d + catSteps.size) % catSteps.size]
        listIndex = 0
    }
    val kidsList = lineup?.let { com.nodo.tv.data.Kids.channels(it, kidsPick.first, kidsPick.second) }.orEmpty()
    val kidsKeys = kidsList.map { it.key }.toSet()
    // Kids mode has its own channels and no menus. Whatever the way (a swipe, a reminder, the guide opened a moment
    // before), a channel outside the kids' list goes back to theirs, and a layer of the grown-ups closes to the tiles.
    LaunchedEffect(kids, current?.key, kidsKeys) {
        val cur = current
        if (kids && cur != null && kidsList.isNotEmpty() && cur.key !in kidsKeys) vm.tune(kidsList.first())
    }
    LaunchedEffect(kids, layer) {
        if (kids && layer !in KIDS_LAYERS) layer = Layer.Kids
    }
    // Going into kids mode, or out of it, starts the controls afresh: no number pad left open, the whole list again.
    LaunchedEffect(kids) { numPad = false; number = ""; category = 0 }
    // The operator switches kids mode from the panel while the TV is on (it shows within the half minute of the
    // device check): on, the kids' tiles come up; off, the TV leaves the tiles, the PIN or bedtime and plays again.
    var wasKids by remember { mutableStateOf(kids) }
    LaunchedEffect(kids) {
        if (!wasKids && kids && layer == Layer.None) layer = Layer.Kids
        if (wasKids && !kids && !kidsOff && (layer == Layer.Kids || layer == Layer.Bed || layer == Layer.Pin)) {
            val rested = layer == Layer.Bed
            layer = Layer.None
            if (rested) current?.let { vm.tune(it) }
        }
        wasKids = kids
    }
    LaunchedEffect(layer, kids, msg) { vm.plainWatch = layer == Layer.None && !kids && msg == null }
    androidx.compose.runtime.DisposableEffect(Unit) { onDispose { vm.plainWatch = false } }
    /** One step through the kids' channels (never the whole list). */
    fun kidsStep(d: Int) {
        if (kidsList.isEmpty()) return
        val at = kidsList.indexOfFirst { it.key == current?.key }
        vm.tune(kidsList[((if (at < 0) 0 else at + d) % kidsList.size + kidsList.size) % kidsList.size])
    }
    val shown = when (category) {
        0 -> all
        1 -> all.filter { it.key in favourites }
        else -> all.filter { it.category == categories.getOrNull(category - 2)?.id }
    }

    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    // The account screen moves the remote's focus onto its own rows; leaving it, the keys come back here.
    var lastLayer by remember { mutableStateOf(layer) }
    LaunchedEffect(layer) {
        if (layer == Layer.None || lastLayer == Layer.Account) runCatching { focus.requestFocus() }
        lastLayer = layer
    }
    // The hidden combination (▲ ▼ ▲ ▼ ▲ with volume or channel): the technician's menu, behind its PIN.
    val secret by vm.secret.collectAsState()
    LaunchedEffect(secret) { if (secret > 0 && layer != Layer.Pin && layer != Layer.Bed) layer = Layer.Tech }
    // The banner shows on every tune and on a key or a tap, then hides after 4 s; never over an operator's message.
    LaunchedEffect(msg) { if (msg != null) banner = false }
    LaunchedEffect(tunes, touched) {
        if (msg != null) return@LaunchedEffect
        banner = true
        delay(4500)
        banner = false
    }
    LaunchedEffect(number) {
        if (number.isEmpty()) return@LaunchedEffect
        delay(1600)
        if (!vm.tuneNumber(number.toInt())) toast = "No hay canal ${number}"
        number = ""
    }
    // Bedtime is checked every half minute: kids mode rests until morning.
    LaunchedEffect(Unit) {
        while (true) {
            if (vm.bedtime() && layer != Layer.Bed && layer != Layer.Pin && layer != Layer.Options && layer != Layer.KidsEdit) {
                rest = "bed"
                vm.stopPlayback()
                layer = Layer.Bed
            }
            delay(30_000)
        }
    }
    // Screen time: every 15 s of a channel playing in kids mode counts; at the limit the picture rests.
    LaunchedEffect(Unit) {
        while (true) {
            delay(15_000)
            if (vm.kids && layer == Layer.None && vm.current.value != null) {
                vm.addKidsUsage(15)
                if (vm.timeUp()) {
                    rest = "time"
                    vm.stopPlayback()
                    layer = Layer.Bed
                }
            }
        }
    }
    // The operator's messages: asked every 5 minutes; every 20 s one that is due comes up, only over a channel that
    // plays with nothing else on the screen (no banner of a change, no list, no number being typed, no key just now).
    LaunchedEffect(Unit) {
        while (true) {
            delay(5 * 60_000L)
            vm.refreshMessages()
        }
    }
    // A new list (the live events said it changed) is looked at right away, and a message waiting for this device
    // comes up a few seconds after it starts.
    LaunchedEffect(Unit) {
        var wait = 7_000L
        while (true) {
            // A new list, or a picture that just arrived for a message waiting for it.
            kotlinx.coroutines.withTimeoutOrNull(wait) {
                kotlinx.coroutines.flow.merge(vm.messages.drop(1), vm.pictures.drop(1)).first()
            }?.let { delay(1500) }
            wait = 20_000L
            val quiet = layer == Layer.None && !banner && number.isEmpty() && !cut && msg == null &&
                playState is PlayState.Playing && System.currentTimeMillis() - touched > 4000
            if (!quiet) continue
            val keys = all.map { it.key }.toSet()
            // A programme of the guide the family asked for, that begins now: the live event card, once.
            val due = if (kids) null else vm.takeDueReminder { it in keys }
            if (due != null) {
                reminders = vm.guideReminders()
                msgDone = ""
                msg = com.nodo.tv.data.MessagePick(com.nodo.tv.data.Reminders.asMessage(due), begun = true, reminded = true)
                continue
            }
            val p = Messages.next(vm.messages.value, vm.messagesSeen(), vm.messagesReminded(), kids, msgBooted,
                System.currentTimeMillis() / 1000, vm.messagesLastShown(), vm.messagesOnce(), { vm.pictureReady(it) }) { it in keys }
            msgBooted = true
            if (p != null) {
                vm.messageShown(p)
                msgDone = ""
                msg = p
            }
        }
    }
    // A banner hides by itself after the operator's seconds (10 if none); "Listo" after Recordarme, after 2.5 s.
    LaunchedEffect(msg, msgDone) {
        val m = msg ?: return@LaunchedEffect
        if (m.message.kind == "banner" || msgDone.isNotEmpty()) {
            delay(if (msgDone.isNotEmpty()) 2500 else (m.message.seconds.takeIf { it > 0 } ?: 10) * 1000L)
            msg = null
        }
    }
    LaunchedEffect(toast) {
        if (toast.isNotEmpty()) {
            delay(2500)
            toast = ""
        }
    }
    // The row above the categories (Favoritos, Opciones) only exists while the list is open: left selected, the next OK on
    // a channel would open Opciones instead of tuning it.
    LaunchedEffect(layer) { topSel = -1; okPending = false; topOkAt = 0 }
    LaunchedEffect(layer) {
        if (layer == Layer.List) {
            vm.refreshGuide()
            val i = shown.indexOfFirst { it.key == current?.key }.coerceAtLeast(0)
            listIndex = i
            runCatching { listState.scrollToItem(maxOf(0, i - 3)) }
        }
        if (layer == Layer.Account) { accIndex = 0; vm.updateNote.value = ""; statement = vm.statement() }
        if (layer == Layer.Net) netBack = false
        if (layer == Layer.Guide) {
            dayFocus = false
            vm.refreshGuide()
            guideIndex = all.indexOfFirst { it.key == current?.key }.coerceAtLeast(0)
        }
        if (layer == Layer.Bed) vm.stopPlayback()
        if (layer == Layer.Kids && vm.bedtime()) { rest = "bed"; layer = Layer.Bed }
        if (layer == Layer.Kids && vm.timeUp()) { rest = "time"; layer = Layer.Bed }
        if (layer == Layer.Kids) kidsIndex = kidsList.indexOfFirst { it.key == current?.key }.coerceAtLeast(0)
        if (layer == Layer.KidsEdit) kidsEditIndex = 0
        if (layer == Layer.Net) vm.runNetTest()
        if (layer == Layer.Tech) {
            pin = ""
            techIndex = 0
        }
    }
    LaunchedEffect(listIndex, layer) {
        if (layer == Layer.List && shown.isNotEmpty()) {
            val first = listState.firstVisibleItemIndex
            val visible = listState.layoutInfo.visibleItemsInfo.size.coerceAtLeast(6)
            if (listIndex < first + 1 || listIndex > first + visible - 2) {
                runCatching { listState.animateScrollToItem(maxOf(0, listIndex - 3)) }
            }
        }
    }

    fun options(): List<Pair<String, String>> {
        if (bump < 0) return emptyList() // reads bump, so a change of mode redraws the list
        val audios = player?.audioLanguages().orEmpty()
        val a = vm.store.audio.ifEmpty { audios.firstOrNull() ?: "" }
        return (if (radios.isNotEmpty()) listOf("Radio" to "${radios.size} emisoras") else emptyList()) + listOf(
            "Audio" to if (audios.size < 2) (audios.firstOrNull()?.let { langName(it) } ?: "Único") else langName(a),
            "Subtítulos" to if (vm.store.subtitles) "Sí" else "No",
            "Formato" to (FITS.firstOrNull { it.first == fit }?.second ?: "Ajustar"),
            "Video" to videoText(vm.store.videoMode, decoder),
            "Favorito" to if (current?.key in favourites) "★ Sí" else "No",
            "Prueba de red" to "Velocidad y estabilidad de la conexión",
            "Mi cuenta" to "Estado de cuenta y cerrar sesión",
            "Ajustes" to "Cuentas y tipo de equipo",
            "Bloquear controles" to if (vm.isTv) "Para desbloquear: mantener OK 3 s" else "Para desbloquear: mantener el candado",
        ) + (if (vm.kidsEnabled) listOf(
            "Canales para niños" to "${kidsList.size}",
            "Tiempo de pantalla" to if (vm.store.kidsLimit > 0) minutesText(vm.store.kidsLimit * 60) + " al día" else "Sin límite",
            "Hora de dormir" to vm.store.kidsBed.ifEmpty { "Sin horario" },
        ) + (if (vm.store.kidsPin.isNotEmpty()) listOf("Cambiar el PIN" to "") else emptyList()) +
            listOf("Volver al modo niños" to "") + (if (vm.kidsHere.value && dev?.config?.kids != true) listOf("Quitar el modo niños" to "")
            else emptyList()) else if (!vm.isXtream) listOf("Dejar en modo niños" to "Siempre empieza en modo niños") else emptyList()) +
            listOf("Volver a la TV" to "") // the Radio goes first: one OK away, not at the bottom of the list
    }

    fun openPin(why: String, back: Layer) {
        pinWhy = why; pinTyped = ""; pinFirst = ""; pinSel = 0; pinError = ""; pinBack = back; layer = Layer.Pin
    }

    fun pinDone() {
        val creating = vm.store.kidsPin.isEmpty() || pinWhy == "set"
        if (creating && pinFirst.isEmpty()) {
            pinFirst = pinTyped
            pinTyped = ""
            pinError = ""
            return
        }
        if (creating) {
            if (pinTyped != pinFirst) {
                pinFirst = ""
                pinTyped = ""
                pinError = "No coinciden. Elija el PIN otra vez."
                return
            }
            vm.store.kidsPin = pinTyped
        } else if (pinTyped != vm.store.kidsPin) {
            pinTyped = ""
            pinError = "PIN incorrecto"
            return
        }
        when (pinWhy) {
            "leave" -> {
                vm.leaveKids()
                layer = Layer.None
                (current ?: kidsList.firstOrNull())?.let { vm.tune(it) }
            }
            "bed" -> {
                vm.unlockBedtime()
                layer = Layer.Kids
            }
            "time" -> {
                vm.addKidsTime()
                layer = Layer.Kids
            }
            "kids" -> { vm.keepKids(true); layer = Layer.Kids }
            else -> { layer = Layer.Options; toast = "PIN cambiado" }
        }
    }

    fun pinKey(k: String) {
        when (k) {
            "⌫" -> pinTyped = pinTyped.dropLast(1)
            "✓" -> if (pinTyped.length == 4) pinDone()
            else -> if (pinTyped.length < 4) {
                pinTyped += k
                if (pinTyped.length == 4) pinDone()
            }
        }
    }

    fun toggleFav(ch: Channel?) {
        if (ch == null) return
        toast = if (vm.toggleFavourite(ch.key)) "★ ${ch.name} en Favoritos" else "${ch.name} ya no está en Favoritos"
    }

    fun cycleAudio() {
        val audios = player?.audioLanguages().orEmpty()
        if (audios.size < 2) {
            toast = "Este canal tiene un solo audio"
            return
        }
        val at = audios.indexOf(vm.store.audio).let { if (it < 0) 0 else it }
        val next = audios[(at + 1) % audios.size]
        vm.setAudio(next)
        toast = "Audio: ${langName(next)}"
    }

    fun toggleSubs() {
        vm.setSubtitles(!vm.store.subtitles)
        toast = if (vm.store.subtitles) (if (player?.hasSubtitles() == true) "Subtítulos encendidos" else "Subtítulos encendidos · este canal no trae") else "Subtítulos apagados"
    }

    fun nextFit() {
        val i = FITS.indexOfFirst { it.first == fit }
        fit = FITS[(i + 1) % FITS.size].first
        vm.store.fit = fit
    }

    fun optionPressed(i: Int) {
        // By name: the list changes with the mode (Xtream, a box set by the operator, kids).
        when (options().getOrNull(i)?.first) {
                "Audio" -> cycleAudio()
                "Subtítulos" -> toggleSubs()
                "Formato" -> nextFit()
                "Video" -> { vm.nextVideoMode(); bump++ }
                "Favorito" -> toggleFav(current)
                "Radio" -> vm.openRadio()
                "Prueba de red" -> layer = Layer.Net
                "Mi cuenta" -> layer = Layer.Account
                "Ajustes" -> vm.openAccounts()
                "Canales para niños" -> layer = Layer.KidsEdit
                "Tiempo de pantalla" -> {
                    val at = LIMITS.indexOf(vm.store.kidsLimit).coerceAtLeast(0)
                    vm.store.kidsLimit = LIMITS[(at + 1) % LIMITS.size]
                    toast = if (vm.store.kidsLimit == 0) "Sin límite de tiempo" else "Tiempo de pantalla: ${minutesText(vm.store.kidsLimit * 60)} al día"
                }
                "Hora de dormir" -> {
                    val at = BEDTIMES.indexOf(vm.store.kidsBed)
                    vm.store.kidsBed = BEDTIMES[(at + 1) % BEDTIMES.size]
                    vm.store.bedOkUntil = 0
                    toast = if (vm.store.kidsBed.isEmpty()) "Sin hora de dormir" else "Hora de dormir: ${vm.store.kidsBed}, hasta las 6:00"
                }
                "Cambiar el PIN" -> openPin("set", Layer.Options)
                "Volver al modo niños" -> { vm.enterKids(); layer = Layer.Kids }
                // The PIN first, to leave it later; with one already, straight in.
                "Dejar en modo niños" -> if (vm.store.kidsPin.isEmpty()) openPin("kids", Layer.Options) else { vm.keepKids(true); layer = Layer.Kids }
                "Quitar el modo niños" -> { vm.keepKids(false); optIndex = 0; toast = "Esta TV ya no empieza en modo niños" }
                "Bloquear controles" -> { layer = Layer.None; vm.lockControls() }
                else -> layer = Layer.None
        }
    }

    val techPin = BuildConfig.TECH_PIN
    val techUnlocked = techPin.isEmpty() || pin == techPin
    val techActions = listOf(
        "Cambiar servidor", "Pantalla de inicio: " + if (vm.homeMode()) "Nodo" else "la del equipo",
        vm.autostartLabel(),
        if (vm.isXtream) "Dejar el otro servidor" else "Otro servidor", "Cerrar",
    )

    fun techPressed(i: Int) {
        when (i) {
            0 -> vm.changeServer()
            1 -> vm.setHomeMode(!vm.homeMode()).also { techIndex = 1; toast = if (vm.homeMode()) "Nodo es la pantalla de inicio" else "Pantalla de inicio del equipo" }
            2 -> toast = vm.toggleAutostart()
            3 -> if (vm.isXtream) vm.leaveXtream() else vm.openXtream()
            else -> layer = Layer.None
        }
    }

    fun isOk(code: Int) = code == AKey.KEYCODE_DPAD_CENTER || code == AKey.KEYCODE_ENTER || code == AKey.KEYCODE_NUMPAD_ENTER
    fun isBack(code: Int) = code == AKey.KEYCODE_BACK || code == AKey.KEYCODE_ESCAPE || code == AKey.KEYCODE_DEL

    fun listOk() {
        shown.getOrNull(listIndex)?.let { vm.tune(it) }
        layer = Layer.None
    }

    fun closeMessage(byKey: Boolean) {
        msg?.let { if (byKey && msgDone.isEmpty()) vm.countMessage(it.message, "cerrado") }
        msg = null
    }

    fun messageOk() {
        val p = msg ?: return
        val m = p.message
        when {
            msgDone.isNotEmpty() -> msg = null
            m.kind == "evento" && p.begun -> {
                vm.countMessage(m, "ver")
                msg = null
                all.firstOrNull { it.key == m.channel }?.let { vm.tune(it) }
            }
            m.kind == "evento" -> {
                vm.remindMessage(m)
                vm.countMessage(m, "cerrado")
                msgDone = "Listo: le avisamos a las " + hourOf(m.eventAt)
            }
            else -> closeMessage(true)
        }
    }

    fun onKey(code: Int): Boolean {
        // A key on a message is the message's: it neither brings up the channel's banner nor shows it after closing.
        if (msg == null) touched = System.currentTimeMillis()
        val back = code == AKey.KEYCODE_BACK || code == AKey.KEYCODE_ESCAPE || code == AKey.KEYCODE_DEL
        val ok = code == AKey.KEYCODE_DPAD_CENTER || code == AKey.KEYCODE_ENTER || code == AKey.KEYCODE_NUMPAD_ENTER
        // An update on offer: OK installs, Back puts it off; other keys go on (it never holds the remote).
        if (update != null && !kids && layer == Layer.None && msg == null) {
            if (ok) { vm.installUpdate(); return true }
            if (back) { vm.laterUpdate(); return true }
        }
        // An operator's message: OK presses the button in focus (OK first), left and right move between OK and Atrás,
        // Back closes; any other key closes a banner and goes on (zapping is never held).
        msg?.let { p ->
            val card = p.message.kind != "banner"
            if (ok) { if (card && msgOnClose) closeMessage(true) else messageOk(); return true }
            if (back) { closeMessage(true); return true }
            if (card && msgDone.isEmpty() && code in listOf(AKey.KEYCODE_DPAD_LEFT, AKey.KEYCODE_DPAD_RIGHT, AKey.KEYCODE_DPAD_UP, AKey.KEYCODE_DPAD_DOWN)) {
                msgOnClose = code == AKey.KEYCODE_DPAD_RIGHT || code == AKey.KEYCODE_DPAD_DOWN
                return true
            }
            if (card) return true
            closeMessage(true)
        }
        val digit = when (code) {
            in AKey.KEYCODE_0..AKey.KEYCODE_9 -> code - AKey.KEYCODE_0
            in AKey.KEYCODE_NUMPAD_0..AKey.KEYCODE_NUMPAD_9 -> code - AKey.KEYCODE_NUMPAD_0
            else -> -1
        }
        // The operator's channel during a cut: OK or Back go back to how to pay; nothing else changes channel.
        if (cut) {
            if (back || ok) vm.leaveCutChannel()
            return true
        }
        if (kids && back && layer != Layer.Pin && layer != Layer.Bed) backDownAt = System.currentTimeMillis()
        when (layer) {
            Layer.Pin -> {
                when {
                    digit >= 0 -> pinKey(digit.toString())
                    // A keyboard's Backspace erases a number (on the remote, Back still closes).
                    code == AKey.KEYCODE_DEL -> pinKey("⌫")
                    code == AKey.KEYCODE_DPAD_LEFT -> if (pinSel % 3 > 0) pinSel--
                    code == AKey.KEYCODE_DPAD_RIGHT -> if (pinSel % 3 < 2) pinSel++
                    code == AKey.KEYCODE_DPAD_UP -> if (pinSel >= 3) pinSel -= 3
                    code == AKey.KEYCODE_DPAD_DOWN -> if (pinSel < 9) pinSel += 3
                    ok -> pinKey(PIN_KEYS[pinSel])
                    back -> layer = pinBack
                }
                return true
            }
            Layer.Bed -> {
                if (ok) openPin(rest, Layer.Bed)
                return true
            }
            Layer.Kids -> {
                val n = kidsList.size
                when {
                    // -1 is «Salir del modo niños», above the first row of tiles.
                    kidsIndex < 0 -> when { // -2 is the Radio beside it, when there are kids' stations
                        ok && kidsIndex == -2 -> vm.openRadio()
                        ok -> openPin("leave", Layer.Kids)
                        code == AKey.KEYCODE_DPAD_LEFT && radios.any { it.kids } -> kidsIndex = -2
                        code == AKey.KEYCODE_DPAD_RIGHT -> kidsIndex = -1
                        code == AKey.KEYCODE_DPAD_DOWN && n > 0 -> kidsIndex = 0
                    }
                    n == 0 -> if (code == AKey.KEYCODE_DPAD_UP) kidsIndex = -1
                    code == AKey.KEYCODE_DPAD_RIGHT -> kidsIndex = (kidsIndex + 1) % n
                    code == AKey.KEYCODE_DPAD_LEFT -> kidsIndex = (kidsIndex - 1 + n) % n
                    code == AKey.KEYCODE_DPAD_DOWN -> kidsIndex = minOf(n - 1, kidsIndex + 3)
                    code == AKey.KEYCODE_DPAD_UP -> kidsIndex = if (kidsIndex % 6 < 3) -1 else kidsIndex - 3
                    ok -> { kidsList.getOrNull(kidsIndex)?.let { vm.tune(it) }; layer = Layer.None }
                }
                return true
            }
            Layer.KidsEdit -> {
                val n = all.size + 1 // the last row puts back the operator's channels
                when {
                    code == AKey.KEYCODE_DPAD_UP -> kidsEditIndex = (kidsEditIndex - 1 + n) % n
                    code == AKey.KEYCODE_DPAD_DOWN -> kidsEditIndex = (kidsEditIndex + 1) % n
                    code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> kidsEditIndex = maxOf(0, kidsEditIndex - 8)
                    code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> kidsEditIndex = minOf(n - 1, kidsEditIndex + 8)
                    ok -> all.getOrNull(kidsEditIndex)?.let { vm.toggleKidsChannel(it) } ?: run { vm.resetKids(); toast = "Volvieron los canales de niños del operador" }
                    back -> layer = Layer.Options
                }
                return true
            }
            Layer.Guide -> {
                val n = all.size
                if (dayFocus) {
                    val nowSec = System.currentTimeMillis() / 1000
                    val ch = all.getOrNull(guideIndex)
                    val days = ch?.let { day[it.key] }?.let { com.nodo.tv.data.GuideDays.split(it, nowSec) }.orEmpty()
                    when {
                        code == AKey.KEYCODE_DPAD_UP -> { daySel = maxOf(0, daySel - 1); return true }
                        code == AKey.KEYCODE_DPAD_DOWN -> { daySel += 1; return true }
                        code == AKey.KEYCODE_DPAD_LEFT && dayOff == 0 -> { dayFocus = false; return true }
                        code == AKey.KEYCODE_DPAD_LEFT -> { dayOff -= 1; daySel = 0; return true }
                        code == AKey.KEYCODE_DPAD_RIGHT -> { if (dayOff < days.size - 1) { dayOff += 1; daySel = 0 }; return true }
                        ok -> {
                            val p = days.getOrNull(dayOff)?.let { it.getOrNull(daySel.coerceIn(0, maxOf(0, it.size - 1))) }
                            if (ch != null && p != null && p.start > nowSec) {
                                val on = vm.toggleReminder(ch.key, p)
                                reminders = vm.guideReminders()
                                toast = if (on) "Listo: le avisamos a las ${hourOf(p.start)}" else "Aviso quitado"
                                return true
                            }
                        }
                    }
                }
                when {
                    n == 0 -> layer = Layer.None
                    code == AKey.KEYCODE_DPAD_UP -> guideIndex = (guideIndex - 1 + n) % n
                    code == AKey.KEYCODE_DPAD_DOWN -> guideIndex = (guideIndex + 1) % n
                    code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> guideIndex = maxOf(0, guideIndex - 6)
                    code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> guideIndex = minOf(n - 1, guideIndex + 6)
                    ok -> { all.getOrNull(guideIndex)?.let { vm.tune(it) }; layer = Layer.None }
                    back || code == AKey.KEYCODE_GUIDE || code == AKey.KEYCODE_PROG_YELLOW || code == AKey.KEYCODE_DPAD_LEFT -> layer = Layer.None
                    code == AKey.KEYCODE_DPAD_RIGHT -> { dayFocus = true; daySel = 0; dayOff = 0 }
                }
                return true
            }
            Layer.Net -> {
                when {
                    code == AKey.KEYCODE_DPAD_LEFT || code == AKey.KEYCODE_DPAD_UP -> netBack = false
                    code == AKey.KEYCODE_DPAD_RIGHT || code == AKey.KEYCODE_DPAD_DOWN -> netBack = true
                    ok && netBack -> { vm.closeNetTest(); layer = Layer.Options }
                    ok -> vm.runNetTest()
                    back -> { vm.closeNetTest(); layer = Layer.Options }
                }
                return true
            }
            Layer.List -> {
                if (topSel >= 0) {
                    // The row above the categories: ‹ › between Favoritos and Opciones, OK opens, ▼ or Atrás back down.
                    // Opciones opens when OK comes up; held 3 s it is the technician menu (no channel browsing does that).
                    when {
                        code == AKey.KEYCODE_DPAD_LEFT || code == AKey.KEYCODE_DPAD_RIGHT -> topSel = 1 - topSel
                        ok && topSel == 0 -> { category = 1; listIndex = 0; topSel = -1 }
                        ok -> topOkAt = System.currentTimeMillis()
                        code == AKey.KEYCODE_DPAD_DOWN || back -> topSel = -1
                    }
                    return true
                }
                when {
                    vm.isTv && code == AKey.KEYCODE_DPAD_UP && (listIndex == 0 || shown.isEmpty()) -> topSel = 0
                    code == AKey.KEYCODE_DPAD_UP -> listIndex = (listIndex - 1 + shown.size).coerceAtLeast(0) % maxOf(1, shown.size)
                    code == AKey.KEYCODE_DPAD_DOWN -> listIndex = (listIndex + 1) % maxOf(1, shown.size)
                    code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> listIndex = maxOf(0, listIndex - 8)
                    code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> listIndex = minOf(shown.size - 1, listIndex + 8)
                    code == AKey.KEYCODE_DPAD_LEFT -> stepCategory(-1)
                    code == AKey.KEYCODE_DPAD_RIGHT -> stepCategory(+1)
                    // OK acts when released, so holding it can mark a favourite instead.
                    ok -> { okPending = true; okHeld = false }
                    back -> layer = Layer.None
                    digit >= 0 -> { layer = Layer.None; number = (number + digit).takeLast(4) }
                    else -> return false
                }
                return true
            }
            Layer.Options -> {
                val n = options().size
                when {
                    code == AKey.KEYCODE_DPAD_UP -> optIndex = (optIndex - 1 + n) % n
                    code == AKey.KEYCODE_DPAD_DOWN -> optIndex = (optIndex + 1) % n
                    ok || code == AKey.KEYCODE_DPAD_RIGHT || code == AKey.KEYCODE_DPAD_LEFT -> optionPressed(optIndex)
                    back || code == AKey.KEYCODE_MENU -> layer = Layer.None
                    else -> return false
                }
                return true
            }
            Layer.Account -> {
                // The ring starts on Atrás, so OK never signs out by surprise; the rows never take the focus.
                when {
                    back -> layer = Layer.Options
                    code == AKey.KEYCODE_DPAD_UP -> accIndex = (accIndex + 3) % 4
                    code == AKey.KEYCODE_DPAD_DOWN -> accIndex = (accIndex + 1) % 4
                    ok -> when (accIndex) {
                        0 -> layer = Layer.Options
                        1 -> { versionTaps++; if (versionTaps >= 7) { versionTaps = 0; layer = Layer.Tech } }
                        2 -> vm.checkUpdate { layer = Layer.None } // an update on offer shows over the picture
                        else -> { vm.logout(); layer = Layer.None }
                    }
                }
                return true
            }
            Layer.Tech -> {
                if (!techUnlocked) {
                    when {
                        digit >= 0 -> { pin = (pin + digit).take(techPin.length); if (pin.length == techPin.length && pin != techPin) { toast = "PIN incorrecto"; pin = "" } }
                        back -> layer = Layer.None
                    }
                    return true
                }
                when {
                    code == AKey.KEYCODE_DPAD_UP -> techIndex = (techIndex - 1 + techActions.size) % techActions.size
                    code == AKey.KEYCODE_DPAD_DOWN -> techIndex = (techIndex + 1) % techActions.size
                    ok -> techPressed(techIndex)
                    back -> layer = Layer.None
                }
                return true
            }
            Layer.None -> Unit
        }
        if (kids) {
            // Kids mode: change channel and go back to the tiles; no menus.
            when {
                code == AKey.KEYCODE_DPAD_UP || code == AKey.KEYCODE_CHANNEL_UP -> kidsStep(+1)
                code == AKey.KEYCODE_DPAD_DOWN || code == AKey.KEYCODE_CHANNEL_DOWN -> kidsStep(-1)
                back || ok -> layer = Layer.Kids
                else -> return code != AKey.KEYCODE_VOLUME_UP && code != AKey.KEYCODE_VOLUME_DOWN && code != AKey.KEYCODE_VOLUME_MUTE
            }
            return true
        }
        when {
            code == AKey.KEYCODE_DPAD_UP || code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> vm.step(+1)
            code == AKey.KEYCODE_DPAD_DOWN || code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> vm.step(-1)
            ok || code == AKey.KEYCODE_DPAD_RIGHT -> { topSel = -1; okPending = false; layer = Layer.List }
            code == AKey.KEYCODE_DPAD_LEFT || code == AKey.KEYCODE_GUIDE || code == AKey.KEYCODE_PROG_YELLOW -> layer = Layer.Guide
            code == AKey.KEYCODE_MENU || code == AKey.KEYCODE_PROG_BLUE || code == AKey.KEYCODE_SETTINGS -> { optIndex = 0; layer = Layer.Options }
            code == AKey.KEYCODE_PROG_GREEN || code == AKey.KEYCODE_MEDIA_AUDIO_TRACK -> cycleAudio()
            code == AKey.KEYCODE_PROG_RED || code == AKey.KEYCODE_CAPTIONS -> toggleSubs()
            code == AKey.KEYCODE_INFO -> touched = System.currentTimeMillis()
            code == AKey.KEYCODE_LAST_CHANNEL -> vm.previous()
            digit >= 0 -> number = (number + digit).takeLast(4)
            back -> {
                if (vm.isTv) {
                    vm.previous() // like a cable box: Back goes to the channel you were on
                } else {
                    val now = System.currentTimeMillis()
                    if (now - exitHint < 2500) onExit() else { exitHint = now; toast = "Pulse Atrás otra vez para salir" }
                }
            }
            else -> return false
        }
        return true
    }

    // Held keys: OK on a channel marks a favourite, on ⚙ Opciones 3 s the technician menu; Back 3 s leaves kids mode.
    fun onRepeat(code: Int): Boolean {
        if (isOk(code) && layer == Layer.List && topOkAt > 0) {
            if (System.currentTimeMillis() - topOkAt >= 3000) { topOkAt = 0; layer = Layer.Tech }
            return true
        }
        if (isOk(code) && layer == Layer.List && okPending) {
            if (!okHeld) {
                okHeld = true
                toggleFav(shown.getOrNull(listIndex))
            }
            return true
        }
        if (isBack(code) && kids) {
            if (backDownAt > 0 && System.currentTimeMillis() - backDownAt >= 3000 && layer != Layer.Pin && layer != Layer.Bed) {
                backDownAt = 0
                openPin("leave", Layer.Kids)
            }
            return true
        }
        val moves = code == AKey.KEYCODE_DPAD_UP || code == AKey.KEYCODE_DPAD_DOWN || code == AKey.KEYCODE_DPAD_LEFT || code == AKey.KEYCODE_DPAD_RIGHT
        return if (moves && layer != Layer.None) onKey(code) else true
    }

    fun onKeyUp(code: Int): Boolean {
        if (isOk(code) && topOkAt > 0) { val held = System.currentTimeMillis() - topOkAt >= 3000; topOkAt = 0; topSel = -1; optIndex = 0; layer = if (held) Layer.Tech else Layer.Options; return true }
        if (isOk(code) && okPending) {
            okPending = false
            if (!okHeld) listOk()
            okHeld = false
            return true
        }
        if (isBack(code)) {
            backDownAt = 0
            return true
        }
        return false
    }

    // The options: a panel at the side when sideways, a sheet over the channels when upright.
    val sheets: @Composable (Modifier) -> Unit = { m ->
        if (layer == Layer.Options) {
            val scroll = androidx.compose.foundation.rememberScrollState()
            val items = options()
            // The remote's selection stays in view: the list scrolls by the share of the way down it is.
            LaunchedEffect(optIndex, scroll.maxValue) {
                if (items.size > 1) scroll.animateScrollTo(scroll.maxValue * optIndex / (items.size - 1))
            }
            Panel("Opciones", m, scroll) {
                var section = ""
                items.forEachIndexed { i, (label, value) ->
                    val s = optionSection(label)
                    if (s != section) {
                        section = s
                        if (s.isNotEmpty()) T(s, 13, C.gold, FontWeight.Black, Modifier.padding(start = px(20), top = px(if (i == 0) 0 else 14), bottom = px(2)))
                    }
                    val nav = label in OPTION_SCREENS
                    val sel = vm.isTv && i == optIndex
                    Row(
                        Modifier.fillMaxWidth()
                            .border(px(3), if (sel) C.gold else Color.Transparent, RoundedCornerShape(px(16)))
                            .background(if (sel) C.track else Color.Transparent, RoundedCornerShape(px(16)))
                            .clickable { optIndex = i; optionPressed(i) }.padding(horizontal = px(20), vertical = px(13)),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(px(12)),
                    ) {
                        Column(Modifier.weight(1f)) {
                            T(label, 21, if (label == "Volver a la TV") C.muted else C.text, FontWeight.Bold, maxLines = 1)
                            if (nav && value.isNotEmpty()) T(value, 15, C.muted, FontWeight.Normal, maxLines = 1)
                        }
                        if (!nav && value.isNotEmpty()) T(value, 19, C.gold, FontWeight.Black, maxLines = 1)
                        if (nav) T("›", 28, C.muted, FontWeight.Normal)
                    }
                }
                Spacer(Modifier.height(px(8)))
                if (vm.isTv) T("Verde: audio · Rojo: subtítulos · Azul: opciones", 15, C.muted)
            }
        }
    }

    val accountScreen: @Composable () -> Unit = {
        AccountScreen(
            account = vm.device?.account,
            statement = statement,
            deviceLabel = vm.device?.config?.label.orEmpty(),
            version = versionText(),
            update = vm.updateNote.collectAsState().value, onCheckUpdate = { vm.checkUpdate { layer = Layer.None } },
            xtream = vm.isXtream,
            tv = vm.isTv,
            onLogout = { vm.logout(); layer = Layer.None },
            onBack = { layer = Layer.Options },
            onVersionTap = { versionTaps++; if (versionTaps >= 7) { versionTaps = 0; layer = Layer.Tech } },
            picked = if (vm.isTv) accIndex else -1,
        )
    }

    // The guide: beside the channel's days when sideways; upright, one list where a channel opens under itself.
    val guideLayer: @Composable (Boolean) -> Unit = { upright ->
        val picked = all.getOrNull(guideIndex)
        // The day of the channel picked, once the remote rests on it a moment.
        LaunchedEffect(picked?.key) { delay(250); picked?.let { vm.loadDay(it.key) } }
        val pickedDay = picked?.let { day[it.key] }
        val nowSec = System.currentTimeMillis() / 1000
        val pickedDays = pickedDay?.let { com.nodo.tv.data.GuideDays.split(it, nowSec) }.orEmpty()
        if ((dayFocus || !vm.isTv) && pickedDays.isNotEmpty()) {
            dayOff = dayOff.coerceIn(0, pickedDays.size - 1)
            daySel = daySel.coerceIn(0, maxOf(0, pickedDays[dayOff].size - 1))
        }
        val pickedProg = pickedDays.getOrNull(dayOff)?.getOrNull(daySel)
        val hint = "▲ ▼: recorrer · ◄ ►: otro día · " + when {
            picked == null || pickedProg == null || pickedProg.start <= nowSec -> "OK: ver este canal"
            reminders.any { it.key == picked.key && it.start == pickedProg.start } -> "OK: quitar el aviso"
            else -> "OK: avisarme cuando empiece"
        } + " · Atrás: volver"
        GuideScreen(all, guideIndex, current?.key, guide, vm.isTv, upright = upright, onPick = { vm.tune(it); layer = Layer.None }, onClose = { layer = Layer.None },
            day = pickedDay, dayFocus = dayFocus, daySel = daySel, dayOff = dayOff,
            reminded = { p -> picked != null && reminders.any { it.key == picked.key && it.start == p.start } }, dayHint = hint,
            onSelect = { guideIndex = it; dayOff = 0; daySel = 0 },
            onDayShift = { d -> dayOff = maxOf(0, dayOff + d); daySel = 0 },
            onProgram = { p ->
                val ch = picked ?: return@GuideScreen
                when {
                    p.start <= nowSec -> { vm.tune(ch); layer = Layer.None }
                    else -> {
                        daySel = pickedDays.getOrNull(dayOff)?.indexOf(p)?.coerceAtLeast(0) ?: 0
                        val on = vm.toggleReminder(ch.key, p)
                        reminders = vm.guideReminders()
                        toast = if (on) "Listo: le avisamos a las ${hourOf(p.start)}" else "Aviso quitado"
                    }
                }
            })
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .focusRequester(focus)
            .onPreviewKeyEvent { e ->
                val c = e.key.nativeKeyCode
                when {
                    // Key-ups of Back are always ours, so Back never closes the activity behind us.
                    e.type == KeyEventType.KeyUp -> onKeyUp(c)
                    e.type != KeyEventType.KeyDown -> false
                    e.nativeKeyEvent.repeatCount > 0 -> onRepeat(c)
                    else -> onKey(c)
                }
            }
            .focusable()
            .then(if (portrait) Modifier else Modifier
                .pointerInput(Unit) {
                    detectTapGestures(onTap = { touched = System.currentTimeMillis(); if (layer != Layer.None) layer = Layer.None })
                }
                .pointerInput(cut, kids, kidsKeys) {
                    var total = 0f
                    detectVerticalDragGestures(
                        onDragStart = { total = 0f },
                        // Only over the bare picture: with a menu, the guide or a message open, a swipe is theirs.
                        onDragEnd = {
                            if (!cut && layer == Layer.None && msg == null && kotlin.math.abs(total) > 120) {
                                if (kids) kidsStep(if (total < 0) +1 else -1) else vm.step(if (total < 0) +1 else -1)
                            }
                        },
                    ) { _, d -> total += d }
                }),
    ) {
        AndroidView(
            factory = { ctx ->
                PlayerView(ctx).apply {
                    useController = false
                    setShutterBackgroundColor(android.graphics.Color.BLACK)
                    keepScreenOn = true
                    isFocusable = false
                }
            },
            update = { v ->
                if (v.player !== player?.exo) v.player = player?.exo
                v.resizeMode = when (fit) {
                    "zoom" -> AspectRatioFrameLayout.RESIZE_MODE_ZOOM
                    "fill" -> AspectRatioFrameLayout.RESIZE_MODE_FILL
                    else -> AspectRatioFrameLayout.RESIZE_MODE_FIT
                }
            },
            modifier = if (portrait) Modifier.fillMaxWidth().aspectRatio(16f / 9f) else Modifier.fillMaxSize(),
        )

        if (portrait) {
            Column(Modifier.fillMaxSize()) {
                // A tap on the picture shows its controls over it (another tap hides them); it never turns the screen.
                val zapOk = !kids && !cut // stepping moves through the whole list: not in kids mode (its own list) or while cut
                Box(
                    Modifier.fillMaxWidth().aspectRatio(16f / 9f).clickable(
                        interactionSource = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }, indication = null,
                    ) { if (banner) banner = false else touched = System.currentTimeMillis() }
                        // A swipe on the picture changes channel, as sideways: up the next one, down the one before;
                        // sideways, a swipe to the right goes back to the last channel watched.
                        .pointerInput(zapOk) {
                            var dy = 0f
                            var dx = 0f
                            detectDragGestures(
                                onDragStart = { dy = 0f; dx = 0f },
                                onDragEnd = {
                                    if (!zapOk || layer != Layer.None) return@detectDragGestures
                                    if (kotlin.math.abs(dy) > 90 && kotlin.math.abs(dy) > kotlin.math.abs(dx)) vm.step(if (dy < 0) +1 else -1)
                                    else if (dx > 160) vm.previous()
                                },
                            ) { _, d -> dy += d.y; dx += d.x }
                        },
                ) {
                    Scaled { StatusLayer(playState) }
                    androidx.compose.animation.AnimatedVisibility(banner && layer == Layer.None, Modifier.fillMaxSize(), enter = fadeIn(), exit = fadeOut()) {
                        Box(Modifier.fillMaxSize().background(Color(0x66000000))) {
                            // ▲ the next channel, ▼ the one before: like the remote's arrows and a swipe up.
                            // Like a remote: the volume on the left, the channels on the right.
                            Box(Modifier.align(Alignment.CenterStart).padding(start = px(14))) {
                                VolumeColumn(40) { touched = System.currentTimeMillis() }
                            }
                            if (zapOk) Column(Modifier.align(Alignment.CenterEnd).padding(end = px(14)), verticalArrangement = Arrangement.spacedBy(px(12))) {
                                RoundGlyph(G.Up, 52) { vm.step(+1); touched = System.currentTimeMillis() }
                                RoundGlyph(G.Down, 52) { vm.step(-1); touched = System.currentTimeMillis() }
                            }
                            Box(Modifier.align(Alignment.Center)) { RoundGlyph(G.Expand, 52) { full = true } }
                        }
                    }
                }
                PortraitPanel(
                    current, guide, if (kids) emptyList() else chips, category, if (kids) kidsList else shown, favourites, toast, kids = kids,
                    tools = (if (zapOk) listOf(
                        Tool(G.Up, "Canal +") { vm.step(+1) },
                        Tool(G.Down, "Canal −") { vm.step(-1) },
                        Tool(G.Number, "Número") { numPad = true },
                    ) else emptyList()) + (if (kids) emptyList() else listOf(
                        Tool(G.Guide, "Guía") { layer = Layer.Guide },
                        Tool(G.Options, "Opciones") { optIndex = 0; layer = Layer.Options },
                    )) + Tool(G.Expand, "Ampliar") { full = true } + radioTool(radios, kids) { vm.openRadio() } + (if (kids) listOf(
                        Tool(G.Lock, "Salir de niños") { openPin("leave", Layer.None) },
                    ) else emptyList()),
                    onCategory = { category = it },
                    onPick = { vm.tune(it) },
                    onFavourite = { toggleFav(it) },
                    modifier = Modifier.weight(1f),
                )
            }
            if (numPad) NumberPad(onGo = { vm.tuneNumber(it) }, onClose = { numPad = false })
            if (layer == Layer.Account) Scaled { accountScreen() }
            if (layer == Layer.Guide) Scaled { guideLayer(true) }
            if (layer == Layer.Net) Scaled {
                NetScreen(net, vm.isTv, onAgain = { vm.runNetTest() }, onClose = { vm.closeNetTest(); layer = Layer.Options }, upright = true)
            }
            if (layer == Layer.Options) Scaled {
                Box(Modifier.fillMaxSize().background(Color(0x99000000)).pointerInput(Unit) { detectTapGestures { layer = Layer.None } }) {
                    sheets(Modifier.align(Alignment.BottomCenter).heightIn(max = px(880)).pointerInput(Unit) { detectTapGestures { } })
                }
            }
        } else Scaled {
            Box(Modifier.fillMaxSize()) {
                StatusLayer(playState)

                if (cut) {
                    Row(
                        Modifier.align(Alignment.TopCenter).padding(top = px(22)).background(C.panel, RoundedCornerShape(px(30)))
                            .padding(horizontal = px(24), vertical = px(10)),
                        horizontalArrangement = Arrangement.spacedBy(px(14)),
                    ) {
                        T("Servicio en pausa", 18, C.gold, FontWeight.Black)
                        T(if (vm.isTv) "OK o Atrás: cómo pagar" else "Toque Atrás: cómo pagar", 18, C.soft)
                    }
                }

                AnimatedVisibility(banner && layer == Layer.None && current != null, Modifier.align(Alignment.BottomCenter), enter = fadeIn(), exit = fadeOut()) {
                    current?.let { if (kids) KidsBanner(it, kidsList.indexOfFirst { k -> k.key == it.key }, guide[it.key], playState, vm.isTv) else Banner(it, guide[it.key], playState, vm.isTv) }
                }

                if (number.isNotEmpty()) {
                    Box(Modifier.align(Alignment.TopEnd).padding(px(40)).background(C.panel, RoundedCornerShape(px(20))).padding(horizontal = px(28), vertical = px(12))) {
                        T(number, 64, C.gold, FontWeight.Black)
                    }
                }

                if (!vm.isTv && layer == Layer.None && banner && !cut) {
                    // A phone sideways: the volume at the left edge, the channel arrows at the right, under the thumbs.
                    Box(Modifier.align(Alignment.CenterStart).padding(px(28))) { VolumeColumn(72) { touched = System.currentTimeMillis() } }
                    if (!kids) {
                        Column(Modifier.align(Alignment.CenterEnd).padding(px(28)), verticalArrangement = Arrangement.spacedBy(px(20))) {
                            RoundGlyph(G.Up, 84) { vm.step(+1); touched = System.currentTimeMillis() }
                            RoundGlyph(G.Down, 84) { vm.step(-1); touched = System.currentTimeMillis() }
                        }
                    }
                    Row(Modifier.align(Alignment.TopEnd).padding(px(24)), horizontalArrangement = Arrangement.spacedBy(px(12))) {
                        if (full) Chip("Vertical") { full = false }
                        if (kids) {
                            Chip("Mis canales") { layer = Layer.Kids }
                            Chip("Salir del modo niños") { openPin("leave", Layer.None) }
                        } else {
                            Chip("123") { numPad = true }
                            Chip("Canales") { topSel = -1; layer = Layer.List }
                            Chip("Guía") { layer = Layer.Guide }
                            Chip("Opciones") { optIndex = 0; layer = Layer.Options }
                        }
                    }
                }

                if (numPad) NumberPad(onGo = { vm.tuneNumber(it) }, onClose = { numPad = false })

                if (layer == Layer.List) {
                    ChannelList(
                        shown, chips, category, listIndex, current?.key, guide, listState, favourites, vm.isTv,
                        topSel = topSel,
                        onTop = { if (it == 0) { category = 1; listIndex = 0 } else { optIndex = 0; layer = Layer.Options } },
                        onCategory = { category = it; listIndex = 0 },
                        onPick = { vm.tune(it); layer = Layer.None },
                        onFavourite = { toggleFav(it) },
                    )
                }
                if (layer == Layer.Guide) guideLayer(false)
                if (layer == Layer.Account) accountScreen()
                if (layer == Layer.Net) {
                    NetScreen(net, vm.isTv, onAgain = { vm.runNetTest() }, onClose = { vm.closeNetTest(); layer = Layer.Options }, backPicked = netBack)
                }
                if (layer == Layer.Kids) {
                    KidsScreen(kidsList, kidsIndex, guide, vm.isTv, vm.kidsLeft(), onPick = { vm.tune(it); layer = Layer.None },
                        onExit = { openPin("leave", Layer.Kids) }, onRadio = if (radios.any { it.kids }) ({ vm.openRadio() }) else null)
                }
                if (layer == Layer.Pin) {
                    val creating = vm.store.kidsPin.isEmpty() || pinWhy == "set"
                    PinScreen(
                        title = if (creating) (if (pinFirst.isEmpty()) "Elija un PIN de la familia" else "Repita el PIN") else "PIN de la familia",
                        text = if (creating) "Cuatro números que solo sepan las personas adultas. Se pedirá para salir del modo niños, después de la hora de dormir y para dar más tiempo de tele."
                        else if (pinWhy == "bed") "Para seguir viendo después de la hora de dormir."
                        else if (pinWhy == "time") "Para dar media hora más de tele hoy." else "Para salir del modo niños.",
                        typed = pinTyped.length, keys = PIN_KEYS, selected = pinSel, error = pinError, tv = vm.isTv,
                        onKey = { i -> pinSel = i; pinKey(PIN_KEYS[i]) }, onCancel = { layer = pinBack },
                    )
                }
                if (layer == Layer.Bed) {
                    BedScreen(rest == "time", vm.isTv, onAdult = { openPin(rest, Layer.Bed) })
                }
                if (layer == Layer.KidsEdit) {
                    KidsEditPanel(all, kidsKeys, kidsEditIndex, vm.isTv, Modifier.align(Alignment.CenterEnd),
                        onToggle = { vm.toggleKidsChannel(it) }, onReset = { vm.resetKids() }, onClose = { layer = Layer.Options })
                }
                sheets(Modifier.align(Alignment.CenterEnd))
                if (layer == Layer.Tech) {
                    Panel("Menú técnico", Modifier.align(Alignment.CenterEnd)) {
                        if (!techUnlocked) {
                            T("Escriba el PIN del técnico", 22)
                            T("•".repeat(pin.length).padEnd(techPin.length, '–'), 40, C.gold, FontWeight.Black)
                            if (!vm.isTv) T("Use los números del control o del teclado.", 16, C.muted)
                        } else {
                            val s = vm.site
                            val d = vm.device
                            Diag("Servidor", vm.store.server)
                            Diag("Sitio", s?.name ?: "")
                            Diag("Equipo", "${d?.id ?: ""} · ${d?.code ?: ""} · ${com.nodo.tv.data.DeviceInfo.kind(androidx.compose.ui.platform.LocalContext.current)}")
                            Diag("Entrega", when (val p = playState) { is PlayState.Playing -> p.delivery; is PlayState.Tuning -> p.delivery + " (abriendo)"; else -> "—" } +
                                " · configurada: ${d?.config?.delivery?.ifEmpty { "automática" }}" + (d?.config?.fallback?.let { if (it.isNotEmpty()) ", respaldo $it" else "" } ?: ""))
                            Diag("Red", com.nodo.tv.data.DeviceInfo.addresses().joinToString { it.hostAddress ?: "" } + if (d?.config?.wireless == true) " · inalámbrica" else "")
                            player?.stats?.let { st -> Diag("Uso", "${st.opens} aperturas · ${if (st.opens > 0) st.openMsTotal / st.opens else 0} ms · ${st.stalls} pausas · ${st.recoveries} reaperturas") }
                            Diag("Versión", BuildConfig.VERSION_NAME + if (BuildConfig.DEBUG) " (prueba)" else "")
                            Spacer(Modifier.height(px(6)))
                            techActions.forEachIndexed { i, a ->
                                Box(
                                    Modifier.fillMaxWidth().background(if (i == techIndex) C.track else C.chip, RoundedCornerShape(px(14)))
                                        .clickable { techIndex = i; techPressed(i) }.padding(horizontal = px(18), vertical = px(12)),
                                ) { T(a, 20, weight = FontWeight.Black) }
                                Spacer(Modifier.height(px(6)))
                            }
                        }
                    }
                }

                update?.takeIf { !kids && layer == Layer.None && msg == null }?.let { u ->
                    UpdateCard(u, vm.isTv, Modifier.align(Alignment.BottomCenter), onOk = { vm.installUpdate() }, onLater = { vm.laterUpdate() })
                }


                if (toast.isNotEmpty()) {
                    Box(Modifier.align(Alignment.TopCenter).padding(top = px(cutPad(cut))).background(C.panel, RoundedCornerShape(px(26))).padding(horizontal = px(26), vertical = px(12))) {
                        T(toast, 20, weight = FontWeight.Black)
                    }
                }

            }
        }
        // The operator's message, over either layout: a phone held upright keeps its list and does not turn for it.
        msg?.let { p ->
            val card: @Composable (Modifier) -> Unit = { mod ->
                MessageCard(p, msgDone, vm.isTv, all.firstOrNull { it.key == p.message.channel }?.name.orEmpty(), mod,
                    onOk = { messageOk() }, onClose = { closeMessage(true) }, onClosePicked = msgOnClose)
            }
            if (portrait) Scaled { Box(Modifier.fillMaxSize()) { card(Modifier.align(alignmentOf(p.message.place))) } }
            else card(Modifier.align(alignmentOf(p.message.place)))
        }
        // Controls locked: a layer over everything takes every touch; only the padlock, held 3 s, unlocks.
        if (locked) {
            Box(Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures(onTap = { vm.showLockHint() }, onLongPress = { vm.showLockHint() }) })
        }
        lockHint?.let { hint ->
            Row(
                Modifier.align(Alignment.BottomCenter).padding(start = px(24), end = px(24), bottom = px(48))
                    .background(Color(0xF20B0C0F), RoundedCornerShape(px(36)))
                    .padding(start = px(12), end = px(28), top = px(12), bottom = px(12)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(16)),
            ) {
                Box(
                    Modifier.size(px(72)).background(C.tile, CircleShape).pointerInput(Unit) {
                        detectTapGestures(onPress = { vm.unlockHold(true); tryAwaitRelease(); vm.unlockHold(false) })
                    },
                    contentAlignment = Alignment.Center,
                ) { T("🔒", 30) }
                T(hint, if (vm.isTv) 22 else 17, weight = FontWeight.Black)
            }
        }
    }
}

private fun cutPad(cut: Boolean) = if (cut) 80 else 28

internal fun hourOf(unix: Long): String {
    val c = java.util.Calendar.getInstance().apply { timeInMillis = unix * 1000 }
    return "${c.get(java.util.Calendar.HOUR_OF_DAY)}:" + c.get(java.util.Calendar.MINUTE).toString().padStart(2, '0')
}

private val PIN_KEYS = listOf("1", "2", "3", "4", "5", "6", "7", "8", "9", "⌫", "0", "✓")
private val LIMITS = listOf(0, 30, 60, 90, 120, 180, 240)

internal fun minutesText(sec: Int): String {
    val m = (sec + 59) / 60
    val h = m / 60
    return if (h > 0) "$h h" + (if (m % 60 > 0) " ${m % 60} min" else "") else "$m min"
}

private val BEDTIMES = listOf("", "19:00", "19:30", "20:00", "20:30", "21:00", "21:30", "22:00")

/** Options that open a screen of their own (shown with ›), not a value that changes in place. */
private val OPTION_SCREENS = setOf("Radio", "Prueba de red", "Mi cuenta", "Ajustes", "Bloquear controles", "Canales para niños", "Cambiar el PIN", "Volver al modo niños", "Dejar en modo niños")

/** The heading an option goes under. */
private fun optionSection(label: String) = when (label) {
    "Audio", "Subtítulos", "Formato", "Video", "Favorito" -> "ESTE CANAL"
    "Prueba de red", "Mi cuenta", "Ajustes", "Bloquear controles" -> "CUENTA Y EQUIPO"
    "Volver a la TV" -> ""
    "Radio" -> "RADIO"
    else -> "NIÑOS"
}

/** Options → Video: the mode, and which kind of decoder is playing now. */
private fun videoText(mode: String, decoder: String): String {
    val m = when (mode) { "device" -> "Del equipo"; "software" -> "Por software"; else -> "Automático" }
    if (decoder.isEmpty()) return m
    val soft = decoder.startsWith("c2.android.") || decoder.startsWith("OMX.google.") || decoder.contains(".sw.")
    return m + if (soft) " · software" else " · equipo"
}

/** The screen place of a message ("arriba-izquierda" … "abajo-derecha") as an alignment in the watch box. */
private fun alignmentOf(place: String): Alignment = when (place) {
    "arriba-izquierda" -> Alignment.TopStart
    "arriba" -> Alignment.TopCenter
    "arriba-derecha" -> Alignment.TopEnd
    "izquierda" -> Alignment.CenterStart
    "derecha" -> Alignment.CenterEnd
    "abajo-izquierda" -> Alignment.BottomStart
    "abajo" -> Alignment.BottomCenter
    "abajo-derecha" -> Alignment.BottomEnd
    else -> Alignment.Center
}

/** The layers kids mode may show: the tiles, the picture, the bedtime rest, the PIN (its editor opens only after it) and the technician's hidden menu. */
private val KIDS_LAYERS = setOf(Layer.None, Layer.Kids, Layer.Bed, Layer.Pin, Layer.KidsEdit, Layer.Tech)
