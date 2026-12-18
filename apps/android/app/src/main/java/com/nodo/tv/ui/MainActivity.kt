package com.nodo.tv.ui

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
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.util.UnstableApi
import com.nodo.tv.BuildConfig

@UnstableApi
class MainActivity : ComponentActivity() {
    private val vm: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        WindowInsetsControllerCompat(window, window.decorView).apply {
            hide(WindowInsetsCompat.Type.systemBars())
            systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        }
        setContent { NodoRoot(vm, onExit = { finish() }) }
    }

    // Leaving the app (Home, another app) stops the stream: it must not keep one of the subscriber's screens busy.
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

    BackHandler(enabled = screen !is Screen.Watch) {
        when (val s = screen) {
            is Screen.Pay -> if (s.reminder) vm.dismissReminder() else if (!vm.isTv) onExit()
            is Screen.Server -> if (vm.store.server.isNotEmpty()) vm.start() else onExit()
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
                    StartingScreen(vm.store.server.ifEmpty { BuildConfig.DEFAULT_SERVER })
                }
            }
            is Screen.Server -> ServerScreen(vm.store.server.ifEmpty { BuildConfig.DEFAULT_SERVER }, s.error) { vm.connect(it) }
            is Screen.Rejected -> MessageScreen(
                "Este servidor no es de su proveedor",
                "Nodo TV solo se conecta a los servidores de su proveedor (${s.reason}).",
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
            Screen.Watch -> Unit
        }
    }
}
