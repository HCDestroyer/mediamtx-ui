package com.nodo.tv.ui

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C as MediaC
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService

/**
 * The Radio's player, one for the whole app: the Radio screen (RadioModel) plays it, and [RadioService] keeps it
 * going while the app is in the background, so a phone hears the station with the screen off or another app open.
 */
@UnstableApi
object RadioPlayer {
    private var exo: ExoPlayer? = null

    fun get(ctx: Context): ExoPlayer = exo ?: ExoPlayer.Builder(ctx.applicationContext)
        .setAudioAttributes(AudioAttributes.Builder().setUsage(MediaC.USAGE_MEDIA).setContentType(MediaC.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
        .setHandleAudioBecomingNoisy(true) // headphones out: it pauses, as every music app
        .setWakeMode(MediaC.WAKE_MODE_NETWORK) // the screen off does not cut the stream
        .build().also { exo = it }

    fun release() {
        exo?.release()
        exo = null
    }
}

/**
 * The Radio in the background: a media session over [RadioPlayer]. Media3 shows the notification with the station
 * (play/pause, also on the lock screen, headphones and the car) and holds the service in the foreground while it
 * plays. Taking the app away from the recent apps stops the station.
 */
@UnstableApi
class RadioService : MediaSessionService() {
    private var session: MediaSession? = null

    override fun onCreate() {
        super.onCreate()
        val open = PendingIntent.getActivity(
            this, 0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        session = MediaSession.Builder(this, RadioPlayer.get(this)).setId("radio").setSessionActivity(open).build()
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? = session

    override fun onTaskRemoved(rootIntent: Intent?) {
        RadioPlayer.get(this).run { stop(); clearMediaItems() }
        stopSelf()
    }

    override fun onDestroy() {
        session?.release()
        session = null
        RadioPlayer.release()
        super.onDestroy()
    }
}
