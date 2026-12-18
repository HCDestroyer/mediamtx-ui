package com.nodo.tv.ui

import android.view.KeyEvent as AKey
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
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
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.nativeKeyCode
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import com.nodo.tv.BuildConfig
import com.nodo.tv.data.Channel
import com.nodo.tv.data.Statement
import com.nodo.tv.player.PlayState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private enum class Layer { None, List, Options, Account, Tech }

private val FITS = listOf("fit" to "Ajustar", "zoom" to "Llenar", "fill" to "Estirar")

private val LANGS = mapOf(
    "spa" to "Español", "es" to "Español", "eng" to "Inglés", "en" to "Inglés", "por" to "Portugués", "pt" to "Portugués",
    "fra" to "Francés", "fre" to "Francés", "fr" to "Francés", "deu" to "Alemán", "ger" to "Alemán", "ita" to "Italiano",
    "qaa" to "Original", "und" to "Original", "mul" to "Varios",
)

fun langName(code: String) = LANGS[code.lowercase()] ?: code.uppercase()

@UnstableApi
@Composable
fun WatchScreen(vm: AppModel, onExit: () -> Unit) {
    val lineup by vm.lineup.collectAsState()
    val current by vm.current.collectAsState()
    val guide by vm.guide.collectAsState()
    val tunes by vm.tunes.collectAsState()
    val cut by vm.cutWatching.collectAsState()
    val player = vm.player
    val idle = remember { kotlinx.coroutines.flow.MutableStateFlow<PlayState>(PlayState.Idle) }
    val playState by (player?.state ?: idle).collectAsState()

    var layer by remember { mutableStateOf(Layer.None) }
    var banner by remember { mutableStateOf(true) }
    var touched by remember { mutableLongStateOf(0L) }
    var number by remember { mutableStateOf("") }
    var listIndex by remember { mutableIntStateOf(0) }
    var category by remember { mutableIntStateOf(-1) } // -1: all
    var optIndex by remember { mutableIntStateOf(0) }
    var downs by remember { mutableIntStateOf(0) }
    var exitHint by remember { mutableLongStateOf(0L) }
    var fit by remember { mutableStateOf(vm.store.fit) }
    var toast by remember { mutableStateOf("") }
    var statement by remember { mutableStateOf<Statement?>(null) }
    var pin by remember { mutableStateOf("") }
    var techIndex by remember { mutableIntStateOf(0) }
    var versionTaps by remember { mutableIntStateOf(0) }
    val focus = remember { FocusRequester() }
    val listState = rememberLazyListState()

    val categories = lineup?.categories.orEmpty().filter { c -> lineup?.channels?.any { it.category == c.id } == true }
    val shown = lineup?.channels.orEmpty().filter { category < 0 || it.category == categories.getOrNull(category)?.id }

    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    LaunchedEffect(layer) { if (layer == Layer.None) runCatching { focus.requestFocus() } }
    // The banner shows on every tune and on a key or a tap, then hides after 4 s.
    LaunchedEffect(tunes, touched) {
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
    LaunchedEffect(toast) {
        if (toast.isNotEmpty()) {
            delay(2500)
            toast = ""
        }
    }
    LaunchedEffect(layer) {
        if (layer == Layer.List) {
            vm.refreshGuide()
            val i = shown.indexOfFirst { it.key == current?.key }.coerceAtLeast(0)
            listIndex = i
            runCatching { listState.scrollToItem(maxOf(0, i - 3)) }
        }
        if (layer == Layer.Account) statement = vm.statement()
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
        val audios = player?.audioLanguages().orEmpty()
        val a = vm.store.audio.ifEmpty { audios.firstOrNull() ?: "" }
        return listOf(
            "Audio" to if (audios.size < 2) (audios.firstOrNull()?.let { langName(it) } ?: "Único") else langName(a),
            "Subtítulos" to if (vm.store.subtitles) "Sí" else "No",
            "Formato" to (FITS.firstOrNull { it.first == fit }?.second ?: "Ajustar"),
            "Mi cuenta" to "",
            "Volver a la TV" to "",
        )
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
        when (i) {
            0 -> cycleAudio()
            1 -> toggleSubs()
            2 -> nextFit()
            3 -> layer = Layer.Account
            else -> layer = Layer.None
        }
    }

    val techPin = BuildConfig.TECH_PIN
    val techUnlocked = techPin.isEmpty() || pin == techPin
    val techActions = listOf("Cambiar servidor", "Pantalla de inicio: " + if (vm.homeMode()) "Nodo" else "la del equipo", "Cerrar")

    fun techPressed(i: Int) {
        when (i) {
            0 -> vm.changeServer()
            1 -> vm.setHomeMode(!vm.homeMode()).also { techIndex = 1; toast = if (vm.homeMode()) "Nodo es la pantalla de inicio" else "Pantalla de inicio del equipo" }
            else -> layer = Layer.None
        }
    }

    fun onKey(code: Int): Boolean {
        touched = System.currentTimeMillis()
        val back = code == AKey.KEYCODE_BACK || code == AKey.KEYCODE_ESCAPE || code == AKey.KEYCODE_DEL
        val ok = code == AKey.KEYCODE_DPAD_CENTER || code == AKey.KEYCODE_ENTER || code == AKey.KEYCODE_NUMPAD_ENTER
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
        when (layer) {
            Layer.List -> {
                if (code == AKey.KEYCODE_DPAD_DOWN) downs++ else if (!ok) downs = 0
                when {
                    code == AKey.KEYCODE_DPAD_UP -> listIndex = (listIndex - 1 + shown.size).coerceAtLeast(0) % maxOf(1, shown.size)
                    code == AKey.KEYCODE_DPAD_DOWN -> listIndex = (listIndex + 1) % maxOf(1, shown.size)
                    code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> listIndex = maxOf(0, listIndex - 8)
                    code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> listIndex = minOf(shown.size - 1, listIndex + 8)
                    code == AKey.KEYCODE_DPAD_LEFT -> { category = if (category < 0) categories.size - 1 else category - 1; listIndex = 0 }
                    code == AKey.KEYCODE_DPAD_RIGHT -> { category = if (category >= categories.size - 1) -1 else category + 1; listIndex = 0 }
                    ok -> {
                        // ▼ ▼ ▼ ▼ ▼ OK with the list open: the technician menu.
                        if (downs >= 5) {
                            downs = 0
                            layer = Layer.Tech
                        } else {
                            shown.getOrNull(listIndex)?.let { vm.tune(it) }
                            layer = Layer.None
                        }
                    }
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
                when {
                    ok -> { vm.logout(); layer = Layer.None }
                    back -> layer = Layer.Options
                    else -> return true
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
        when {
            code == AKey.KEYCODE_DPAD_UP || code == AKey.KEYCODE_CHANNEL_UP || code == AKey.KEYCODE_PAGE_UP -> vm.step(+1)
            code == AKey.KEYCODE_DPAD_DOWN || code == AKey.KEYCODE_CHANNEL_DOWN || code == AKey.KEYCODE_PAGE_DOWN -> vm.step(-1)
            ok || code == AKey.KEYCODE_DPAD_RIGHT || code == AKey.KEYCODE_DPAD_LEFT || code == AKey.KEYCODE_GUIDE -> layer = Layer.List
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

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .focusRequester(focus)
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) {
                    // Swallow the matching key-up of what we handled, so Back never closes the activity behind us.
                    val c = e.key.nativeKeyCode
                    c == AKey.KEYCODE_BACK
                } else onKey(e.key.nativeKeyCode)
            }
            .focusable()
            .pointerInput(Unit) {
                detectTapGestures(onTap = { touched = System.currentTimeMillis(); if (layer != Layer.None) layer = Layer.None })
            }
            .pointerInput(cut) {
                var total = 0f
                detectVerticalDragGestures(
                    onDragStart = { total = 0f },
                    onDragEnd = { if (!cut && kotlin.math.abs(total) > 120) vm.step(if (total < 0) +1 else -1) },
                ) { _, d -> total += d }
            },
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
            modifier = Modifier.fillMaxSize(),
        )

        Scaled {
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
                    current?.let { Banner(it, guide[it.key], playState, vm.isTv) }
                }

                if (number.isNotEmpty()) {
                    Box(Modifier.align(Alignment.TopEnd).padding(px(40)).background(C.panel, RoundedCornerShape(px(20))).padding(horizontal = px(28), vertical = px(12))) {
                        T(number, 64, C.gold, FontWeight.Black)
                    }
                }

                if (!vm.isTv && layer == Layer.None && banner && !cut) {
                    Row(Modifier.align(Alignment.TopEnd).padding(px(24)), horizontalArrangement = Arrangement.spacedBy(px(12))) {
                        Chip("Canales") { layer = Layer.List }
                        Chip("Opciones") { optIndex = 0; layer = Layer.Options }
                    }
                }

                if (layer == Layer.List) {
                    ChannelList(
                        shown, categories.map { it.name }, category, listIndex, current?.key, guide, listState,
                        onCategory = { category = it; listIndex = 0 },
                        onPick = { vm.tune(it); layer = Layer.None },
                    )
                }
                if (layer == Layer.Options) {
                    Panel("Opciones", Modifier.align(Alignment.CenterEnd)) {
                        options().forEachIndexed { i, (label, value) ->
                            Row(
                                Modifier.fillMaxWidth().background(if (i == optIndex) C.track else Color.Transparent, RoundedCornerShape(px(16)))
                                    .clickable { optIndex = i; optionPressed(i) }.padding(horizontal = px(20), vertical = px(16)),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                T(label, 22, if (i == optIndex) C.text else C.soft, FontWeight.Black, Modifier.weight(1f))
                                if (value.isNotEmpty()) T(value, 20, C.gold)
                            }
                        }
                        Spacer(Modifier.height(px(8)))
                        T(if (vm.isTv) "Verde: audio · Rojo: subtítulos · Azul: opciones" else "", 15, C.muted)
                    }
                }
                if (layer == Layer.Account) {
                    Panel("Mi cuenta", Modifier.align(Alignment.CenterEnd)) {
                        val acc = vm.device?.account
                        T(acc?.name?.ifEmpty { acc.user } ?: "", 26, weight = FontWeight.Black)
                        val estado = when (acc?.state) { "activo" -> "Al día"; "corte" -> "En pausa"; "pendiente" -> "Por activar"; else -> acc?.state ?: "" }
                        if (estado.isNotEmpty()) T("Estado: $estado" + if (acc?.overdue == true) " · pago pendiente" else "", 20, C.soft)
                        statement?.let { s ->
                            if (s.balance.isNotEmpty()) T("Saldo: ${s.currency} ${s.balance}".trim(), 22, C.gold, FontWeight.Black)
                            if (s.reference.isNotEmpty()) T("Referencia de pago: ${s.reference}", 18, C.soft)
                        }
                        val label = vm.device?.config?.label.orEmpty()
                        if (label.isNotEmpty()) T("Este equipo: $label", 18, C.soft)
                        Spacer(Modifier.height(px(10)))
                        Box(
                            Modifier.background(C.track, RoundedCornerShape(px(30))).clickable { vm.logout(); layer = Layer.None }
                                .padding(horizontal = px(24), vertical = px(14)),
                        ) { T(if (vm.isTv) "OK: cerrar sesión en esta TV" else "Cerrar sesión en este equipo", 20, weight = FontWeight.Black) }
                        Spacer(Modifier.height(px(10)))
                        T(
                            versionText(vm.verified), 15, C.muted,
                            modifier = Modifier.clickable {
                                versionTaps++
                                if (versionTaps >= 7) { versionTaps = 0; layer = Layer.Tech }
                            },
                        )
                    }
                }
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
                            Diag("Sitio", (s?.name ?: "") + if (vm.verified) " · firma ${s?.key}" else " · sin verificar")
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

                if (toast.isNotEmpty()) {
                    Box(Modifier.align(Alignment.TopCenter).padding(top = px(cutPad(cut))).background(C.panel, RoundedCornerShape(px(26))).padding(horizontal = px(26), vertical = px(12))) {
                        T(toast, 20, weight = FontWeight.Black)
                    }
                }
            }
        }
    }
}

private fun cutPad(cut: Boolean) = if (cut) 80 else 28

@Composable
private fun Diag(label: String, value: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = px(3))) {
        T(label, 16, C.muted, modifier = Modifier.width(px(110)))
        T(value, 16, C.soft, modifier = Modifier.weight(1f), maxLines = 2)
    }
}

@Composable
private fun Chip(label: String, onClick: () -> Unit) {
    Box(Modifier.background(C.panel, RoundedCornerShape(px(26))).clickable(onClick = onClick).padding(horizontal = px(22), vertical = px(12))) {
        T(label, 18, weight = FontWeight.Black)
    }
}

@Composable
private fun Panel(title: String, modifier: Modifier, content: @Composable () -> Unit) {
    Column(
        modifier.padding(px(28)).width(px(480)).background(C.panel, RoundedCornerShape(px(28))).padding(px(26)),
        verticalArrangement = Arrangement.spacedBy(px(6)),
    ) {
        T(title, 28, weight = FontWeight.Black)
        Spacer(Modifier.height(px(6)))
        content()
    }
}

/** What the viewer sees when there is no picture yet: tuning, recovering, or why not. */
@Composable
private fun StatusLayer(st: PlayState) {
    var late by remember { mutableStateOf(false) }
    LaunchedEffect(st is PlayState.Tuning, (st as? PlayState.Tuning)?.channel?.key) {
        late = false
        if (st is PlayState.Tuning) {
            delay(700) // a quick tune shows nothing at all
            late = true
        }
    }
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        when (st) {
            is PlayState.Tuning -> if (late) Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(px(14))) {
                LoaderRing(110, st.channel.name)
                Box(Modifier.background(C.panel, RoundedCornerShape(px(20))).padding(horizontal = px(22), vertical = px(10))) {
                    T(st.channel.name, 22, weight = FontWeight.Black, maxLines = 1)
                }
            }
            is PlayState.Waiting -> Column(
                Modifier.width(px(620)).background(C.panel, RoundedCornerShape(px(28))).padding(px(30)),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(px(12)),
            ) {
                val screens = st.code == "pantallas_ocupadas"
                Mono(if (screens) "2+" else "!", 64, bg = C.chip, fg = C.gold)
                T(if (screens) "Pantallas ocupadas" else if (st.mensaje.isNotEmpty()) st.channel.name else "Recuperando la señal…", 28, weight = FontWeight.Black)
                T(st.mensaje.ifEmpty { "El canal no responde. Seguimos intentando solos." }, 20, C.muted)
                if (st.retryIn > 0) T("Reintentando en ${st.retryIn} s", 18, C.gold)
            }
            else -> Unit
        }
    }
}

@Composable
private fun Banner(ch: Channel, g: com.nodo.tv.data.GuideEntry?, st: PlayState, tv: Boolean) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { delay(15_000); now = System.currentTimeMillis() } }
    Row(
        Modifier.padding(px(28)).fillMaxWidth().background(C.panel, RoundedCornerShape(px(26))).padding(horizontal = px(28), vertical = px(20)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(px(22)),
    ) {
        T(ch.num.toString(), 44, C.gold, FontWeight.Black)
        Logo(ch, 72)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(4))) {
            T(ch.name, 28, weight = FontWeight.Black, maxLines = 1)
            g?.now?.let { p ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(10))) {
                    T("Ahora", 16, C.gold, FontWeight.Black)
                    T(p.title, 20, C.soft, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
                }
                if (p.start > 0 && p.end > p.start) {
                    val f = ((now / 1000f - p.start) / (p.end - p.start)).coerceIn(0f, 1f)
                    Box(Modifier.width(px(360)).height(px(6)).background(C.track, CircleShape)) {
                        Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(C.gold, CircleShape))
                    }
                }
            }
            g?.next?.let { p -> T("Después: ${p.title}", 16, C.muted, maxLines = 1) }
        }
        Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(px(6))) {
            T(SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(now)), 26, weight = FontWeight.Black)
            val status = when (st) {
                is PlayState.Tuning -> "Cargando…"
                is PlayState.Waiting -> "Sin señal"
                else -> if (ch.audio.size > 1) "Audio: " + langName(ch.audio.first()) else ""
            }
            if (status.isNotEmpty()) T(status, 15, if (st is PlayState.Playing) C.muted else C.gold)
            if (tv) T("OK: canales", 14, C.muted)
        }
    }
}

private val logoCache = android.util.LruCache<String, ImageBitmap>(80)

/** The channel's logo when it has one and it loads, else its initials. */
@Composable
fun Logo(ch: Channel, sizePx: Int) {
    var bmp by remember(ch.logo) { mutableStateOf(logoCache.get(ch.logo)) }
    LaunchedEffect(ch.logo) {
        if (bmp != null || ch.logo.isEmpty() || !ch.logo.startsWith("http")) return@LaunchedEffect
        bmp = withContext(Dispatchers.IO) {
            runCatching {
                val c = URL(ch.logo).openConnection() as HttpURLConnection
                c.connectTimeout = 4000
                c.readTimeout = 6000
                c.inputStream.use { android.graphics.BitmapFactory.decodeStream(it) }?.asImageBitmap()
            }.getOrNull()
        }?.also { logoCache.put(ch.logo, it) }
    }
    val b = bmp
    if (b != null) {
        Box(Modifier.size(px(sizePx)).background(C.tile, RoundedCornerShape(px(sizePx / 4))).padding(px(sizePx / 10))) {
            Image(b, ch.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
        }
    } else {
        Mono(ch.name, sizePx)
    }
}

@Composable
private fun ChannelList(
    channels: List<Channel>,
    categories: List<String>,
    category: Int,
    selected: Int,
    currentKey: String?,
    guide: Map<String, com.nodo.tv.data.GuideEntry>,
    state: androidx.compose.foundation.lazy.LazyListState,
    onCategory: (Int) -> Unit,
    onPick: (Channel) -> Unit,
) {
    Column(
        Modifier.fillMaxHeight().width(px(560)).background(C.panel).padding(horizontal = px(26), vertical = px(24)),
        verticalArrangement = Arrangement.spacedBy(px(12)),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(px(8)), verticalAlignment = Alignment.CenterVertically) {
            T("‹", 26, C.muted)
            val names = listOf("Todos") + categories
            val at = category + 1
            // Only the chosen category and its neighbours: the row never overflows on a small screen.
            names.forEachIndexed { i, n ->
                if (kotlin.math.abs(i - at) <= 1) {
                    Box(
                        Modifier.background(if (i == at) C.gold else C.chip, RoundedCornerShape(px(20))).clickable { onCategory(i - 1) }
                            .padding(horizontal = px(16), vertical = px(8)),
                    ) { T(n, 17, if (i == at) C.ink else C.soft, FontWeight.Black, maxLines = 1) }
                }
            }
            T("›", 26, C.muted)
        }
        LazyColumn(state = state, verticalArrangement = Arrangement.spacedBy(px(4)), modifier = Modifier.weight(1f)) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val sel = i == selected
                Row(
                    Modifier.fillMaxWidth().background(if (sel) C.track else Color.Transparent, RoundedCornerShape(px(16)))
                        .clickable { onPick(c) }.padding(horizontal = px(14), vertical = px(10)),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(px(14)),
                ) {
                    T(c.num.toString(), 20, if (sel) C.gold else C.muted, FontWeight.Black, Modifier.width(px(46)))
                    Logo(c, 44)
                    Column(Modifier.weight(1f)) {
                        T(c.name, 20, if (sel) C.text else C.soft, FontWeight.Black, maxLines = 1)
                        guide[c.key]?.now?.let { T(it.title, 15, C.muted, maxLines = 1) }
                    }
                    if (c.key == currentKey) Box(Modifier.size(px(12)).background(C.gold, CircleShape))
                }
            }
        }
        T("OK: ver · ‹ ›: categoría · Atrás: cerrar", 15, C.muted)
    }
}
