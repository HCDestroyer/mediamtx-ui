package com.nodo.radio.ui

import android.content.Context
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import com.nodo.radio.R
import com.nodo.radio.core.Booth
import com.nodo.radio.core.BoothClient
import com.nodo.radio.core.PairResult
import com.nodo.radio.core.cleanCode
import com.nodo.radio.core.newNonce
import com.nodo.radio.core.parseAddress
import com.nodo.radio.core.parseCloud
import com.nodo.radio.core.validCode
import com.nodo.radio.core.Invite
import java.net.URI
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private fun phoneName(c: Context): String =
    Settings.Global.getString(c.contentResolver, "device_name")?.takeIf { it.isNotBlank() } ?: Build.MODEL

/** Asks before it pairs, whether the code came from the camera, from a link or by hand. */
@Composable
fun PairScreen(invite: Invite?, onBack: () -> Unit, onPaired: (Booth) -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var address by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var name by remember { mutableStateOf(phoneName(context)) }
    var problem by remember { mutableStateOf<Int?>(null) }
    var busy by remember { mutableStateOf(false) }

    val go = go@{
        val (hosts, port, key) = if (invite != null) Triple(invite.addresses, invite.port, invite.code) else {
            val at = parseAddress(address)
            if (at == null) { problem = R.string.pair_bad_address; return@go }
            if (!validCode(cleanCode(code))) { problem = R.string.pair_bad_code; return@go }
            Triple(listOf(at.first), at.second, cleanCode(code))
        }
        busy = true
        problem = null
        scope.launch {
            var result: PairResult = PairResult.NotFound
            withContext(Dispatchers.IO) {
                for (h in hosts) {
                    result = BoothClient(h, port).pair(key, name.trim().ifEmpty { Build.MODEL }, invite?.name.orEmpty())
                    if (result is PairResult.Paired) break // another address may be another computer's on this network
                }
            }
            busy = false
            when (val r = result) {
                is PairResult.Paired -> onPaired(r.booth)
                PairResult.NotFound -> problem = R.string.pair_not_found
                PairResult.WrongCode -> problem = R.string.pair_wrong
                PairResult.Closed -> problem = R.string.pair_wrong
            }
        }
        Unit
    }

    Page(stringResource(R.string.pair_title), onBack) {
        if (invite != null) Help(stringResource(R.string.pair_with, invite.name.ifEmpty { invite.addresses.first() }))
        else {
            Field(stringResource(R.string.pair_address), address, stringResource(R.string.pair_address_hint), KeyboardOptions(keyboardType = KeyboardType.Uri)) { address = it }
            Field(
                stringResource(R.string.pair_code), code, stringResource(R.string.pair_code_hint),
                KeyboardOptions(KeyboardCapitalization.Characters, autoCorrectEnabled = false, keyboardType = KeyboardType.Password),
            ) { code = it }
        }
        Field(stringResource(R.string.pair_name), name) { name = it }
        problem?.let { Help(stringResource(it), Warning) }
        Main(stringResource(if (busy) R.string.pair_working else R.string.pair_go), !busy, go)
    }
}

@Composable
fun CloudScreen(onBack: () -> Unit, onAdd: (Booth) -> Unit) {
    var address by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var bad by remember { mutableStateOf(false) }
    Page(stringResource(R.string.cloud_title), onBack) {
        Help(stringResource(R.string.cloud_help))
        Field(stringResource(R.string.cloud_address), address, stringResource(R.string.cloud_address_hint), KeyboardOptions(keyboardType = KeyboardType.Uri)) { address = it; bad = false }
        Field(stringResource(R.string.cloud_name), name) { name = it }
        if (bad) Help(stringResource(R.string.cloud_bad), Warning)
        Main(stringResource(R.string.cloud_add)) {
            val url = parseCloud(address)
            if (url == null) bad = true else onAdd(Booth(newNonce(), name.trim().ifEmpty { URI(url).host }, cloud = url))
        }
    }
}
