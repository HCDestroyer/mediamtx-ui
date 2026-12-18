package com.nodo.tv

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.provider.Settings
import kotlinx.coroutines.flow.MutableStateFlow
import java.io.File

/**
 * Installs an update the node offers, with Android's own installer: the system asks the person to confirm the first
 * time, and refuses an APK not signed with the same key as the installed app.
 */
object Updater {
    /** How the last install ended, when it did not succeed: the app shows it on the update card. */
    val failure = MutableStateFlow("")

    /** Android 8 and later ask once whether this app may install apps. */
    fun canInstall(ctx: Context) = Build.VERSION.SDK_INT < 26 || ctx.packageManager.canRequestPackageInstalls()

    /** Opens the setting that lets this app install apps; false when the device has no such screen. */
    fun askPermission(ctx: Context): Boolean = runCatching {
        ctx.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx.packageName)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }.isSuccess

    fun install(ctx: Context, apk: File) {
        failure.value = ""
        val installer = ctx.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setAppPackageName(ctx.packageName)
        params.setSize(apk.length())
        // Once Nodo TV installed itself, later updates need no tap (Android 12+).
        if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
        val id = installer.createSession(params)
        installer.openSession(id).use { s ->
            s.openWrite("nodo-tv.apk", 0, apk.length()).use { out ->
                apk.inputStream().use { it.copyTo(out) }
                s.fsync(out)
            }
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
            val done = PendingIntent.getBroadcast(ctx, id, Intent(ctx, InstallReceiver::class.java).setPackage(ctx.packageName), flags)
            s.commit(done.intentSender)
        }
    }
}

/** Android's answer to an install: the confirmation to show, or how it failed. */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                else @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_INTENT)
                runCatching { ctx.startActivity(confirm!!.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                    .onFailure { Updater.failure.value = "No se pudo abrir el instalador" }
            }
            PackageInstaller.STATUS_SUCCESS -> Updater.failure.value = ""
            PackageInstaller.STATUS_FAILURE_ABORTED -> Updater.failure.value = "Se canceló la instalación"
            PackageInstaller.STATUS_FAILURE_CONFLICT, PackageInstaller.STATUS_FAILURE_INCOMPATIBLE ->
                Updater.failure.value = "Esta versión no se puede instalar sobre la que tiene (otra firma o equipo no compatible)"
            else -> Updater.failure.value = "No se pudo instalar (${intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: status})"
        }
    }
}
