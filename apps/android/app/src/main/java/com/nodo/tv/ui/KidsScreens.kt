package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.Image
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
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
import kotlinx.coroutines.delay

internal val KIDS_PALETTE = listOf(0xFFFF9F43, 0xFFFF8A8A, 0xFF5EC8F2, 0xFFC9A0FF, 0xFFFF8FB8, 0xFF7ED957).map { Color(it) }

/** Kids mode: big coloured tiles, six to a page, with a photo of what each channel shows and what is on now. */
@Composable
internal fun KidsScreen(
    channels: List<Channel>, selected: Int, guide: Map<String, GuideEntry>, tv: Boolean, leftSec: Int, onPick: (Channel) -> Unit, onExit: () -> Unit,
    onRadio: (() -> Unit)? = null, // the kids' stations of Radio, beside the way out (selected -2)
) {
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
            val shape = RoundedCornerShape(px(26))
            if (onRadio != null) {
                Row(
                    Modifier.background(Color(0x33FFFFFF), shape)
                        .then(if (selected == -2) Modifier.border(px(5), Color.White, shape) else Modifier)
                        .clickable(onClick = onRadio).padding(horizontal = px(22), vertical = px(12)),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(px(10)),
                ) {
                    T("📻", 22)
                    T("Radio", 22, weight = FontWeight.Black)
                }
                Spacer(Modifier.width(px(16)))
            }
            // For the grown-ups, always in reach: it asks for the family PIN (selected with ▲ from the first row).
            Row(
                Modifier.background(Color(0x33FFFFFF), shape)
                    .then(if (selected == -1) Modifier.border(px(5), Color.White, shape) else Modifier)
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
            T("¿Olvidó el PIN? Pida al operador que apague el modo niños de este equipo, o que lo encienda y lo apague si no lo tenía: eso borra el PIN.", 14, soft, modifier = Modifier.widthIn(max = px(560)))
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
