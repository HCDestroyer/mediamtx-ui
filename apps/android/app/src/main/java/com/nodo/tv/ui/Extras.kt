package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.Image
import androidx.compose.ui.unit.dp
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight

/** A message's picture, scaled down while decoding to about the screen's width; null until it loads or if it fails. */
@Composable
private fun rememberPicture(url: String): ImageBitmap? {
    val dir = androidx.compose.ui.platform.LocalContext.current.cacheDir
    var bmp by remember(url) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(url) {
        if (url.isEmpty()) return@LaunchedEffect
        bmp = withContext(Dispatchers.IO) {
            runCatching {
                // Fetched ahead by the app (see AppModel.prefetchPictures); straight from the server only if it is not.
                val kept = com.nodo.tv.data.MessagePictures.file(dir, url)
                val bytes = (if (kept.isFile) kept.readBytes() else null) ?: fetch(url) ?: return@runCatching null
                val bounds = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
                var sample = 1
                while (bounds.outWidth / (sample * 2) >= 1280) sample *= 2
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, android.graphics.BitmapFactory.Options().apply { inSampleSize = sample })
            }.getOrNull()?.asImageBitmap()
        }
    }
    return bmp
}

internal fun fetch(url: String): ByteArray? {
    val c = URL(url).openConnection() as HttpURLConnection
    return try {
        c.connectTimeout = 4000
        c.readTimeout = 8000
        if (c.responseCode != 200) null else c.inputStream.use { it.readBytes() }
    } finally {
        c.disconnect()
    }
}

/** A message of the operator over the picture: a banner at the bottom, a card in the middle, the notice full screen. */
@Composable
internal fun MessageCard(
    p: com.nodo.tv.data.MessagePick, done: String, tv: Boolean, channelName: String, modifier: Modifier, onOk: () -> Unit, onClose: () -> Unit,
    onClosePicked: Boolean = false,
) {
    val m = p.message
    val live = m.kind == "evento"
    val kicker = when {
        done.isNotEmpty() -> done
        m.id < 0 -> "EMPIEZA AHORA · SU AVISO" // a reminder of the guide
        live && p.begun -> "EMPIEZA AHORA · EN VIVO"
        live -> "HOY ${hourOf(m.eventAt)} · EN VIVO"
        else -> ""
    }
    val ok = when {
        done.isNotEmpty() || m.kind == "banner" -> ""
        live -> if (p.begun) "Ver ahora" else "Recordarme"
        else -> "Entendido"
    }
    val text = listOf(m.text, if (live) channelName else "").filter { it.isNotEmpty() }.joinToString(" · ")
    val icon = when (m.kind) { "evento" -> "●"; "anuncio" -> "★"; "recordatorio" -> "!"; else -> "i" }
    val full = m.kind == "anuncio"
    val picture = rememberPicture(if (m.kind == "banner") "" else m.image)
    val shape = RoundedCornerShape(if (full) 0.dp else px(26))
    val box = if (full) Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Brush.radialGradient(listOf(Color(0xFF1D3A6B), Color(0xFF0A1020))))
    // A banner spans the width at the top or the bottom; in a corner, a side or the middle it keeps narrow.
    else if (m.kind == "banner" && (m.place == "abajo" || m.place == "arriba"))
        modifier.padding(horizontal = px(64), vertical = px(40)).fillMaxWidth().background(Color(0xF00B0C0F), shape)
    else if (m.kind == "banner") modifier.padding(horizontal = px(64), vertical = px(40)).widthIn(max = px(760)).background(Color(0xF00B0C0F), shape)
    else modifier.widthIn(max = px(840)).padding(px(40)).background(Color(0xF00B0C0F), shape)
    Column(
        box.clickable(onClick = onOk).padding(horizontal = px(32), vertical = px(if (m.kind == "banner") 18 else 30)),
        horizontalAlignment = if (full) Alignment.CenterHorizontally else Alignment.Start,
        verticalArrangement = if (full) Arrangement.spacedBy(px(22), Alignment.CenterVertically) else Arrangement.spacedBy(px(10)),
    ) {
        if (picture != null) androidx.compose.foundation.Image(
            picture, contentDescription = null,
            contentScale = if (full) androidx.compose.ui.layout.ContentScale.Fit else androidx.compose.ui.layout.ContentScale.Crop,
            modifier = if (full) Modifier.widthIn(max = px(1024)).heightIn(max = px(480)).clip(RoundedCornerShape(px(16)))
            else Modifier.fillMaxWidth().aspectRatio(16f / 9f).heightIn(max = px(360)).clip(RoundedCornerShape(px(16))),
        )
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(20))) {
            Box(
                Modifier.size(px(if (full) 96 else 56)).background(if (live) Color(0xFFE5484D) else C.gold, CircleShape),
                contentAlignment = Alignment.Center,
            ) { T(icon, if (full) 44 else 26, if (live) Color.White else C.ink, FontWeight.Black) }
            if (!full) Column(Modifier.weight(1f, fill = false)) {
                if (kicker.isNotEmpty()) T(kicker, 17, C.gold, FontWeight.Black)
                T(m.title, 28, weight = FontWeight.Black, maxLines = 2)
                if (text.isNotEmpty()) T(text, 20, C.muted, maxLines = 3)
            }
        }
        if (full) {
            T(m.title, 48, weight = FontWeight.Black)
            if (text.isNotEmpty()) T(text, 26, C.muted, modifier = Modifier.widthIn(max = px(780)))
        }
        // With a remote, a gold ring marks the button OK presses: OK first, Atrás · Cerrar after left or right.
        val closeOn = tv && (onClosePicked || ok.isEmpty())
        val ring = Modifier.border(px(4), C.gold, RoundedCornerShape(px(30))).padding(px(6))
        val noRing = Modifier.padding(px(10))
        Row(verticalAlignment = Alignment.CenterVertically, modifier = if (full) Modifier else Modifier.align(Alignment.End)) {
            if (ok.isNotEmpty()) Box(if (tv && !closeOn) ring else noRing) {
                Box(Modifier.background(C.gold, RoundedCornerShape(px(24))).clickable(onClick = onOk).padding(horizontal = px(22), vertical = px(10))) {
                    T(if (tv) "OK · $ok" else ok, 18, C.ink, FontWeight.Black)
                }
            }
            Box(if (closeOn) ring else noRing) {
                Box(Modifier.background(C.chip, RoundedCornerShape(px(24))).clickable(onClick = onClose).padding(horizontal = px(22), vertical = px(10))) {
                    T(if (tv) "Atrás · Cerrar" else "Cerrar", 18, weight = FontWeight.Black)
                }
            }
        }
    }
}

/** The node offers a newer app: what it is, the download as it goes, and what went wrong. */
@Composable
internal fun UpdateCard(s: AppModel.UpdateState, tv: Boolean, modifier: Modifier, onOk: () -> Unit, onLater: () -> Unit) {
    val loading = s.progress in 0..100 && s.error.isEmpty()
    val mb = "%.1f".format(s.app.size / 1048576.0)
    Column(
        modifier.padding(horizontal = px(64), vertical = px(40)).widthIn(max = px(900)).fillMaxWidth()
            .background(Color(0xF00B0C0F), RoundedCornerShape(px(26))).padding(horizontal = px(32), vertical = px(22)),
        verticalArrangement = Arrangement.spacedBy(px(10)),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(20))) {
            Box(Modifier.size(px(56)).background(C.gold, CircleShape), contentAlignment = Alignment.Center) { T("↑", 28, C.ink, FontWeight.Black) }
            Column(Modifier.weight(1f)) {
                T(if (loading) (if (s.progress >= 100) "INSTALANDO" else "DESCARGANDO · ${s.progress} %") else "ACTUALIZACIÓN", 17, C.gold, FontWeight.Black)
                T("Nodo Play ${s.app.versionName.ifEmpty { s.app.versionCode.toString() }} lista para instalar", 26, weight = FontWeight.Black, maxLines = 2)
                T(s.error.ifEmpty { if (loading) "Puede seguir viendo mientras se descarga." else "Mejoras de su operador · $mb MB. Tarda un minuto." }, 19,
                    if (s.error.isNotEmpty()) Color(0xFFFF8A8A) else C.muted, maxLines = 3)
            }
        }
        if (loading) Box(Modifier.fillMaxWidth().height(px(8)).background(C.track, RoundedCornerShape(px(4)))) {
            Box(Modifier.fillMaxWidth(s.progress.coerceIn(2, 100) / 100f).height(px(8)).background(C.gold, RoundedCornerShape(px(4))))
        }
        if (!loading) Row(horizontalArrangement = Arrangement.spacedBy(px(12)), modifier = Modifier.align(Alignment.End)) {
            Box(Modifier.background(C.gold, RoundedCornerShape(px(24))).clickable(onClick = onOk).padding(horizontal = px(22), vertical = px(10))) {
                T(if (tv) "OK · ${if (s.error.isEmpty()) "Actualizar" else "Reintentar"}" else if (s.error.isEmpty()) "Actualizar" else "Reintentar", 18, C.ink, FontWeight.Black)
            }
            Box(Modifier.background(C.chip, RoundedCornerShape(px(24))).clickable(onClick = onLater).padding(horizontal = px(22), vertical = px(10))) {
                T(if (tv) "Atrás · Más tarde" else "Más tarde", 18, weight = FontWeight.Black)
            }
        }
    }
}

/**
 * «Mi cuenta», full screen in either way the phone is held: who is signed in, how the account stands, this device, and
 * signing out. «Volver» (or Back) goes to the options.
 */
@Composable
internal fun AccountScreen(
    account: com.nodo.tv.data.Account?,
    statement: com.nodo.tv.data.Statement?,
    deviceLabel: String,
    version: String,
    update: String, // what «Buscar actualización» found; empty before asking
    xtream: Boolean,
    tv: Boolean,
    onLogout: () -> Unit,
    onBack: () -> Unit,
    onVersionTap: () -> Unit,
    onCheckUpdate: () -> Unit,
    picked: Int = -1, // with a remote: 0 Atrás, 1 Versión, 2 Actualización, 3 Cerrar sesión, ringed; the TV's key handler moves it
) {
    // A TV never hands the focus to these rows: the OK that opened the screen would be released on «Atrás» and close
    // it at once. Touch screens keep the focus behaviour.
    val first = remember { androidx.compose.ui.focus.FocusRequester() }
    LaunchedEffect(Unit) { if (picked < 0) runCatching { first.requestFocus() } }
    val scroll = androidx.compose.foundation.rememberScrollState()
    LaunchedEffect(picked) { if (picked >= 2) scroll.animateScrollTo(scroll.maxValue) else if (picked == 0) scroll.animateScrollTo(0) }
    Box(Modifier.fillMaxSize().background(C.ink).padding(horizontal = px(36), vertical = px(28)), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier.widthIn(max = px(760)).fillMaxHeight().verticalScroll(scroll),
            verticalArrangement = Arrangement.spacedBy(px(22)),
        ) {
            BackBar("Mi cuenta", onBack, if (picked < 0) first else null, tv, picked = picked == 0)
            val name = account?.name?.ifEmpty { account.user }.orEmpty()
            val (state, color) = when {
                account?.overdue == true -> "Pago pendiente" to C.gold
                account?.state == "activo" -> "Al día" to C.green
                account?.state == "corte" -> "En pausa" to C.red
                account?.state == "pendiente" -> "Por activar" to C.gold
                else -> (account?.state ?: "") to C.muted
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(px(18))) {
                Mono(name.ifEmpty { "?" }, 76)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(px(6))) {
                    T(name.ifEmpty { "Sin nombre" }, 28, weight = FontWeight.Black, maxLines = 2)
                    if (account?.user?.isNotEmpty() == true && account.user != name) T("Usuario ${account.user}", 16, C.muted)
                    if (state.isNotEmpty()) Pill(state, color)
                }
            }
            if (statement != null && (statement.balance.isNotEmpty() || statement.reference.isNotEmpty())) {
                SettingsGroup("ESTADO DE CUENTA") {
                    if (statement.balance.isNotEmpty()) SettingRow("Saldo", value = "${statement.currency} ${statement.balance}".trim())
                    if (statement.balance.isNotEmpty() && statement.reference.isNotEmpty()) RowLine()
                    if (statement.reference.isNotEmpty()) SettingRow("Referencia de pago", value = statement.reference, valueColor = C.text)
                }
            }
            SettingsGroup("ESTE EQUIPO") {
                if (deviceLabel.isNotEmpty()) { SettingRow("Nombre", value = deviceLabel, valueColor = C.text); RowLine() }
                SettingRow("Servicio", value = if (xtream) "Otro servidor" else "Nodo", valueColor = C.text)
                RowLine()
                SettingRow("Versión", subtitle = version, modifier = Modifier.clickable(onClick = onVersionTap), picked = picked == 1)
                RowLine()
                // Asks the Nodo now whether it has a newer app; one on offer shows over the picture with its screen.
                SettingRow("Buscar actualización", subtitle = update.ifEmpty { if (xtream) "Solo con un servidor Nodo" else "Pregunta al servidor si hay una versión nueva" },
                    onClick = onCheckUpdate, picked = picked == 2)
            }
            SettingsGroup("", footer = if (xtream) "Para volver a entrar, escriba otra vez el usuario y la contraseña." else "Para volver a ver, este equipo se habilita otra vez con su código.") {
                SettingRow(
                    if (tv) "Cerrar sesión en esta TV" else "Cerrar sesión en este equipo",
                    titleColor = C.red, onClick = onLogout, chevron = false, picked = picked == 3,
                )
            }
            Spacer(Modifier.height(px(12)))
        }
    }
}
