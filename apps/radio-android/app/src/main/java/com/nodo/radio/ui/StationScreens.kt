package com.nodo.radio.ui

import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import com.nodo.radio.R
import com.nodo.radio.mobile.Cabin
import com.nodo.radio.mobile.Checked
import com.nodo.radio.mobile.RadioApi
import com.nodo.radio.mobile.Station
import com.nodo.radio.mobile.Why
import com.nodo.radio.mobile.typedStation
import com.nodo.radio.tunnel.Tunnel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Adds an input of a station: the one a QR brought, asking first, or the one someone types. */
@Composable
fun AddStationScreen(found: Station?, onBack: () -> Unit, onAdd: (Station) -> Unit) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val tunnel = remember { Tunnel.of(context) }
    DisposableEffect(Unit) { onDispose { tunnel.release("add") } }
    var address by remember { mutableStateOf("") }
    var mount by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var said by remember { mutableStateOf<Int?>(null) }
    var anyway by remember { mutableStateOf<Station?>(null) }

    fun add() {
        val s = found ?: typedStation(address, mount, password, name)
        said = null
        anyway = null
        if (s == null) { said = R.string.station_bad; return }
        busy = true
        scope.launch {
            if (tunnel.reaches(s.host)) {
                tunnel.hold("add")
                tunnel.ready(10_000)
            }
            when (val c = withContext(Dispatchers.IO) { RadioApi(s, Cabin.AGENT).check() }) {
                is Checked.Ok -> onAdd(s.copy(booth = c.view.input.ifEmpty { s.booth }, name = if (found == null && name.isBlank()) c.view.station.ifEmpty { s.name } else s.name, shape = c.view.shape.takeIf { c.view.mine != true }))
                Checked.Other -> onAdd(s) // an Icecast: its password is known when it goes on the air
                is Checked.No -> {
                    said = if (c.why == Why.NETWORK) R.string.station_unreachable else refusal(c.why)
                    if (c.why == Why.NETWORK) anyway = s
                }
            }
            busy = false
        }
    }
    Page(stringResource(R.string.station_title), onBack) {
        if (found != null) Help(stringResource(R.string.station_ask, found.called, found.authority))
        else {
            Help(stringResource(R.string.station_help))
            Field(stringResource(R.string.station_address), address, stringResource(R.string.station_address_hint), KeyboardOptions(keyboardType = KeyboardType.Uri)) { address = it }
            Field(stringResource(R.string.station_mount), mount, stringResource(R.string.station_mount_hint), KeyboardOptions(keyboardType = KeyboardType.Uri)) { mount = it }
            Field(stringResource(R.string.station_password), password, keyboard = KeyboardOptions(keyboardType = KeyboardType.Password)) { password = it }
            Field(stringResource(R.string.station_name), name) { name = it }
        }
        said?.let { Help(stringResource(it), Warning) }
        TunnelConsent()
        Main(stringResource(if (busy) R.string.station_checking else R.string.station_add), !busy) { add() }
        anyway?.let { s -> Other(stringResource(R.string.station_add_anyway)) { onAdd(s) } }
    }
}

fun refusal(why: Why): Int = when (why) {
    Why.PASSWORD -> R.string.refused_password
    Why.NO_STATION -> R.string.refused_station
    Why.WAIT -> R.string.refused_wait
    Why.ENCODER -> R.string.refused_encoder
    else -> R.string.refused_icecast
}

fun reason(why: Why): Int = when (why) {
    Why.SLOW -> R.string.why_slow
    Why.BUSY -> R.string.why_busy
    Why.WAIT -> R.string.why_wait
    else -> R.string.why_network
}
