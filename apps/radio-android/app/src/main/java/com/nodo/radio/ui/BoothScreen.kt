package com.nodo.radio.ui

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R
import com.nodo.radio.core.Booth
import com.nodo.radio.core.Finder
import com.nodo.radio.core.Relay
import com.nodo.radio.tunnel.Net
import com.nodo.radio.tunnel.Tunnel
import com.nodo.radio.tunnel.ipv4
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private sealed class Phase {
    data object Finding : Phase()
    data class Here(val booth: Booth, val attempt: Int, val relay: Relay? = null) : Phase()
    data object Lost : Phase()
    data object Gone : Phase()
}

/** Whether this phone is on a network where a booth can be, and not only on its data plan. */
private fun onLocalNetwork(c: Context): Boolean {
    val m = c.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    val n = m.activeNetwork?.let(m::getNetworkCapabilities) ?: return true
    return !n.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) || n.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
}

/** The way to the booth through the tunnel, when this phone and the booth are in the same one. */
private fun relayTo(tunnel: Tunnel, b: Booth): Relay? {
    val j = tunnel.joined ?: return null
    val ip = ipv4(b.tunnel) ?: return null
    return if (Net.parse(j.address)?.contains(ip) == true) Relay(j.server, j.relayPort) else null
}

/** One booth: finds it, opens its page, and when it is lost keeps looking until it comes back. */
@Composable
fun BoothScreen(booth: Booth, onLeave: () -> Unit, onMoved: (Booth) -> Unit, onPairAgain: () -> Unit) {
    var known by remember { mutableStateOf(booth) }
    var phase by remember { mutableStateOf<Phase>(Phase.Finding) }
    var attempt by remember { mutableIntStateOf(0) }
    val context = LocalContext.current
    val tunnel = remember { Tunnel.of(context) }
    DisposableEffect(Unit) { onDispose { tunnel.release("booth") } }
    LaunchedEffect(attempt) {
        if (known.cloud.isNotEmpty()) { // its page is the one that knows; after a failure, let the network breathe
            if (attempt > 0) { phase = Phase.Lost; delay(4000) }
            phase = Phase.Here(known, attempt)
            return@LaunchedEffect
        }
        while (true) {
            val relay = relayTo(tunnel, known)
            // A booth on this network answers at once; when it does not, the tunnel gets ready while it is looked for.
            val early = relay?.let { launch { delay(800); tunnel.hold("booth") } }
            var at = if (onLocalNetwork(context)) withContext(Dispatchers.IO) { Finder.locate(known) } else Finder.Place.Lost
            early?.cancel()
            if (at == Finder.Place.Lost && relay != null) {
                tunnel.hold("booth")
                if (tunnel.ready(8000)) at = withContext(Dispatchers.IO) { Finder.locate(known, relay) }
            }
            when (at) {
                is Finder.Place.Here -> {
                    if (at.booth != known) { known = at.booth; onMoved(at.booth) }
                    if (at.relay == null) tunnel.release("booth")
                    // Through the tunnel, its page has the booth's address there.
                    phase = Phase.Here(if (at.relay == null) at.booth else known.copy(address = known.tunnel), attempt, at.relay)
                    return@LaunchedEffect
                }
                Finder.Place.Gone -> { phase = Phase.Gone; return@LaunchedEffect }
                Finder.Place.Lost -> { phase = Phase.Lost; delay(3000) }
            }
        }
    }
    when (val p = phase) {
        is Phase.Here -> BoothPage(p.booth, p.relay, p.attempt, onLeave) { phase = Phase.Finding; attempt++ }
        else -> {
            BackHandler { onLeave() }
            Column(Modifier.fillMaxSize().padding(28.dp), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
                Mark(72)
                when (p) {
                    Phase.Gone -> {
                        Said(stringResource(R.string.booth_gone), stringResource(R.string.booth_gone_text))
                        Main(stringResource(R.string.home_scan)) { onPairAgain() }
                    }
                    Phase.Lost -> {
                        Said(stringResource(R.string.booth_lost), stringResource(if (known.cloud.isEmpty()) R.string.booth_lost_text else R.string.booth_lost_cloud))
                        if (known.cloud.isEmpty()) TunnelConsent()
                        CircularProgressIndicator()
                    }
                    else -> {
                        Text(stringResource(R.string.booth_finding, known.name), textAlign = TextAlign.Center)
                        CircularProgressIndicator()
                    }
                }
                Other(stringResource(R.string.back), onLeave)
            }
        }
    }
}

@Composable
fun Said(title: String, text: String) {
    Text(title, fontSize = 21.sp, lineHeight = 26.sp, textAlign = TextAlign.Center)
    Text(text, color = Muted, fontSize = 15.sp, lineHeight = 21.sp, textAlign = TextAlign.Center)
}
