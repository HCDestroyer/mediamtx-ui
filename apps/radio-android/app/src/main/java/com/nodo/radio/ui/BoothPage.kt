package com.nodo.radio.ui

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.net.Uri
import android.net.http.SslError
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.PermissionRequest
import android.webkit.RenderProcessGoneDetail
import android.webkit.SslErrorHandler
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.webkit.ProxyConfig
import androidx.webkit.ProxyController
import androidx.webkit.WebViewFeature
import com.nodo.radio.R
import com.nodo.radio.core.BackGate
import com.nodo.radio.core.Booth
import com.nodo.radio.core.BoothClient
import com.nodo.radio.core.Relay
import com.nodo.radio.core.fingerOf
import com.nodo.radio.core.sameOrigin

/** What the booth's page asks of the app (window.cabinaApp in src/booth/api.ts). It comes from another thread. */
class PageBridge(private val view: WebView, private val onLost: () -> Unit) {
    @JavascriptInterface
    fun keepAwake(on: Boolean) { view.post { view.keepScreenOn = on } }

    /** The page has not heard from the booth for a while. */
    @JavascriptInterface
    fun lost() { view.post(onLost) }
}

/** The booth's page uses CSS that older engines do not know. */
private const val OLDEST_ENGINE = 111

private fun engine(context: Context): Int =
    Regex("""Chrome/(\d+)""").find(WebSettings.getDefaultUserAgent(context))?.groupValues?.get(1)?.toInt() ?: 0

/** The booth's own page. On the network its certificate is signed by nobody: the only one taken is the one this phone
 * paired with. */
@Composable
fun BoothPage(booth: Booth, relay: Relay?, attempt: Int, onLeave: () -> Unit, onLost: () -> Unit) {
    val context = LocalContext.current
    if (remember { engine(context) } < OLDEST_ENGINE) {
        BackHandler { onLeave() }
        Column(Modifier.fillMaxSize().padding(28.dp), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
            Mark(72)
            Help(stringResource(R.string.booth_old))
            Other(stringResource(R.string.back), onLeave)
        }
        return
    }
    key(booth.url, attempt) { Web(booth, relay, onLeave, onLost) }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun Web(booth: Booth, relay: Relay?, onLeave: () -> Unit, onLost: () -> Unit) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    val lost by rememberUpdatedState(onLost)
    var asking by remember { mutableStateOf<PermissionRequest?>(null) }
    val microphone = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { yes ->
        asking?.let { if (yes) it.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE)) else it.deny() }
        asking = null
    }
    val view = remember {
        WebView(context).apply {
            // Without a size of its own, a page as tall as its screen is laid out endless and nothing is drawn.
            layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
            setBackgroundColor(Black.toArgb())
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            settings.textZoom = 100
            addJavascriptInterface(PageBridge(this) { lost() }, "cabinaApp")
            webViewClient = PageClient(booth) { lost() }
            webChromeClient = object : WebChromeClient() {
                override fun onPermissionRequest(request: PermissionRequest) {
                    if (PermissionRequest.RESOURCE_AUDIO_CAPTURE !in request.resources || !sameOrigin(request.origin.toString(), booth.url)) return request.deny()
                    if (context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
                        return request.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE))
                    }
                    asking?.deny()
                    asking = request
                    microphone.launch(Manifest.permission.RECORD_AUDIO)
                }

                override fun onPermissionRequestCanceled(request: PermissionRequest) { if (asking == request) asking = null }
            }
            val cookies = CookieManager.getInstance()
            through(relay) {
                if (booth.cloud.isEmpty()) {
                    cookies.setCookie(booth.url, "${BoothClient.COOKIE}=${booth.token}; Path=/; Secure; HttpOnly; SameSite=Strict") { loadUrl(booth.url) }
                } else loadUrl(booth.url)
            }
        }
    }
    DisposableEffect(owner) {
        val watch = LifecycleEventObserver { _, e ->
            if (e == Lifecycle.Event.ON_RESUME) view.onResume() else if (e == Lifecycle.Event.ON_PAUSE) view.onPause()
        }
        owner.lifecycle.addObserver(watch)
        onDispose {
            owner.lifecycle.removeObserver(watch)
            view.destroy()
            // This phone's key stays in the app's own storage, not in the browser's.
            if (booth.cloud.isEmpty()) CookieManager.getInstance().setCookie(booth.url, "${BoothClient.COOKIE}=; Path=/; Secure; Max-Age=0")
        }
    }
    val gate = remember { BackGate(SystemClock::elapsedRealtime) }
    BackHandler {
        val question = gate.press()
        if (question == null) onLeave()
        else {
            view.evaluateJavascript("!!(window.cabinaBack && window.cabinaBack())") { if (gate.answered(question, it == "true")) onLeave() }
            view.postDelayed({ if (gate.late(question)) onLeave() }, BackGate.WAIT)
        }
    }
    Column(Modifier.fillMaxSize()) {
        TopBar(booth.name, stringResource(R.string.booth_kind), onLeave)
        AndroidView({ view }, Modifier.weight(1f).fillMaxWidth())
    }
}

/** Sets how the app's pages reach the network, straight or by a relay, and goes on once it is so. */
private fun through(relay: Relay?, then: () -> Unit) {
    if (!WebViewFeature.isFeatureSupported(WebViewFeature.PROXY_OVERRIDE)) return then() // the page says it cannot open
    val main = Handler(Looper.getMainLooper())
    val proxy = ProxyController.getInstance()
    if (relay == null) proxy.clearProxyOverride({ main.post(it) }, then)
    else proxy.setProxyOverride(ProxyConfig.Builder().addProxyRule("http://${relay.host}:${relay.port}").build(), { main.post(it) }, then)
}

private class PageClient(private val booth: Booth, private val onLost: () -> Unit) : WebViewClient() {
    private var over = false

    private fun lose() {
        if (over) return
        over = true
        onLost()
    }

    override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
        if (!sameOrigin(url, booth.url)) view.stopLoading()
    }

    /** Only the booth's page opens here; a link to anywhere else goes to the browser. */
    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
        if (sameOrigin(request.url.toString(), booth.url)) return false
        if (request.isForMainFrame && request.hasGesture() && request.url.scheme == "https") {
            runCatching { view.context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(request.url.toString()))) }
        }
        return true
    }

    @SuppressLint("WebViewClientOnReceivedSslError") // it goes on only with the certificate this phone paired with
    override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
        val seen = certificateOf(error)
        if (booth.finger.isNotEmpty() && seen != null && sameOrigin(error.url, booth.url) && fingerOf(seen) == booth.finger) return handler.proceed()
        handler.cancel()
        lose()
    }

    private fun certificateOf(error: SslError): ByteArray? =
        if (Build.VERSION.SDK_INT >= 29) error.certificate.x509Certificate?.encoded
        else android.net.http.SslCertificate.saveState(error.certificate).getByteArray("x509-certificate")

    override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
        if (request.isForMainFrame) lose()
    }

    override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
        lose()
        return true
    }
}
