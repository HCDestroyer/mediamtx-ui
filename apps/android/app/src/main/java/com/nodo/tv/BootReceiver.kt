package com.nodo.tv

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.nodo.tv.data.Store
import com.nodo.tv.ui.MainActivity

/** On a box the operator set as a television ("stb" mode), Nodo opens by itself when the box turns on, and again
 * after it updated itself. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        if (Store(context).mode != "stb") return
        runCatching {
            context.startActivity(Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }
}
