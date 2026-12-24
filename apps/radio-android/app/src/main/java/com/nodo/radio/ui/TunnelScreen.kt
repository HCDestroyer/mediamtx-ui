package com.nodo.radio.ui

import android.net.VpnService
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.nodo.radio.R
import com.nodo.radio.tunnel.Joined
import com.nodo.radio.tunnel.Trouble
import com.nodo.radio.tunnel.Tunnel
import com.nodo.radio.tunnel.TunnelState
import com.nodo.radio.tunnel.parseJoinCode

/** The phone's tunnel: joins the server that gave the code, says how it is, and leaves it. */
@Composable
fun TunnelScreen(found: Joined?, onScan: () -> Unit, onBack: () -> Unit) {
    val context = LocalContext.current
    val tunnel = remember { Tunnel.of(context) }
    val t by tunnel.state.collectAsState()
    var code by remember { mutableStateOf("") }
    var bad by remember { mutableStateOf(false) }
    var brought by remember { mutableStateOf(found) } // read by the camera: it asks before joining
    var leaving by remember { mutableStateOf(false) }
    val joined = t.joined
    // While this screen is open the tunnel is up, to see that it works.
    LaunchedEffect(joined == null) { if (joined != null) tunnel.hold("screen") }
    DisposableEffect(Unit) { onDispose { tunnel.release("screen") } }
    Page(stringResource(R.string.tunnel_title), onBack) {
        val b = brought
        if (b != null) {
            Help(stringResource(R.string.tunnel_ask, b.endpoint.substringBeforeLast(':')))
            if (joined != null) Help(stringResource(R.string.tunnel_replaces), Warning)
            Main(stringResource(R.string.tunnel_join)) { tunnel.join(b); brought = null; tunnel.hold("screen") }
            return@Page
        }
        if (joined == null) {
            Help(stringResource(R.string.tunnel_help))
            Main(stringResource(R.string.home_scan), onClick = onScan)
            Field(stringResource(R.string.tunnel_code), code, "nodo-wg1:…") { code = it; bad = false }
            if (bad) Help(stringResource(R.string.tunnel_bad), Warning)
            Other(stringResource(R.string.tunnel_join)) {
                val j = parseJoinCode(code)
                if (j == null) bad = true else { tunnel.join(j); code = "" }
            }
            return@Page
        }
        val (text, color) = said(t)
        Help(stringResource(text), color)
        TunnelConsent()
        Help(stringResource(R.string.tunnel_server, joined.server))
        Help(stringResource(R.string.tunnel_self, joined.self))
        Help(stringResource(R.string.tunnel_when))
        Other(stringResource(R.string.tunnel_leave)) { leaving = true }
    }
    if (leaving) AlertDialog(
        { leaving = false },
        confirmButton = { TextButton({ leaving = false; tunnel.release("screen"); tunnel.leave() }) { Text(stringResource(R.string.tunnel_leave)) } },
        dismissButton = { TextButton({ leaving = false }) { Text(stringResource(R.string.cancel)) } },
        title = { Text(stringResource(R.string.tunnel_leave_title)) },
        text = { Text(stringResource(R.string.tunnel_leave_text)) },
    )
}

fun said(t: TunnelState): Pair<Int, Color> = when {
    t.consent -> R.string.tunnel_consent to Warning
    t.connected -> R.string.tunnel_connected to Lime
    t.trouble == Trouble.REFUSED -> R.string.tunnel_refused to Warning
    t.trouble == Trouble.NO_NAME -> R.string.tunnel_no_name to Warning
    t.trouble == Trouble.FAILED -> R.string.tunnel_failed to Warning
    // To a code already used the server does not even answer.
    t.trouble == Trouble.NO_ANSWER && t.joined?.registered == false -> R.string.tunnel_no_answer_new to Warning
    t.trouble == Trouble.NO_ANSWER -> R.string.tunnel_no_answer to Warning
    t.wanted -> R.string.tunnel_connecting to Muted
    else -> R.string.tunnel_resting to Muted
}

/** Android asks once whether this app may have a tunnel; the button opens its question. Nothing when it need not. */
@Composable
fun TunnelConsent() {
    val context = LocalContext.current
    val tunnel = remember { Tunnel.of(context) }
    val t by tunnel.state.collectAsState()
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { tunnel.retry() }
    if (!t.wanted || !t.consent) return
    Main(stringResource(R.string.tunnel_allow)) { VpnService.prepare(context)?.let { runCatching { ask.launch(it) } } ?: tunnel.retry() }
}
