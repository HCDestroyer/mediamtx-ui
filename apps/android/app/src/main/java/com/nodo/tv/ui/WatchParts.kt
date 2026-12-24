package com.nodo.tv.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.border
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.key.key
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import com.nodo.tv.data.Logos
import com.nodo.tv.data.Channel
import com.nodo.tv.data.GuideEntry
import com.nodo.tv.player.PlayState
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
internal fun Diag(label: String, value: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = px(3))) {
        T(label, 16, C.muted, modifier = Modifier.width(px(110)))
        T(value, 16, C.soft, modifier = Modifier.weight(1f), maxLines = 2)
    }
}

@Composable
internal fun Chip(label: String, onClick: () -> Unit) {
    Box(Modifier.background(C.panel, RoundedCornerShape(px(26))).clickable(onClick = onClick).padding(horizontal = px(22), vertical = px(12))) {
        T(label, 18, weight = FontWeight.Black)
    }
}

@Composable
internal fun Panel(title: String, modifier: Modifier, scroll: androidx.compose.foundation.ScrollState? = null, content: @Composable () -> Unit) {
    Column(
        modifier.padding(px(28)).width(px(480)).background(C.panel, RoundedCornerShape(px(28)))
            .then(if (scroll != null) Modifier.verticalScroll(scroll) else Modifier).padding(px(26)),
        verticalArrangement = Arrangement.spacedBy(px(6)),
    ) {
        T(title, 28, weight = FontWeight.Black)
        Spacer(Modifier.height(px(6)))
        content()
    }
}

/** What the viewer sees when there is no picture yet: tuning, recovering, or why not. */
@Composable
internal fun StatusLayer(st: PlayState) {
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
                LoaderRing(110, st.channel.name, st.channel)
                Box(Modifier.background(C.panel, RoundedCornerShape(px(20))).padding(horizontal = px(22), vertical = px(10))) {
                    T(st.channel.name, 22, weight = FontWeight.Black, maxLines = 1)
                }
            }
            is PlayState.Waiting -> Column(
                Modifier.widthIn(max = px(620)).fillMaxWidth(0.9f).background(C.panel, RoundedCornerShape(px(28))).padding(px(30)),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(px(12)),
            ) {
                val screens = st.code == "pantallas_ocupadas"
                Mono(if (screens) "2+" else "!", 64, bg = C.chip, fg = C.gold)
                T(if (screens) "Pantallas ocupadas" else if (st.mensaje.isNotEmpty()) st.channel.name else "Recuperando la señal…", 28, weight = FontWeight.Black)
                T(st.mensaje.ifEmpty { "El canal no responde. Seguimos intentando solos." }, 20, C.muted)
                if (st.retryIn > 0) T("Reintentando en ${st.retryIn} s", 18, C.gold)
                // What the player saw, for whoever reports it: says whether it is the network, the stream or the device.
                if (st.detail.isNotEmpty()) T(st.detail, 14, C.muted, maxLines = 4)
            }
            else -> Unit
        }
    }
}

@Composable
internal fun Banner(ch: Channel, g: com.nodo.tv.data.GuideEntry?, st: PlayState, tv: Boolean) {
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

/** The operator's black-and-white logos (the lineup's monoLogos): the logos at outside addresses are greyed here. */
var monoLogos by androidx.compose.runtime.mutableStateOf(false)

/** The picture formats of Opciones → Formato. */
internal val FITS = listOf("fit" to "Ajustar", "zoom" to "Llenar", "fill" to "Estirar")

private val LANGS = mapOf(
    "spa" to "Español", "es" to "Español", "eng" to "Inglés", "en" to "Inglés", "por" to "Portugués", "pt" to "Portugués",
    "fra" to "Francés", "fre" to "Francés", "fr" to "Francés", "deu" to "Alemán", "ger" to "Alemán", "ita" to "Italiano",
    "qaa" to "Original", "und" to "Original", "mul" to "Varios",
)

fun langName(code: String) = LANGS[code.lowercase()] ?: code.uppercase()

private val greyLogo = androidx.compose.ui.graphics.ColorFilter.colorMatrix(androidx.compose.ui.graphics.ColorMatrix().apply { setToSaturation(0f) })

/** The channel's logo when it has one and it loads, else its initials (logos are kept on the device: data/Logos). */
@Composable
fun Logo(ch: Channel, sizePx: Int) = Logo(ch.name, ch.logo, sizePx)

/** A logo by its address (a channel's, a radio station's), with the name's initials while it loads or without one. */
@Composable
fun Logo(name: String, logo: String, sizePx: Int) {
    var bmp by remember(logo) { mutableStateOf(Logos.cached(logo)?.asImageBitmap()) }
    LaunchedEffect(logo) {
        if (bmp != null || !logo.startsWith("http")) return@LaunchedEffect
        bmp = Logos.get(logo)?.asImageBitmap()
    }
    val b = bmp
    if (b != null) {
        Box(Modifier.size(px(sizePx)).background(C.tile, RoundedCornerShape(px(sizePx / 4))).padding(px(sizePx / 10))) {
            Image(b, name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit, colorFilter = if (monoLogos) greyLogo else null)
        }
    } else {
        Mono(name, sizePx)
    }
}

/**
 * A row of chips showing the [at] one plus as many neighbours as fit in the width, growing right then left in turn;
 * the chips that don't fit are not drawn, so the row is always full and never scrolls sideways.
 */
@Composable
private fun ChipWindow(at: Int, gap: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    androidx.compose.ui.layout.Layout(content, modifier) { measurables, c ->
        val max = c.maxWidth
        val chips = measurables.map { it.measure(c.copy(minWidth = 0, maxWidth = max)) }
        if (chips.isEmpty()) return@Layout layout(0, 0) {}
        val g = gap.roundToPx()
        var lo = at.coerceIn(0, chips.size - 1)
        var hi = lo
        var w = chips[lo].width
        var grew = true
        while (grew) {
            grew = false
            if (hi + 1 < chips.size && w + g + chips[hi + 1].width <= max) { hi++; w += g + chips[hi].width; grew = true }
            if (lo > 0 && w + g + chips[lo - 1].width <= max) { lo--; w += g + chips[lo].width; grew = true }
        }
        layout(max, chips.maxOf { it.height }) {
            var x = 0
            for (i in lo..hi) { chips[i].placeRelative(x, 0); x += chips[i].width + g }
        }
    }
}

@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
internal fun ChannelList(
    channels: List<Channel>,
    categories: List<String>,
    category: Int,
    selected: Int,
    currentKey: String?,
    guide: Map<String, com.nodo.tv.data.GuideEntry>,
    state: androidx.compose.foundation.lazy.LazyListState,
    favourites: Set<String>,
    tv: Boolean,
    topSel: Int = -1,
    onTop: (Int) -> Unit = {},
    onCategory: (Int) -> Unit,
    onPick: (Channel) -> Unit,
    onFavourite: (Channel) -> Unit,
) {
    Column(
        Modifier.fillMaxHeight().width(px(560)).background(C.panel).padding(horizontal = px(26), vertical = px(24)),
        verticalArrangement = Arrangement.spacedBy(px(12)),
    ) {
        if (tv) {
            // Favoritos and Opciones, fixed above the categories; the gold ring marks the one OK opens.
            Row(horizontalArrangement = Arrangement.spacedBy(px(10))) {
                listOf("★ Favoritos", "⚙ Opciones").forEachIndexed { i, n ->
                    val lit = i == 0 && category == 1
                    Box(
                        Modifier.border(px(3), if (topSel == i) C.gold else Color.Transparent, RoundedCornerShape(px(22)))
                            .padding(px(3))
                            .background(if (lit) C.gold else C.chip, RoundedCornerShape(px(20))).clickable { onTop(i) }
                            .padding(horizontal = px(16), vertical = px(8)),
                    ) { T(n, 17, if (lit) C.ink else C.soft, FontWeight.Black, maxLines = 1) }
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(px(8)), verticalAlignment = Alignment.CenterVertically) {
            // On a TV, Favoritos lives in the row above: the categories are Todos and the lineup's.
            val names = if (tv) categories.filterIndexed { i, _ -> i != 1 } else categories
            val at = if (tv) (if (category == 1) -9 else if (category > 1) category - 1 else 0) else category
            // The arrows move to the previous or next category (also by touch), and light up when there are more.
            val many = names.size > 1
            val step = { d: Int ->
                val from = at.coerceAtLeast(0)
                val to = (from + d + names.size) % names.size
                onCategory(if (tv && to > 0) to + 1 else to)
            }
            Box(Modifier.clickable(enabled = many) { step(-1) }.padding(horizontal = px(6))) { T("‹", 30, if (many) C.gold else C.muted, FontWeight.Black) }
            // As many categories as fit around the chosen one: the row fills its width and never scrolls sideways.
            ChipWindow(at.coerceAtLeast(0), px(8), Modifier.weight(1f)) {
                names.forEachIndexed { i, n ->
                    Box(
                        Modifier.background(if (i == at) C.gold else C.chip, RoundedCornerShape(px(20))).clickable { onCategory(if (tv && i > 0) i + 1 else i) }
                            .padding(horizontal = px(16), vertical = px(8)),
                    ) { T(n, 17, if (i == at) C.ink else C.soft, FontWeight.Black, maxLines = 1) }
                }
            }
            Box(Modifier.clickable(enabled = many) { step(1) }.padding(horizontal = px(6))) { T("›", 30, if (many) C.gold else C.muted, FontWeight.Black) }
            if (many) T("${at.coerceAtLeast(0) + 1}/${names.size}", 15, C.muted)
        }
        LazyColumn(state = state, verticalArrangement = Arrangement.spacedBy(px(4)), modifier = Modifier.weight(1f)) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val sel = i == selected
                Row(
                    Modifier.fillMaxWidth().background(if (sel) C.track else Color.Transparent, RoundedCornerShape(px(16)))
                        .combinedClickable(onClick = { onPick(c) }, onLongClick = { onFavourite(c) }).padding(horizontal = px(14), vertical = px(10)),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(px(14)),
                ) {
                    T(c.num.toString(), 20, if (sel) C.gold else C.muted, FontWeight.Black, Modifier.width(px(46)))
                    Logo(c, 44)
                    Column(Modifier.weight(1f)) {
                        T(c.name, 20, if (sel) C.text else C.soft, FontWeight.Black, maxLines = 1)
                        guide[c.key]?.now?.let { T(it.title, 15, C.muted, maxLines = 1) }
                    }
                    if (c.key in favourites) T("★", 20, C.gold)
                    if (c.key == currentKey) Box(Modifier.size(px(12)).background(C.gold, CircleShape))
                }
            }
            if (channels.isEmpty()) item {
                T(if (category == 1) "Todavía no hay favoritos: " + (if (tv) "mantenga OK" else "mantenga el dedo") + " sobre un canal para guardarlo aquí." else "No hay canales en esta categoría.", 18, C.muted)
            }
        }
        T(if (tv) "OK: ver · mantener OK: favorito · ‹ ›: categoría · ▲ arriba: Favoritos y Opciones" else "Toque: ver · mantener: favorito", 15, C.muted)
    }
}
