package com.nodo.tv.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.changedToDown
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

/**
 * The controls locked: keys and touches do nothing but show how to unlock, which is holding OK (or the padlock on a
 * touch screen) for [holdMs]. The notice goes away by itself [hideMs] after the last touch, always: only a hold in
 * course keeps it. It stays locked after the device turns off ([save]).
 */
class ControlsLock(
    locked: Boolean,
    private val save: (Boolean) -> Unit,
    private val scope: CoroutineScope,
    private val isTv: () -> Boolean,
    val holdMs: Long = 3000,
    private val hideMs: Long = 3000,
) {
    private val _locked = MutableStateFlow(locked)
    val locked: StateFlow<Boolean> = _locked
    private val _hint = MutableStateFlow<String?>(null)
    /** The notice on the screen, null when there is none. */
    val hint: StateFlow<String?> = _hint
    private val _holding = MutableStateFlow(false)
    /** OK or the padlock is held: the ring fills up. */
    val holding: StateFlow<Boolean> = _holding
    private var hiding: Job? = null
    private var unlocking: Job? = null

    fun lock() {
        set(true)
        show()
    }

    /** Shows how to unlock, for a moment. A hold in course keeps its own notice. */
    fun show() {
        if (!_holding.value) say(if (isTv()) "Controles bloqueados · mantenga OK para desbloquear" else "Controles bloqueados · mantenga el candado")
    }

    /** OK (or the padlock) pressed or let go: held long enough, it unlocks. */
    fun hold(down: Boolean) {
        if (!down) {
            unlocking?.cancel()
            if (_holding.value) { _holding.value = false; show() }
            return
        }
        if (_holding.value || !_locked.value) return
        _holding.value = true
        hiding?.cancel()
        _hint.value = "Siga manteniendo…"
        unlocking = scope.launch {
            delay(holdMs)
            set(false)
            _holding.value = false
            say("Controles desbloqueados")
        }
    }

    private fun set(v: Boolean) {
        save(v)
        _locked.value = v
    }

    private fun say(text: String) {
        _hint.value = text
        hiding?.cancel()
        hiding = scope.launch { delay(hideMs); _hint.value = null }
    }
}

/**
 * The layer over everything while [lock] is on: it takes every touch (a swipe does not change channel) and shows the
 * padlock, always in the same place whatever the notice says, so the finger that holds it never finds it gone.
 */
@Composable
internal fun LockLayer(lock: ControlsLock, isTv: Boolean) {
    val locked by lock.locked.collectAsState()
    val hint by lock.hint.collectAsState()
    val holding by lock.holding.collectAsState()
    if (locked) {
        Box(Modifier.fillMaxSize().pointerInput(lock) {
            awaitPointerEventScope {
                while (true) {
                    val e = awaitPointerEvent()
                    if (e.changes.any { it.changedToDown() }) lock.show()
                    e.changes.forEach { it.consume() }
                }
            }
        })
    }
    // How much of the hold is done. Counted on the clock and not with an animation: a phone with the animations off
    // (battery saver) would fill the ring at once, and the ring says how long is left.
    var progress by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(holding, locked) {
        if (holding) {
            val from = withFrameMillis { it }
            while (progress < 1f) withFrameMillis { progress = ((it - from).toFloat() / lock.holdMs).coerceIn(0f, 1f) }
        } else if (locked) {
            animate(progress, 0f, animationSpec = tween(200)) { v, _ -> progress = v }
        } else if (hint != null) progress = 1f
    }
    // The last words stay while the notice fades out.
    var words by remember { mutableStateOf("") }
    hint?.let { words = it }
    AnimatedVisibility(hint != null, Modifier.fillMaxSize(), enter = fadeIn(), exit = fadeOut()) {
        Scaled {
            Box(Modifier.fillMaxSize()) {
                Column(
                    Modifier.align(Alignment.BottomCenter).padding(start = px(24), end = px(24), bottom = px(40)),
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(px(16)),
                ) {
                    T(words, 24, weight = FontWeight.Black, align = TextAlign.Center,
                        modifier = Modifier.background(Color(0xF20B0C0F), RoundedCornerShape(px(28))).padding(horizontal = px(28), vertical = px(14)))
                    Padlock(lock, progress, open = !locked, sizePx = if (isTv) 96 else 136)
                }
            }
        }
    }
}

@Composable
private fun Padlock(lock: ControlsLock, progress: Float, open: Boolean, sizePx: Int) {
    Box(
        Modifier.size(px(sizePx)).background(Color(0xF20B0C0F), CircleShape)
            .semantics { contentDescription = "Mantener presionado para desbloquear" }
            // Held until every finger is up, wherever it moves: a finger never stays on the same pixel.
            .pointerInput(lock) {
                awaitEachGesture {
                    awaitFirstDown().consume()
                    lock.hold(true)
                    try {
                        do {
                            val e = awaitPointerEvent()
                            e.changes.forEach { it.consume() }
                        } while (e.changes.any { it.pressed })
                    } finally {
                        lock.hold(false)
                    }
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.fillMaxSize().padding(px(8))) {
            val w = size.minDimension * 0.08f
            val at = Offset(w / 2, w / 2)
            val box = Size(size.width - w, size.height - w)
            drawArc(C.track, 0f, 360f, false, at, box, style = Stroke(w))
            if (progress > 0f) drawArc(C.gold, -90f, 360f * progress, false, at, box, style = Stroke(w, cap = StrokeCap.Round))
        }
        Glyph(if (open) G.Unlock else G.Lock, sizePx * 2 / 5, if (open) C.gold else C.text)
    }
}
