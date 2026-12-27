package com.nodo.radio.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.BuildConfig
import com.nodo.radio.R
import com.nodo.radio.core.Booth
import com.nodo.radio.mobile.Cabin
import com.nodo.radio.mobile.Link
import com.nodo.radio.mobile.Station
import com.nodo.radio.tunnel.Tunnel

/** What is being taken out, and what to say about it. */
private class Going(val name: String, val text: Int, val remove: () -> Unit)

@Composable
fun HomeScreen(booths: List<Booth>, stations: List<Station>, onRemove: (Booth) -> Unit, onRemoveStation: (Station) -> Unit, go: (Screen) -> Unit) {
    var going by remember { mutableStateOf<Going?>(null) }
    var typing by remember { mutableStateOf(false) }
    val context = LocalContext.current
    val cabin by remember { Cabin.of(context) }.state.collectAsState()
    Page(stringResource(R.string.app_name)) {
        Main(stringResource(R.string.home_scan)) { go(Screen.Scan) }
        Section(stringResource(R.string.home_stations))
        if (stations.isEmpty()) Help(stringResource(R.string.home_stations_empty))
        for (s in stations) {
            val on = cabin.onAir && cabin.station?.id == s.id
            val live = on && cabin.link is Link.On
            Item(
                s.name,
                listOfNotNull(
                    stringResource(if (live) R.string.home_station_on else R.string.home_station_lost).takeIf { on },
                    if (s.booth.isEmpty()) stringResource(R.string.home_station_kind).takeIf { !on } else stringResource(R.string.cabin_booth, s.booth),
                ).joinToString(" · "),
                if (live) Lime else if (on) Warning else Muted, { go(Screen.Cabin(s.id)) },
                if (on) null else { { going = Going(s.called, R.string.home_remove_station_text) { onRemoveStation(s) } } }, // on the air it stays
            )
        }
        Section(stringResource(R.string.home_booths))
        if (booths.isEmpty()) Help(stringResource(R.string.home_booths_empty))
        for (b in booths) Item(
            b.name, stringResource(if (b.cloud.isEmpty()) R.string.home_lan_kind else R.string.home_cloud_kind), Muted, { go(Screen.Open(b)) },
            { going = Going(b.name, R.string.home_remove_text) { onRemove(b) } },
        )
        val t by remember { Tunnel.of(context) }.state.collectAsState()
        t.joined?.let {
            Section(stringResource(R.string.tunnel_title))
            val (text, color) = said(t)
            Item(it.endpoint.substringBeforeLast(':'), stringResource(text), color, { go(Screen.Tunnel(null)) }, null)
        }
        Other(stringResource(R.string.home_add)) { typing = true }
        TextButton({ go(Screen.Licenses) }) { Text(stringResource(R.string.home_about, BuildConfig.VERSION_NAME), color = Muted) }
    }
    if (typing) AlertDialog(
        { typing = false },
        confirmButton = { TextButton({ typing = false }) { Text(stringResource(R.string.cancel)) } },
        title = { Text(stringResource(R.string.home_add_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Other(stringResource(R.string.home_typed_station)) { go(Screen.AddStation(null)) }
                Other(stringResource(R.string.home_typed)) { go(Screen.Pair(null)) }
                Other(stringResource(R.string.home_cloud)) { go(Screen.Cloud) }
                Other(stringResource(R.string.home_tunnel)) { go(Screen.Tunnel(null)) }
            }
        },
    )
    going?.let { g ->
        AlertDialog(
            { going = null },
            confirmButton = { TextButton({ going = null; g.remove() }) { Text(stringResource(R.string.home_remove)) } },
            dismissButton = { TextButton({ going = null }) { Text(stringResource(R.string.cancel)) } },
            title = { Text(stringResource(R.string.home_remove_title, g.name)) },
            text = { Text(stringResource(g.text)) },
        )
    }
}

@Composable
private fun Section(text: String) =
    Text(text, Modifier.padding(top = 8.dp).semantics { heading() }, fontSize = 18.sp, lineHeight = 23.sp, fontWeight = FontWeight.Bold)

@Composable
private fun Item(name: String, kind: String, color: Color, onOpen: () -> Unit, onRemove: (() -> Unit)?) = Row(
    Modifier.fillMaxWidth().clip(RoundedCornerShape(20.dp)).background(Surface).clickable(role = Role.Button, onClick = onOpen).padding(start = 18.dp, top = 12.dp, bottom = 12.dp, end = 6.dp),
    Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
) {
    Column(Modifier.weight(1f)) {
        Text(name, fontSize = 18.sp, lineHeight = 23.sp, fontWeight = FontWeight.Bold)
        Text(kind, color = color, fontSize = 14.sp)
    }
    if (onRemove != null) TextButton(onRemove) { Text(stringResource(R.string.home_remove), color = Muted) }
}
