package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.key
import androidx.compose.ui.text.font.FontWeight
import com.nodo.tv.data.Channel
import com.nodo.tv.data.GuideEntry

/** A button of the phone's toolbar. */
internal class Tool(val glyph: G, val label: String, val onClick: () -> Unit)

/** The few icons the phone screens need, drawn here (no icon font to depend on). */
internal enum class G { Up, Down, Number, Guide, Options, Expand, Plus, Minus, Lock, Unlock, Radio }

/** The Radio straight from the phone's toolbar, when the subscriber has stations (in kids mode, the kids' ones). */
internal fun radioTool(radios: List<com.nodo.tv.data.RadioStation>, kids: Boolean, open: () -> Unit) =
    if (radios.any { !kids || it.kids }) listOf(Tool(G.Radio, "Radio", open)) else emptyList()

@Composable
internal fun Glyph(g: G, sizePx: Int, color: Color = C.text) {
    androidx.compose.foundation.Canvas(Modifier.size(px(sizePx))) {
        val s = size.minDimension
        val w = s * 0.09f
        val st = androidx.compose.ui.graphics.drawscope.Stroke(w, cap = androidx.compose.ui.graphics.StrokeCap.Round, join = androidx.compose.ui.graphics.StrokeJoin.Round)
        fun p(vararg xy: Float) = androidx.compose.ui.graphics.Path().apply {
            moveTo(xy[0] * s, xy[1] * s)
            var i = 2
            while (i < xy.size) { lineTo(xy[i] * s, xy[i + 1] * s); i += 2 }
        }
        fun dot(x: Float, y: Float, r: Float = w * 0.85f) = drawCircle(color, r, androidx.compose.ui.geometry.Offset(x * s, y * s))
        when (g) {
            G.Up -> drawPath(p(0.18f, 0.64f, 0.5f, 0.32f, 0.82f, 0.64f), color, style = st)
            G.Down -> drawPath(p(0.18f, 0.36f, 0.5f, 0.68f, 0.82f, 0.36f), color, style = st)
            G.Plus -> {
                drawPath(p(0.22f, 0.5f, 0.78f, 0.5f), color, style = st)
                drawPath(p(0.5f, 0.22f, 0.5f, 0.78f), color, style = st)
            }
            G.Minus -> drawPath(p(0.22f, 0.5f, 0.78f, 0.5f), color, style = st)
            G.Lock -> {
                drawPath(p(0.24f, 0.46f, 0.76f, 0.46f, 0.76f, 0.84f, 0.24f, 0.84f, 0.24f, 0.46f), color, style = st)
                drawPath(p(0.35f, 0.46f, 0.35f, 0.3f, 0.43f, 0.19f, 0.57f, 0.19f, 0.65f, 0.3f, 0.65f, 0.46f), color, style = st)
            }
            G.Unlock -> { // the same padlock with its shackle up and to the side
                drawPath(p(0.24f, 0.46f, 0.76f, 0.46f, 0.76f, 0.84f, 0.24f, 0.84f, 0.24f, 0.46f), color, style = st)
                drawPath(p(0.35f, 0.46f, 0.35f, 0.22f, 0.43f, 0.11f, 0.57f, 0.11f, 0.65f, 0.22f), color, style = st)
            }
            G.Guide -> listOf(0.28f, 0.5f, 0.72f).forEach { y -> drawPath(p(0.18f, y, 0.82f, y), color, style = st) }
            G.Options -> listOf(0.22f, 0.5f, 0.78f).forEach { x -> dot(x, 0.5f, w * 1.1f) }
            G.Number -> for (y in listOf(0.22f, 0.5f, 0.78f)) for (x in listOf(0.22f, 0.5f, 0.78f)) dot(x, y)
            G.Radio -> { // a radio: the body, its dial and the aerial
                drawPath(p(0.14f, 0.4f, 0.86f, 0.4f, 0.86f, 0.84f, 0.14f, 0.84f, 0.14f, 0.4f), color, style = st)
                drawPath(p(0.3f, 0.4f, 0.72f, 0.14f), color, style = st)
                drawCircle(color, s * 0.11f, androidx.compose.ui.geometry.Offset(0.64f * s, 0.62f * s), style = st)
                dot(0.3f, 0.62f)
            }
            G.Expand -> {
                drawPath(p(0.18f, 0.4f, 0.18f, 0.18f, 0.4f, 0.18f), color, style = st)
                drawPath(p(0.6f, 0.18f, 0.82f, 0.18f, 0.82f, 0.4f), color, style = st)
                drawPath(p(0.82f, 0.6f, 0.82f, 0.82f, 0.6f, 0.82f), color, style = st)
                drawPath(p(0.4f, 0.82f, 0.18f, 0.82f, 0.18f, 0.6f), color, style = st)
            }
        }
    }
}

/**
 * The device's volume on the screen: + over a bar of the level over −. Phones have their own keys, but a phone lying
 * on a table or held sideways is easier with these; it moves the media volume, the same the keys move.
 */
@Composable
internal fun VolumeColumn(btnPx: Int, onTouch: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    val am = remember { ctx.getSystemService(android.content.Context.AUDIO_SERVICE) as android.media.AudioManager }
    val stream = android.media.AudioManager.STREAM_MUSIC
    val max = remember { am.getStreamMaxVolume(stream).coerceAtLeast(1) }
    var vol by remember { mutableIntStateOf(am.getStreamVolume(stream)) }
    fun set(v: Int) {
        am.setStreamVolume(stream, v.coerceIn(0, max), 0)
        vol = am.getStreamVolume(stream)
        onTouch()
    }
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(px(8))) {
        RoundGlyph(G.Plus, btnPx) { set(vol + 1) }
        Box(Modifier.width(px(6)).height(px(btnPx)).background(Color(0x66FFFFFF), CircleShape)) {
            Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().fillMaxHeight(vol.toFloat() / max).background(C.gold, CircleShape))
        }
        RoundGlyph(G.Minus, btnPx) { set(vol - 1) }
    }
}

/** A round button with one icon, over the picture. */
@Composable
internal fun RoundGlyph(g: G, sizePx: Int, onClick: () -> Unit) {
    Box(
        Modifier.size(px(sizePx)).background(Color(0x99000000), CircleShape).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { Glyph(g, sizePx / 2) }
}

/** A keypad to go straight to a channel by its number (phones have no remote digits). */
@Composable
internal fun NumberPad(onGo: (Int) -> Boolean, onClose: () -> Unit) {
    var typed by remember { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    Box(
        Modifier.fillMaxSize().background(Color(0xB3000000)).clickable(onClick = onClose),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            // Never wider than a phone held upright: on a wide screen or in landscape it stays a compact pad.
            Modifier.widthIn(max = px(420)).fillMaxWidth().background(C.panel, RoundedCornerShape(topStart = px(24), topEnd = px(24)))
                .clickable(enabled = false) {}.padding(px(20)),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(px(10)),
        ) {
            T("Ir al canal", 15, C.muted, FontWeight.Black)
            T(typed.ifEmpty { "—" }, 40, C.gold, FontWeight.Black)
            if (error.isNotEmpty()) T(error, 14, C.red)
            listOf(listOf("1", "2", "3"), listOf("4", "5", "6"), listOf("7", "8", "9"), listOf("⌫", "0", "Ir")).forEach { row ->
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(px(10))) {
                    row.forEach { k ->
                        val go = k == "Ir"
                        Box(
                            Modifier.weight(1f).height(px(54)).background(if (go) C.gold else C.btn, RoundedCornerShape(px(16))).clickable {
                                when (k) {
                                    "⌫" -> { typed = typed.dropLast(1); error = "" }
                                    "Ir" -> typed.toIntOrNull()?.let { n -> if (onGo(n)) onClose() else error = "No hay un canal $n" }
                                    else -> if (typed.length < 4) { typed += k; error = "" }
                                }
                            },
                            contentAlignment = Alignment.Center,
                        ) { T(k, 22, if (go) C.ink else C.text, FontWeight.Black) }
                    }
                }
            }
        }
    }
}

/**
 * The phone held upright, under the picture: what is on now and next, the shortcuts, the categories and the channels
 * to touch (a long touch adds or takes a favourite).
 */
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
internal fun PortraitPanel(
    current: Channel?,
    guide: Map<String, GuideEntry>,
    chips: List<String>,
    category: Int,
    channels: List<Channel>,
    favourites: Set<String>,
    toast: String,
    kids: Boolean,
    tools: List<Tool>,
    onCategory: (Int) -> Unit,
    onPick: (Channel) -> Unit,
    onFavourite: (Channel) -> Unit,
    modifier: Modifier,
) {
    val nowSec = System.currentTimeMillis() / 1000
    if (kids) {
        KidsPortrait(current, guide, channels, toast, tools, onPick, modifier)
        return
    }
    Column(modifier.fillMaxWidth().background(C.ink)) {
        current?.let { ch ->
            val g = guide[ch.key]
            Row(Modifier.fillMaxWidth().padding(horizontal = px(16), vertical = px(12)), horizontalArrangement = Arrangement.spacedBy(px(12)), verticalAlignment = Alignment.CenterVertically) {
                Logo(ch, 44)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(3))) {
                    T("${ch.num}  ${ch.name}", 17, weight = FontWeight.Black, maxLines = 1)
                    g?.now?.let { p ->
                        T(p.title, 15, C.soft, maxLines = 1)
                        if (p.end > p.start) {
                            val f = ((nowSec - p.start).toFloat() / (p.end - p.start)).coerceIn(0f, 1f)
                            Box(Modifier.fillMaxWidth().height(px(4)).background(C.chip, CircleShape)) {
                                Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(C.gold, CircleShape))
                            }
                        }
                    }
                    g?.next?.let { n -> T("Después ${hourOf(n.start)} · ${n.title}", 13, C.muted, maxLines = 1) }
                }
            }
        }
        // One toolbar, an icon over each word: what each button does reads at a glance.
        Row(
            Modifier.fillMaxWidth().padding(horizontal = px(12)).background(C.panel, RoundedCornerShape(px(18))).padding(vertical = px(6)),
        ) {
            tools.forEach { t ->
                Column(
                    Modifier.weight(1f).clip(RoundedCornerShape(px(14))).clickable(onClick = t.onClick).padding(vertical = px(8)),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(px(4)),
                ) {
                    Glyph(t.glyph, 26)
                    T(t.label, 11, C.soft, FontWeight.Black, maxLines = 1)
                }
            }
        }
        if (toast.isNotEmpty()) T(toast, 14, C.gold, FontWeight.Black, Modifier.padding(horizontal = px(16), vertical = px(6)))
        if (chips.isNotEmpty()) {
            LazyRow(Modifier.fillMaxWidth().padding(top = px(12)), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = px(16)), horizontalArrangement = Arrangement.spacedBy(px(8))) {
                itemsIndexed(chips) { i, name ->
                    Box(Modifier.background(if (i == category) C.gold else C.chip, RoundedCornerShape(px(18))).clickable { onCategory(i) }.padding(horizontal = px(14), vertical = px(8))) {
                        T(name, 14, if (i == category) C.ink else C.text, FontWeight.Black, maxLines = 1)
                    }
                }
            }
        }
        if (channels.isEmpty()) {
            T(if (category == 1) "Mantenga presionado un canal para agregarlo a Favoritos." else "No hay canales aquí.", 15, C.muted, modifier = Modifier.padding(px(16)))
        }
        LazyColumn(Modifier.fillMaxWidth().weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(vertical = px(8))) {
            itemsIndexed(channels, key = { _, c -> c.key }) { _, c ->
                val on = c.key == current?.key
                Row(
                    Modifier.fillMaxWidth().background(if (on) C.chip else Color.Transparent)
                        .combinedClickable(onClick = { onPick(c) }, onLongClick = { onFavourite(c) })
                        .padding(horizontal = px(16), vertical = px(8)),
                    horizontalArrangement = Arrangement.spacedBy(px(12)),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    T("${c.num}", 14, C.muted, FontWeight.Black, Modifier.width(px(34)))
                    Logo(c, 36)
                    Column(Modifier.weight(1f)) {
                        T(c.name, 16, if (on) C.gold else C.text, FontWeight.Black, maxLines = 1)
                        guide[c.key]?.now?.let { T(it.title, 13, C.muted, maxLines = 1) }
                    }
                    if (c.key in favourites) T("★", 16, C.gold)
                }
            }
        }
    }
}
