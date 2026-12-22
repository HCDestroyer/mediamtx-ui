package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.runtime.mutableStateOf
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
