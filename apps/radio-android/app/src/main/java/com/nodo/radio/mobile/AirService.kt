package com.nodo.radio.mobile

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import com.nodo.radio.R
import com.nodo.radio.ui.MainActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** Keeps the booth on the air with the screen off or another app in front, and says so in a notification. */
class AirService : Service() {
    private val scope = CoroutineScope(Dispatchers.Main.immediate)
    private var wake: PowerManager.WakeLock? = null
    private var wifi: WifiManager.WifiLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        if (Build.VERSION.SDK_INT >= 26) (getSystemService(NOTIFICATION_SERVICE) as NotificationManager)
            .createNotificationChannel(NotificationChannel(CHANNEL, getString(R.string.air_channel), NotificationManager.IMPORTANCE_LOW))
        front()
        val cabin = Cabin.of(this)
        wake = (getSystemService(POWER_SERVICE) as PowerManager).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "nodo-radio:air").apply { acquire() }
        @Suppress("DEPRECATION") // the newer mode only works with the screen on
        wifi = (applicationContext.getSystemService(WIFI_SERVICE) as? WifiManager)?.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "nodo-radio:air")?.apply { acquire() }
        scope.launch {
            cabin.state.map { Triple(it.link, it.knobs.mic, it.station?.name) }.distinctUntilChanged().collect {
                (getSystemService(NOTIFICATION_SERVICE) as NotificationManager).notify(ID, notification(cabin.state.value))
            }
        }
    }

    private fun front() {
        var type = 0
        if (Build.VERSION.SDK_INT >= 29) type = ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK
        if (Build.VERSION.SDK_INT >= 30 && checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
            type = type or ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE
        ServiceCompat.startForeground(this, ID, notification(Cabin.of(this).state.value), type)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val cabin = Cabin.of(this)
        when (intent?.action) {
            CUT -> cabin.cut()
            MIC -> cabin.setMic(!cabin.state.value.knobs.mic)
            START -> runCatching { front() } // from the background Android may not give it the microphone
        }
        // Killed by Android, it does not come back by itself: nobody would know the phone is on the air again.
        if (!cabin.wanted) stopSelf()
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        scope.cancel()
        wake?.release()
        wifi?.release()
        super.onDestroy()
    }

    private fun notification(s: CabinState): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        fun act(what: String, code: Int) = PendingIntent.getService(this, code, Intent(this, AirService::class.java).setAction(what), PendingIntent.FLAG_IMMUTABLE)
        val text = when (s.link) {
            is Link.On -> R.string.air_on
            is Link.Retrying -> R.string.air_retrying
            else -> R.string.air_connecting
        }
        return NotificationCompat.Builder(this, CHANNEL).setSmallIcon(R.drawable.ic_air).setContentTitle(s.station?.called ?: getString(R.string.app_name))
            .setContentText(getString(text)).setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true).setShowWhen(false)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(0, getString(if (s.knobs.mic) R.string.air_mic_close else R.string.air_mic_open), act(MIC, 1))
            .addAction(0, getString(R.string.air_cut), act(CUT, 2)).build()
    }

    companion object {
        private const val CHANNEL = "air"
        private const val ID = 1
        private const val START = "start"
        private const val LOOK = "look"
        private const val CUT = "cut"
        private const val MIC = "mic"

        fun start(context: Context) {
            val i = Intent(context, AirService::class.java).setAction(START)
            if (Build.VERSION.SDK_INT >= 26) context.startForegroundService(i) else context.startService(i)
        }

        /** Asks it to look again: stopped before it had shown its notification, Android would take the whole app down. */
        fun stop(context: Context) { runCatching { context.startService(Intent(context, AirService::class.java).setAction(LOOK)) } }
    }
}
