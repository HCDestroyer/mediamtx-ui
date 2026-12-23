package com.nodo.tv.player

import android.content.Context
import android.net.wifi.WifiManager
import android.os.SystemClock
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.hls.HlsMediaSource
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.extractor.DefaultExtractorsFactory
import androidx.media3.extractor.ts.DefaultTsPayloadReaderFactory
import com.nodo.tv.BuildConfig
import com.nodo.tv.data.Api
import com.nodo.tv.data.ApiProblem
import com.nodo.tv.data.Channel
import com.nodo.tv.data.Delivery
import com.nodo.tv.data.DeviceConfig
import com.nodo.tv.data.DeviceInfo
import com.nodo.tv.data.Json
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

sealed interface PlayState {
    data object Idle : PlayState
    data class Tuning(val channel: Channel, val delivery: String) : PlayState
    data class Playing(val channel: Channel, val delivery: String) : PlayState
    /** No picture: the app keeps trying every [retryIn] seconds. [mensaje] comes from Nodo when it said why. */
    /** [detail]: what each delivery tried showed (state, codec, cushion, error), for whoever reports the problem. */
    data class Waiting(val channel: Channel, val retryIn: Int, val mensaje: String, val code: String, val detail: String = "") : PlayState
}

/** Counters for the network report of the panel (POST /equipo/red). */
class PlayStats {
    var opens = 0
    var openMsTotal = 0L
    var stalls = 0
    var recoveries = 0
    var watchedMs = 0L
}

/**
 * Plays a channel the way the operator decided (multicast, HTTP-TS or HLS), and moves to the next delivery by itself
 * when the first gives no picture in time: 1.5 s for multicast, longer for HTTP. Never asks the viewer which.
 */
@UnstableApi
class NodoPlayer(
    private val context: Context,
    private val scope: CoroutineScope,
    private val api: Api,
    config: DeviceConfig,
    /** The play URLs stopped being valid (401): reload the lineup and call [play] again. */
    private val onStale: () -> Unit,
    /** Nodo says this account cannot watch (403 cuenta_sin_acceso). */
    private val onNoAccess: () -> Unit,
    /** "auto" (the device's decoder, software per channel when it shows nothing), "device" or "software". */
    videoMode: String = "auto",
    /** Channels that needed the software decoder before, in "auto". */
    softwareChannels: Set<String> = emptySet(),
    /** A channel needed the software decoder: remember it for the next time. */
    private val onSoftwareChannel: (String) -> Unit = {},
) {
    var videoMode: String = videoMode
        private set
    private val swChannels = softwareChannels.toMutableSet()

    /**
     * Video through the software decoder first, for the channel playing. Many devices' own decoders take interlaced
     * H.264 (1080i, common in satellite-fed IPTV) and never show a picture; Android's software decoder does, but it is
     * slower and on some devices worse with other streams: so only the channels that need it. Read when a codec starts.
     */
    val softwareVideo: Boolean
        get() = when (videoMode) {
            "software" -> true
            "device" -> false
            else -> channel?.key in swChannels
        }

    /** The video decoder in use (its Android name), for Options. */
    private val _decoder = MutableStateFlow("")
    val decoder: StateFlow<String> = _decoder

    /** Another video mode: the channel starts again with it. */
    fun changeVideoMode(mode: String) {
        videoMode = mode
        channel?.let { play(it) }
    }

    private val codecs = MediaCodecSelector { mime, secure, tunneling ->
        val all = MediaCodecSelector.DEFAULT.getDecoderInfos(mime, secure, tunneling)
        if (softwareVideo && mime.startsWith("video/")) all.sortedBy { !it.softwareOnly } else all
    }

    private val _state = MutableStateFlow<PlayState>(PlayState.Idle)
    val state: StateFlow<PlayState> = _state
    val stats = PlayStats()

    var config: DeviceConfig = config
        private set

    private val http = DefaultHttpDataSource.Factory()
        .setConnectTimeoutMs(6000)
        .setReadTimeoutMs(10000)
        .setAllowCrossProtocolRedirects(true)
        .setUserAgent("NodoTV-Android/" + BuildConfig.VERSION_NAME)
    private val extractors = FieldPairExtractorsFactory(DefaultExtractorsFactory().setTsExtractorFlags(
        DefaultTsPayloadReaderFactory.FLAG_ALLOW_NON_IDR_KEYFRAMES or DefaultTsPayloadReaderFactory.FLAG_DETECT_ACCESS_UNITS,
    ))
    private val multicast = DataSource.Factory { MulticastDataSource() }

    // Built on first use, not while the class is still being built: [build] adds [listener], declared further down,
    // which is still null during construction (ExoPlayer rejects a null listener with a NullPointerException).
    private var built: ExoPlayer? = null
    val exo: ExoPlayer
        get() = built ?: build(config.wireless).also { built = it }

    private var channel: Channel? = null
    private var order: List<Delivery> = emptyList()
    private var index = 0
    private var openedAt = 0L
    private var playingSince = 0L
    private var watchdog: Job? = null
    private var stallJob: Job? = null
    private var lease: Job? = null
    private var leaseFor = -1
    private var failures = 0
    private var wasReady = false
    /** What each delivery tried for this channel showed, until one plays or all failed. */
    private val tries = mutableListOf<String>()
    private val wifiLock: WifiManager.MulticastLock? = runCatching {
        (context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager).createMulticastLock("nodo").apply {
            setReferenceCounted(false)
        }
    }.getOrNull()

    private fun build(wireless: Boolean): ExoPlayer {
        // Wireless keeps a bigger cushion: the radio has short gaps a fibre does not.
        val load = if (wireless) {
            DefaultLoadControl.Builder().setBufferDurationsMs(6000, 30000, 1500, 3000).build()
        } else {
            DefaultLoadControl.Builder().setBufferDurationsMs(2500, 15000, 700, 1500).build()
        }
        // Decoder fallback: a decoder that fails to start gives way to the next one instead of failing the channel.
        // Extension renderers ON: the device's decoders go first and FFmpeg (ffmpeg/) takes the audio they cannot
        // play, such as AC3 or MP2 on a phone or box without them, so the channel does not stay silent.
        val renderers = DefaultRenderersFactory(context)
            .setEnableDecoderFallback(true)
            .setMediaCodecSelector(codecs)
            .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
        return ExoPlayer.Builder(context, renderers).setLoadControl(load).build().also { p ->
            p.playWhenReady = true
            p.addListener(listener)
            p.addAnalyticsListener(object : androidx.media3.exoplayer.analytics.AnalyticsListener {
                override fun onVideoDecoderInitialized(
                    eventTime: androidx.media3.exoplayer.analytics.AnalyticsListener.EventTime,
                    decoderName: String,
                    initializedTimestampMs: Long,
                    initializationDurationMs: Long,
                ) { _decoder.value = decoderName }

                // Says in the log which decoder plays the audio: the device's, or FFmpeg's when it has none.
                override fun onAudioDecoderInitialized(
                    eventTime: androidx.media3.exoplayer.analytics.AnalyticsListener.EventTime,
                    decoderName: String,
                    initializedTimestampMs: Long,
                    initializationDurationMs: Long,
                ) { android.util.Log.i("NodoTV", "audio decoder: $decoderName") }
            })
        }
    }

    /** A new configuration from the operator: rebuilds the player only when the cushion must change. */
    fun reconfigure(c: DeviceConfig): Boolean {
        val rebuild = c.wireless != config.wireless
        config = c
        if (rebuild) {
            built?.let { it.removeListener(listener); it.release() }
            built = build(c.wireless)
        }
        return rebuild
    }

    fun play(ch: Channel) {
        channel = ch
        failures = 0
        tries.clear()
        order = deliveries(ch, config)
        index = 0
        start()
    }

    /** Plays the same channel again from its first delivery (after the lineup was reloaded, or to recover). */
    fun replay(ch: Channel? = channel) {
        if (ch != null) play(ch)
    }

    fun stop() {
        countWatched()
        watchdog?.cancel()
        stallJob?.cancel()
        releaseLease()
        exo.stop()
        exo.clearMediaItems()
        channel = null
        _state.value = PlayState.Idle
    }

    fun release() {
        stop()
        exo.removeListener(listener)
        exo.release()
    }

    private fun start() {
        val ch = channel ?: return
        watchdog?.cancel()
        stallJob?.cancel()
        countWatched()
        if (order.isEmpty()) {
            _state.value = PlayState.Waiting(ch, 0, "Este canal no tiene una forma de verse en este equipo.", "sin_entrega")
            return
        }
        val d = order[index]
        _state.value = PlayState.Tuning(ch, d.type)
        wasReady = false
        openedAt = SystemClock.elapsedRealtime()
        stats.opens++
        if (d.type == "multicast") {
            startMulticast(ch, d)
        } else {
            releaseLease()
            open(d)
        }
        // No picture in time: next delivery.
        val wait = when (d.type) { "multicast" -> 1500L; "http-ts" -> 8000L; else -> 12000L }
        watchdog = scope.launch {
            delay(wait)
            if (_state.value !is PlayState.Tuning) return@launch
            // The video is arriving, only its first picture is late (channels without IDR frames): wait once more
            // instead of starting over with another delivery, which would wait for that picture again.
            if (exo.videoFormat != null && exo.totalBufferedDuration >= 1000) {
                delay(wait)
                if (_state.value !is PlayState.Tuning) return@launch
            }
            val seen = seen()
            if (trySoftware(null)) {
                tries += "${d.type}: sin imagen en ${wait / 1000} s, $seen → decodificador por software"
                start()
            } else {
                next("timeout", "sin imagen en ${wait / 1000} s, $seen")
            }
        }
    }

    private fun startMulticast(ch: Channel, d: Delivery) {
        val permit = config.multicastPermit
        lease?.cancel()
        lease = scope.launch {
            try {
                // Asking again on every tune is fine: changing channel never takes another screen.
                var renew = api.multicastLease(permit, ch.id)
                leaseFor = ch.id
                runCatching { wifiLock?.acquire() }
                open(d)
                while (isActive) {
                    delay(renew * 1000L)
                    renew = api.multicastLease(permit, ch.id)
                }
            } catch (p: ApiProblem) {
                leaseFor = -1
                if (p.code == "pantallas_ocupadas") hold(ch, p.mensaje, p.code) else next("permit ${p.status}")
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) throw e
                leaseFor = -1
                next("permit")
            }
        }
    }

    private fun releaseLease() {
        lease?.cancel()
        lease = null
        if (leaseFor >= 0) {
            leaseFor = -1
            val permit = config.multicastPermit
            scope.launch { api.multicastRelease(permit) }
        }
        runCatching { wifiLock?.release() }
    }

    private fun open(d: Delivery) {
        exo.setMediaSource(source(d))
        exo.prepare()
        exo.play()
    }

    private fun source(d: Delivery): MediaSource = when (d.type) {
        "hls" -> HlsMediaSource.Factory(http).setAllowChunklessPreparation(true)
            .createMediaSource(MediaItem.Builder().setUri(d.url).setMimeType(MimeTypes.APPLICATION_M3U8).build())
        "multicast" -> ProgressiveMediaSource.Factory(multicast, extractors)
            .createMediaSource(MediaItem.fromUri(d.url.replace("://@", "://")))
        else -> ProgressiveMediaSource.Factory(http, extractors).createMediaSource(MediaItem.fromUri(d.url))
    }

    /**
     * Switches video to the software decoder when the stream is fine but this device's decoder is not: it found the
     * video and holds data yet shows no picture, or the decoder failed. Once only; true when it switched.
     */
    private fun trySoftware(errorCode: Int?): Boolean {
        val key = channel?.key ?: return false
        if (videoMode != "auto" || softwareVideo || !needsSoftwareDecoder(errorCode, exo.videoFormat != null, exo.totalBufferedDuration)) return false
        swChannels += key
        onSoftwareChannel(key)
        android.util.Log.w("NodoTV", "channel $key moves to the software decoder (error $errorCode)")
        return true
    }

    /** What the player has right now, in a few words: its state, the video it found and how much it holds. */
    private fun seen(): String {
        val state = when (exo.playbackState) {
            Player.STATE_IDLE -> "inactivo"
            Player.STATE_BUFFERING -> "cargando"
            Player.STATE_READY -> "listo"
            else -> "terminado"
        }
        val video = exo.videoFormat?.let { f -> "${f.sampleMimeType?.substringAfter('/') ?: "video"} ${f.width}x${f.height}" } ?: "sin video"
        val audio = exo.audioFormat?.sampleMimeType?.substringAfter('/') ?: "sin audio"
        val fields = FieldPairTrackOutput.joined.get().let { if (it > 0) ", $it pares de campos unidos" else "" } +
            FieldPairTrackOutput.recovered.get().let { if (it > 0) ", $it campos recuperados" else "" }
        return "$state, $video, $audio, búfer ${"%.1f".format(exo.totalBufferedDuration / 1000.0)} s$fields"
    }

    private fun next(why: String, detail: String = why) {
        val ch = channel ?: return
        order.getOrNull(index)?.let { tries += "${it.type}: $detail" }
        if (index + 1 < order.size) {
            index++
            start()
            return
        }
        // Every delivery failed: wait and start again from the first, a little longer each time (up to 30 s).
        failures++
        index = 0
        val seconds = minOf(30, 3 shl minOf(failures - 1, 4))
        stats.recoveries++
        val seen = tries.joinToString(" · ")
        tries.clear()
        android.util.Log.w("NodoTV", "channel ${ch.num} did not start: $seen")
        hold(ch, "", why, seconds, seen)
    }

    private fun hold(ch: Channel, mensaje: String, code: String, seconds: Int = 15, detail: String = "") {
        watchdog?.cancel()
        releaseLease()
        exo.stop()
        watchdog = scope.launch {
            for (s in seconds downTo 1) {
                _state.value = PlayState.Waiting(ch, s, mensaje, code, detail)
                delay(1000)
            }
            if (channel == ch) start()
        }
    }

    private fun countWatched() {
        if (playingSince > 0) {
            stats.watchedMs += SystemClock.elapsedRealtime() - playingSince
            playingSince = 0
        }
    }

    private val listener = object : Player.Listener {
        override fun onRenderedFirstFrame() {
            val ch = channel ?: return
            android.util.Log.i("NodoTV", "first frame of ${ch.key}: ${FieldPairTrackOutput.joined.get()} field pairs joined, ${FieldPairTrackOutput.recovered.get()} fields recovered so far")
            val st = _state.value
            if (st is PlayState.Tuning) {
                stats.openMsTotal += SystemClock.elapsedRealtime() - openedAt
                watchdog?.cancel()
                failures = 0
                tries.clear()
                playingSince = SystemClock.elapsedRealtime()
                _state.value = PlayState.Playing(ch, st.delivery)
            }
        }

        override fun onPlaybackStateChanged(state: Int) {
            val ch = channel ?: return
            when (state) {
                Player.STATE_READY -> {
                    wasReady = true
                    stallJob?.cancel()
                    // Radio-only channels never render a frame: being ready is enough.
                    val st = _state.value
                    if (st is PlayState.Tuning && exo.videoFormat == null && exo.audioFormat != null) onRenderedFirstFrame()
                }
                Player.STATE_BUFFERING -> if (wasReady && _state.value is PlayState.Playing) {
                    stats.stalls++
                    stallJob?.cancel()
                    stallJob = scope.launch {
                        delay(10000)
                        if (exo.playbackState == Player.STATE_BUFFERING && channel == ch) {
                            stats.recoveries++
                            start()
                        }
                    }
                }
                Player.STATE_ENDED -> if (channel == ch) start() // a live stream that "ends" was cut: reopen it
                else -> Unit
            }
        }

        override fun onPlayerError(error: PlaybackException) {
            val ch = channel ?: return
            val http = generateSequence(error as Throwable) { it.cause }.filterIsInstance<HttpDataSource.InvalidResponseCodeException>().firstOrNull()
            if (http != null) {
                val p = Json.problem(http.responseCode, String(http.responseBody), 0)
                when {
                    http.responseCode == 401 -> { onStale(); return }
                    p.code == "cuenta_sin_acceso" -> { onNoAccess(); hold(ch, p.mensaje, p.code, 30); return }
                    p.code == "pantallas_ocupadas" || http.responseCode == 429 -> { hold(ch, p.mensaje, p.code, 15); return }
                }
            }
            if (error.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW) {
                exo.seekToDefaultPosition()
                exo.prepare()
                return
            }
            if (trySoftware(error.errorCode)) {
                tries += "${order.getOrNull(index)?.type}: ${error.errorCodeName} → decodificador por software"
                start()
                return
            }
            if (_state.value is PlayState.Playing) {
                // It was playing: reopen the same delivery once before moving on.
                stats.recoveries++
                start()
            } else {
                val status = http?.let { " HTTP ${it.responseCode}" } ?: ""
                // The cause says more than the code (ERROR_CODE_IO_UNSPECIFIED alone tells nothing).
                val cause = generateSequence(error.cause) { it.cause }.lastOrNull()
                    ?.let { c -> " (${c.javaClass.simpleName}${c.message?.let { ": " + it.take(70) } ?: ""})" } ?: ""
                next("error ${error.errorCode}", "${error.errorCodeName}$status$cause, ${seen()}")
            }
        }

        override fun onTracksChanged(tracks: Tracks) = Unit
    }

    /** Audio languages the channel really carries now (from the stream), else what the lineup says. */
    fun audioLanguages(): List<String> {
        val fromStream = exo.currentTracks.groups.filter { it.type == C.TRACK_TYPE_AUDIO }
            .mapNotNull { g -> (0 until g.length).firstNotNullOfOrNull { g.getTrackFormat(it).language } }
            .distinct()
        return fromStream.ifEmpty { channel?.audio ?: emptyList() }
    }

    fun hasSubtitles(): Boolean =
        exo.currentTracks.groups.any { it.type == C.TRACK_TYPE_TEXT } || (channel?.subtitles?.isNotEmpty() == true)

    fun setAudio(lang: String) {
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon()
            .setPreferredAudioLanguage(lang.ifEmpty { null }).build()
    }

    fun setSubtitles(on: Boolean, lang: String) {
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, !on)
            .setPreferredTextLanguage(lang.ifEmpty { null })
            .build()
    }

    companion object {
        /**
         * Only a decoder error moves a channel to the software decoder. A slow first picture does not: satellite channels
         * without IDR frames take a while to show, and on phones the software decoder garbles interlaced video and
         * drops frames, worse than waiting. Options → Video still forces it by hand.
         */
        @Suppress("UNUSED_PARAMETER")
        fun needsSoftwareDecoder(errorCode: Int?, videoFound: Boolean, bufferedMs: Long): Boolean =
            errorCode != null &&
                errorCode in PlaybackException.ERROR_CODE_DECODER_INIT_FAILED..PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED

        /**
         * The deliveries to try, in order: the operator's choice and its fallback; multicast only on a network where
         * it arrives and with a permit URL. When neither can be used here (a phone away from home), the channel's own
         * order, so it still plays by HTTP.
         */
        fun deliveries(ch: Channel, c: DeviceConfig, inNetworks: (List<String>) -> Boolean = { DeviceInfo.inNetworks(it) }): List<Delivery> {
            val usable = ch.deliveries.filter { d ->
                when (d.type) {
                    "multicast" -> c.multicastPermit.isNotEmpty() && (d.networks.isEmpty() || inNetworks(d.networks))
                    "http-ts", "hls" -> d.url.isNotEmpty()
                    else -> false
                }
            }
            val chosen = listOfNotNull(
                usable.firstOrNull { it.type == c.delivery },
                usable.firstOrNull { it.type == c.fallback && c.fallback != c.delivery },
            )
            return chosen.ifEmpty { usable }
        }
    }
}
