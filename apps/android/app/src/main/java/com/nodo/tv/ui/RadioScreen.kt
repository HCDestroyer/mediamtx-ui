package com.nodo.tv.ui

import android.view.KeyEvent as AKey
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.nativeKeyCode
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.media3.common.util.UnstableApi
import com.nodo.tv.data.RadioStation

/**
 * Radio: the stations on one side, the one that plays big on the other (upright on a phone, one above the other).
 * ▲ ▼ choose, OK listens, CH+ CH− go to the next station, Atrás (MainActivity's BackHandler) back to the channel.
 */
@UnstableApi
@Composable
internal fun RadioScreen(vm: AppModel) {
    val r = vm.radio
    val all by r.list.collectAsState()
    val playing by r.playing.collectAsState()
    val phase by r.phase.collectAsState()
    val title by r.title.collectAsState()
    val list = remember(all, vm.kids) { r.stations() }
    var sel by remember { mutableIntStateOf(maxOf(0, list.indexOfFirst { it.key == playing?.key })) }
    val focus = remember { FocusRequester() }
    val listState = rememberLazyListState()
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    LaunchedEffect(sel) { if (list.isNotEmpty()) runCatching { listState.animateScrollToItem(maxOf(0, sel - 2)) } }
    // The panel took away the station that plays (or every one): the next, or back to the TV.
    LaunchedEffect(list) {
        if (list.isEmpty()) vm.closeRadio()
        else if (playing != null && list.none { it.key == playing?.key }) r.play(list.first())
        sel = sel.coerceIn(0, maxOf(0, list.size - 1))
    }
    val cfg = LocalConfiguration.current
    val upright = cfg.screenHeightDp > cfg.screenWidthDp

    Box(
        Modifier.fillMaxSize().background(C.ink).focusRequester(focus).onKeyEvent { e ->
            if (e.type != KeyEventType.KeyDown) return@onKeyEvent false
            when (e.key.nativeKeyCode) {
                AKey.KEYCODE_DPAD_UP -> { sel = maxOf(0, sel - 1); true }
                AKey.KEYCODE_DPAD_DOWN -> { sel = minOf(list.size - 1, sel + 1); true }
                AKey.KEYCODE_PAGE_UP -> { sel = maxOf(0, sel - 6); true }
                AKey.KEYCODE_PAGE_DOWN -> { sel = minOf(list.size - 1, sel + 6); true }
                AKey.KEYCODE_DPAD_CENTER, AKey.KEYCODE_ENTER, AKey.KEYCODE_NUMPAD_ENTER -> { list.getOrNull(sel)?.let { r.play(it) }; true }
                AKey.KEYCODE_CHANNEL_UP -> { r.step(+1); true }
                AKey.KEYCODE_CHANNEL_DOWN -> { r.step(-1); true }
                else -> false
            }
        }.focusable(),
    ) {
        val rows: @Composable (Modifier) -> Unit = { m ->
            LazyColumn(m, state = listState, verticalArrangement = Arrangement.spacedBy(px(12))) {
                itemsIndexed(list, key = { _, s -> s.key }) { i, s ->
                    StationRow(s, picked = vm.isTv && i == sel, on = s.key == playing?.key, phase = phase) { sel = i; r.play(s) }
                }
            }
        }
        if (upright) {
            Column(Modifier.fillMaxSize().padding(horizontal = px(28), vertical = px(28)), verticalArrangement = Arrangement.spacedBy(px(20))) {
                BackBar("Radio", { vm.closeRadio() }, null, vm.isTv)
                NowPlaying(playing, phase, title, Modifier.fillMaxWidth().heightIn(min = px(380))) // grows with a long title: the state line never cut
                rows(Modifier.fillMaxWidth().weight(1f))
            }
        } else {
            Column(Modifier.fillMaxSize().padding(horizontal = px(56), vertical = px(36)), verticalArrangement = Arrangement.spacedBy(px(20))) {
                if (vm.isTv) T("Radio", 40, weight = FontWeight.Black) else BackBar("Radio", { vm.closeRadio() }, null, false)
                Row(Modifier.fillMaxWidth().weight(1f), horizontalArrangement = Arrangement.spacedBy(px(28))) {
                    rows(Modifier.weight(1f).fillMaxHeight())
                    NowPlaying(playing, phase, title, Modifier.width(px(420)).fillMaxHeight())
                }
                if (vm.isTv) T("▲ ▼ elegir · OK escuchar · CH+ CH− siguiente emisora · Atrás volver a la TV", 17, C.muted)
            }
        }
    }
}

@Composable
private fun StationRow(s: RadioStation, picked: Boolean, on: Boolean, phase: RadioPhase, onTap: () -> Unit) {
    val shape = RoundedCornerShape(px(22))
    Row(
        Modifier.fillMaxWidth().height(px(92)).background(if (on || picked) C.chip else C.card, shape)
            .then(if (picked) Modifier.border(px(4), C.gold, shape) else Modifier)
            .clickable(onClick = onTap).padding(horizontal = px(22)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(px(18)),
    ) {
        Logo(s.name, s.logo, 60)
        Column(Modifier.weight(1f)) {
            T(s.name, 22, weight = FontWeight.Black, maxLines = 2)
            if (s.genre.isNotEmpty()) T(s.genre, 16, C.muted, maxLines = 1)
        }
        if (on) T(when (phase) { RadioPhase.On -> "♪"; RadioPhase.Paused -> "❚❚"; else -> "…" }, 30, C.gold, FontWeight.Black)
    }
}

@Composable
private fun NowPlaying(s: RadioStation?, phase: RadioPhase, title: String, modifier: Modifier) {
    Column(
        modifier.background(C.card, RoundedCornerShape(px(22))).padding(px(24)),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(px(14), Alignment.CenterVertically),
    ) {
        if (s == null) return@Column
        Logo(s.name, s.logo, 160)
        T(s.name, 30, weight = FontWeight.Black, maxLines = 2, lineHeight = 1.2f)
        if (s.genre.isNotEmpty()) T(s.genre, 19, C.muted)
        if ((phase == RadioPhase.On || phase == RadioPhase.Paused) && title.isNotEmpty()) T(title, 22, weight = FontWeight.Black, maxLines = 3, lineHeight = 1.25f, align = androidx.compose.ui.text.style.TextAlign.Center)
        Bars(phase == RadioPhase.On)
        T(
            when (phase) {
                RadioPhase.Connecting, RadioPhase.Idle -> "Conectando…"
                RadioPhase.On -> "Sonando"
                RadioPhase.Paused -> "En pausa"
                RadioPhase.Failed -> "La emisora no responde. Reintentamos solos…"
            },
            19, if (phase == RadioPhase.Failed) C.red else C.gold, FontWeight.Black,
        )
    }
}

/** Five bars that move while the station sounds, still while it connects. */
@Composable
private fun Bars(on: Boolean) {
    val t = rememberInfiniteTransition(label = "bars")
    Row(Modifier.height(px(48)), horizontalArrangement = Arrangement.spacedBy(px(6)), verticalAlignment = Alignment.Bottom) {
        listOf(0, 400, 800, 200, 600).forEach { lag ->
            val h by t.animateFloat(12f, 48f, infiniteRepeatable(tween(1100, delayMillis = lag), RepeatMode.Reverse), label = "bar")
            Box(Modifier.width(px(12)).height(px(if (on) h.toInt() else 12)).background(if (on) C.gold else C.track, RoundedCornerShape(px(6))))
        }
    }
}
