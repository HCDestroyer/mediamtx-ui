package com.nodo.radio.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R

// The brand's colours, as in the booth's page (src/booth/booth.css).
val Black = Color(0xFF0A0C10)
val Surface = Color(0xFF15171B)
val Surface2 = Color(0xFF1F2126)
val Lime = Color(0xFFB8FF3D)
val Ink = Color(0xFFF4F5F7)
val Muted = Color(0xFF9DA3AE)
val Warning = Color(0xFFFFB84D)
val Danger = Color(0xFFD93A3A)

@Composable
fun Look(content: @Composable () -> Unit) = MaterialTheme(
    colorScheme = darkColorScheme(
        primary = Lime, onPrimary = Black, background = Black, onBackground = Ink, surface = Surface, onSurface = Ink,
        surfaceContainerHigh = Surface2, onSurfaceVariant = Muted, outline = Color(0xFF3A3D44), error = Warning,
    ),
    content = content,
)

private val round = RoundedCornerShape(18.dp)

@Composable
fun Main(text: String, enabled: Boolean = true, onClick: () -> Unit) =
    Button(onClick, Modifier.fillMaxWidth().heightIn(min = 56.dp), enabled, round) { Text(text, fontSize = 17.sp, fontWeight = FontWeight.Bold) }

@Composable
fun Other(text: String, onClick: () -> Unit) =
    OutlinedButton(onClick, Modifier.fillMaxWidth().heightIn(min = 52.dp), shape = round, border = BorderStroke(1.dp, Color(0xFF3A3D44))) {
        Text(text, color = Ink, fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
    }

@Composable
fun Help(text: String, color: Color = Muted) = Text(text, color = color, fontSize = 15.sp, lineHeight = 21.sp)

@Composable
fun Field(label: String, value: String, hint: String = "", keyboard: KeyboardOptions = KeyboardOptions.Default, onChange: (String) -> Unit) =
    OutlinedTextField(
        value, onChange, Modifier.fillMaxWidth(), label = { Text(label) }, placeholder = { Text(hint, color = Muted) },
        singleLine = true, shape = RoundedCornerShape(14.dp), keyboardOptions = keyboard,
    )

@Composable
fun Mark(size: Int = 44) = Image(painterResource(R.drawable.mark), null, Modifier.size(size.dp))

/** The way back, always in the same place and big enough for a thumb. */
@Composable
fun Back(onBack: () -> Unit) =
    OutlinedButton(onBack, Modifier.heightIn(min = 48.dp), shape = round, border = BorderStroke(1.dp, Color(0xFF3A3D44)), contentPadding = PaddingValues(horizontal = 14.dp)) {
        Text("←", Modifier.padding(end = 6.dp).clearAndSetSemantics { }, color = Ink, fontSize = 17.sp)
        Text(stringResource(R.string.back), color = Ink, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
    }

/** Over a booth, the remote one or the phone's: the way back, and which one it is. */
@Composable
fun TopBar(title: String, detail: String, onBack: () -> Unit) =
    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Back(onBack)
        Column(Modifier.weight(1f)) {
            Text(title, Modifier.semantics { heading() }, fontSize = 17.sp, lineHeight = 21.sp, fontWeight = FontWeight.Bold)
            if (detail.isNotEmpty()) Text(detail, color = Muted, fontSize = 13.sp, lineHeight = 17.sp)
        }
    }

/** A screen with its title and, when there is where to go back to, a way back. It scrolls down, never sideways. */
@Composable
fun Page(title: String, onBack: (() -> Unit)? = null, content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(Modifier.widthIn(max = 520.dp).fillMaxWidth(), Arrangement.spacedBy(16.dp)) {
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                if (onBack != null) Back(onBack) else Mark()
                Text(title, Modifier.weight(1f).semantics { heading() }, fontSize = 24.sp, lineHeight = 29.sp, fontWeight = FontWeight.Black)
            }
            content()
        }
    }
}
