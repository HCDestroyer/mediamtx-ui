package com.nodo.tv

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.graphics.PixelFormat
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.util.Log
import android.view.View
import android.view.WindowManager
import com.nodo.tv.data.Store
import com.nodo.tv.ui.MainActivity

/** Nodo opens by itself when the box turns on, and again after it updated itself, on a box set to do so: a TV the
 * operator put in "stb" mode, or the technician's «Abrir al encender» (see [Store.wantsAutostart]). */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        if (!Store(context).wantsAutostart) return
        val app = context.applicationContext
        // Since Android 14, «Mostrar sobre otras apps» lets an app open from the background only while one of its
        // windows is on screen; without one Android drops the start (BAL_BLOCK). So a transparent one-pixel overlay goes
        // up, the app opens once it is drawn, and the overlay comes down. Before Android 10 no permission is needed.
        // An empty view never draws, so Android would not count it as shown: it gets a nearly transparent colour.
        val wm = app.getSystemService(WindowManager::class.java)
        val dot = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && Settings.canDrawOverlays(app)) {
            View(app).apply { setBackgroundColor(0x01000000) }
        } else null
        val shown = dot != null && runCatching { wm.addView(dot, overlay()) }.onFailure { Log.w(TAG, "no overlay: $it") }.isSuccess
        if (!shown) {
            open(app)
            return
        }
        val done = goAsync()
        val main = Handler(Looper.getMainLooper())
        var opened = false
        val openOnce = { if (!opened) { opened = true; open(app) } }
        // Opens a moment after the overlay draws (Android counts it as shown once the frame is on screen; slow boxes take
        // longer at power-on), or after 4 s anyway.
        dot!!.viewTreeObserver.addOnDrawListener { main.postDelayed(openOnce, 1500) }
        main.postDelayed(openOnce, 4000)
        main.postDelayed({ runCatching { wm.removeView(dot) }; done.finish() }, 8000)
    }

    private fun open(app: Context) {
        Log.i(TAG, "opening on power-on")
        runCatching { app.startActivity(Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            .onFailure { Log.w(TAG, "could not open on power-on: $it") }
    }

    private fun overlay() = WindowManager.LayoutParams(
        1, 1, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
        WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
        PixelFormat.TRANSLUCENT,
    )

    private companion object { const val TAG = "NodoTV" }
}
