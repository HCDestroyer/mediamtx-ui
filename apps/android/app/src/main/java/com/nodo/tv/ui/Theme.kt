package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The palette of Nodo TV (agent/modules/iptv/tv/tv.css), so the app and the web TV look the same.
object C {
    val ink = Color(0xFF101216)
    val panel = Color(0xE6101216)
    val card = Color(0xFF1A1D23)
    val tile = Color(0xFF1C2027)
    val chip = Color(0xFF262B34)
    val btn = Color(0xFF2E343F)
    val track = Color(0xFF3A404B)
    val text = Color(0xFFF4F1EA)
    val muted = Color(0xFFC3C8D2)
    val soft = Color(0xFFDDE1E8)
    val gold = Color(0xFFFFC83D)
    val green = Color(0xFF3DDC97)
    val red = Color(0xFFFF8A8A)
}

/**
 * The design is drawn for a 1280x720 screen; [Scale] turns its pixels into dp for this screen, so a 4K TV, a 720p box
 * and a phone held sideways show the same layout. A phone held upright takes the screens as about 600 wide.
 */
class Scale(private val dpPerPx: Float) {
    val Int.px: Dp get() = (this * dpPerPx).dp
    val Float.px: Dp get() = (this * dpPerPx).dp
    fun sp(px: Int, fontScale: Float): TextUnit = (px * dpPerPx / fontScale).sp
}

val LocalScale = staticCompositionLocalOf { Scale(1f) }

@Composable
fun Scaled(content: @Composable () -> Unit) {
    BoxWithConstraints {
        val k = (if (maxHeight > maxWidth) minOf(maxWidth.value / 600f, maxHeight.value / 1066f)
        else minOf(maxWidth.value / 1280f, maxHeight.value / 720f)).coerceAtLeast(0.3f)
        CompositionLocalProvider(LocalScale provides Scale(k)) { content() }
    }
}

@Composable
fun px(v: Int): Dp = with(LocalScale.current) { v.px }

/** Text size in design pixels; ignores the system font scale so the TV layout never overflows. */
@Composable
fun tsp(v: Int): TextUnit = LocalScale.current.sp(v, LocalDensity.current.fontScale)

@Composable
fun T(
    text: String,
    size: Int = 22,
    color: Color = C.text,
    weight: FontWeight = FontWeight.Bold,
    modifier: Modifier = Modifier,
    maxLines: Int = Int.MAX_VALUE,
    lineHeight: Float = 1.3f,
) {
    Text(
        text, modifier = modifier, maxLines = maxLines,
        overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
        style = TextStyle(color = color, fontSize = tsp(size), fontWeight = weight, lineHeight = tsp((size * lineHeight).toInt())),
    )
}

/** A remote-friendly button: a gold ring when focused, OK or a tap presses it. */
@Composable
fun NodoButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    primary: Boolean = false,
    focus: FocusRequester? = null,
) {
    val source = remember { MutableInteractionSource() }
    val focused by source.collectIsFocusedAsState()
    val shape = RoundedCornerShape(px(34))
    Box(
        modifier
            .then(if (focus != null) Modifier.focusRequester(focus) else Modifier)
            .border(px(4), if (focused) C.gold else Color.Transparent, shape)
            .padding(px(4))
            .background(if (primary) C.gold else if (focused) C.track else C.btn, shape)
            .clickable(interactionSource = source, indication = null, onClick = onClick)
            .focusable(interactionSource = source)
            .padding(horizontal = px(28), vertical = px(16)),
        contentAlignment = Alignment.Center,
    ) {
        T(label, 22, if (primary) C.ink else C.text, FontWeight.Black, maxLines = 1)
    }
}

/** The round logo with the first letters of a name, like the channel tiles of Nodo TV. */
@Composable
fun Mono(text: String, sizePx: Int, modifier: Modifier = Modifier, bg: Color = C.gold, fg: Color = C.ink, exact: Boolean = false) {
    Box(
        modifier.size(px(sizePx)).background(bg, RoundedCornerShape(px(sizePx / 4))),
        contentAlignment = Alignment.Center,
    ) {
        // [exact]: the text as given (a word such as "Nodo"), a little smaller when it is longer than initials.
        val shown = if (exact) text else initials(text)
        T(shown, if (shown.length > 3) sizePx / 4 else sizePx / 3, fg, FontWeight.Black, maxLines = 1)
    }
}

fun initials(name: String): String {
    val words = name.split(' ', '-', '_').filter { it.isNotBlank() }
    return when {
        words.isEmpty() -> "TV"
        words.size == 1 -> words[0].take(3).uppercase()
        else -> words.take(3).joinToString("") { it.take(1) }.uppercase()
    }
}

val Zero = 0.dp
