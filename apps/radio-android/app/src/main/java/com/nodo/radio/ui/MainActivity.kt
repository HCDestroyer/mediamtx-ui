package com.nodo.radio.ui

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp
import com.nodo.radio.core.Booth
import com.nodo.radio.core.BoothStore
import com.nodo.radio.core.Invite
import com.nodo.radio.core.parseInvite
import com.nodo.radio.core.with
import com.nodo.radio.mobile.Station
import com.nodo.radio.mobile.StationStore
import com.nodo.radio.mobile.parseStation
import com.nodo.radio.mobile.withStation
import com.nodo.radio.tunnel.Joined
import com.nodo.radio.tunnel.parseJoinCode

sealed class Screen {
    data object Home : Screen()
    data object Scan : Screen()
    data class Pair(val invite: Invite?) : Screen()
    data object Cloud : Screen()
    data class Open(val booth: Booth) : Screen()
    data class AddStation(val found: Station?) : Screen()
    data class Cabin(val id: String) : Screen()
    data class Tunnel(val found: Joined?) : Screen()
    data object Licenses : Screen()
}

class MainActivity : ComponentActivity() {
    private var screen by mutableStateOf<Screen>(Screen.Home)

    override fun onCreate(savedInstanceState: Bundle?) {
        val bars = SystemBarStyle.dark(Black.toArgb())
        enableEdgeToEdge(bars, bars)
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) follow(intent)
        setContent {
            Look {
                CompositionLocalProvider(LocalContentColor provides Ink, LocalTextStyle provides TextStyle(letterSpacing = 0.sp)) {
                    Box(Modifier.fillMaxSize().background(Black).safeDrawingPadding()) { Screens() }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        follow(intent)
    }

    /** A QR read with the phone's camera: it opens the screen that asks, and pairs nothing by itself. */
    private fun follow(intent: Intent?) {
        val link = intent?.dataString ?: return
        parseInvite(link)?.let { screen = Screen.Pair(it) } ?: parseStation(link)?.let { screen = Screen.AddStation(it) }
            ?: parseJoinCode(link)?.let { screen = Screen.Tunnel(it) }
    }

    @Composable
    private fun Screens() {
        val store = remember { BoothStore(this) }
        var booths by remember { mutableStateOf(store.load()) }
        val keep = { l: List<Booth> -> booths = l; store.save(l) }
        val radios = remember { StationStore(this) }
        var stations by remember { mutableStateOf(radios.load()) }
        val keepStations = { l: List<Station> -> stations = l; radios.save(l) }
        val home = { stations = radios.load(); screen = Screen.Home } // the booth notes there how each station sounds
        val add = { b: Booth -> keep(booths.with(b)); screen = Screen.Open(b) }
        BackHandler(screen != Screen.Home && screen !is Screen.Open && screen !is Screen.Cabin) { home() }
        when (val s = screen) {
            Screen.Home -> HomeScreen(
                booths, stations, { b -> keep(booths.filterNot { it.id == b.id }) }, { s -> keepStations(stations.filterNot { it.id == s.id }) },
            ) { screen = it }
            Screen.Scan -> ScanScreen(home, { screen = Screen.Pair(null) }, { screen = Screen.AddStation(it) }, { screen = Screen.Tunnel(it) }) { screen = Screen.Pair(it) }
            is Screen.Pair -> key(s) { PairScreen(s.invite, home, add) }
            is Screen.AddStation -> key(s) {
                AddStationScreen(s.found, home) { n ->
                    val all = radios.load().withStation(n) // the phone's booth may have written there since
                    keepStations(all)
                    screen = Screen.Cabin(all.first { it.isSame(n) }.id)
                }
            }
            is Screen.Cabin -> stations.firstOrNull { it.id == s.id }?.let { st ->
                CabinScreen(st, home) { n -> keepStations(stations.map { if (it.id == n.id) n else it }) }
            } ?: home()
            Screen.Cloud -> CloudScreen(home, add)
            Screen.Licenses -> LicensesScreen(home)
            is Screen.Tunnel -> key(s) { TunnelScreen(s.found, { screen = Screen.Scan }, home) }
            is Screen.Open -> key(s.booth.id) {
                BoothScreen(s.booth, home, onMoved = { moved -> keep(booths.map { if (it.id == moved.id) moved else it }) }, onPairAgain = { screen = Screen.Scan })
            }
        }
    }
}
