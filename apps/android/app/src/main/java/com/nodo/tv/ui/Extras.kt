package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.Image
import androidx.compose.ui.unit.dp
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import com.nodo.tv.data.Channel
import com.nodo.tv.data.GuideEntry
import com.nodo.tv.data.NetProgress
import kotlinx.coroutines.delay
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private fun hhmm(sec: Long) = if (sec <= 0) "" else SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(sec * 1000))

/** The guide: every channel with what is on now (and how far along) and what comes next, and beside it the next
 * hours of the channel picked ([day], null while it loads); [dayFocus] when the remote is in that day. */
@Composable
internal fun GuideScreen(
    channels: List<Channel>,
    selected: Int,
    currentKey: String?,
    guide: Map<String, GuideEntry>,
    tv: Boolean,
    onPick: (Channel) -> Unit,
    onClose: () -> Unit,
    day: List<com.nodo.tv.data.Program>? = null,
    dayFocus: Boolean = false,
    daySel: Int = 0,
    dayOff: Int = 0,
    reminded: (com.nodo.tv.data.Program) -> Boolean = { false },
    dayHint: String = "",
    /** Touch: a channel tapped once shows its days; tapped again it plays. */
    onSelect: (Int) -> Unit = {},
    /** Touch: ◀ or ▶ of the days. */
    onDayShift: (Int) -> Unit = {},
    /** Touch: a programme of the days (the one on now plays, a later one sets or clears its reminder). */
    onProgram: (com.nodo.tv.data.Program) -> Unit = {},
    /** A phone held upright: one list, the channel tapped opens its days under itself. */
    upright: Boolean = false,
) {
    if (upright) {
        GuideUpright(channels, selected, currentKey, guide, onPick, onClose, day, daySel, dayOff, reminded, onSelect, onDayShift, onProgram)
        return
    }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { delay(15_000); now = System.currentTimeMillis() } }
    val list = rememberLazyListState()
    LaunchedEffect(selected) { runCatching { list.animateScrollToItem(maxOf(0, selected - 2)) } }
    Column(Modifier.fillMaxSize().background(C.ink.copy(alpha = 0.96f)).padding(horizontal = px(48), vertical = px(32))) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("Guía", 36, weight = FontWeight.Black, modifier = Modifier.weight(1f))
            T(SimpleDateFormat("EEEE d · HH:mm", Locale("es")).format(Date(now)), 22, C.soft)
            if (!tv) {
                Spacer(Modifier.width(px(20)))
                Box(Modifier.background(C.chip, RoundedCornerShape(px(24))).clickable(onClick = onClose).padding(horizontal = px(20), vertical = px(10))) {
                    T("Cerrar", 18, weight = FontWeight.Black)
                }
            }
        }
        Spacer(Modifier.height(px(18)))
        Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(px(20))) {
        Column(Modifier.weight(1f)) {
        Row(Modifier.padding(horizontal = px(16))) {
            T("CANAL", 14, C.muted, FontWeight.Black, Modifier.width(px(300)))
            T("AHORA Y DESPUÉS", 14, C.muted, FontWeight.Black, Modifier.weight(1f))
        }
        Spacer(Modifier.height(px(8)))
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(px(6)), modifier = Modifier.weight(1f)) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val sel = i == selected
                val g = guide[c.key]
                Row(
                    Modifier.fillMaxWidth().background(if (sel) C.track else C.panel, RoundedCornerShape(px(18)))
                        .then(if (sel) Modifier.border(px(3), C.gold, RoundedCornerShape(px(18))) else Modifier)
                        // A remote moves first and presses OK to watch; a finger taps once to look, twice to watch.
                        .clickable { if (tv || sel) onPick(c) else onSelect(i) }.padding(horizontal = px(16), vertical = px(12)),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(Modifier.width(px(300)), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(12))) {
                        T(c.num.toString(), 20, if (sel) C.gold else C.muted, FontWeight.Black, Modifier.width(px(44)))
                        Logo(c, 44)
                        T(c.name, 19, if (sel) C.text else C.soft, FontWeight.Black, maxLines = 1, modifier = Modifier.weight(1f))
                        if (c.key == currentKey) Box(Modifier.size(px(10)).background(C.gold, CircleShape))
                    }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(6))) {
                        val p = g?.now
                        T(p?.title ?: "Sin información de la programación", 18, if (p != null) C.text else C.muted, if (p != null) FontWeight.Black else FontWeight.Normal, maxLines = 1)
                        if (p != null && p.start > 0 && p.end > p.start) {
                            val f = ((now / 1000f - p.start) / (p.end - p.start)).coerceIn(0f, 1f)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(10))) {
                                Box(Modifier.weight(1f).height(px(5)).background(C.chip, CircleShape)) {
                                    Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(C.gold, CircleShape))
                                }
                                T("${hhmm(p.start)}–${hhmm(p.end)}", 14, C.muted)
                            }
                        }
                        // What follows sits under it: the day beside has the rest of the channel picked.
                        g?.next?.let { n -> T("Después${if (n.start > 0) " " + hhmm(n.start) else ""} · ${n.title}", 15, C.muted, maxLines = 1) }
                    }
                }
            }
        }
        }
        channels.getOrNull(selected)?.let {
            DayPanel(it, day, dayFocus || !tv, daySel, dayOff, now / 1000, reminded, Modifier.width(px(520)).fillMaxHeight(),
                touch = !tv, onDayShift = onDayShift, onProgram = onProgram)
        }
        }
        Spacer(Modifier.height(px(10)))
        T(
            when {
                !tv -> "Toque un canal para ver su programación y otra vez para verlo · toque un programa que viene para que le avisemos"
                dayFocus -> dayHint
                else -> "▲ ▼: canal · ►: programación de los próximos días · OK: ver · Atrás: volver"
            }, 15, C.muted,
        )
    }
}

/**
 * The guide on a phone held upright: the channels with what is on now and next; a tap opens the channel's days under
 * it, with «Ver ahora», and a programme that comes later sets a reminder.
 */
@Composable
private fun GuideUpright(
    channels: List<Channel>,
    selected: Int,
    currentKey: String?,
    guide: Map<String, GuideEntry>,
    onPick: (Channel) -> Unit,
    onClose: () -> Unit,
    day: List<com.nodo.tv.data.Program>?,
    daySel: Int,
    dayOff: Int,
    reminded: (com.nodo.tv.data.Program) -> Boolean,
    onSelect: (Int) -> Unit,
    onDayShift: (Int) -> Unit,
    onProgram: (com.nodo.tv.data.Program) -> Unit,
) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { delay(15_000); now = System.currentTimeMillis() } }
    // Nothing opens until a channel is tapped: the list first, then the days of the one picked.
    var open by remember { mutableStateOf(false) }
    val list = rememberLazyListState()
    LaunchedEffect(Unit) { runCatching { list.scrollToItem(maxOf(0, selected - 1)) } }
    Column(Modifier.fillMaxSize().background(C.ink).padding(horizontal = px(22), vertical = px(22)), verticalArrangement = Arrangement.spacedBy(px(14))) {
        BackBar("Guía", onClose)
        T(SimpleDateFormat("EEEE d 'de' MMMM · HH:mm", Locale("es")).format(Date(now)).replaceFirstChar { it.uppercase() }, 17, C.muted)
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(px(8)), modifier = Modifier.weight(1f)) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val sel = open && i == selected
                val g = guide[c.key]
                val shape = RoundedCornerShape(px(18))
                Column(
                    Modifier.fillMaxWidth().background(if (sel) C.track else C.chip, shape)
                        .then(if (sel) Modifier.border(px(3), C.gold, shape) else Modifier),
                ) {
                    Row(
                        Modifier.fillMaxWidth().clickable { if (sel) open = false else { open = true; onSelect(i) } }
                            .padding(horizontal = px(14), vertical = px(12)),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(px(12)),
                    ) {
                        T(c.num.toString(), 17, if (sel) C.gold else C.muted, FontWeight.Black, Modifier.width(px(38)))
                        Logo(c, 46)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(3))) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(8))) {
                                T(c.name, 17, C.text, FontWeight.Black, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
                                if (c.key == currentKey) Pill("Viendo", C.gold)
                            }
                            val p = g?.now
                            T(p?.title ?: "Sin información de la programación", 15, if (p != null) C.soft else C.muted, FontWeight.Bold, maxLines = 1)
                            if (p != null && p.start > 0 && p.end > p.start) {
                                val f = ((now / 1000f - p.start) / (p.end - p.start)).coerceIn(0f, 1f)
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(8))) {
                                    Box(Modifier.weight(1f).height(px(4)).background(C.ink, CircleShape)) {
                                        Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(C.gold, CircleShape))
                                    }
                                    T("${hhmm(p.start)}–${hhmm(p.end)}", 12, C.muted)
                                }
                            }
                            g?.next?.let { n -> T("Después${if (n.start > 0) " " + hhmm(n.start) else ""} · ${n.title}", 13, C.muted, FontWeight.Normal, maxLines = 1) }
                        }
                        T(if (sel) "⌃" else "⌄", 22, C.muted, FontWeight.Normal)
                    }
                    if (sel) {
                        Column(Modifier.padding(start = px(10), end = px(10), bottom = px(12)), verticalArrangement = Arrangement.spacedBy(px(10))) {
                            NodoButton("▶  Ver ahora", { onPick(c) }, Modifier.fillMaxWidth(), primary = true)
                            if (day == null || day.isNotEmpty()) {
                                DayPanel(c, day, true, daySel, dayOff, now / 1000, reminded, Modifier.fillMaxWidth(),
                                    touch = true, onDayShift = onDayShift, onProgram = onProgram)
                            }
                        }
                    }
                }
            }
        }
        T("Toque un canal para ver su programación · toque un programa que viene para que le avisemos", 13, C.muted)
    }
}

/** The days of a channel in the guide, one at a time ([dayOff] 0 is today from now): the picked programme shows its
 * description, and a bell marks those the family asked to be told of. */
@Composable
private fun DayPanel(
    c: Channel, day: List<com.nodo.tv.data.Program>?, focus: Boolean, sel: Int, dayOff: Int, nowSec: Long,
    reminded: (com.nodo.tv.data.Program) -> Boolean, modifier: Modifier,
    touch: Boolean = false, onDayShift: (Int) -> Unit = {}, onProgram: (com.nodo.tv.data.Program) -> Unit = {},
) {
    val shape = RoundedCornerShape(px(22))
    Column(
        modifier.background(C.panel, shape).then(if (focus) Modifier.border(px(3), C.gold, shape) else Modifier)
            .padding(horizontal = px(22), vertical = px(18)),
        verticalArrangement = Arrangement.spacedBy(px(8)),
    ) {
        T("PROGRAMACIÓN", 14, C.gold, FontWeight.Black)
        T(c.name, 22, weight = FontWeight.Black, maxLines = 1)
        val days = day?.let { com.nodo.tv.data.GuideDays.split(it, nowSec) }
        when {
            days == null -> T("Cargando…", 17, C.muted)
            days.isEmpty() -> T("Este canal no tiene programación para las próximas horas.", 17, C.muted)
            else -> {
                val off = if (focus) dayOff.coerceIn(0, days.size - 1) else 0
                val list = days[off]
                val first = maxOf(list[0].start, nowSec)
                val name = dayName(first).let { if (it == "HOY" || it == "MAÑANA") it else it + " " + SimpleDateFormat("d", Locale("es")).format(Date(first * 1000)) }
                Row(horizontalArrangement = Arrangement.spacedBy(px(10)), verticalAlignment = Alignment.CenterVertically) {
                    // On a phone the arrows are buttons, big enough for a finger.
                    val arrow = if (touch) Modifier.background(C.chip, CircleShape).padding(horizontal = px(14), vertical = px(6)) else Modifier.width(px(18))
                    T(if (off > 0) "◀" else "", 15, if (focus) C.gold else C.muted, FontWeight.Black,
                        if (off > 0 && touch) arrow.clickable { onDayShift(-1) } else if (touch) Modifier.width(px(18)) else arrow)
                    T(name, 15, C.text, FontWeight.Black)
                    T(if (off < days.size - 1) "▶" else "", 15, if (focus) C.gold else C.muted, FontWeight.Black,
                        if (off < days.size - 1 && touch) arrow.clickable { onDayShift(+1) } else Modifier)
                }
                val pick = sel.coerceIn(0, list.size - 1)
                val from = if (focus) maxOf(0, pick - 2) else 0
                list.drop(from).take(7).forEachIndexed { k, p ->
                    val i = from + k
                    val on = p.start in 1..nowSec && (p.end <= 0 || nowSec < p.end)
                    val picked = if (focus) i == pick else i == 0
                    Column(
                        Modifier.fillMaxWidth().background(if (focus && picked) C.chip else Color.Transparent, RoundedCornerShape(px(14)))
                            .then(if (touch) Modifier.clickable { onProgram(p) } else Modifier)
                            .padding(horizontal = px(10), vertical = px(6)),
                        verticalArrangement = Arrangement.spacedBy(px(4)),
                    ) {
                        Row(horizontalArrangement = Arrangement.spacedBy(px(12)), verticalAlignment = Alignment.CenterVertically) {
                            T(if (on) "AHORA" else hhmm(p.start), 16, if (on) C.gold else C.muted, FontWeight.Black, Modifier.width(px(72)))
                            T((if (!on && p.start > nowSec && reminded(p)) "⏰ " else "") + p.title, 18, if (on || picked) C.text else C.soft, FontWeight.Black, maxLines = 1)
                        }
                        if (on && p.end > p.start) {
                            val f = ((nowSec - p.start).toFloat() / (p.end - p.start)).coerceIn(0f, 1f)
                            Box(Modifier.padding(start = px(84)).fillMaxWidth().height(px(5)).background(C.chip, CircleShape)) {
                                Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(C.gold, CircleShape))
                            }
                        }
                        if (picked && p.description.isNotEmpty()) T(p.description, 15, C.soft, maxLines = 3, modifier = Modifier.padding(start = px(84)))
                    }
                }
            }
        }
    }
}

/** HOY, MAÑANA or the day of the week of a programme. */
private fun dayName(sec: Long): String {
    if (sec <= 0) return ""
    val c = java.util.Calendar.getInstance()
    val today = c.get(java.util.Calendar.YEAR) * 400 + c.get(java.util.Calendar.DAY_OF_YEAR)
    c.timeInMillis = sec * 1000
    val that = c.get(java.util.Calendar.YEAR) * 400 + c.get(java.util.Calendar.DAY_OF_YEAR)
    return when (that - today) {
        0 -> "HOY"
        1 -> "MAÑANA"
        else -> SimpleDateFormat("EEEE", Locale("es")).format(Date(sec * 1000)).uppercase(Locale("es"))
    }
}

private val NET_STEPS = listOf(
    Triple("rtt", "Respuesta del servidor", "Cuánto tarda un mensaje en ir al servidor de canales y volver."),
    Triple("jitter", "Estabilidad", "Cuánto varía esa respuesta. Si varía mucho, la imagen puede cortarse."),
    Triple("down", "Velocidad de bajada", "Descargamos datos del servidor, como si fueran video."),
)

/** Prueba de red: each measure with what it means, live while it runs, and a verdict at the end. */
@Composable
internal fun NetScreen(p: NetProgress?, tv: Boolean, onAgain: () -> Unit, onClose: () -> Unit, upright: Boolean = false, backPicked: Boolean = false) {
    val r = p?.result
    Column(
        Modifier.fillMaxSize().background(if (upright) C.ink else C.ink.copy(alpha = 0.97f))
            .then(if (upright) Modifier.verticalScroll(rememberScrollState()) else Modifier)
            .padding(horizontal = px(if (upright) 28 else 64), vertical = px(if (upright) 28 else 40)),
        verticalArrangement = Arrangement.spacedBy(px(16)),
    ) {
        if (upright) BackBar("Prueba de red", onClose, null, tv) else T("Prueba de red", 38, weight = FontWeight.Black)
        val channel = p?.via == "canal"
        T(
            if (channel) "Mide la conexión de este equipo con el servidor Xtream. La velocidad se mide con el canal que estaba viendo, que se pausa unos segundos y vuelve solo."
            else "Mide la conexión de este equipo con el servidor de Nodo. El resultado también llega al operador.",
            19, C.soft,
        )
        Spacer(Modifier.height(px(6)))
        NET_STEPS.forEach { (key, title, general) ->
            val text = when {
                !channel || key != "down" -> general
                r != null && r.needMbps > 0 -> "El canal necesita %.1f Mbps para verse sin cortes: %s".format(Locale.US, r.needMbps,
                    if (r.keepsUp) "llega completo." else "llega más lento de lo que se ve.")
                else -> "Leemos el canal como lo haría el reproductor: no pasa de lo que el servidor manda para ese canal."
            }
            val pings = p?.pings.orEmpty()
            val tail = if (pings.size > 1) pings.drop(1) else pings
            val (value, state) = when (key) {
                "rtt" -> when {
                    r != null -> "${r.rttMs} ms" to grade(r.rttMs <= 60, r.rttMs <= 150)
                    tail.isNotEmpty() -> "${tail.sorted()[tail.size / 2].toInt()} ms" to 0
                    else -> "" to 0
                }
                "jitter" -> when {
                    r != null -> "± ${r.jitterMs} ms" to grade(r.jitterMs <= 15, r.jitterMs <= 40)
                    else -> "" to 0
                }
                else -> when {
                    r != null -> "%.1f Mbps".format(Locale.US, r.downMbps) to when {
                        r.channelOnly && r.needMbps > 0 -> if (r.keepsUp) 1 else 3
                        r.channelOnly -> grade(r.downMbps >= 3, r.downMbps >= 1.5)
                        else -> grade(r.downMbps >= 10, r.downMbps >= 5)
                    }
                    p != null && p.downSec > 0 -> "%.1f Mbps".format(Locale.US, p.downBytes * 8 / p.downSec / 1e6) to 0
                    else -> "" to 0
                }
            }
            val running = p != null && r == null && p.phase != "error" && ((key == "rtt" && p.phase == "rtt") || (key == "down" && p.phase == "down") || (key == "jitter" && p.phase == "rtt"))
            Row(
                Modifier.fillMaxWidth().background(if (upright) C.chip else C.panel, RoundedCornerShape(px(22))).padding(horizontal = px(if (upright) 20 else 26), vertical = px(18)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(if (upright) 14 else 20)),
            ) {
                Box(Modifier.size(px(16)).background(when (state) { 1 -> C.green; 2 -> C.gold; 3 -> C.red; else -> if (running) C.gold.copy(alpha = 0.5f) else C.chip }, CircleShape))
                Column(Modifier.weight(1f)) {
                    T(title, 22, weight = FontWeight.Black)
                    T(text, 16, C.muted, maxLines = if (upright) 4 else 2)
                }
                T(value.ifEmpty { if (running) "midiendo…" else "—" }, 26, if (value.isEmpty()) C.muted else C.text, FontWeight.Black)
            }
        }
        val verdict = when {
            p?.phase == "error" -> p.error
            r == null -> "Midiendo… tarda unos segundos."
            r.verdict == "buena" && r.channelOnly -> "Conexión buena: el canal llega sin problema."
            r.verdict == "lenta" && r.channelOnly -> "El canal llega lento: puede haber cortes. Acerque el equipo al módem o use cable."
            r.verdict == "buena" -> "Conexión buena: los canales en HD se ven sin cortes."
            r.verdict == "justa" -> "Conexión justa: alcanza para HD, con poco margen si otros equipos usan internet."
            r.verdict == "inestable" -> "La conexión varía mucho: el equipo guardará más video de reserva para evitar cortes."
            else -> "Conexión lenta: puede haber cortes en canales HD. Acerque el equipo al módem o use cable."
        }
        T(verdict, 22, if (r?.verdict == "buena") C.green else C.gold, FontWeight.Black)
        if (upright) {
            // Standing up the buttons go full width under the verdict, easy to reach with the thumb.
            Spacer(Modifier.height(px(8)))
            Box(Modifier.fillMaxWidth().background(C.gold, RoundedCornerShape(px(28))).clickable(onClick = onAgain).padding(vertical = px(16)), contentAlignment = Alignment.Center) {
                T("Repetir la prueba", 20, C.ink, FontWeight.Black)
            }
            return@Column
        }
        Spacer(Modifier.weight(1f))
        // With a remote a gold ring marks the button OK presses; ‹ › move it, Atrás always goes back.
        val ring = Modifier.border(px(4), C.gold, RoundedCornerShape(px(34))).padding(px(6))
        val noRing = Modifier.padding(px(10))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(if (tv && !backPicked) ring else noRing) {
                Box(Modifier.background(C.gold, RoundedCornerShape(px(28))).clickable(onClick = onAgain).padding(horizontal = px(26), vertical = px(14))) {
                    T("Repetir la prueba", 20, C.ink, FontWeight.Black)
                }
            }
            Box(if (tv && backPicked) ring else noRing) {
                Box(Modifier.background(C.chip, RoundedCornerShape(px(28))).clickable(onClick = onClose).padding(horizontal = px(26), vertical = px(14))) {
                    T("Volver", 20, weight = FontWeight.Black)
                }
            }
        }
        if (tv) T("‹ ›: elegir · OK: pulsar · Atrás: volver", 15, C.muted)
    }
}

private fun grade(good: Boolean, fair: Boolean) = if (good) 1 else if (fair) 2 else 3

internal val KIDS_PALETTE = listOf(0xFFFF9F43, 0xFFFF8A8A, 0xFF5EC8F2, 0xFFC9A0FF, 0xFFFF8FB8, 0xFF7ED957).map { Color(it) }

/** Kids mode: big coloured tiles, six to a page, with a photo of what each channel shows and what is on now. */
@Composable
internal fun KidsScreen(channels: List<Channel>, selected: Int, guide: Map<String, GuideEntry>, tv: Boolean, leftSec: Int, onPick: (Channel) -> Unit, onExit: () -> Unit) {
    val per = 6
    val from = (selected.coerceAtLeast(0) / per) * per
    // The server cuts a new photo every minute and a half; the tiles ask for it as often.
    var bucket by remember { mutableLongStateOf(System.currentTimeMillis() / 90_000) }
    LaunchedEffect(Unit) { while (true) { delay(30_000); bucket = System.currentTimeMillis() / 90_000 } }
    Column(
        Modifier.fillMaxSize().background(Color(0xFF1B1530)).padding(horizontal = px(56), vertical = px(36)),
        verticalArrangement = Arrangement.spacedBy(px(22)),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("¿Qué vemos?", 44, weight = FontWeight.Black, modifier = Modifier.weight(1f))
            if (leftSec >= 0) {
                Box(Modifier.background(Color(0xFFFFE3A3), RoundedCornerShape(px(22))).padding(horizontal = px(20), vertical = px(10))) {
                    T("Te quedan ${minutesText(leftSec)}", 22, Color(0xFF2B2112), FontWeight.Black)
                }
                Spacer(Modifier.width(px(16)))
            }
            // For the grown-ups, always in reach: it asks for the family PIN (selected with ▲ from the first row).
            val shape = RoundedCornerShape(px(26))
            Row(
                Modifier.background(Color(0x33FFFFFF), shape)
                    .then(if (selected < 0) Modifier.border(px(5), Color.White, shape) else Modifier)
                    .clickable(onClick = onExit).padding(horizontal = px(22), vertical = px(12)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(10)),
            ) {
                T("🔒", 22)
                T("Salir del modo niños", 22, weight = FontWeight.Black)
            }
        }
        if (channels.isEmpty()) {
            T("No hay canales para niños en esta TV. Una persona adulta puede elegirlos en Opciones → Canales para niños.", 22, C.soft)
        }
        channels.drop(from).take(per).chunked(3).forEachIndexed { row, items ->
            Row(Modifier.fillMaxWidth().weight(1f), horizontalArrangement = Arrangement.spacedBy(px(22))) {
                items.forEachIndexed { k, c ->
                    val i = from + row * 3 + k
                    KidsTile(c, i, i == selected, guide[c.key]?.now, bucket, Modifier.weight(1f).fillMaxHeight()) { onPick(c) }
                }
                repeat(3 - items.size) { Spacer(Modifier.weight(1f)) }
            }
        }
        if (channels.size > per) T("Página ${from / per + 1} de ${(channels.size + per - 1) / per}", 18, C.soft)
        T(if (tv) "Para salir: suba hasta «Salir del modo niños» o mantenga Atrás 3 segundos. Se pide el PIN de la familia." else "", 16, C.muted)
    }
}

@Composable
private fun KidsTile(c: Channel, i: Int, sel: Boolean, now: com.nodo.tv.data.Program?, bucket: Long, modifier: Modifier, onClick: () -> Unit) {
    val shape = RoundedCornerShape(px(36))
    val photo = rememberPhoto(c, bucket)
    val ink = Color(0xFF1B1530)
    Box(
        modifier.background(KIDS_PALETTE[i % KIDS_PALETTE.size], shape)
            .then(if (sel) Modifier.border(px(6), Color.White, shape) else Modifier)
            .clip(shape).clickable(onClick = onClick),
    ) {
        if (photo != null) {
            Image(photo, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            Row(
                Modifier.align(Alignment.BottomCenter).fillMaxWidth().background(Color(0xEBFFF8E6)).padding(horizontal = px(16), vertical = px(10)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(12)),
            ) {
                Logo(c, 48)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(3))) {
                    T(c.name, 22, ink, FontWeight.Black, maxLines = 1)
                    now?.let { T(it.title, 16, Color(0xFF5A4A20), maxLines = 1) }
                    NowBar(now, ink, Modifier.fillMaxWidth())
                }
            }
        } else {
            Column(Modifier.fillMaxSize().padding(px(20)), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                Logo(c, if (sel) 120 else 104)
                Spacer(Modifier.height(px(14)))
                T(c.name, 26, ink, FontWeight.Black, maxLines = 1)
                now?.let { T(it.title, 18, ink.copy(alpha = 0.8f), maxLines = 1) }
                Spacer(Modifier.height(px(6)))
                NowBar(now, ink, Modifier.fillMaxWidth(0.7f))
            }
        }
    }
}

@Composable
private fun NowBar(p: com.nodo.tv.data.Program?, color: Color, modifier: Modifier) {
    if (p == null || p.start <= 0 || p.end <= p.start) return
    val f = ((System.currentTimeMillis() / 1000f - p.start) / (p.end - p.start)).coerceIn(0f, 1f)
    Box(modifier.height(px(6)).background(color.copy(alpha = 0.15f), CircleShape)) {
        Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(color, CircleShape))
    }
}

/**
 * The photo of a kids channel: the server's JPEG when it has FFmpeg, else the one-keyframe clip Nodo cut, decoded here
 * by the device's own decoder. Null until it loads, or when the channel has none: the tile shows the logo.
 */
/** A message's picture, scaled down while decoding to about the screen's width; null until it loads or if it fails. */
@Composable
private fun rememberPicture(url: String): ImageBitmap? {
    val dir = androidx.compose.ui.platform.LocalContext.current.cacheDir
    var bmp by remember(url) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(url) {
        if (url.isEmpty()) return@LaunchedEffect
        bmp = withContext(Dispatchers.IO) {
            runCatching {
                // Fetched ahead by the app (see AppModel.prefetchPictures); straight from the server only if it is not.
                val kept = com.nodo.tv.data.MessagePictures.file(dir, url)
                val bytes = (if (kept.isFile) kept.readBytes() else null) ?: fetch(url) ?: return@runCatching null
                val bounds = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
                var sample = 1
                while (bounds.outWidth / (sample * 2) >= 1280) sample *= 2
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, android.graphics.BitmapFactory.Options().apply { inSampleSize = sample })
            }.getOrNull()?.asImageBitmap()
        }
    }
    return bmp
}

@Composable
private fun rememberPhoto(c: Channel, bucket: Long): ImageBitmap? {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var bmp by remember(c.key) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(c.thumb, c.frame, bucket) {
        if (c.thumb.isEmpty() && c.frame.isEmpty()) return@LaunchedEffect
        val got = withContext(Dispatchers.IO) {
            runCatching {
                if (c.thumb.isNotEmpty()) {
                    fetch(c.thumb + "?t=" + bucket)?.let { android.graphics.BitmapFactory.decodeByteArray(it, 0, it.size) }
                } else {
                    val bytes = fetch(c.frame + "?t=" + bucket) ?: return@runCatching null
                    val f = java.io.File(ctx.cacheDir, "frame-${c.id}.ts")
                    f.writeBytes(bytes)
                    val r = android.media.MediaMetadataRetriever()
                    try {
                        r.setDataSource(f.absolutePath)
                        r.getFrameAtTime(0, android.media.MediaMetadataRetriever.OPTION_CLOSEST_SYNC)
                    } finally {
                        runCatching { r.release() }
                    }
                }
            }.getOrNull()?.asImageBitmap()
        }
        if (got != null) bmp = got
    }
    return bmp
}

internal fun fetch(url: String): ByteArray? {
    val c = URL(url).openConnection() as HttpURLConnection
    return try {
        c.connectTimeout = 4000
        c.readTimeout = 8000
        if (c.responseCode != 200) null else c.inputStream.use { it.readBytes() }
    } finally {
        c.disconnect()
    }
}

/** The family's PIN, with a keypad the remote's arrows move on (many remotes have no digits). */
@Composable
internal fun PinScreen(title: String, text: String, typed: Int, keys: List<String>, selected: Int, error: String, tv: Boolean, onKey: (Int) -> Unit, onCancel: () -> Unit) {
    val ink = Color(0xFF2B2112)
    val soft = Color(0xFF5A4A20)
    // The pad and the words around it: one column when the screen is tall enough, side by side when it is low (a
    // phone on its side), and it scrolls rather than spill off the screen.
    BoxWithConstraints(Modifier.fillMaxSize().background(Color(0xFFFFF4D6)).padding(px(24))) {
        val low = maxHeight < px(780)
        val info: @Composable () -> Unit = {
            T(title, if (low) 32 else 40, ink, FontWeight.Black)
            T(text, 18, soft, modifier = Modifier.widthIn(max = px(640)))
            Row(horizontalArrangement = Arrangement.spacedBy(px(20))) {
                repeat(4) { i ->
                    Box(Modifier.size(px(22)).background(if (i < typed) ink else Color.Transparent, CircleShape).border(px(3), ink, CircleShape))
                }
            }
            if (error.isNotEmpty()) T(error, 18, Color(0xFFB3261E), FontWeight.Black)
        }
        val foot: @Composable () -> Unit = {
            Box(
                Modifier.background(Color(0x1F2B2112), RoundedCornerShape(px(20))).clickable(onClick = onCancel)
                    .padding(horizontal = px(28), vertical = px(10)),
            ) { T("Cancelar", 20, ink, FontWeight.Black) }
            T(if (tv) "También puede marcarlo con los números del control. Atrás: cancelar." else "También puede escribirlo con los números del teclado.", 14, soft,
                modifier = Modifier.widthIn(max = px(560)))
            T("¿Olvidó el PIN? Pida al operador que apague y vuelva a encender el modo niños de este equipo.", 14, soft, modifier = Modifier.widthIn(max = px(560)))
        }
        val pad: @Composable () -> Unit = {
            Column(verticalArrangement = Arrangement.spacedBy(px(12)), horizontalAlignment = Alignment.CenterHorizontally) {
                keys.chunked(3).forEachIndexed { r, row ->
                    Row(horizontalArrangement = Arrangement.spacedBy(px(12))) {
                        row.forEachIndexed { k, key ->
                            val i = r * 3 + k
                            val shape = RoundedCornerShape(px(18))
                            Box(
                                Modifier.size(px(84), px(if (low) 60 else 68)).background(Color(0xFFFFE3A3), shape)
                                    .then(if (i == selected) Modifier.border(px(5), ink, shape) else Modifier)
                                    .clickable { onKey(i) },
                                contentAlignment = Alignment.Center,
                            ) { T(key, 28, ink, FontWeight.Black) }
                        }
                    }
                }
            }
        }
        if (low) {
            Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(px(40), Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically) {
                Column(
                    Modifier.weight(1f, fill = false).widthIn(max = px(640)).verticalScroll(rememberScrollState()),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(px(12)),
                ) { info(); foot() }
                Box(Modifier.verticalScroll(rememberScrollState())) { pad() }
            }
        } else {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState()),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(px(14), Alignment.CenterVertically),
            ) {
                info()
                pad()
                foot()
            }
        }
    }
}

/** Kids mode resting: bedtime (until 6 in the morning) or the day's screen time used up; an adult goes on with the PIN. */
@Composable
internal fun BedScreen(time: Boolean, tv: Boolean, onAdult: () -> Unit) {
    val colors = if (time) listOf(Color(0xFF3B6B3A), Color(0xFF102A14)) else listOf(Color(0xFF2A2F6B), Color(0xFF0E1030))
    Column(
        Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Brush.radialGradient(colors))
            .clickable(onClick = onAdult).padding(px(40)),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(px(18), Alignment.CenterVertically),
    ) {
        T(if (time) "⏳" else "🌙", 110)
        T(if (time) "Se acabó el tiempo de hoy" else "Hora de dormir", 52, weight = FontWeight.Black)
        T(if (time) "Mañana hay más tele. ¡Hora de jugar a otra cosa!" else "Mañana seguimos viendo. ¡Buenas noches!", 26, Color(0xFFC9CCF2))
        Spacer(Modifier.height(px(24)))
        T(if (tv) "Una persona adulta puede seguir con OK y el PIN." else "Una persona adulta puede seguir tocando la pantalla y con el PIN.", 18, Color(0xFF9CA0D6))
    }
}

/** Opciones → Canales para niños: the operator's are marked to start; the family adds or takes out any channel. */
@Composable
internal fun KidsEditPanel(
    all: List<Channel>,
    chosen: Set<String>,
    selected: Int,
    tv: Boolean,
    modifier: Modifier,
    onToggle: (Channel) -> Unit,
    onReset: () -> Unit,
    onClose: () -> Unit,
) {
    val list = rememberLazyListState()
    LaunchedEffect(selected) { runCatching { list.animateScrollToItem(maxOf(0, selected - 3)) } }
    Column(
        modifier.fillMaxHeight().width(px(560)).background(C.panel).padding(horizontal = px(26), vertical = px(24)),
        verticalArrangement = Arrangement.spacedBy(px(10)),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T("Canales para niños", 28, weight = FontWeight.Black, modifier = Modifier.weight(1f))
            if (!tv) T("Listo", 20, C.gold, FontWeight.Black, modifier = Modifier.clickable(onClick = onClose))
        }
        T("Marcamos los del operador. Usted decide cuáles quedan: quite o agregue los que quiera.", 16, C.muted)
        T("${chosen.size} de ${all.size} canales", 16, C.gold, FontWeight.Black)
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(px(4)), modifier = Modifier.weight(1f)) {
            itemsIndexed(all, key = { _, c -> c.key }) { i, c ->
                val sel = i == selected
                val on = c.key in chosen
                Row(
                    Modifier.fillMaxWidth().background(if (sel) C.track else Color.Transparent, RoundedCornerShape(px(14)))
                        .clickable { onToggle(c) }.padding(horizontal = px(12), vertical = px(8)),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(px(12)),
                ) {
                    Box(
                        Modifier.size(px(28)).background(if (on) C.gold else Color.Transparent, RoundedCornerShape(px(8)))
                            .border(px(2), if (on) C.gold else C.muted, RoundedCornerShape(px(8))),
                        contentAlignment = Alignment.Center,
                    ) { if (on) T("✓", 18, C.ink, FontWeight.Black) }
                    Logo(c, 36)
                    T(c.name, 19, if (sel) C.text else C.soft, FontWeight.Black, maxLines = 1, modifier = Modifier.weight(1f))
                }
            }
            item {
                val sel = selected == all.size
                Box(
                    Modifier.fillMaxWidth().padding(top = px(8)).background(if (sel) C.track else C.chip, RoundedCornerShape(px(14)))
                        .clickable(onClick = onReset).padding(horizontal = px(16), vertical = px(12)),
                ) { T("Volver a los del operador", 19, weight = FontWeight.Black) }
            }
        }
        if (tv) T("OK: marcar o quitar · Atrás: volver", 15, C.muted)
    }
}

/** A message of the operator over the picture: a banner at the bottom, a card in the middle, the notice full screen. */
@Composable
internal fun MessageCard(
    p: com.nodo.tv.data.MessagePick, done: String, tv: Boolean, channelName: String, modifier: Modifier, onOk: () -> Unit, onClose: () -> Unit,
    onClosePicked: Boolean = false,
) {
    val m = p.message
    val live = m.kind == "evento"
    val kicker = when {
        done.isNotEmpty() -> done
        m.id < 0 -> "EMPIEZA AHORA · SU AVISO" // a reminder of the guide
        live && p.begun -> "EMPIEZA AHORA · EN VIVO"
        live -> "HOY ${hourOf(m.eventAt)} · EN VIVO"
        else -> ""
    }
    val ok = when {
        done.isNotEmpty() || m.kind == "banner" -> ""
        live -> if (p.begun) "Ver ahora" else "Recordarme"
        else -> "Entendido"
    }
    val text = listOf(m.text, if (live) channelName else "").filter { it.isNotEmpty() }.joinToString(" · ")
    val icon = when (m.kind) { "evento" -> "●"; "anuncio" -> "★"; "recordatorio" -> "!"; else -> "i" }
    val full = m.kind == "anuncio"
    val picture = rememberPicture(if (m.kind == "banner") "" else m.image)
    val shape = RoundedCornerShape(if (full) 0.dp else px(26))
    val box = if (full) Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Brush.radialGradient(listOf(Color(0xFF1D3A6B), Color(0xFF0A1020))))
    // A banner spans the width at the top or the bottom; in a corner, a side or the middle it keeps narrow.
    else if (m.kind == "banner" && (m.place == "abajo" || m.place == "arriba"))
        modifier.padding(horizontal = px(64), vertical = px(40)).fillMaxWidth().background(Color(0xF00B0C0F), shape)
    else if (m.kind == "banner") modifier.padding(horizontal = px(64), vertical = px(40)).widthIn(max = px(760)).background(Color(0xF00B0C0F), shape)
    else modifier.widthIn(max = px(840)).padding(px(40)).background(Color(0xF00B0C0F), shape)
    Column(
        box.clickable(onClick = onOk).padding(horizontal = px(32), vertical = px(if (m.kind == "banner") 18 else 30)),
        horizontalAlignment = if (full) Alignment.CenterHorizontally else Alignment.Start,
        verticalArrangement = if (full) Arrangement.spacedBy(px(22), Alignment.CenterVertically) else Arrangement.spacedBy(px(10)),
    ) {
        if (picture != null) androidx.compose.foundation.Image(
            picture, contentDescription = null,
            contentScale = if (full) androidx.compose.ui.layout.ContentScale.Fit else androidx.compose.ui.layout.ContentScale.Crop,
            modifier = if (full) Modifier.widthIn(max = px(1024)).heightIn(max = px(480)).clip(RoundedCornerShape(px(16)))
            else Modifier.fillMaxWidth().aspectRatio(16f / 9f).heightIn(max = px(360)).clip(RoundedCornerShape(px(16))),
        )
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(20))) {
            Box(
                Modifier.size(px(if (full) 96 else 56)).background(if (live) Color(0xFFE5484D) else C.gold, CircleShape),
                contentAlignment = Alignment.Center,
            ) { T(icon, if (full) 44 else 26, if (live) Color.White else C.ink, FontWeight.Black) }
            if (!full) Column(Modifier.weight(1f, fill = false)) {
                if (kicker.isNotEmpty()) T(kicker, 17, C.gold, FontWeight.Black)
                T(m.title, 28, weight = FontWeight.Black, maxLines = 2)
                if (text.isNotEmpty()) T(text, 20, C.muted, maxLines = 3)
            }
        }
        if (full) {
            T(m.title, 48, weight = FontWeight.Black)
            if (text.isNotEmpty()) T(text, 26, C.muted, modifier = Modifier.widthIn(max = px(780)))
        }
        // With a remote, a gold ring marks the button OK presses: OK first, Atrás · Cerrar after left or right.
        val closeOn = tv && (onClosePicked || ok.isEmpty())
        val ring = Modifier.border(px(4), C.gold, RoundedCornerShape(px(30))).padding(px(6))
        val noRing = Modifier.padding(px(10))
        Row(verticalAlignment = Alignment.CenterVertically, modifier = if (full) Modifier else Modifier.align(Alignment.End)) {
            if (ok.isNotEmpty()) Box(if (tv && !closeOn) ring else noRing) {
                Box(Modifier.background(C.gold, RoundedCornerShape(px(24))).clickable(onClick = onOk).padding(horizontal = px(22), vertical = px(10))) {
                    T(if (tv) "OK · $ok" else ok, 18, C.ink, FontWeight.Black)
                }
            }
            Box(if (closeOn) ring else noRing) {
                Box(Modifier.background(C.chip, RoundedCornerShape(px(24))).clickable(onClick = onClose).padding(horizontal = px(22), vertical = px(10))) {
                    T(if (tv) "Atrás · Cerrar" else "Cerrar", 18, weight = FontWeight.Black)
                }
            }
        }
    }
}

/** The node offers a newer app: what it is, the download as it goes, and what went wrong. */
@Composable
internal fun UpdateCard(s: AppModel.UpdateState, tv: Boolean, modifier: Modifier, onOk: () -> Unit, onLater: () -> Unit) {
    val loading = s.progress in 0..100 && s.error.isEmpty()
    val mb = "%.1f".format(s.app.size / 1048576.0)
    Column(
        modifier.padding(horizontal = px(64), vertical = px(40)).widthIn(max = px(900)).fillMaxWidth()
            .background(Color(0xF00B0C0F), RoundedCornerShape(px(26))).padding(horizontal = px(32), vertical = px(22)),
        verticalArrangement = Arrangement.spacedBy(px(10)),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(20))) {
            Box(Modifier.size(px(56)).background(C.gold, CircleShape), contentAlignment = Alignment.Center) { T("↑", 28, C.ink, FontWeight.Black) }
            Column(Modifier.weight(1f)) {
                T(if (loading) (if (s.progress >= 100) "INSTALANDO" else "DESCARGANDO · ${s.progress} %") else "ACTUALIZACIÓN", 17, C.gold, FontWeight.Black)
                T("Nodo Play ${s.app.versionName.ifEmpty { s.app.versionCode.toString() }} lista para instalar", 26, weight = FontWeight.Black, maxLines = 2)
                T(s.error.ifEmpty { if (loading) "Puede seguir viendo mientras se descarga." else "Mejoras de su operador · $mb MB. Tarda un minuto." }, 19,
                    if (s.error.isNotEmpty()) Color(0xFFFF8A8A) else C.muted, maxLines = 3)
            }
        }
        if (loading) Box(Modifier.fillMaxWidth().height(px(8)).background(C.track, RoundedCornerShape(px(4)))) {
            Box(Modifier.fillMaxWidth(s.progress.coerceIn(2, 100) / 100f).height(px(8)).background(C.gold, RoundedCornerShape(px(4))))
        }
        if (!loading) Row(horizontalArrangement = Arrangement.spacedBy(px(12)), modifier = Modifier.align(Alignment.End)) {
            Box(Modifier.background(C.gold, RoundedCornerShape(px(24))).clickable(onClick = onOk).padding(horizontal = px(22), vertical = px(10))) {
                T(if (tv) "OK · ${if (s.error.isEmpty()) "Actualizar" else "Reintentar"}" else if (s.error.isEmpty()) "Actualizar" else "Reintentar", 18, C.ink, FontWeight.Black)
            }
            Box(Modifier.background(C.chip, RoundedCornerShape(px(24))).clickable(onClick = onLater).padding(horizontal = px(22), vertical = px(10))) {
                T(if (tv) "Atrás · Más tarde" else "Más tarde", 18, weight = FontWeight.Black)
            }
        }
    }
}

/**
 * «Mi cuenta», full screen in either way the phone is held: who is signed in, how the account stands, this device, and
 * signing out. «Volver» (or Back) goes to the options.
 */
@Composable
internal fun AccountScreen(
    account: com.nodo.tv.data.Account?,
    statement: com.nodo.tv.data.Statement?,
    deviceLabel: String,
    version: String,
    xtream: Boolean,
    tv: Boolean,
    onLogout: () -> Unit,
    onBack: () -> Unit,
    onVersionTap: () -> Unit,
    picked: Int = -1, // with a remote: 0 Atrás, 1 Versión, 2 Cerrar sesión, ringed; the TV's key handler moves it
) {
    // A TV never hands the focus to these rows: the OK that opened the screen would be released on «Atrás» and close
    // it at once. Touch screens keep the focus behaviour.
    val first = remember { androidx.compose.ui.focus.FocusRequester() }
    LaunchedEffect(Unit) { if (picked < 0) runCatching { first.requestFocus() } }
    val scroll = androidx.compose.foundation.rememberScrollState()
    LaunchedEffect(picked) { if (picked == 2) scroll.animateScrollTo(scroll.maxValue) else if (picked == 0) scroll.animateScrollTo(0) }
    Box(Modifier.fillMaxSize().background(C.ink).padding(horizontal = px(36), vertical = px(28)), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier.widthIn(max = px(760)).fillMaxHeight().verticalScroll(scroll),
            verticalArrangement = Arrangement.spacedBy(px(22)),
        ) {
            BackBar("Mi cuenta", onBack, if (picked < 0) first else null, tv, picked = picked == 0)
            val name = account?.name?.ifEmpty { account.user }.orEmpty()
            val (state, color) = when {
                account?.overdue == true -> "Pago pendiente" to C.gold
                account?.state == "activo" -> "Al día" to C.green
                account?.state == "corte" -> "En pausa" to C.red
                account?.state == "pendiente" -> "Por activar" to C.gold
                else -> (account?.state ?: "") to C.muted
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(18))) {
                Mono(name.ifEmpty { "?" }, 76)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(6))) {
                    T(name.ifEmpty { "Sin nombre" }, 28, weight = FontWeight.Black, maxLines = 2)
                    if (account?.user?.isNotEmpty() == true && account.user != name) T("Usuario ${account.user}", 16, C.muted)
                    if (state.isNotEmpty()) Pill(state, color)
                }
            }
            if (statement != null && (statement.balance.isNotEmpty() || statement.reference.isNotEmpty())) {
                SettingsGroup("ESTADO DE CUENTA") {
                    if (statement.balance.isNotEmpty()) SettingRow("Saldo", value = "${statement.currency} ${statement.balance}".trim())
                    if (statement.balance.isNotEmpty() && statement.reference.isNotEmpty()) RowLine()
                    if (statement.reference.isNotEmpty()) SettingRow("Referencia de pago", value = statement.reference, valueColor = C.text)
                }
            }
            SettingsGroup("ESTE EQUIPO") {
                if (deviceLabel.isNotEmpty()) { SettingRow("Nombre", value = deviceLabel, valueColor = C.text); RowLine() }
                SettingRow("Servicio", value = if (xtream) "Cuenta Xtream" else "Nodo", valueColor = C.text)
                RowLine()
                SettingRow("Versión", subtitle = version, modifier = Modifier.clickable(onClick = onVersionTap), picked = picked == 1)
            }
            SettingsGroup("", footer = if (xtream) "La cuenta queda guardada en Ajustes para volver a entrar." else "Para volver a ver, este equipo se habilita otra vez con su código.") {
                SettingRow(
                    if (tv) "Cerrar sesión en esta TV" else "Cerrar sesión en este equipo",
                    titleColor = C.red, onClick = onLogout, chevron = false, picked = picked == 2,
                )
            }
            Spacer(Modifier.height(px(12)))
        }
    }
}
