package com.nodo.tv.ui

import androidx.compose.foundation.background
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
import com.nodo.tv.data.NetProgress
import kotlinx.coroutines.delay
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private fun hhmm(sec: Long) = if (sec <= 0) "" else SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(sec * 1000))

/** The guide: every channel with what is on now (and how far along) and what comes next. */
@Composable
internal fun GuideScreen(
    channels: List<Channel>,
    selected: Int,
    currentKey: String?,
    guide: Map<String, GuideEntry>,
    tv: Boolean,
    onPick: (Channel) -> Unit,
    onClose: () -> Unit,
) {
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
        Row(Modifier.padding(horizontal = px(16))) {
            T("CANAL", 14, C.muted, FontWeight.Black, Modifier.width(px(330)))
            T("AHORA", 14, C.muted, FontWeight.Black, Modifier.weight(1.3f))
            T("DESPUÉS", 14, C.muted, FontWeight.Black, Modifier.weight(1f))
        }
        Spacer(Modifier.height(px(8)))
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(px(6)), modifier = Modifier.weight(1f)) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val sel = i == selected
                val g = guide[c.key]
                Row(
                    Modifier.fillMaxWidth().background(if (sel) C.track else C.panel, RoundedCornerShape(px(18)))
                        .then(if (sel) Modifier.border(px(3), C.gold, RoundedCornerShape(px(18))) else Modifier)
                        .clickable { onPick(c) }.padding(horizontal = px(16), vertical = px(12)),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(Modifier.width(px(330)), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(12))) {
                        T(c.num.toString(), 20, if (sel) C.gold else C.muted, FontWeight.Black, Modifier.width(px(44)))
                        Logo(c, 44)
                        T(c.name, 19, if (sel) C.text else C.soft, FontWeight.Black, maxLines = 1, modifier = Modifier.weight(1f))
                        if (c.key == currentKey) Box(Modifier.size(px(10)).background(C.gold, CircleShape))
                    }
                    Column(Modifier.weight(1.3f).padding(end = px(18)), verticalArrangement = Arrangement.spacedBy(px(6))) {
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
                    }
                    Column(Modifier.weight(1f)) {
                        g?.next?.let { n ->
                            if (n.start > 0) T(hhmm(n.start), 14, C.gold, FontWeight.Black)
                            T(n.title, 17, C.soft, maxLines = 1)
                        }
                    }
                }
            }
        }
        Spacer(Modifier.height(px(10)))
        T(if (tv) "▲ ▼: canal · OK: ver · ►: lista de canales · Atrás: volver" else "Toque un canal para verlo", 15, C.muted)
    }
}

private val NET_STEPS = listOf(
    Triple("rtt", "Respuesta del servidor", "Cuánto tarda un mensaje en ir al servidor de canales y volver."),
    Triple("jitter", "Estabilidad", "Cuánto varía esa respuesta. Si varía mucho, la imagen puede cortarse."),
    Triple("down", "Velocidad de bajada", "Descargamos datos del servidor, como si fueran video."),
)

/** Prueba de red: each measure with what it means, live while it runs, and a verdict at the end. */
@Composable
internal fun NetScreen(p: NetProgress?, tv: Boolean, onAgain: () -> Unit, onClose: () -> Unit) {
    val r = p?.result
    Column(
        Modifier.fillMaxSize().background(C.ink.copy(alpha = 0.97f)).padding(horizontal = px(64), vertical = px(40)),
        verticalArrangement = Arrangement.spacedBy(px(16)),
    ) {
        T("Prueba de red", 38, weight = FontWeight.Black)
        T("Mide la conexión de este equipo con el servidor de Nodo. El resultado también llega al operador.", 19, C.soft)
        Spacer(Modifier.height(px(6)))
        NET_STEPS.forEach { (key, title, text) ->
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
                    r != null -> "%.1f Mbps".format(Locale.US, r.downMbps) to grade(r.downMbps >= 10, r.downMbps >= 5)
                    p != null && p.downSec > 0 -> "%.1f Mbps".format(Locale.US, p.downBytes * 8 / p.downSec / 1e6) to 0
                    else -> "" to 0
                }
            }
            val running = p != null && r == null && p.phase != "error" && ((key == "rtt" && p.phase == "rtt") || (key == "down" && p.phase == "down") || (key == "jitter" && p.phase == "rtt"))
            Row(
                Modifier.fillMaxWidth().background(C.panel, RoundedCornerShape(px(22))).padding(horizontal = px(26), vertical = px(18)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(20)),
            ) {
                Box(Modifier.size(px(16)).background(when (state) { 1 -> C.green; 2 -> C.gold; 3 -> C.red; else -> if (running) C.gold.copy(alpha = 0.5f) else C.chip }, CircleShape))
                Column(Modifier.weight(1f)) {
                    T(title, 22, weight = FontWeight.Black)
                    T(text, 16, C.muted, maxLines = 2)
                }
                T(value.ifEmpty { if (running) "midiendo…" else "—" }, 26, if (value.isEmpty()) C.muted else C.text, FontWeight.Black)
            }
        }
        val verdict = when {
            p?.phase == "error" -> p.error
            r == null -> "Midiendo… tarda unos segundos."
            r.verdict == "buena" -> "Conexión buena: los canales en HD se ven sin cortes."
            r.verdict == "justa" -> "Conexión justa: alcanza para HD, con poco margen si otros equipos usan internet."
            r.verdict == "inestable" -> "La conexión varía mucho: el equipo guardará más video de reserva para evitar cortes."
            else -> "Conexión lenta: puede haber cortes en canales HD. Acerque el equipo al módem o use cable."
        }
        T(verdict, 22, if (r?.verdict == "buena") C.green else C.gold, FontWeight.Black)
        Spacer(Modifier.weight(1f))
        Row(horizontalArrangement = Arrangement.spacedBy(px(14))) {
            Box(Modifier.background(C.gold, RoundedCornerShape(px(28))).clickable(onClick = onAgain).padding(horizontal = px(26), vertical = px(14))) {
                T(if (tv) "OK: repetir la prueba" else "Repetir la prueba", 20, C.ink, FontWeight.Black)
            }
            Box(Modifier.background(C.chip, RoundedCornerShape(px(28))).clickable(onClick = onClose).padding(horizontal = px(26), vertical = px(14))) {
                T(if (tv) "Atrás: volver" else "Volver", 20, weight = FontWeight.Black)
            }
        }
    }
}

private fun grade(good: Boolean, fair: Boolean) = if (good) 1 else if (fair) 2 else 3

private val KIDS_PALETTE = listOf(0xFFFF9F43, 0xFFFF8A8A, 0xFF5EC8F2, 0xFFC9A0FF, 0xFFFF8FB8, 0xFF7ED957).map { Color(it) }

/** Kids mode: big coloured tiles, six to a page, only the channels the family keeps for kids. */
@Composable
internal fun KidsScreen(channels: List<Channel>, selected: Int, tv: Boolean, onPick: (Channel) -> Unit) {
    val per = 6
    val from = (selected / per) * per
    Column(
        Modifier.fillMaxSize().background(Color(0xFF1B1530)).padding(horizontal = px(56), vertical = px(36)),
        verticalArrangement = Arrangement.spacedBy(px(22)),
    ) {
        T("¿Qué vemos?", 44, weight = FontWeight.Black)
        if (channels.isEmpty()) {
            T("No hay canales para niños en esta TV. Una persona adulta puede elegirlos en Opciones → Canales para niños.", 22, C.soft)
        }
        channels.drop(from).take(per).chunked(3).forEachIndexed { row, items ->
            Row(Modifier.fillMaxWidth().weight(1f), horizontalArrangement = Arrangement.spacedBy(px(22))) {
                items.forEachIndexed { k, c ->
                    val i = from + row * 3 + k
                    val sel = i == selected
                    Column(
                        Modifier.weight(1f).fillMaxHeight().background(KIDS_PALETTE[i % KIDS_PALETTE.size], RoundedCornerShape(px(36)))
                            .then(if (sel) Modifier.border(px(6), Color.White, RoundedCornerShape(px(36))) else Modifier)
                            .clickable { onPick(c) }.padding(px(20)),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        Logo(c, if (sel) 120 else 104)
                        Spacer(Modifier.height(px(14)))
                        T(c.name, 26, Color(0xFF1B1530), FontWeight.Black, maxLines = 1)
                    }
                }
                repeat(3 - items.size) { Spacer(Modifier.weight(1f)) }
            }
        }
        if (channels.size > per) T("Página ${from / per + 1} de ${(channels.size + per - 1) / per}", 18, C.soft)
        T(if (tv) "Para salir del modo niños, una persona adulta mantiene Atrás 3 segundos." else "", 16, C.muted)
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
