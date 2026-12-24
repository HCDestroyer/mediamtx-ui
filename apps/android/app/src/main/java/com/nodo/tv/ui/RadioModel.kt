package com.nodo.tv.ui

import android.app.Application
import android.content.ComponentName
import android.net.Uri
import androidx.lifecycle.viewModelScope
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import com.google.common.util.concurrent.ListenableFuture
import com.nodo.tv.data.RadioStation
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

/** What the station that plays is doing, in the words the screen shows. */
enum class RadioPhase { Idle, Connecting, On, Paused, Failed }

/**
 * Nodo Play's Radio: the node's stations (GET /nodo/v1/radios) and an audio player of its own, apart from the TV's,
 * so the channel can rest while a station plays. The addresses are on the node with the device's ticket: the station's
 * own never reaches the device. A station that stops is tried again by itself, a little later each time, after
 * asking the list again (the ticket of an address lasts a day or two). The song's title, when the station sends one,
 * comes from GET /nodo/v1/radios/now every 15 seconds while a station plays. The player is the app's one
 * (RadioPlayer): on a phone the station goes on in the background through RadioService and its notification.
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
    private var controller: ListenableFuture<MediaController>? = null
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

    private val listener = object : Player.Listener {
        override fun onPlaybackStateChanged(state: Int) {
            when (state) {
                Player.STATE_READY -> { _phase.value = if (exo?.playWhenReady == false) RadioPhase.Paused else RadioPhase.On; fails = 0 }
                Player.STATE_BUFFERING -> if (_phase.value == RadioPhase.On) _phase.value = RadioPhase.Connecting
                Player.STATE_ENDED -> trouble()
            }
        }
        // Paused from the notification, the lock screen or the headphones, and played again from there.
        override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
            if (_playing.value == null) return
            if (!playWhenReady) _phase.value = RadioPhase.Paused
            else if (exo?.playbackState == Player.STATE_READY) _phase.value = RadioPhase.On
        }
        override fun onPlayerError(error: PlaybackException) = trouble()
    }

    /** The app's player (the service releases it when it ends): this model listens to the one there is now. */
    private fun player(): ExoPlayer = RadioPlayer.get(app).also { p ->
        if (p !== exo) { p.addListener(listener); exo = p }
    }

    /** Joins the media session, which starts RadioService: the notification, and the station in the background. */
    private fun session() {
        controller?.let { f ->
            // Still joining, or joined: nothing to do. A service that ended (and freed the player) is joined again.
            if (!f.isDone || runCatching { f.get().isConnected }.getOrDefault(false)) return
            MediaController.releaseFuture(f)
        }
        controller = MediaController.Builder(app, SessionToken(app, ComponentName(app, RadioService::class.java))).buildAsync()
    }

    private fun item(st: RadioStation, title: String) = MediaItem.Builder().setUri(st.url).setMediaId(st.key).setMediaMetadata(
        MediaMetadata.Builder().setTitle(title.ifEmpty { st.name }).setArtist(if (title.isEmpty()) st.genre else st.name)
            .setStation(st.name).setArtworkUri(st.logo.takeIf { it.isNotEmpty() }?.let(Uri::parse)).build(),
    ).build()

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
        p.setMediaItem(item(st, ""))
        p.prepare()
        p.playWhenReady = true
        session()
        _title.value = ""
        titles?.cancel()
        titles = vm.viewModelScope.launch {
            delay(4_000) // the first title comes with the first seconds of audio
            while (true) {
                vm.api?.let { api -> runCatching { api.radiosNow() }.onSuccess { now -> retitle(st, now[st.key].orEmpty()) } }
                delay(15_000)
            }
        }
    }

    /** A new song: on screen, and in the notification without cutting the sound (the same stream, new words). */
    private fun retitle(st: RadioStation, title: String) {
        if (title == _title.value || _playing.value?.key != st.key) return
        _title.value = title
        exo?.takeIf { it.mediaItemCount > 0 && it.currentMediaItem?.mediaId == st.key }?.replaceMediaItem(0, item(st, title))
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

    /** The app goes away: the station stops and the session is left, so the service ends and frees the player. */
    fun release() {
        stop()
        exo?.removeListener(listener)
        exo = null
        controller?.let { MediaController.releaseFuture(it) }
        controller = null
    }
}
