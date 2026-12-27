package com.nodo.radio.ui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.SecondaryTabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R
import com.nodo.radio.mobile.Cabin
import com.nodo.radio.mobile.CabinState
import com.nodo.radio.mobile.Link
import com.nodo.radio.mobile.MicState
import com.nodo.radio.mobile.Station
import com.nodo.radio.mobile.db
import kotlinx.coroutines.delay

/** The phone as a booth: its microphone, its music and its carts, straight to a station. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CabinScreen(station: Station, onLeave: () -> Unit, onChange: (Station) -> Unit) {
    val context = LocalContext.current
    val cabin = remember { Cabin.of(context) }
    val s by cabin.state.collectAsState()
    var tab by remember { mutableIntStateOf(0) }
    var cutting by remember { mutableStateOf(false) }
    var starting by remember { mutableStateOf(false) }
    var denied by remember { mutableStateOf(false) }
    val askMic = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok -> denied = !ok; if (ok) cabin.setMic(true) }
    val askNote = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    // On the air somewhere else, coming in here would cut that one: only if the person says so.
    val busy = s.station?.takeIf { s.onAir && it.id != station.id }
    var opened by remember(station.id) { mutableStateOf(busy == null) }
    DisposableEffect(station.id, opened) {
        if (opened) cabin.open(station)
        onDispose { if (opened) cabin.leave() }
    }
    if (!opened) {
        AlertDialog(
            onLeave,
            confirmButton = { TextButton({ opened = true }) { Text(stringResource(R.string.cabin_switch)) } },
            dismissButton = { TextButton(onLeave) { Text(stringResource(R.string.cancel)) } },
            title = { Text(stringResource(R.string.cabin_switch_title, busy?.called ?: station.called)) },
            text = { Text(stringResource(R.string.cabin_switch_text)) },
        )
        return
    }
    var leaving by remember { mutableStateOf(false) }
    val leave = { if (s.onAir) leaving = true else onLeave() }
    BackHandler { leave() }

    fun mic() {
        when {
            s.knobs.mic -> cabin.setMic(false)
            context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED -> { denied = false; cabin.setMic(true) }
            else -> askMic.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    fun air() {
        cabin.goOnAir()
        // Without it the booth works the same; only its notification is missing.
        if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            askNote.launch(Manifest.permission.POST_NOTIFICATIONS)
    }
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
        Column(Modifier.widthIn(max = 640.dp).fillMaxWidth()) {
            TopBar(station.name, if (station.booth.isEmpty()) stringResource(R.string.home_station_kind) else stringResource(R.string.cabin_booth, station.booth), leave)
            Column(Modifier.padding(start = 20.dp, end = 20.dp, bottom = 6.dp), Arrangement.spacedBy(8.dp)) {
                Status(s)
                Meter(s.air, stringResource(R.string.voice_air), Modifier.height(6.dp))
            }
        }
        val names = listOf(R.string.tab_voice, R.string.tab_music, R.string.tab_carts, R.string.tab_settings)
        SecondaryTabRow(tab, Modifier.widthIn(max = 640.dp).fillMaxWidth(), containerColor = Color.Transparent) {
            names.forEachIndexed { i, n ->
                Tab(tab == i, { tab = i }, Modifier.heightIn(min = 48.dp), unselectedContentColor = Muted) {
                    Text(stringResource(n), Modifier.padding(horizontal = 2.dp, vertical = 12.dp), fontSize = 14.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                }
            }
        }
        val scroll = key(tab) { rememberScrollState() } // each tab starts at its top
        Column(Modifier.weight(1f).widthIn(max = 640.dp).fillMaxWidth().verticalScroll(scroll).padding(20.dp), Arrangement.spacedBy(16.dp)) {
            TunnelConsent()
            when (tab) {
                0 -> VoiceTab(s, cabin, denied) {
                    context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
                }
                1 -> MusicTab(s, cabin)
                2 -> CartsTab(s, cabin)
                else -> CabinSettings(s, cabin, station, onChange)
            }
        }
        Row(Modifier.widthIn(max = 640.dp).fillMaxWidth().background(Surface).padding(12.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            MicButton(s, Modifier.weight(1f)) { mic() }
            val on = s.onAir
            Button(
                { if (on) cutting = true else starting = true }, Modifier.weight(1f).heightIn(min = 72.dp), shape = RoundedCornerShape(20.dp),
                colors = if (on) ButtonDefaults.buttonColors(Surface2, Ink) else ButtonDefaults.buttonColors(Lime, Black),
            ) { Text(stringResource(if (on) R.string.cabin_cut else R.string.cabin_go), fontSize = 17.sp, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center) }
        }
    }
    if (leaving && s.onAir) AlertDialog(
        { leaving = false },
        confirmButton = {},
        title = { Text(stringResource(R.string.cabin_leave_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Main(stringResource(R.string.cabin_leave_on)) { leaving = false; onLeave() }
                Other(stringResource(R.string.cabin_leave_cut)) { leaving = false; cabin.cut(); onLeave() }
                Other(stringResource(R.string.cabin_leave_stay)) { leaving = false }
            }
        },
    ) else if (!s.onAir) leaving = false
    if (cutting && s.onAir) AlertDialog(
        { cutting = false },
        confirmButton = { TextButton({ cutting = false; cabin.cut() }) { Text(stringResource(R.string.cabin_cut)) } },
        dismissButton = { TextButton({ cutting = false }) { Text(stringResource(R.string.cabin_cut_keep)) } },
        title = { Text(stringResource(R.string.cabin_cut_title)) },
        text = { Text(stringResource(R.string.cabin_cut_text)) },
    ) else if (!s.onAir) cutting = false
    if (starting && !s.onAir) AlertDialog(
        { starting = false },
        confirmButton = { TextButton({ starting = false; air() }) { Text(stringResource(R.string.cabin_go)) } },
        dismissButton = { TextButton({ starting = false }) { Text(stringResource(R.string.cancel)) } },
        title = { Text(stringResource(R.string.cabin_go_title)) },
        text = { Text(stringResource(R.string.cabin_go_text)) },
    ) else if (s.onAir) starting = false
}

@Composable
private fun MicButton(s: CabinState, modifier: Modifier, onClick: () -> Unit) {
    val open = s.mic == MicState.OPEN
    val said = stringResource(
        when (s.mic) {
            MicState.CLOSED -> R.string.cabin_mic_closed
            MicState.OPENING -> R.string.cabin_mic_opening
            MicState.OPEN -> R.string.cabin_mic_open
            MicState.SILENCED -> R.string.cabin_mic_silenced
            MicState.FAILED -> R.string.cabin_mic_failed
        },
    )
    Button(
        onClick, modifier.heightIn(min = 72.dp).semantics { stateDescription = said }, shape = RoundedCornerShape(20.dp),
        colors = when (s.mic) {
            MicState.OPEN, MicState.OPENING -> ButtonDefaults.buttonColors(Danger, Color.White) // red, as in every studio
            MicState.CLOSED -> ButtonDefaults.buttonColors(Surface2, Ink)
            else -> ButtonDefaults.buttonColors(Warning, Black)
        },
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Text(stringResource(R.string.cabin_mic), fontSize = 17.sp, fontWeight = FontWeight.Bold)
            Text(said, fontSize = 13.sp, fontWeight = if (open) FontWeight.Bold else FontWeight.Normal)
        }
    }
}

@Composable
private fun Status(s: CabinState) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(s.link) { while (s.link is Link.On) { now = System.currentTimeMillis(); delay(1000) } }
    val who = s.server?.onAir.orEmpty()
    val link = s.link
    val (text, color) = when {
        link is Link.Refused -> stringResource(refusal(link.why)) to Warning
        !s.onAir -> (if (who.isEmpty()) stringResource(R.string.cabin_off) else stringResource(R.string.cabin_off_now, who)) to Muted
        link is Link.On && s.server?.mine == false -> stringResource(R.string.cabin_waiting, who) to Warning
        link is Link.On -> stringResource(R.string.cabin_on, clock(now - link.since)) to Lime
        link is Link.Retrying -> stringResource(R.string.cabin_retrying, stringResource(reason(link.why))) to Warning
        else -> stringResource(R.string.cabin_connecting) to Muted
    }
    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        // The clock would be read out every second: the state is said once, when it changes.
        val stable = if (link is Link.On && s.server?.mine != false && s.onAir) stringResource(R.string.air_on) else text
        Text(text, Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite; stateDescription = stable }, color = color, fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold)
        s.server?.listeners?.let { Text(pluralStringResource(R.plurals.cabin_listeners, it, it), color = Muted, fontSize = 14.sp) }
    }
}

fun clock(ms: Long): String {
    val t = maxOf(0, ms) / 1000
    return if (t >= 3600) "%d:%02d:%02d".format(t / 3600, t / 60 % 60, t % 60) else "%d:%02d".format(t / 60, t % 60)
}

/** A level bar, from -50 dB to the top. */
@Composable
fun Meter(peak: Float, name: String, modifier: Modifier = Modifier) {
    val part = ((db(peak) + 50f) / 50f).coerceIn(0f, 1f)
    val color = if (db(peak) > -1.5f) Danger else if (db(peak) > -6f) Warning else Lime
    Box(modifier.fillMaxWidth().clip(RoundedCornerShape(50)).background(Surface2).clearAndSetSemantics { stateDescription = name }) {
        Box(Modifier.fillMaxWidth(part).fillMaxHeight().background(color))
    }
}
