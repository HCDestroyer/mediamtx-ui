package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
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
import androidx.compose.ui.input.key.key
import androidx.compose.ui.text.font.FontWeight
import com.nodo.tv.data.Channel
import com.nodo.tv.data.GuideEntry
import com.nodo.tv.player.PlayState
import kotlinx.coroutines.delay

private val KIDS_INK = Color(0xFF1B1530)
private val KIDS_CARD = Color(0xFF2A2148)
private val KIDS_SUN = Color(0xFFFFD25E)

/**
 * The picture's banner in kids mode: the channel's own colour, big friendly words and what is on now. No clock,
 * audio or channel numbers: nothing of the grown-ups' controls.
 */
@Composable
internal fun KidsBanner(ch: Channel, at: Int, g: com.nodo.tv.data.GuideEntry?, st: PlayState, tv: Boolean) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { delay(15_000); now = System.currentTimeMillis() } }
    val tint = KIDS_PALETTE[(if (at < 0) 0 else at) % KIDS_PALETTE.size]
    Row(
        Modifier.padding(px(28)).fillMaxWidth().background(KIDS_INK.copy(alpha = 0.94f), RoundedCornerShape(px(40)))
            .border(px(4), tint, RoundedCornerShape(px(40))).padding(horizontal = px(26), vertical = px(18)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(px(22)),
    ) {
        Box(Modifier.size(px(84)).background(tint, RoundedCornerShape(px(28))), contentAlignment = Alignment.Center) { Logo(ch, 64) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(8))) {
            T(ch.name, 32, weight = FontWeight.Black, maxLines = 1)
            g?.now?.let { p ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(12))) {
                    Box(Modifier.background(KIDS_SUN, RoundedCornerShape(px(16))).padding(horizontal = px(14), vertical = px(4))) {
                        T("Ahora", 16, KIDS_INK, FontWeight.Black)
                    }
                    T(p.title, 22, Color.White, FontWeight.Bold, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
                }
                if (p.start > 0 && p.end > p.start) {
                    val f = ((now / 1000f - p.start) / (p.end - p.start)).coerceIn(0f, 1f)
                    Box(Modifier.width(px(420)).height(px(12)).background(Color(0x33FFFFFF), CircleShape)) {
                        Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(tint, CircleShape))
                    }
                }
            }
        }
        val status = when (st) {
            is PlayState.Tuning -> "¡Ya viene!"
            is PlayState.Waiting -> "Este canal descansa"
            else -> ""
        }
        if (status.isNotEmpty()) T(status, 20, KIDS_SUN, FontWeight.Black)
        if (tv) T("OK: mis canales", 16, Color(0xFFC9C2E8), FontWeight.Black)
    }
}

/**
 * The phone held upright in kids mode: the kids' channels as big coloured cards with what is on now, the few
 * buttons kids mode allows (enlarge and, for the grown-ups, leaving it). No categories, favourites or numbers.
 */
@Composable
internal fun KidsPortrait(
    current: Channel?, guide: Map<String, GuideEntry>, channels: List<Channel>, toast: String, tools: List<Tool>,
    onPick: (Channel) -> Unit, modifier: Modifier,
) {
    Column(modifier.fillMaxWidth().background(KIDS_INK)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = px(18), vertical = px(14)), verticalAlignment = Alignment.CenterVertically) {
            T("¿Qué vemos?", 24, weight = FontWeight.Black, modifier = Modifier.weight(1f))
            tools.forEach { t ->
                Row(
                    Modifier.padding(start = px(8)).clip(RoundedCornerShape(px(18))).background(KIDS_CARD).clickable(onClick = t.onClick)
                        .padding(horizontal = px(12), vertical = px(8)),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(px(6)),
                ) {
                    Glyph(t.glyph, 18)
                    T(t.label, 12, Color.White, FontWeight.Black, maxLines = 1)
                }
            }
        }
        if (toast.isNotEmpty()) T(toast, 14, KIDS_SUN, FontWeight.Black, Modifier.padding(horizontal = px(18), vertical = px(4)))
        if (channels.isEmpty()) {
            T("No hay canales para niños en este equipo. Una persona adulta puede elegirlos en Opciones → Canales para niños.", 15, Color(0xFFC9C2E8), modifier = Modifier.padding(px(18)))
        }
        LazyColumn(
            Modifier.fillMaxWidth().weight(1f),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = px(14), vertical = px(6)),
            verticalArrangement = Arrangement.spacedBy(px(10)),
        ) {
            itemsIndexed(channels, key = { _, c -> c.key }) { i, c ->
                val on = c.key == current?.key
                val tint = KIDS_PALETTE[i % KIDS_PALETTE.size]
                val shape = RoundedCornerShape(px(26))
                Row(
                    Modifier.fillMaxWidth().clip(shape).background(if (on) tint else KIDS_CARD)
                        .then(if (on) Modifier.border(px(4), Color.White, shape) else Modifier)
                        .clickable { onPick(c) }.padding(px(12)),
                    horizontalArrangement = Arrangement.spacedBy(px(14)),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(Modifier.size(px(58)).background(if (on) Color.White.copy(alpha = 0.85f) else tint, RoundedCornerShape(px(20))), contentAlignment = Alignment.Center) { Logo(c, 44) }
                    Column(Modifier.weight(1f)) {
                        T(c.name, 18, if (on) KIDS_INK else Color.White, FontWeight.Black, maxLines = 1)
                        guide[c.key]?.now?.let { T(it.title, 14, if (on) KIDS_INK.copy(alpha = 0.8f) else Color(0xFFC9C2E8), maxLines = 1) }
                    }
                    if (on) T("▶", 20, KIDS_INK, FontWeight.Black)
                }
            }
        }
    }
}
