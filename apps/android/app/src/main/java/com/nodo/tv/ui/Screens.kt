package com.nodo.tv.ui

import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.nativeKeyCode
import com.nodo.tv.BuildConfig
import com.nodo.tv.data.Statement

/** A full screen on the dark background, its content centred and never wider than the design. */
@Composable
fun Solid(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize().background(C.ink).padding(horizontal = px(72), vertical = px(48)), contentAlignment = Alignment.Center) {
        content()
    }
}

/** The ring of the loader, around the Nodo mark. */
@Composable
fun LoaderRing(sizePx: Int = 96, label: String = "", channel: com.nodo.tv.data.Channel? = null) {
    val spin = rememberInfiniteTransition(label = "spin")
    val angle by spin.animateFloat(0f, 360f, infiniteRepeatable(tween(1100, easing = LinearEasing), RepeatMode.Restart), label = "a")
    Box(Modifier.size(px(sizePx)), contentAlignment = Alignment.Center) {
        val track = C.track
        val gold = C.gold
        Canvas(Modifier.fillMaxSize().rotate(angle)) {
            val w = size.minDimension * 0.07f
            drawArc(track, 0f, 360f, false, style = Stroke(w))
            drawArc(gold, -90f, 100f, false, style = Stroke(w, cap = androidx.compose.ui.graphics.StrokeCap.Round))
        }
        // A channel opening shows its logo in the ring, as Nodo TV does; without one, its initials.
        if (channel != null) Logo(channel, (sizePx * 0.55f).toInt())
        else if (label == "Nodo") NodoMark((sizePx * 0.55f).toInt()) else if (label.isNotEmpty()) Mono(label, (sizePx * 0.55f).toInt())
    }
}

@Composable
fun StartingScreen(server: String) {
    Solid {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(px(20))) {
            LoaderRing(110, "Nodo")
            T("Conectando…", 30, weight = FontWeight.Black)
            if (server.isNotEmpty()) T(server, 18, C.muted)
            T("Para cambiar de servidor, pulse cualquier tecla.", 16, C.muted)
        }
    }
}

@Composable
fun Field(
    value: String,
    onChange: (String) -> Unit,
    label: String,
    password: Boolean = false,
    keyboard: KeyboardType = KeyboardType.Text,
    done: () -> Unit = {},
    focus: FocusRequester? = null,
    modifier: Modifier = Modifier,
    /** More fields follow: the keyboard's key says "Next" and OK goes to the next one; else it says "Done" and does [done]. */
    next: Boolean = false,
) {
    var focused by remember { mutableStateOf(false) }
    val focusManager = androidx.compose.ui.platform.LocalFocusManager.current
    val keyboardCtl = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    Column(modifier, verticalArrangement = Arrangement.spacedBy(px(8))) {
        T(label, 18, C.muted)
        BasicTextField(
            value = value,
            onValueChange = onChange,
            singleLine = true,
            textStyle = TextStyle(color = C.text, fontSize = tsp(26), fontWeight = FontWeight.Bold),
            cursorBrush = SolidColor(C.gold),
            visualTransformation = if (password) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(
                keyboardType = if (password) KeyboardType.Password else keyboard,
                imeAction = if (next) ImeAction.Next else ImeAction.Done,
                autoCorrectEnabled = false,
            ),
            keyboardActions = KeyboardActions(
                onNext = { focusManager.moveFocus(androidx.compose.ui.focus.FocusDirection.Down) },
                onDone = { keyboardCtl?.hide(); done() },
            ),
            modifier = Modifier
                .fillMaxWidth()
                .then(if (focus != null) Modifier.focusRequester(focus) else Modifier)
                // The remote's arrows leave the field (a text field keeps them otherwise), up and down between the
                // fields and the buttons; Enter on a hardware keyboard does the same as the keyboard's key.
                .onPreviewKeyEvent { e ->
                    if (e.type != androidx.compose.ui.input.key.KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (e.key.nativeKeyCode) {
                        android.view.KeyEvent.KEYCODE_DPAD_DOWN -> focusManager.moveFocus(androidx.compose.ui.focus.FocusDirection.Down)
                        android.view.KeyEvent.KEYCODE_DPAD_UP -> focusManager.moveFocus(androidx.compose.ui.focus.FocusDirection.Up)
                        android.view.KeyEvent.KEYCODE_ENTER, android.view.KeyEvent.KEYCODE_NUMPAD_ENTER ->
                            if (next) focusManager.moveFocus(androidx.compose.ui.focus.FocusDirection.Down) else { keyboardCtl?.hide(); done(); true }
                        else -> false
                    }
                }
                .onFocusChanged { focused = it.isFocused }
                .border(px(3), if (focused) C.gold else C.track, RoundedCornerShape(px(18)))
                .background(C.tile, RoundedCornerShape(px(18)))
                .padding(horizontal = px(22), vertical = px(18)),
        )
    }
}

@Composable
fun ServerScreen(initial: String, error: String, onConnect: (String) -> Unit, onXtream: () -> Unit, onAccounts: (() -> Unit)? = null) {
    var value by rememberSaveable { mutableStateOf(initial) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Solid {
        Column(Modifier.width(px(720)).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(22))) {
            NodoMark(72)
            T("Escriba la dirección de su proveedor", 36, weight = FontWeight.Black)
            T("Se la da su proveedor de cable o internet. Solo se pide una vez.", 20, C.muted)
            Field(value, { value = it }, "Dirección del servidor", keyboard = KeyboardType.Uri, done = { onConnect(value) }, focus = focus)
            if (error.isNotEmpty()) T(error, 18, C.red)
            Row(horizontalArrangement = Arrangement.spacedBy(px(16))) {
                NodoButton("Conectar", { onConnect(value) }, primary = true)
                NodoButton("Usar otro servidor", onXtream)
            }
            onAccounts?.let { NodoButton("Ajustes y cuentas", it) }
        }
    }
}

/**
 * The first time: a television (remote control, always sideways) or a phone/tablet (touch, the screen turns as it is
 * held). What the device looks like comes first; it can be changed later in Options.
 */
@Composable
fun ModeScreen(looksLikeTv: Boolean, onPick: (Boolean) -> Unit) {
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    val choices = listOf(
        true to ("Televisor" to "Con control remoto. La imagen siempre a lo ancho."),
        false to ("Teléfono o tableta" to "Con la pantalla táctil. Gira como usted la sostenga."),
    ).sortedBy { if (it.first == looksLikeTv) 0 else 1 }
    Solid {
        Column(Modifier.widthIn(max = px(720)).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(22))) {
            NodoMark(72)
            T("¿Dónde va a ver Nodo Play?", 36, weight = FontWeight.Black)
            T("Así se acomoda la pantalla. Puede cambiarlo después en Opciones.", 20, C.muted)
            choices.forEachIndexed { i, (tv, texts) ->
                Column(verticalArrangement = Arrangement.spacedBy(px(6))) {
                    NodoButton(texts.first, { onPick(tv) }, Modifier.fillMaxWidth(), primary = i == 0, focus = if (i == 0) first else null)
                    T(texts.second, 17, C.muted, modifier = Modifier.padding(start = px(12)))
                }
            }
        }
    }
}

/** The sign-in of an Xtream account: the server of the line, its user and password. */
@Composable
fun XtreamScreen(server: String, user: String, error: String, busy: Boolean, saved: Boolean, onLogin: (String, String, String) -> Unit, onBack: () -> Unit, onAccounts: (() -> Unit)? = null) {
    var s by rememberSaveable { mutableStateOf(server) }
    var u by rememberSaveable { mutableStateOf(user) }
    var p by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Solid {
        Column(Modifier.width(px(720)).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(18))) {
            Mono("OS", 72)
            T("Otro servidor", 36, weight = FontWeight.Black)
            T("Canales en vivo de otro servidor, con el usuario y la contraseña de su línea. Las funciones de Nodo (multicast, modo niños, pagos, mensajes) no están con estas cuentas.", 18, C.muted)
            Field(s, { s = it }, "Servidor (http://dirección:puerto)", keyboard = KeyboardType.Uri, focus = focus, next = true)
            Field(u, { u = it }, "Usuario", next = true)
            Field(p, { p = it }, "Contraseña", password = true, done = { onLogin(s, u, p) })
            if (error.isNotEmpty()) T(error, 18, C.red)
            Row(horizontalArrangement = Arrangement.spacedBy(px(16))) {
                NodoButton(if (busy) "Entrando…" else "Entrar", { if (!busy) onLogin(s, u, p) }, primary = true)
                NodoButton(if (saved) "Dejar esta cuenta" else "Volver", onBack)
            }
            onAccounts?.let { NodoButton("Ajustes y cuentas", it) }
        }
    }
}

/** The accounts saved on this device: pick one to switch to it, add a Nodo server or an Xtream line, or forget one. */
@Composable
fun AccountsScreen(
    accounts: List<com.nodo.tv.data.SavedAccount>,
    active: String,
    onPick: (com.nodo.tv.data.SavedAccount) -> Unit,
    onForget: (com.nodo.tv.data.SavedAccount) -> Unit,
    onAdd: (xtream: Boolean) -> Unit,
    onBack: () -> Unit,
    /** "tv" or "phone"; empty on a set-top box, which has no choice to make. */
    formFactor: String = "",
    /** Switches the layout to the other kind of device (the app starts its screens again). */
    onFormFactor: () -> Unit = {},
) {
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    // "Quitar" asks once: a remote's OK pressed one row too far must not lose an account.
    var confirm by remember { mutableStateOf("") }
    // Changing the kind of device redraws everything: it asks first, with what will happen.
    var deviceAsk by remember { mutableStateOf(false) }
    val tv = formFactor != "phone"
    Box(Modifier.fillMaxSize().background(C.ink).padding(horizontal = px(36), vertical = px(28)), contentAlignment = Alignment.TopCenter) {
        Column(Modifier.widthIn(max = px(760)).fillMaxHeight().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(22))) {
            BackBar("Ajustes", onBack, null, tv)
            SettingsGroup("CUENTAS", footer = "Toque una cuenta para usarla. Se guardan solo en este equipo, con su usuario y contraseña.") {
                if (accounts.isEmpty()) SettingRow("Todavía no hay cuentas guardadas", valueColor = C.muted)
                accounts.forEachIndexed { i, a ->
                    val inUse = a.key == active
                    if (i > 0) RowLine()
                    SettingRow(
                        a.name,
                        subtitle = a.server.removePrefix("http://").removePrefix("https://") + if (a.xtream) " · usuario ${a.user}" else "",
                        onClick = { if (!inUse) onPick(a) },
                        chevron = false,
                        focus = if (i == 0) first else null,
                        leading = { Mono(if (a.xtream) "OS" else "N", 52, bg = if (a.xtream) C.track else C.gold, fg = if (a.xtream) C.text else C.ink, exact = true) },
                        trailing = {
                            Row(horizontalArrangement = Arrangement.spacedBy(px(10)), verticalAlignment = Alignment.CenterVertically) {
                                if (inUse) Pill("En uso", C.green)
                                // «Quitar» asks once: a remote's OK pressed one row too far must not lose an account.
                                SmallAction(if (confirm == a.key) "¿Quitar?" else "Quitar", C.red) {
                                    if (confirm == a.key) { confirm = ""; onForget(a) } else confirm = a.key
                                }
                            }
                        },
                    )
                }
                RowLine()
                SettingRow("Agregar servidor Nodo", onClick = { onAdd(false) }, focus = if (accounts.isEmpty()) first else null,
                    leading = { Mono("+", 52, bg = C.chip, fg = C.gold, exact = true) })
                RowLine()
                SettingRow("Agregar otro servidor", onClick = { onAdd(true) },
                    leading = { Mono("+", 52, bg = C.chip, fg = C.gold, exact = true) })
            }
            if (formFactor.isNotEmpty()) {
                val isTv = formFactor == "tv"
                SettingsGroup("ESTE EQUIPO", footer = "Cambia cómo se ve y se maneja la app en este equipo.") {
                    SettingRow(
                        "Tipo de equipo",
                        subtitle = if (isTv) "Control remoto, siempre a lo ancho" else "Con el dedo, gira como se sostenga",
                        value = if (isTv) "Televisor" else "Teléfono o tableta",
                        onClick = { deviceAsk = !deviceAsk },
                    )
                    if (deviceAsk) {
                        RowLine()
                        Column(Modifier.padding(horizontal = px(24), vertical = px(14)), verticalArrangement = Arrangement.spacedBy(px(14))) {
                            T(
                                if (isTv) "¿Usar este equipo como teléfono o tableta? La pantalla se reorganiza para el dedo y en vertical."
                                else "¿Usar este equipo como televisor? La pantalla pasa a horizontal y se maneja con control remoto.",
                                18, C.text, FontWeight.Bold,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(px(16))) {
                                NodoButton("Sí, cambiar", { deviceAsk = false; onFormFactor() }, primary = true)
                                NodoButton("No", { deviceAsk = false })
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(px(12)))
        }
    }
}

/** A small text action inside a row, such as «Quitar». */
@Composable
private fun SmallAction(label: String, color: Color, onClick: () -> Unit) {
    val source = remember { androidx.compose.foundation.interaction.MutableInteractionSource() }
    val focused by source.collectIsFocusedAsState()
    Box(
        Modifier.border(px(3), if (focused) C.gold else Color.Transparent, RoundedCornerShape(px(18)))
            .background(if (focused) C.track else C.ink.copy(alpha = 0.35f), RoundedCornerShape(px(18)))
            .clickable(interactionSource = source, indication = null, onClick = onClick)
            .focusable(interactionSource = source)
            .padding(horizontal = px(14), vertical = px(8)),
    ) { T(label, 16, color, FontWeight.Black, maxLines = 1) }
}

@Composable
fun MessageScreen(
    title: String,
    text: String,
    actions: List<Pair<String, () -> Unit>>,
    footer: String = "",
    icon: @Composable () -> Unit = { Mono("!", 72, bg = C.chip, fg = C.gold) },
) {
    val first = remember { FocusRequester() }
    LaunchedEffect(actions.size) { runCatching { first.requestFocus() } }
    Solid {
        Column(Modifier.width(px(760)), verticalArrangement = Arrangement.spacedBy(px(20))) {
            icon()
            T(title, 36, weight = FontWeight.Black)
            if (text.isNotEmpty()) T(text, 22, C.muted)
            Row(horizontalArrangement = Arrangement.spacedBy(px(16)), modifier = Modifier.padding(top = px(8))) {
                actions.forEachIndexed { i, (label, act) ->
                    NodoButton(label, act, primary = i == 0, focus = if (i == 0) first else null)
                }
            }
            if (footer.isNotEmpty()) T(footer, 16, C.muted)
        }
    }
}

fun prettyCode(code: String): String = if (code.length == 8 && !code.contains('-')) code.take(4) + "–" + code.drop(4) else code.replace("-", "–")

@Composable
fun PendingScreen(
    code: String,
    id: String,
    message: String,
    support: String,
    loginError: String,
    busy: Boolean,
    onLogin: (String, String) -> Unit,
    onChangeServer: () -> Unit,
    onXtream: () -> Unit = {},
) {
    var form by rememberSaveable { mutableStateOf(false) }
    var user by rememberSaveable { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    val first = remember { FocusRequester() }
    val userFocus = remember { FocusRequester() }
    LaunchedEffect(form) { runCatching { if (form) userFocus.requestFocus() else first.requestFocus() } }
    Solid {
        Row(horizontalArrangement = Arrangement.spacedBy(px(56)), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(18))) {
                T("Habilite este equipo", 38, weight = FontWeight.Black)
                if (!form) {
                    T(message.ifEmpty { "Su técnico lo habilita en el panel con este código, o escriba aquí el usuario y la contraseña del abonado." }, 22, C.muted)
                    Row(horizontalArrangement = Arrangement.spacedBy(px(16)), modifier = Modifier.padding(top = px(10))) {
                        NodoButton("Usar usuario y contraseña", { form = true }, primary = true, focus = first)
                        NodoButton("Cambiar servidor", onChangeServer)
                    }
                    NodoButton("Usar otro servidor", onXtream)
                } else {
                    Field(user, { user = it }, "Usuario del abonado", focus = userFocus)
                    Field(pass, { pass = it }, "Contraseña", password = true, done = { onLogin(user, pass) })
                    if (loginError.isNotEmpty()) T(loginError, 18, C.red)
                    Row(horizontalArrangement = Arrangement.spacedBy(px(16))) {
                        NodoButton(if (busy) "Habilitando…" else "Habilitar", { onLogin(user, pass) }, primary = true)
                        NodoButton("Volver", { form = false; pass = "" })
                    }
                    T("La contraseña no se guarda en este equipo.", 16, C.muted)
                }
                if (support.isNotEmpty()) T(support, 18, C.muted)
            }
            Column(
                Modifier.background(C.card, RoundedCornerShape(px(28))).padding(px(36)),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(px(12)),
            ) {
                T("Código del equipo", 20, C.muted)
                T(prettyCode(code), 64, C.gold, FontWeight.Black, maxLines = 1)
                T(id, 18, C.muted, maxLines = 1)
                Spacer(Modifier.height(px(6)))
                LoaderRing(44)
                T("Esperando…", 16, C.muted)
            }
        }
    }
}

/** QR of the payment screen: the bank's image when there is one, else drawn from the text. */
@Composable
fun Qr(text: String, image: String, sizePx: Int) {
    val bmp: ImageBitmap? = remember(text, image) {
        if (image.startsWith("data:image/")) {
            runCatching {
                val bytes = Base64.decode(image.substringAfter(","), Base64.DEFAULT)
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size).asImageBitmap()
            }.getOrNull()
        } else if (text.isNotEmpty()) {
            runCatching {
                val m = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, mapOf(EncodeHintType.MARGIN to 1))
                val bm = android.graphics.Bitmap.createBitmap(m.width, m.height, android.graphics.Bitmap.Config.ARGB_8888)
                for (y in 0 until m.height) for (x in 0 until m.width) bm.setPixel(x, y, if (m[x, y]) 0xFF101216.toInt() else 0xFFFFFFFF.toInt())
                bm.asImageBitmap()
            }.getOrNull()
        } else null
    }
    if (bmp != null) {
        Image(bmp, null, Modifier.size(px(sizePx)).background(Color.White, RoundedCornerShape(px(12))).padding(px(8)), filterQuality = FilterQuality.None)
    }
}

@Composable
fun PayScreen(
    st: Statement?,
    reminder: Boolean,
    cutChannelName: String?,
    support: String,
    busy: Boolean,
    onCheck: () -> Unit,
    onWatchCut: () -> Unit,
    onContinue: () -> Unit,
) {
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    Solid {
        Row(horizontalArrangement = Arrangement.spacedBy(px(48)), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(px(16))) {
                Mono(if (reminder) "!" else "II", 56, bg = C.chip, fg = C.gold)
                T(if (reminder) "Tiene un pago pendiente" else "Su servicio está en pausa", 40, weight = FontWeight.Black)
                T(
                    if (reminder) "Pague antes de la fecha de corte para seguir viendo sin interrupciones."
                    else "Para volver a ver sus canales, pague el saldo pendiente. En cuanto se registre el pago, la TV vuelve sola.",
                    22, C.muted,
                )
                if (st != null && st.balance.isNotEmpty()) {
                    T("Saldo: ${st.currency} ${st.balance}".trim(), 26, C.gold, FontWeight.Black)
                }
                val howTo = st?.instructions.orEmpty()
                if (howTo.isNotEmpty()) T(howTo, 20)
                st?.accounts?.take(3)?.forEach { a ->
                    Column(Modifier.fillMaxWidth().background(C.card, RoundedCornerShape(px(16))).padding(px(16))) {
                        T(listOf(a.bank, a.kind).filter { it.isNotEmpty() }.joinToString(" · "), 16, C.muted)
                        T(a.number, 28, C.gold, FontWeight.Black)
                        if (a.holder.isNotEmpty()) T("A nombre de ${a.holder}", 15, C.muted)
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(px(14)), modifier = Modifier.padding(top = px(8))) {
                    if (reminder) {
                        NodoButton("Seguir viendo", onContinue, primary = true, focus = first)
                        NodoButton(if (busy) "Comprobando…" else "Ya pagué", onCheck)
                    } else {
                        NodoButton(if (busy) "Comprobando…" else "Ya pagué: comprobar", onCheck, primary = true, focus = first)
                        if (cutChannelName != null) NodoButton("Ver $cutChannelName", onWatchCut)
                    }
                }
                if (st?.stale == true) T("Datos de la última consulta: el sistema de cobros no respondió.", 15, C.muted)
            }
            val qrText = st?.qr.orEmpty()
            val qrImage = st?.qrImage.orEmpty()
            if (qrText.isNotEmpty() || qrImage.isNotEmpty() || !st?.reference.isNullOrEmpty()) {
                Column(
                    Modifier.width(px(330)).background(Color(0xFFF4F1EA), RoundedCornerShape(px(28))).padding(px(26)),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(px(10)),
                ) {
                    T("Pague desde su teléfono", 18, C.ink, FontWeight.Black)
                    Qr(qrText, qrImage, 220)
                    if (!st?.reference.isNullOrEmpty()) {
                        T("Su referencia de pago", 15, Color(0xFF4A505C))
                        T(st!!.reference, 30, C.ink, FontWeight.Black, maxLines = 1)
                    }
                    val help = st?.support?.ifEmpty { support } ?: support
                    if (help.isNotEmpty()) T("¿Dudas? $help", 14, Color(0xFF4A505C))
                }
            }
        }
    }
}

/** Version line of the account panel; seven taps open the technician menu on a phone. It also carries the notice
 * the LGPL asks for: the audio decoders come from FFmpeg (ffmpeg/README.md). */
fun versionText() = "Nodo Play ${BuildConfig.VERSION_NAME} · audio con FFmpeg (LGPL 2.1)"

