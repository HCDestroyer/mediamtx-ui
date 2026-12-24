package com.nodo.tv.ui

import android.app.Activity
import android.content.pm.ActivityInfo
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.util.UnstableApi
import com.nodo.tv.BuildConfig

@UnstableApi
class MainActivity : ComponentActivity() {
    private val vm: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        installSplashScreen() // Theme.Nodo.Starting: Pantallín until the first frame
        super.onCreate(savedInstanceState)
        requestedOrientation = if (vm.isTv) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_FULL_USER
        WindowCompat.setDecorFitsSystemWindows(window, false)
        WindowInsetsControllerCompat(window, window.decorView).apply {
            hide(WindowInsetsCompat.Type.systemBars())
            systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        }
        setContent { NodoRoot(vm, onExit = { finish() }) }
    }

    private val combo = com.nodo.tv.data.SecretCombo()

    // Every key goes by here first: the hidden menu's combination is watched without taking the keys from anyone.
    override fun dispatchKeyEvent(event: android.view.KeyEvent): Boolean {
        // Controls locked: every key is ours and does nothing; only OK held 3 s unlocks.
        if (vm.locked.value) {
            val ok = event.keyCode == android.view.KeyEvent.KEYCODE_DPAD_CENTER || event.keyCode == android.view.KeyEvent.KEYCODE_ENTER ||
                event.keyCode == android.view.KeyEvent.KEYCODE_NUMPAD_ENTER
            when {
                ok && event.action == android.view.KeyEvent.ACTION_DOWN && event.repeatCount == 0 -> vm.unlockHold(true)
                ok && event.action == android.view.KeyEvent.ACTION_UP -> vm.unlockHold(false)
                !ok && event.action == android.view.KeyEvent.ACTION_DOWN -> vm.showLockHint()
            }
            return true
        }
        if (event.action == android.view.KeyEvent.ACTION_DOWN && event.repeatCount == 0 &&
            combo.feed(com.nodo.tv.data.SecretCombo.dir(event.keyCode), event.eventTime)
        ) {
            vm.secretMenu()
        }
        return super.dispatchKeyEvent(event)
    }

    // Leaving the app (Home, another app) stops the stream: it must not keep one of the subscriber's screens busy.
    // A phone's radio goes on (RadioService), as any music app.
    override fun onStop() {
        super.onStop()
        vm.pause()
    }

    override fun onStart() {
        super.onStart()
        vm.resume()
    }
}

@UnstableApi
@Composable
fun NodoRoot(vm: AppModel, onExit: () -> Unit) {
    val screen by vm.screen.collectAsState()
    val loginError by vm.loginError.collectAsState()
    val busy by vm.busy.collectAsState()
    val accounts by vm.accounts.collectAsState()
    val wide by vm.wide.collectAsState()
    val activity = androidx.compose.ui.platform.LocalContext.current as? Activity

    // A television is always sideways. A phone turns as it is held, except where the screen needs the width: the
    // payment and activation screens, and the watch screen with a menu, a message or full screen open.
    LaunchedEffect(screen::class, wide, vm.store.formFactor) {
        activity?.requestedOrientation = when {
            vm.isTv -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            screen is Screen.Pay || screen is Screen.Pending -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            screen is Screen.Watch && wide -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            else -> ActivityInfo.SCREEN_ORIENTATION_FULL_USER
        }
    }

    BackHandler(enabled = screen !is Screen.Watch) {
        when (val s = screen) {
            is Screen.Pay -> if (s.reminder) vm.dismissReminder() else if (!vm.isTv) onExit()
            is Screen.Server -> if (s.fresh || vm.store.server.isNotEmpty()) vm.back() else onExit()
            is Screen.Xtream -> if (s.fresh || vm.store.xtServer.isNotEmpty()) vm.back() else vm.changeServer()
            Screen.Accounts -> vm.back()
            Screen.Radio -> vm.closeRadio()
            else -> if (!vm.isTv) onExit()
        }
    }

    if (screen is Screen.Watch) {
        WatchScreen(vm, onExit)
        return
    }
    Scaled {
        when (val s = screen) {
            Screen.Starting -> {
                // Any key while connecting: change the server (the launcher of LG and Samsung does the same).
                val f = remember { FocusRequester() }
                LaunchedEffect(Unit) { runCatching { f.requestFocus() } }
                Box(Modifier.fillMaxSize().focusRequester(f).onKeyEvent { e -> if (e.type == KeyEventType.KeyDown) vm.changeServer(); true }.focusable()) {
                    StartingScreen(vm.connectingTo.ifEmpty { vm.store.server.ifEmpty { BuildConfig.DEFAULT_SERVER } })
                }
            }
            is Screen.Server -> ServerScreen(if (s.fresh) "" else vm.store.server.ifEmpty { BuildConfig.DEFAULT_SERVER }, s.error,
                onConnect = { vm.connect(it) }, onXtream = { vm.openXtream() },
                onAccounts = if (accounts.isEmpty()) null else ({ vm.openAccounts() }))
            Screen.Accounts -> AccountsScreen(accounts, vm.activeAccount,
                onPick = { vm.switchAccount(it) }, onForget = { vm.forgetAccount(it) },
                onAdd = { vm.addAccount(it) }, onBack = { vm.back() },
                formFactor = if (vm.store.mode == "stb") "" else if (vm.isTv) "tv" else "phone",
                onFormFactor = {
                    val tv = !vm.isTv
                    vm.chooseFormFactor(tv, startAfter = false)
                    activity?.requestedOrientation = if (tv) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_FULL_USER
                    activity?.recreate() // every screen sets itself up again for the new choice
                })
            Screen.Mode -> ModeScreen(vm.looksLikeTv) { tv ->
                vm.chooseFormFactor(tv, startAfter = true)
                activity?.requestedOrientation = if (tv) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_FULL_USER
            }
            Screen.Rejected -> MessageScreen(
                "Esa dirección no es un servidor Nodo",
                "Revise la dirección que le dio su proveedor.",
                listOf("Cambiar servidor" to { vm.changeServer() }, "Reintentar" to { vm.start() }),
            )
            is Screen.Offline -> MessageScreen(
                "Sin conexión con el servidor",
                "Revise el cable de red o el Wi-Fi. Reintentando en ${s.retryIn} s.",
                listOf("Reintentar ahora" to { vm.start() }, "Cambiar servidor" to { vm.changeServer() }),
                footer = vm.store.server,
                icon = { LoaderRing(72) },
            )
            is Screen.Pending -> PendingScreen(
                s.code, s.id, s.message, vm.site?.support.orEmpty(), loginError, busy,
                onLogin = { u, p -> vm.login(u, p) },
                onChangeServer = { vm.changeServer() },
                onXtream = { vm.openXtream() },
            )
            is Screen.Pay -> PayScreen(
                s.statement, s.reminder, s.cutChannel?.name, vm.site?.support.orEmpty(), busy,
                onCheck = { vm.checkPayment() },
                onWatchCut = { vm.watchCutChannel() },
                onContinue = { vm.dismissReminder() },
            )
            is Screen.NoAccess -> MessageScreen(
                s.title, s.text,
                listOf("Comprobar de nuevo" to { vm.checkPayment() }),
                footer = vm.site?.support.orEmpty(),
            )
            is Screen.Xtream -> XtreamScreen(
                if (s.fresh) s.server else s.server.ifEmpty { vm.store.xtServer }, if (s.fresh) "" else vm.store.xtUser, s.error, s.busy,
                saved = !s.fresh && vm.store.xtServer.isNotEmpty(),
                onLogin = { server, user, pass -> vm.xtreamLogin(server, user, pass) },
                onBack = { if (s.fresh) vm.backFromAdd() else if (vm.store.xtServer.isNotEmpty()) vm.leaveXtream() else vm.changeServer() },
                onAccounts = if (accounts.isEmpty()) null else ({ vm.openAccounts() }))
            Screen.Radio -> RadioScreen(vm)
            Screen.Watch -> Unit
        }
    }
}
