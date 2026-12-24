package com.nodo.radio.mobile

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioDeviceCallback
import android.media.AudioDeviceInfo
import android.media.AudioFocusRequest
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioTrack
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.ProgressiveMediaSource

// What the person at the phone hears: their own music and carts, and the station (the return).

private val media: AudioAttributes = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build()

/** The phone's own music and carts, at the moment they go out. */
class OwnSound {
    private val track = runCatching {
        val f = AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_FLOAT).setSampleRate(RATE).setChannelMask(AudioFormat.CHANNEL_OUT_STEREO).build()
        val least = AudioTrack.getMinBufferSize(RATE, AudioFormat.CHANNEL_OUT_STEREO, AudioFormat.ENCODING_PCM_FLOAT)
        AudioTrack.Builder().setAudioAttributes(media).setAudioFormat(f).setBufferSizeInBytes(maxOf(least, BLOCK * 8 * 6))
            .apply { if (Build.VERSION.SDK_INT >= 26) setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY) }
            .build().apply { play() }
    }.getOrNull() // a phone without a speaker still transmits

    fun play(block: FloatArray) {
        track?.write(block, 0, block.size, AudioTrack.WRITE_NON_BLOCKING)
    }

    fun close() {
        track?.release()
    }
}

/** What is plugged in, and whether another app (a call) has taken the sound. */
class Ears(context: Context, private val onChange: () -> Unit) {
    private val audio = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    @Volatile var headphones = false; private set
    @Volatile var taken = false; private set
    private val devices = object : AudioDeviceCallback() {
        override fun onAudioDevicesAdded(l: Array<out AudioDeviceInfo>) = look()
        override fun onAudioDevicesRemoved(l: Array<out AudioDeviceInfo>) = look()
    }
    private val focus = AudioManager.OnAudioFocusChangeListener {
        taken = it == AudioManager.AUDIOFOCUS_LOSS || it == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT
        onChange()
    }
    private val ask = if (Build.VERSION.SDK_INT >= 26) AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
        .setAudioAttributes(media).setOnAudioFocusChangeListener(focus, Handler(Looper.getMainLooper())).build() else null

    fun open() {
        audio.registerAudioDeviceCallback(devices, Handler(Looper.getMainLooper()))
        look()
        claim()
    }

    /** Takes the sound back after a call, when the person touches something here. */
    @Suppress("DEPRECATION")
    fun claim() {
        val got = if (Build.VERSION.SDK_INT >= 26) audio.requestAudioFocus(ask!!) else audio.requestAudioFocus(focus, AudioManager.STREAM_MUSIC, AudioManager.AUDIOFOCUS_GAIN)
        taken = got != AudioManager.AUDIOFOCUS_REQUEST_GRANTED
    }

    @Suppress("DEPRECATION")
    fun close() {
        audio.unregisterAudioDeviceCallback(devices)
        if (Build.VERSION.SDK_INT >= 26) audio.abandonAudioFocusRequest(ask!!) else audio.abandonAudioFocus(focus)
    }

    private fun look() {
        headphones = audio.getDevices(AudioManager.GET_DEVICES_OUTPUTS).any { it.type in WORN }
        onChange()
    }

    private companion object {
        // By number: some are newer than the oldest Android this runs on.
        val WORN = setOf(
            AudioDeviceInfo.TYPE_WIRED_HEADSET, AudioDeviceInfo.TYPE_WIRED_HEADPHONES, AudioDeviceInfo.TYPE_LINE_ANALOG,
            AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, AudioDeviceInfo.TYPE_USB_DEVICE, 22 /* USB headset */, 23 /* hearing aid */, 26 /* BLE headset */,
        )
    }
}

/** The station as its listeners hear it, with as little delay as a stream allows. Main thread only. */
class Return(private val context: Context) {
    private var player: ExoPlayer? = null
    private var url = ""
    var playing = false; private set
    var failed = false; private set

    fun play(to: String, agent: String) {
        if (player != null && url == to) return
        stop()
        url = to
        val load = DefaultLoadControl.Builder().setBufferDurationsMs(1000, 4000, 300, 800).build()
        val http = DefaultHttpDataSource.Factory().setUserAgent(agent).setConnectTimeoutMs(8000).setReadTimeoutMs(8000)
        player = ExoPlayer.Builder(context).setLoadControl(load).build().apply {
            setMediaSource(ProgressiveMediaSource.Factory(http).createMediaSource(MediaItem.fromUri(Uri.parse(to))))
            addListener(object : Player.Listener {
                override fun onIsPlayingChanged(on: Boolean) { playing = on; if (on) failed = false }
                override fun onPlayerError(e: PlaybackException) { failed = true; again() }
                override fun onPlaybackStateChanged(state: Int) { if (state == Player.STATE_ENDED) again() }
            })
            playWhenReady = true
            prepare()
        }
    }

    private fun again() {
        val p = player ?: return
        Handler(Looper.getMainLooper()).postDelayed({ if (player === p) { p.seekToDefaultPosition(); p.prepare() } }, 3000)
    }

    fun stop() {
        player?.release()
        player = null
        url = ""
        playing = false
        failed = false
    }
}
