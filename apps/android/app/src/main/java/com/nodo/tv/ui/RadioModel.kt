package com.nodo.tv.ui

import android.app.Application
import androidx.lifecycle.viewModelScope
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C as MediaC
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import com.nodo.tv.data.RadioStation
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

/** What the station that plays is doing, in the words the screen shows. */
enum class RadioPhase { Idle, Connecting, On, Failed }

/**
 * Nodo Play's Radio: the node's stations (GET /nodo/v1/radios) and an audio player of its own, apart from the TV's,
 * so the channel can rest while a station plays. The addresses are on the node with the device's ticket: the station's
 * own never reaches the device. A station that stops is tried again by itself, a little later each time, after
 * asking the list again (the ticket of an address lasts a day or two). The song's title, when the station sends one,
 * comes from GET /nodo/v1/radios/now every 15 seconds while a station plays.
 */
@UnstableApi
class RadioModel(private val vm: AppModel, private val app: Application) {
    private val _list = MutableStateFlow<List<RadioStation>>(emptyList())
    /** Every station of the account; [stations] is what this device lists now (kids mode: only the kids' ones). */
    val list: StateFlow<List<RadioStation>> = _list
    private val _playing = MutableStateFlow<RadioStation?>(null)
    val playing: StateFlow<RadioStation?> = _playing
    private val _phase = MutableStateFlow(RadioPhase.Idle)
    val phase: StateFlow<RadioPhase> = _phase
    private val _title = MutableStateFlow("")
    /** What the station plays now, "" when it says nothing. */
    val title: StateFlow<String> = _title

    private var exo: ExoPlayer? = null
    private var retry: Job? = null
    private var titles: Job? = null
    private var fails = 0
    private var loadedAt = 0L

    init {
        // Any way out of the Radio screen (the payment screen, another account, signing out) stops the station.
        vm.viewModelScope.launch { vm.screen.collect { if (it !is Screen.Radio && _playing.value != null) stop() } }
    }

    fun stations(): List<RadioStation> = _list.value.filter { !vm.kids || it.kids }

    /** Asks the node for the stations; [force] asks even if it did a moment ago. Nothing for an Xtream account. */
    fun load(force: Boolean = false) {
        val api = vm.api
        if (vm.isXtream || api == null || api.token.isEmpty()) { _list.value = emptyList(); return }
        val now = System.currentTimeMillis()
        if (!force && now - loadedAt < 10 * 60_000) return
        loadedAt = now
        vm.viewModelScope.launch {
            runCatching { api.radios() }.onSuccess { _list.value = it }.onFailure { loadedAt = 0L }
        }
    }

    private suspend fun reload() {
        val api = vm.api ?: return
        runCatching { api.radios() }.onSuccess { _list.value = it; loadedAt = System.currentTimeMillis() }
    }

    private fun player(): ExoPlayer = exo ?: ExoPlayer.Builder(app).build().also { p ->
        p.setAudioAttributes(AudioAttributes.Builder().setUsage(MediaC.USAGE_MEDIA).setContentType(MediaC.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
        p.addListener(object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                when (state) {
                    Player.STATE_READY -> { _phase.value = RadioPhase.On; fails = 0 }
                    Player.STATE_BUFFERING -> if (_phase.value == RadioPhase.On) _phase.value = RadioPhase.Connecting
                    Player.STATE_ENDED -> trouble()
                }
            }
            override fun onPlayerError(error: PlaybackException) = trouble()
        })
        exo = p
    }

    fun play(st: RadioStation) {
        retry?.cancel()
        fails = 0
        start(st)
    }

    private fun start(st: RadioStation) {
        _playing.value = st
        _phase.value = RadioPhase.Connecting
        vm.store.radioLast = st.key
        val p = player()
        p.setMediaItem(MediaItem.fromUri(st.url))
        p.prepare()
        p.playWhenReady = true
        _title.value = ""
        titles?.cancel()
        titles = vm.viewModelScope.launch {
            delay(4_000) // the first title comes with the first seconds of audio
            while (true) {
                vm.api?.let { api -> runCatching { api.radiosNow() }.onSuccess { _title.value = it[st.key].orEmpty() } }
                delay(15_000)
            }
        }
    }

    /** The station plays first: the last one heard, else the first of the list. */
    fun first(): RadioStation? = stations().let { l -> l.firstOrNull { it.key == vm.store.radioLast } ?: l.firstOrNull() }

    fun step(delta: Int) {
        val l = stations()
        if (l.isEmpty()) return
        val i = l.indexOfFirst { it.key == _playing.value?.key }.coerceAtLeast(0)
        play(l[(i + delta + l.size) % l.size])
    }

    private fun trouble() {
        val st = _playing.value ?: return
        _phase.value = RadioPhase.Failed
        fails++
        retry?.cancel()
        retry = vm.viewModelScope.launch {
            delay(minOf(30, 3 * fails) * 1000L)
            reload()
            val again = _list.value.firstOrNull { it.key == st.key } ?: return@launch
            start(again)
        }
    }

    /** Stops the station (Atrás, another screen, the app to the background); the player stays for the next one. */
    fun stop() {
        retry?.cancel()
        titles?.cancel()
        _title.value = ""
        _playing.value = null
        _phase.value = RadioPhase.Idle
        exo?.stop()
        exo?.clearMediaItems()
    }

    fun release() {
        stop()
        exo?.release()
        exo = null
    }
}
