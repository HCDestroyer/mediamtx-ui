package com.nodo.radio.ui

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.BarcodeView
import com.journeyapps.barcodescanner.DefaultDecoderFactory
import com.nodo.radio.R
import com.nodo.radio.core.Invite
import com.nodo.radio.core.parseInvite
import com.nodo.radio.mobile.Station
import com.nodo.radio.mobile.parseStation
import com.nodo.radio.tunnel.Joined
import com.nodo.radio.tunnel.parseJoinCode

@Composable
fun ScanScreen(onBack: () -> Unit, onTyped: () -> Unit, onStation: (Station) -> Unit, onTunnel: (Joined) -> Unit, onFound: (Invite) -> Unit) {
    val context = LocalContext.current
    var allowed by remember { mutableStateOf(context.checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) }
    var wrong by remember { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed = it }
    LaunchedEffect(Unit) { if (!allowed) ask.launch(Manifest.permission.CAMERA) }
    Page(stringResource(R.string.scan_title), onBack) {
        if (allowed) {
            Help(stringResource(R.string.scan_help))
            Box(Modifier.fillMaxWidth().aspectRatio(1f).clip(RoundedCornerShape(24.dp))) {
                Camera { text -> parseInvite(text)?.let(onFound) ?: parseStation(text)?.let(onStation) ?: parseJoinCode(text)?.let(onTunnel) ?: run { wrong = true } }
            }
            if (wrong) Help(stringResource(R.string.scan_wrong), Warning)
        } else {
            Help(stringResource(R.string.scan_denied), Warning)
            Main(stringResource(R.string.scan_allow)) { ask.launch(Manifest.permission.CAMERA) }
        }
        Other(stringResource(R.string.home_typed), onTyped)
    }
}

/** The camera, reading QR codes until the screen goes away. */
@Composable
private fun Camera(onText: (String) -> Unit) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    val view = remember {
        BarcodeView(context).apply {
            decoderFactory = DefaultDecoderFactory(listOf(BarcodeFormat.QR_CODE))
            decodeContinuous { it.text?.let(onText) }
        }
    }
    DisposableEffect(owner) {
        val watch = LifecycleEventObserver { _, e ->
            if (e == Lifecycle.Event.ON_RESUME) view.resume() else if (e == Lifecycle.Event.ON_PAUSE) view.pause()
        }
        owner.lifecycle.addObserver(watch)
        onDispose {
            owner.lifecycle.removeObserver(watch)
            view.stopDecoding()
            view.pause()
        }
    }
    AndroidView({ view }, Modifier.fillMaxWidth())
}
