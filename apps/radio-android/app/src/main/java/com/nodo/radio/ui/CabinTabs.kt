package com.nodo.radio.ui

import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R
import com.nodo.radio.mobile.Cabin
import com.nodo.radio.mobile.CabinState
import com.nodo.radio.mobile.MicState
import com.nodo.radio.mobile.Quality
import com.nodo.radio.mobile.Recorder
import com.nodo.radio.mobile.Sound
import com.nodo.radio.mobile.SoundStore
import com.nodo.radio.mobile.Station
import com.nodo.radio.tunnel.Tunnel
import com.nodo.radio.mobile.db
import com.nodo.radio.mobile.shapeFor
import com.nodo.radio.mobile.takeSound
import com.nodo.radio.mobile.typedStation
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val AUDIO = arrayOf("audio/*", "application/ogg")

@Composable
fun VoiceTab(s: CabinState, cabin: Cabin, denied: Boolean, onPermissions: () -> Unit) {
    if (denied && s.mic == MicState.CLOSED) {
        Help(stringResource(R.string.voice_denied), Warning)
        Other(stringResource(R.string.voice_allow), onPermissions)
    }
    if (s.mic == MicState.SILENCED) Help(stringResource(R.string.voice_silenced), Warning)
    if (s.mic == MicState.FAILED) Help(stringResource(R.string.voice_failed), Warning)
    if (s.slow && s.onAir) Help(stringResource(R.string.voice_slow), Warning)
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.voice_level), fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
        Meter(s.voice, stringResource(R.string.voice_level), Modifier.height(18.dp))
        // The same lines whatever is said, so that nothing below moves while speaking.
        Help(if (db(s.voice) > -1.5f) stringResource(R.string.voice_loud) else "", Warning)
    }
    if (s.onAir && s.mic == MicState.CLOSED && !s.deck.playing && s.deck.firing.isEmpty()) Help(stringResource(R.string.voice_silent), Warning)
    Toggle(stringResource(R.string.voice_listen), stringResource(R.string.voice_listen_help), s.listen) { cabin.setListen(it) }
    if (!s.headphones && s.mic != MicState.CLOSED && (s.listen || s.deck.playing)) Help(stringResource(R.string.voice_no_headphones), Warning)
    var song by remember(s.title) { mutableStateOf(s.title) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Field(stringResource(R.string.voice_song), song, stringResource(R.string.voice_song_hint)) { song = it }
        Help(stringResource(R.string.voice_song_help))
        if (song.trim() != s.title) Other(stringResource(R.string.voice_song_send)) { cabin.setTitle(song) }
    }
}

@Composable
fun MusicTab(s: CabinState, cabin: Cabin) {
    val d = s.deck
    val pick = pickSounds { cabin.deck.add(it) }
    if (d.music.isEmpty()) Help(stringResource(R.string.music_empty))
    else {
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(20.dp)).background(Surface).padding(16.dp), Arrangement.spacedBy(10.dp)) {
            Text(d.music.getOrNull(d.at)?.name.orEmpty(), fontSize = 17.sp, lineHeight = 22.sp, fontWeight = FontWeight.Bold)
            LinearProgressIndicator({ if (d.lengthMs > 0) (d.ms.toFloat() / d.lengthMs).coerceIn(0f, 1f) else 0f }, Modifier.fillMaxWidth(), trackColor = Surface2, drawStopIndicator = {})
            Row(Modifier.fillMaxWidth(), Arrangement.SpaceBetween) {
                Text(clock(d.ms), color = Muted, fontSize = 13.sp)
                Text(clock(d.lengthMs), color = Muted, fontSize = 13.sp)
            }
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
                Button({ cabin.deck.toggle() }, Modifier.weight(1f).heightIn(min = 52.dp), shape = RoundedCornerShape(16.dp)) {
                    Text(stringResource(if (d.playing) R.string.music_pause else R.string.music_play), fontSize = 16.sp, fontWeight = FontWeight.Bold)
                }
                Box(Modifier.weight(1f)) { Other(stringResource(R.string.music_next)) { cabin.deck.skip() } }
            }
            val volume = stringResource(R.string.music_volume)
            Text(volume, color = Muted, fontSize = 14.sp)
            Slider(s.knobs.music, { v -> cabin.change { it.copy(music = v) } }, Modifier.semantics { contentDescription = volume })
        }
        Toggle(stringResource(R.string.music_duck), "", s.knobs.duck) { v -> cabin.change { it.copy(duck = v) } }
        Toggle(stringResource(R.string.music_repeat), "", d.repeat) { cabin.deck.repeat = it }
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            d.music.forEachIndexed { i, m ->
                val here = i == d.at && (d.playing || d.ms > 0)
                Row(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(if (here) Surface2 else Surface).clickable(role = Role.Button) { cabin.deck.play(i) }.padding(start = 14.dp),
                    Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f).padding(vertical = 8.dp)) {
                        Text(m.name, color = if (here) Lime else Ink, fontSize = 15.sp, lineHeight = 20.sp)
                        if (m.uri in d.broken) Text(stringResource(R.string.music_broken), color = Warning, fontSize = 13.sp)
                        else if (m.ms > 0) Text(clock(m.ms), color = Muted, fontSize = 13.sp)
                    }
                    TextButton({ cabin.deck.remove(i) }) { Text(stringResource(R.string.music_remove), color = Muted) }
                }
            }
        }
    }
    val add = stringResource(R.string.music_add)
    if (d.music.isEmpty()) Main(add) { pick() } else Other(add) { pick() }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun CartsTab(s: CabinState, cabin: Cabin) {
    var changing by remember { mutableIntStateOf(-1) }
    var to by remember { mutableIntStateOf(0) }
    val pick = pickSound { cabin.deck.cart(to, it) }
    Help(stringResource(R.string.carts_help))
    val change = stringResource(R.string.carts_choose)
    for (row in 0 until SoundStore.CARTS / 2) Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp)) {
        for (i in row * 2..row * 2 + 1) {
            val c = s.deck.carts[i]
            val on = i in s.deck.firing
            Box(
                Modifier.weight(1f).heightIn(min = 84.dp).clip(RoundedCornerShape(20.dp)).background(if (on) Lime else if (c == null) Surface else Surface2)
                    .combinedClickable(role = Role.Button, onLongClickLabel = change, onLongClick = { changing = i }) {
                        if (c == null) { to = i; pick() } else cabin.deck.fire(i)
                    }.padding(12.dp),
                Alignment.Center,
            ) {
                val broken = c != null && c.uri in s.deck.broken
                Text(
                    if (broken) stringResource(R.string.music_broken) else c?.name ?: stringResource(R.string.carts_empty),
                    color = if (on) Black else if (broken) Warning else if (c == null) Muted else Ink, fontSize = 15.sp, lineHeight = 19.sp,
                    fontWeight = if (c == null) FontWeight.Normal else FontWeight.Bold, textAlign = TextAlign.Center, maxLines = 3,
                )
            }
        }
    }
    if (changing >= 0) {
        val i = changing
        AlertDialog(
            { changing = -1 },
            confirmButton = { TextButton({ changing = -1; to = i; pick() }) { Text(change) } },
            dismissButton = { if (s.deck.carts[i] != null) TextButton({ changing = -1; cabin.deck.cart(i, null) }) { Text(stringResource(R.string.carts_clear)) } },
            title = { Text(stringResource(R.string.carts_change, i + 1)) },
            text = { Text(s.deck.carts[i]?.name ?: stringResource(R.string.carts_empty)) },
        )
    }
}

@Composable
fun CabinSettings(s: CabinState, cabin: Cabin, station: Station, onChange: (Station) -> Unit) {
    val known = s.station?.takeIf { it.id == station.id }?.shape ?: station.shape
    val set = { next: Station -> val n = next.copy(shape = known); onChange(n); cabin.changed(n) }
    Text(stringResource(R.string.set_quality), fontSize = 17.sp, fontWeight = FontWeight.Bold)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        for ((q, name, help) in listOf(
            Triple(Quality.SAME, R.string.set_same, R.string.set_same_help),
            Triple(Quality.HIGH, R.string.set_high, R.string.set_high_help),
            Triple(Quality.LIGHT, R.string.set_light, R.string.set_light_help),
        )) {
            val shape = shapeFor(q, known)
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).selectable(station.quality == q, role = Role.RadioButton) { set(station.copy(quality = q)) }.padding(vertical = 8.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                RadioButton(station.quality == q, null)
                Column(Modifier.weight(1f)) {
                    Text(stringResource(name), fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
                    Text(stringResource(help), color = Muted, fontSize = 14.sp, lineHeight = 19.sp)
                    Text(stringResource(R.string.set_format, shape.codec.uppercase(), shape.kbps, shape.kbps * 45 / 100), color = Muted, fontSize = 13.sp)
                }
            }
        }
        if (s.onAir) Help(stringResource(R.string.set_later))
    }
    Toggle(stringResource(R.string.set_level), stringResource(R.string.set_level_help), s.knobs.level) { v -> cabin.change { it.copy(level = v) } }
    Toggle(stringResource(R.string.set_clean), stringResource(R.string.set_clean_help), s.clean) { cabin.setClean(it) }
    if (Recorder.possible) {
        Toggle(stringResource(R.string.set_save), stringResource(R.string.set_save_help), s.saving) { cabin.save(it) }
        if (s.saved.isNotEmpty()) Help(stringResource(R.string.set_saved, s.saved), Lime)
    }
    val context = LocalContext.current
    val tunnel by remember { Tunnel.of(context) }.state.collectAsState()
    if (tunnel.joined != null && !s.onAir)
        Toggle(stringResource(R.string.set_tunnel), stringResource(R.string.set_tunnel_help), station.tunnel) { set(station.copy(tunnel = it)) }
    if (!s.onAir) StationData(station) { set(it) }
    if (!station.tls && !(tunnel.joined != null && station.tunnel)) Help(stringResource(R.string.set_plain))
}

/** The server's data, to change them: a new password, another port. */
@Composable
private fun StationData(station: Station, onKeep: (Station) -> Unit) {
    var address by remember(station) { mutableStateOf((if (station.tls) "https://" else "") + station.authority) }
    var mount by remember(station) { mutableStateOf(station.mount) }
    var password by remember(station) { mutableStateOf("") }
    var name by remember(station) { mutableStateOf(station.name) }
    var bad by remember(station) { mutableStateOf(false) }
    Text(stringResource(R.string.set_station), fontSize = 17.sp, fontWeight = FontWeight.Bold)
    Field(stringResource(R.string.station_name), name) { name = it }
    Field(stringResource(R.string.station_address), address) { address = it }
    Field(stringResource(R.string.station_mount), mount) { mount = it }
    Field(stringResource(R.string.station_password), password, "••••••••") { password = it }
    val next = typedStation(address, mount, password.ifBlank { station.password }, name)?.copy(id = station.id, quality = station.quality, tunnel = station.tunnel)
        ?.let { if (it.mount == station.mount && it.password == station.password) it.copy(input = station.input, booth = station.booth) else it } // else, another booth
    if (bad) Help(stringResource(R.string.station_bad), Warning)
    if (next == null || next != station.copy(shape = null)) Main(stringResource(R.string.set_keep)) { if (next == null) bad = true else onKeep(next) }
}

/** A switch with its text, all of it to touch. */
@Composable
fun Toggle(text: String, help: String, on: Boolean, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth().toggleable(on, role = Role.Switch, onValueChange = onChange), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(text, fontSize = 16.sp, lineHeight = 21.sp, fontWeight = FontWeight.SemiBold)
            if (help.isNotEmpty()) Text(help, color = Muted, fontSize = 14.sp, lineHeight = 19.sp)
        }
        Switch(on, null, colors = SwitchDefaults.colors(uncheckedThumbColor = Muted, uncheckedTrackColor = Surface2))
    }
}

/** Opens Android's file chooser and gives the sounds chosen; what is not a sound is left out, saying so. */
@Composable
private fun pickSounds(onPicked: (List<Sound>) -> Unit): () -> Unit {
    val take = takeAll(onPicked)
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { take(it) }
    return { runCatching { launcher.launch(AUDIO) } }
}

@Composable
private fun pickSound(onPicked: (Sound) -> Unit): () -> Unit {
    val take = takeAll { l -> l.firstOrNull()?.let(onPicked) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { u -> u?.let { take(listOf(it)) } }
    return { runCatching { launcher.launch(AUDIO) } }
}

@Composable
private fun takeAll(onPicked: (List<Sound>) -> Unit): (List<Uri>) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val some = stringResource(R.string.music_not_sound)
    return { uris ->
        if (uris.isNotEmpty()) scope.launch {
            val l = withContext(Dispatchers.IO) { uris.map { takeSound(context, it) } }
            onPicked(l.filterNotNull())
            if (null in l) Toast.makeText(context, some, Toast.LENGTH_LONG).show()
        }
    }
}
