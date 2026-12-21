package com.nodo.tv.ui

import android.app.Application
import android.content.ComponentName
import android.content.pm.PackageManager
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import androidx.media3.common.util.UnstableApi
import com.nodo.tv.BuildConfig
import com.nodo.tv.Updater
import com.nodo.tv.data.Logos
import com.nodo.tv.data.SavedAccount
import com.nodo.tv.data.Api
import com.nodo.tv.data.NotNodo
import com.nodo.tv.data.reachError
import com.nodo.tv.data.AppUpdate
import com.nodo.tv.data.ApiProblem
import com.nodo.tv.data.Channel
import com.nodo.tv.data.DeviceConfig
import com.nodo.tv.data.DeviceInfo
import com.nodo.tv.data.DeviceState
import com.nodo.tv.data.GuideEntry
import com.nodo.tv.data.GuideReminder
import com.nodo.tv.data.Reminders
import com.nodo.tv.data.Lineup
import com.nodo.tv.data.MessagePick
import com.nodo.tv.data.Messages
import com.nodo.tv.data.TvMessage
import com.nodo.tv.data.Xtream
import com.nodo.tv.data.NetProgress
import com.nodo.tv.data.NetResult
import com.nodo.tv.data.NetTest
import com.nodo.tv.data.Site
import com.nodo.tv.data.SiteVerifier
import com.nodo.tv.data.Statement
import com.nodo.tv.data.Store
import com.nodo.tv.data.serverOrigin
import com.nodo.tv.player.NodoPlayer
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject

sealed interface Screen {
    data object Starting : Screen
    /** The Nodo address; [fresh] when adding another account (starts blank). */
    data class Server(val error: String = "", val fresh: Boolean = false) : Screen
    data class Rejected(val reason: String) : Screen
    data class Offline(val retryIn: Int) : Screen
    data class Pending(val code: String, val id: String, val message: String) : Screen
    data object Watch : Screen
    /** The payment screen: cut ([reminder] false) or a reminder before watching. */
    data class Pay(val statement: Statement?, val reminder: Boolean, val cutChannel: Channel?) : Screen
    data class NoAccess(val title: String, val text: String) : Screen
    /** The first time: is this a television or a phone/tablet? */
    data object Mode : Screen
    /** The sign-in of an Xtream account; [server] fills the address (one typed as a Nodo server that was not one). */
    data class Xtream(val error: String = "", val busy: Boolean = false, val server: String = "", val fresh: Boolean = false) : Screen

    /** The accounts saved on this device, to switch between them or add one. */
    data object Accounts : Screen
}

@UnstableApi
class AppModel(app: Application) : AndroidViewModel(app) {
    val store = Store(app)
    private val detectedTv = DeviceInfo.isTv(app)
    /** A television (remote, landscape) or a phone/tablet (touch, turns): what the viewer chose, else what it looks like. */
    val isTv: Boolean
        get() = when (store.formFactor) {
            "tv" -> true
            "phone" -> false
            else -> store.mode == "stb" || detectedTv
        }
    /** What it looks like before anyone chose: the first choice offered. */
    val looksLikeTv get() = detectedTv
    /** The watch screen needs the whole screen sideways (a menu, a message, full screen): a phone turns to landscape. */
    val wide = MutableStateFlow(false)

    /** The viewer's choice of television or phone; the screen is set up again for it. */
    fun chooseFormFactor(tv: Boolean, startAfter: Boolean) {
        store.formFactor = if (tv) "tv" else "phone"
        if (startAfter) start()
    }

    private val _screen = MutableStateFlow<Screen>(Screen.Starting)
    val screen: StateFlow<Screen> = _screen

    private val _lineup = MutableStateFlow<Lineup?>(null)
    val lineup: StateFlow<Lineup?> = _lineup
    private val _guide = MutableStateFlow<Map<String, GuideEntry>>(emptyMap())
    val guide: StateFlow<Map<String, GuideEntry>> = _guide
    private val _current = MutableStateFlow<Channel?>(null)
    val current: StateFlow<Channel?> = _current

    init {
        // The logos live on the device: every lineup that comes fetches ahead the ones still missing.
        Logos.init(app.cacheDir)
        viewModelScope.launch {
            _lineup.collect { l ->
                if (l != null) monoLogos = l.monoLogos
                l?.channels?.let { chs -> runCatching { Logos.prefetch(chs.map { it.logo }) } }
            }
        }
        // Zapping: the logos of the channels around the one on screen are read into memory, the nearest first.
        viewModelScope.launch {
            current.collectLatest { ch ->
                val chs = _lineup.value?.channels ?: return@collectLatest
                val i = chs.indexOfFirst { it.key == ch?.key }.takeIf { it >= 0 } ?: return@collectLatest
                val near = (1..12).flatMap { d -> listOf(i + d, i - d) }.map { Math.floorMod(it, chs.size) }
                runCatching { Logos.warm(listOf(chs[i].logo) + near.map { chs[it].logo }) }
            }
        }
    }
    /** Goes up on every tune, so the screen shows the banner. */
    private val _tunes = MutableStateFlow(0)
    val tunes: StateFlow<Int> = _tunes
    /** Watching the operator's channel during a cut. */
    private val _cutWatching = MutableStateFlow(false)
    val cutWatching: StateFlow<Boolean> = _cutWatching
    private val _loginError = MutableStateFlow("")
    val loginError: StateFlow<String> = _loginError
    private val _busy = MutableStateFlow(false)
    val busy: StateFlow<Boolean> = _busy
    private val _favourites = MutableStateFlow(store.favourites)
    val favourites: StateFlow<Set<String>> = _favourites
    private val _net = MutableStateFlow<NetProgress?>(null)
    val net: StateFlow<NetProgress?> = _net
    private var netResult: NetResult? = null
    private var netJob: Job? = null
    /** Kids mode left on this TV (Back held 3 s) until the app opens again. */
    private val _kidsOff = MutableStateFlow(false)
    val kidsOff: StateFlow<Boolean> = _kidsOff

    var site: Site? = null
        private set
    var verified = false
        private set
    var device: DeviceState? = null
        private set(v) {
            field = v
            _dev.value = v
            // The operator turning kids mode off is how a family that forgot its PIN starts again.
            if (v != null && v.id != Xtream.DEVICE_ID && !v.config.kids && store.kidsPin.isNotEmpty()) store.kidsPin = ""
        }
    private val _dev = MutableStateFlow<DeviceState?>(null)
    /** The device as the node last answered it, for the screens that follow its config (kids mode) live. */
    val dev: StateFlow<DeviceState?> = _dev
    /** The TV is on with nothing over it (no menu, no kids mode, no message): a payment reminder may come up. */
    @Volatile var plainWatch = false
    var api: Api? = null
        private set
    var player: NodoPlayer? = null
        private set

    private var loops: Job? = null
    private var events: Job? = null
    /** The live events asked for a device check now, without waiting for the half minute. */
    private val nudge = kotlinx.coroutines.channels.Channel<Unit>(kotlinx.coroutines.channels.Channel.CONFLATED)
    private var reminderShown = false
    private var guideAt = 0L


    // ---- updates from the node ----

    /** An update on offer: [progress] -1 while offered, 0..100 downloading; [error] when the last try failed. */
    data class UpdateState(val app: AppUpdate, val progress: Int = -1, val error: String = "")

    private val _update = MutableStateFlow<UpdateState?>(null)
    val update: StateFlow<UpdateState?> = _update

    private fun offerUpdate(d: DeviceState) {
        val u = d.app ?: return
        if (!u.newerThan(getApplication<Application>().packageName, BuildConfig.VERSION_CODE.toLong())) return
        if (store.updateLater == "${u.versionCode}|${msgToday()}" || _update.value != null) return
        _update.value = UpdateState(u)
    }

    /** "Más tarde": not offered again today. A download already under way goes on. */
    fun laterUpdate() {
        val s = _update.value ?: return
        if (s.progress in 0..100 && s.error.isEmpty()) return
        store.updateLater = "${s.app.versionCode}|${msgToday()}"
        _update.value = null
    }

    /** Downloads the update, checks it and hands it to Android's installer. */
    fun installUpdate() {
        val s = _update.value ?: return
        if (s.progress in 0..100 && s.error.isEmpty()) return
        val ctx = getApplication<Application>()
        if (!Updater.canInstall(ctx)) {
            val opened = Updater.askPermission(ctx)
            _update.value = s.copy(error = if (opened) "Active «Permitir de esta fuente» para Nodo Play y vuelva a pulsar Actualizar"
            else "Este equipo no deja instalar apps: pida al técnico que la actualice")
            return
        }
        val a = api ?: return
        _update.value = s.copy(progress = 0, error = "")
        viewModelScope.launch {
            try {
                val f = java.io.File(ctx.cacheDir, "nodo-tv-update.apk")
                a.fetchApp(s.app, f) { p -> _update.value?.let { if (it.error.isEmpty()) _update.value = it.copy(progress = p) } }
                kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) { Updater.install(ctx, f) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _update.value = s.copy(progress = -1, error = "No se pudo actualizar: " + (e.message ?: "sin conexión"))
            }
        }
    }

    /** The Xtream line being watched, in the hidden Xtream mode; null in Nodo mode. */
    var xtream: Xtream? = null
        private set
    val isXtream get() = xtream != null

    fun start() {
        if (store.formFactor.isEmpty() && store.mode != "stb") {
            _screen.value = Screen.Mode
            return
        }
        if (store.xtServer.isNotEmpty()) {
            // A saved line signs in on its own: "Conectando", not the sign-in form flashing by.
            xtreamLogin(store.xtServer, store.xtUser, store.xtPass, quiet = true)
            return
        }
        val server = store.server.ifEmpty { BuildConfig.DEFAULT_SERVER }
        _screen.value = when {
            server.isNotEmpty() -> return connect(server)
            _accounts.value.isNotEmpty() -> Screen.Accounts
            else -> Screen.Server()
        }
    }

    // ---- saved accounts ----

    private val _accounts = MutableStateFlow(com.nodo.tv.data.Accounts.parse(store.accounts))
    val accounts: StateFlow<List<SavedAccount>> = _accounts

    /** The account in use now, as a key of the saved list. */
    val activeAccount: String
        get() = if (store.xtServer.isNotEmpty()) SavedAccount.keyOf("xtream", store.xtServer, store.xtUser) else SavedAccount.keyOf("nodo", store.server)

    private fun saveAccounts(list: List<SavedAccount>) {
        _accounts.value = list
        store.accounts = com.nodo.tv.data.Accounts.encode(list)
    }

    /** Keeps the account being watched in the saved list (latest first), with this device's token for a Nodo server. */
    private fun rememberAccount() {
        val a = if (xtream != null) {
            SavedAccount("xtream", store.xtUser + " · " + hostOf(store.xtServer), store.xtServer, store.xtUser, store.xtPass)
        } else {
            if (store.server.isEmpty()) return
            SavedAccount("nodo", site?.name?.ifBlank { null } ?: hostOf(store.server), store.server, token = store.token)
        }
        saveAccounts(com.nodo.tv.data.Accounts.upsert(_accounts.value, a))
    }

    private fun hostOf(server: String): String = runCatching { java.net.URI(serverOrigin(server)).host }.getOrNull() ?: server

    fun openAccounts() {
        loops?.cancel()
        stopWatching()
        _screen.value = Screen.Accounts
    }

    /** Goes to a saved account: its Nodo server with this device's token there, or its Xtream line. */
    fun switchAccount(a: SavedAccount) {
        if (a.xtream) {
            xtreamLogin(a.server, a.user, a.pass, quiet = true)
            return
        }
        dropXtream()
        store.server = a.server
        store.token = a.token
        connect(a.server)
    }

    /** Options → Video: which decoder goes first; the channel starts again with it. */
    fun nextVideoMode(): String {
        val m = when (store.videoMode) { "auto" -> "device"; "device" -> "software"; else -> "auto" }
        store.videoMode = m
        player?.changeVideoMode(m)
        return m
    }

    fun forgetAccount(a: SavedAccount) = saveAccounts(com.nodo.tv.data.Accounts.remove(_accounts.value, a.key))

    /** Adds an account: the Nodo address or the Xtream sign-in, blank. */
    fun addAccount(xtream: Boolean) {
        loops?.cancel()
        stopWatching()
        _screen.value = if (xtream) Screen.Xtream(fresh = true) else Screen.Server(fresh = true)
    }

    /**
     * Back from a sign-in or the accounts: to the channel that was on (Ajustes stopped it and forgot it, so it is tuned
     * again from the last channel) with the server's loops running again; else start again.
     */
    fun back() {
        val l = _lineup.value
        if (l != null && l.channels.isNotEmpty() && player != null && device != null) {
            watch(l)
            if (xtream == null) watchLoops()
        } else {
            start()
        }
    }

    /** Back from adding an account: to Ajustes, where it was asked for, when there are saved accounts. */
    fun backFromAdd() {
        if (_accounts.value.isNotEmpty()) _screen.value = Screen.Accounts else back()
    }

    /**
     * "Cambiar servidor": asks the address again. Nothing is forgotten yet: the token goes only when the viewer connects
     * to a different server, so a key pressed by mistake while connecting costs nothing.
     */
    fun changeServer() {
        loops?.cancel()
        stopWatching()
        _screen.value = Screen.Server()
    }

    // ---- Xtream accounts ----

    /** Goes up each time the hidden combination is pressed while watching: the screen opens the technician's menu. */
    private val _secret = MutableStateFlow(0)
    val secret: StateFlow<Int> = _secret

    /** The hidden combination: the technician's menu while watching; elsewhere, straight to the Xtream sign-in. */
    // ---- controls locked ----

    private val _locked = MutableStateFlow(store.locked)
    /** Keys and touches do nothing but show how to unlock: OK held 3 s, or the padlock held on a touch screen. */
    val locked: StateFlow<Boolean> = _locked
    private val _lockHint = MutableStateFlow<String?>(null)
    val lockHint: StateFlow<String?> = _lockHint
    private var lockHintJob: Job? = null
    private var unlockJob: Job? = null

    fun lockControls() {
        store.locked = true
        _locked.value = true
        showLockHint(if (isTv) "Controles bloqueados · para desbloquear, mantenga OK 3 segundos"
        else "Controles bloqueados · para desbloquear, mantenga presionado el candado")
    }

    fun showLockHint(text: String? = null) {
        _lockHint.value = text ?: if (isTv) "Controles bloqueados · mantenga OK 3 segundos para desbloquear"
        else "Controles bloqueados · mantenga presionado el candado para desbloquear"
        lockHintJob?.cancel()
        lockHintJob = viewModelScope.launch {
            delay(4000)
            if (unlockJob?.isActive != true) _lockHint.value = null
        }
    }

    /** OK (or the padlock) pressed or let go: held 3 s, it unlocks. */
    fun unlockHold(down: Boolean) {
        if (!down) {
            if (unlockJob?.isActive == true) { unlockJob?.cancel(); showLockHint() }
            return
        }
        if (unlockJob?.isActive == true) return
        showLockHint("Desbloqueando… siga manteniendo")
        unlockJob = viewModelScope.launch {
            delay(3000)
            store.locked = false
            _locked.value = false
            showLockHint("Controles desbloqueados")
        }
    }

    fun secretMenu() {
        if (_screen.value is Screen.Watch) _secret.value++ else if (_screen.value !is Screen.Xtream) openXtream()
    }

    /** Opens the Xtream sign-in (from the server or activation screen, the technician's menu, or the combination). */
    fun openXtream() {
        loops?.cancel()
        stopWatching()
        _screen.value = Screen.Xtream()
    }

    /** The address being connected to, for the "Conectando" screen (a Nodo server or an Xtream line). */
    var connectingTo = ""
        private set

    fun xtreamLogin(server: String, user: String, password: String, quiet: Boolean = false) {
        val origin = serverOrigin(server)
        if (origin.isEmpty() || user.isBlank()) {
            _screen.value = Screen.Xtream("Escriba la dirección del servidor Xtream, el usuario y la contraseña.")
            return
        }
        loops?.cancel()
        connectingTo = hostOf(server)
        _screen.value = if (quiet) Screen.Starting else Screen.Xtream(busy = true)
        loops = viewModelScope.launch {
            try {
                val x = Xtream(origin, user.trim(), password)
                val acc = x.login()
                val l = x.lineup()
                store.xtServer = server.trim()
                store.xtUser = user.trim()
                store.xtPass = password
                if (xtream?.origin != x.origin || xtream?.user != x.user) {
                    player?.release()
                    player = null
                    _current.value = null
                }
                xtream = x
                api = Api(origin)
                device = DeviceState(Xtream.DEVICE_ID, "", "", "habilitado", "", "", 0, DeviceConfig(delivery = "http-ts", fallback = "hls"), acc)
                _lineup.value = l
                forgetGuide()
                if (l.channels.isEmpty()) {
                    _screen.value = Screen.NoAccess("Esta cuenta no tiene canales en vivo", "El servidor Xtream no devolvió canales para este usuario.")
                } else {
                    // The account works; a failure from here on is the player's, and says so.
                    try {
                        watch(l)
                    } catch (e: Exception) {
                        android.util.Log.e("NodoTV", "Xtream: player did not start", e)
                        _screen.value = Screen.Xtream("La cuenta entró (${l.channels.size} canales), pero el reproductor no arrancó: ${e.javaClass.simpleName}${e.message?.let { " " + it.take(100) } ?: ""}")
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Xtream.Refused) {
                _screen.value = Screen.Xtream(e.message ?: "")
            } catch (e: Exception) {
                _screen.value = Screen.Xtream(reachError(e))
            }
        }
    }

    /** Leaves the Xtream mode: forgets the line and goes back to the Nodo server. */
    fun leaveXtream() {
        // "Dejar esta cuenta": it also leaves the saved list.
        saveAccounts(com.nodo.tv.data.Accounts.remove(_accounts.value, SavedAccount.keyOf("xtream", store.xtServer, store.xtUser)))
        dropXtream()
        start()
    }

    /** Forgets the Xtream line in use (it stays in the saved accounts) and everything that came from it. */
    private fun dropXtream() {
        if (xtream == null && store.xtServer.isEmpty()) return
        loops?.cancel()
        stopWatching()
        player?.release()
        player = null
        xtream = null
        api = null
        device = null
        _lineup.value = null
        _current.value = null
        forgetGuide()
        store.xtServer = ""
        store.xtUser = ""
        store.xtPass = ""
    }

    fun connect(input: String) {
        if (input.trim().equals("xtream", ignoreCase = true)) {
            openXtream()
            return
        }
        val origin = serverOrigin(input)
        if (origin.isEmpty()) {
            _screen.value = Screen.Server("Escriba la dirección que le dio su proveedor, por ejemplo 10.0.0.1:8080.")
            return
        }
        connectingTo = input.trim()
        dropXtream() // a Nodo server now: the Xtream line in use stays only in the saved accounts
        loops?.cancel()
        _screen.value = Screen.Starting
        loops = viewModelScope.launch {
            try {
                val probe = Api(origin)
                val (body, sig) = probe.site()
                val r = SiteVerifier.check(body, sig, SiteVerifier.keys(BuildConfig.SITE_KEYS), System.currentTimeMillis() / 1000, BuildConfig.DEBUG)
                when (r) {
                    is SiteVerifier.Result.Rejected -> {
                        _screen.value = Screen.Rejected(r.reason)
                        return@launch
                    }
                    is SiteVerifier.Result.Ok -> {
                        site = r.site
                        verified = r.verified
                    }
                }
                if (store.server != input.trim()) {
                    // A new server: whatever token we had belongs to the old one.
                    store.server = input.trim()
                    store.token = ""
                }
                val a = Api(origin, site!!.api)
                a.token = store.token
                a.onDevice = { offerUpdate(it) }
                api = a
                enroll()
            } catch (e: CancellationException) {
                throw e
            } catch (e: NotNodo) {
                // It answers but is not a Nodo: most likely the viewer's Xtream server. Offer its sign-in with the
                // address already in (only when it was typed now, not a saved Nodo server that is having trouble).
                if (store.server == input.trim()) offline()
                else _screen.value = Screen.Xtream("Esa dirección no es un servidor Nodo. Si es su servidor Xtream, escriba el usuario y la contraseña.", server = input.trim())
            } catch (e: Exception) {
                offline()
            }
        }
    }

    private suspend fun offline() {
        for (s in 5 downTo 1) {
            _screen.value = Screen.Offline(s)
            delay(1000)
        }
        start()
    }

    /** Registers the device or asks how it stands, then goes where its state says. */
    private suspend fun enroll() {
        val a = api ?: return
        val d = if (a.token.isNotEmpty()) {
            try {
                a.device()
            } catch (p: ApiProblem) {
                if (p.status != 401) throw p
                a.token = ""
                register()
            }
        } else {
            register()
        }
        route(d)
    }

    private suspend fun register(): DeviceState {
        val a = api!!
        val ctx = getApplication<Application>()
        val s = site!!
        val tests = JSONObject().put("http-ts", true).put("hls", true)
        if (s.multicastTest.isNotEmpty() && DeviceInfo.inNetworks(s.multicastNetworks)) {
            tests.put("multicast", DeviceInfo.probeMulticast(s.multicastTest))
        }
        val reg = JSONObject()
            .put("kind", DeviceInfo.kind(ctx).let { k -> if (!isTv) "android_movil" else if (k == "android_movil") "android_tv" else k })
            .put("model", DeviceInfo.model())
            .put("appVersion", BuildConfig.VERSION_NAME)
            .put("tests", tests)
        val mac = DeviceInfo.mac()
        if (mac.isNotEmpty()) reg.put("mac", mac) else reg.put("installId", store.installId)
        val d = a.register(reg)
        if (d.token.isNotEmpty()) {
            a.token = d.token
            store.token = d.token
        }
        return d
    }

    private suspend fun route(d: DeviceState) {
        device = d
        store.mode = d.config.mode
        if (!d.enabled) {
            stopWatching()
            _screen.value = Screen.Pending(d.code, d.mac.ifEmpty { store.installId.take(8).uppercase() }, d.message)
            pollPending(d.pollSeconds)
            return
        }
        player?.reconfigure(d.config)
        val l = api!!.lineup(null) ?: _lineup.value
        _lineup.value = l
        refreshMessages()
        decide(l, d)
    }

    private suspend fun pollPending(seconds: Int) {
        while (true) {
            delay(seconds * 1000L)
            val d = try {
                api!!.device()
            } catch (p: ApiProblem) {
                if (p.status == 401) {
                    api!!.token = ""
                    register()
                } else continue
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                continue
            }
            if (d.enabled) {
                route(d)
                return
            }
            val cur = _screen.value
            if (cur is Screen.Pending && cur.code != d.code) _screen.value = cur.copy(code = d.code)
        }
    }

    private suspend fun decide(l: Lineup?, d: DeviceState) {
        val account = d.account
        if (l != null && l.watch && l.channels.isNotEmpty()) {
            _cutWatching.value = false
            if (account?.screen == "recordatorio" && !reminderShown) {
                reminderShown = true
                _screen.value = Screen.Pay(runCatching { api!!.statement() }.getOrNull(), reminder = true, cutChannel = null)
            } else {
                watch(l)
            }
            watchLoops()
            return
        }
        // No channels: the payment screen (with the operator's channel when there is one), or why not.
        val st = runCatching { api!!.statement() }.getOrNull()
        val screen = st?.screen?.ifEmpty { null } ?: account?.screen ?: ""
        val cut = if (l != null && l.cut) l.channels.firstOrNull() else null
        stopPlayback()
        _screen.value = when {
            screen == "pago" || cut != null -> Screen.Pay(st, reminder = false, cutChannel = cut)
            screen == "instalacion" -> Screen.NoAccess("Su servicio se está instalando", "Los canales aparecen solos cuando el técnico termine. Si tarda, llame a su proveedor.")
            l != null && l.watch -> Screen.NoAccess("Este equipo no tiene canales", "Su plan todavía no tiene canales. Llame a su proveedor.")
            else -> Screen.NoAccess("Este equipo no tiene canales", "La cuenta de este equipo no tiene acceso a los canales.")
        }
        watchLoops()
    }

    /** Leaves the reminder and watches. */
    fun dismissReminder() {
        _lineup.value?.let { watch(it) }
    }

    /** From the payment screen: watch the operator's channel while cut. */
    fun watchCutChannel() {
        val l = _lineup.value ?: return
        if (!l.cut || l.channels.isEmpty()) return
        _cutWatching.value = true
        watch(l)
    }

    fun leaveCutChannel() {
        _cutWatching.value = false
        stopPlayback()
        viewModelScope.launch { device?.let { decide(_lineup.value, it) } }
    }

    /** "Ya pagué: comprobar". */
    fun checkPayment() {
        if (_busy.value) return
        _busy.value = true
        viewModelScope.launch {
            try {
                val d = api!!.device()
                device = d
                val l = api!!.lineup(null)
                _lineup.value = l
                decide(l, d)
            } catch (_: Exception) {
            } finally {
                _busy.value = false
            }
        }
    }

    private fun watch(l: Lineup) {
        val d = device ?: return
        rememberAccount()
        val p = player ?: NodoPlayer(getApplication(), viewModelScope, api!!, d.config, onStale = { reloadAndReplay() }, onNoAccess = { if (xtream == null) checkPayment() },
            videoMode = store.videoMode, softwareChannels = store.softwareChannels,
            onSoftwareChannel = { store.softwareChannels = store.softwareChannels + it })
            .also { player = it }
        _screen.value = Screen.Watch
        val start = when {
            _cutWatching.value -> l.channels.first()
            d.config.startAlways && d.config.startChannel > 0 -> l.channels.firstOrNull { it.id == d.config.startChannel }
            else -> null
        } ?: l.channels.firstOrNull { it.key == store.lastChannel }
            ?: l.channels.firstOrNull { it.id == d.config.startChannel }
            ?: l.channels.first()
        if (_current.value?.key != start.key || p.state.value is com.nodo.tv.player.PlayState.Idle) tune(start)
        p.setAudio(store.audio)
        p.setSubtitles(store.subtitles, store.audio)
    }

    fun tune(ch: Channel) {
        val p = player ?: return
        val prev = _current.value
        if (prev != null && prev.key != ch.key) store.previousChannel = prev.key
        if (!_cutWatching.value) store.lastChannel = ch.key
        _current.value = ch
        _tunes.value++
        p.play(ch)
        refreshGuide()
    }

    fun step(delta: Int) {
        val chs = _lineup.value?.channels ?: return
        if (chs.isEmpty() || _cutWatching.value) return
        val i = chs.indexOfFirst { it.key == _current.value?.key }.coerceAtLeast(0)
        tune(chs[(i + delta + chs.size) % chs.size])
    }

    fun tuneNumber(num: Int): Boolean {
        val ch = _lineup.value?.channels?.firstOrNull { it.num == num } ?: return false
        tune(ch)
        return true
    }

    fun previous() {
        val ch = _lineup.value?.channels?.firstOrNull { it.key == store.previousChannel } ?: return
        tune(ch)
    }

    // ---- the operator's messages ----

    private val _messages = MutableStateFlow<List<TvMessage>>(emptyList())
    val messages: StateFlow<List<TvMessage>> = _messages

    /**
     * Keeps the live events open while watching: "mensajes" brings the messages again, "estado" checks the device and
     * the lineup now. When the stream breaks it opens again after a pause; the half-minute check goes on meanwhile.
     */
    private fun listenEvents() {
        if (xtream != null || events?.isActive == true) return
        events = viewModelScope.launch {
            while (isActive) {
                val a = api ?: return@launch
                runCatching {
                    a.events { name ->
                        when (name) {
                            "mensajes" -> refreshMessages()
                            "estado" -> nudge.trySend(Unit)
                        }
                    }
                }.exceptionOrNull()?.let { if (it is CancellationException) throw it }
                delay(10_000)
            }
        }
    }

    fun refreshMessages() {
        if (xtream != null) return
        viewModelScope.launch {
            runCatching { api?.messages() }.getOrNull()?.let {
                prefetchPictures(it)
                _messages.value = it
            }
        }
    }

    /** Pictures of the messages already on the device (or that failed: the message then shows without one). */
    private val _pictures = MutableStateFlow<Set<String>>(emptySet())
    val pictures: StateFlow<Set<String>> = _pictures
    private val picturesAsked = mutableSetOf<String>()
    private var picturesFirst = true

    fun pictureReady(m: TvMessage): Boolean = m.image.isEmpty() || m.kind == "banner" || m.image in _pictures.value

    /**
     * Fetches the pictures of the messages ahead into the cache, so a card never opens empty. The first list (at start)
     * at once; a message that arrives later is fetched after a random pause, spread over [MessagePictures.SPREAD_MS].
     */
    private fun prefetchPictures(list: List<TvMessage>) {
        val first = picturesFirst
        picturesFirst = false
        val dir = getApplication<Application>().cacheDir
        for (m in list) {
            val url = m.image
            if (url.isEmpty() || m.kind == "banner" || !picturesAsked.add(url)) continue
            val file = com.nodo.tv.data.MessagePictures.file(dir, url)
            if (file.isFile) { _pictures.value = _pictures.value + url; continue }
            viewModelScope.launch {
                if (!first) delay(kotlin.random.Random.nextLong(com.nodo.tv.data.MessagePictures.SPREAD_MS))
                kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                    runCatching { fetch(url)?.let { b -> java.io.File(dir, file.name + ".part").apply { writeBytes(b) }.renameTo(file) } }
                }
                _pictures.value = _pictures.value + url
            }
        }
    }

    private fun msgToday(): String {
        val c = java.util.Calendar.getInstance()
        return "${c.get(java.util.Calendar.YEAR)}-${c.get(java.util.Calendar.DAY_OF_YEAR)}"
    }

    /** How many times each message showed today on this device, and when it last did (unix seconds). */
    private fun messagesToday(): Map<Long, Pair<Int, Long>> {
        val (day, rest) = store.msgSeen.split("|", limit = 2).let { it[0] to it.getOrElse(1) { "" } }
        if (day != msgToday()) return emptyMap()
        return rest.split(",").mapNotNull { e ->
            val f = e.split(":")
            val id = f.getOrNull(0)?.toLongOrNull() ?: return@mapNotNull null
            if (f.size < 2) return@mapNotNull null
            id to ((f[1].toIntOrNull() ?: 0) to (f.getOrNull(2)?.toLongOrNull() ?: 0L))
        }.toMap()
    }

    fun messagesSeen(): Map<Long, Int> = messagesToday().mapValues { it.value.first }

    fun messagesLastShown(): Map<Long, Long> = messagesToday().mapValues { it.value.second }

    fun messagesOnce(): Set<Long> = store.msgOnce.split(",").mapNotNull { it.toLongOrNull() }.toSet()

    fun messagesReminded(): Set<Long> = store.msgRemind.split(",").mapNotNull { it.toLongOrNull() }.toSet()

    /** Marks a message shown (a reminded event counts as done for the day) and tells the panel. */
    // ---- reminders of the guide ----

    fun guideReminders() = Reminders.decode(store.guideRemind, System.currentTimeMillis() / 1000)

    /** Sets or takes away the reminder of a programme to come; says whether it is set now. */
    fun toggleReminder(key: String, p: com.nodo.tv.data.Program): Boolean {
        val (list, on) = Reminders.toggle(guideReminders(), GuideReminder(key, p.start, p.title))
        store.guideRemind = Reminders.encode(list)
        return on
    }

    /** The reminder due now, taken out of the list: it is told once. */
    fun takeDueReminder(hasChannel: (String) -> Boolean): GuideReminder? {
        val list = guideReminders()
        val r = Reminders.due(list, System.currentTimeMillis() / 1000, hasChannel) ?: return null
        store.guideRemind = Reminders.encode(list - r)
        return r
    }

    fun messageShown(p: MessagePick) {
        if (p.message.id < 0) return // a reminder of the guide: nothing to count
        val seen = messagesToday().toMutableMap()
        val times = if (p.reminded) Messages.REMINDED else (seen[p.message.id]?.first ?: 0) + 1
        seen[p.message.id] = times to System.currentTimeMillis() / 1000
        store.msgSeen = msgToday() + "|" + seen.entries.joinToString(",") { "${it.key}:${it.value.first}:${it.value.second}" }
        if (p.message.once) store.msgOnce = (messagesOnce() + p.message.id).toList().takeLast(200).joinToString(",")
        countMessage(p.message, "visto")
    }

    fun remindMessage(m: TvMessage) {
        store.msgRemind = (messagesReminded() + m.id).toList().takeLast(20).joinToString(",")
    }

    fun countMessage(m: TvMessage, what: String) {
        if (m.id < 0) return
        viewModelScope.launch { api?.messageSeen(m.id, what) }
    }

    fun refreshGuide(force: Boolean = false) {
        // Xtream has no guide of all channels in one call: the channel on screen at once, the rest a few at a time.
        xtream?.let { x ->
            _current.value?.let { ch ->
                viewModelScope.launch { runCatching { x.shortEpg(ch.id) }.getOrNull()?.let { _guide.value = _guide.value + (ch.key to it) } }
            }
            val now = System.currentTimeMillis()
            val channels = _lineup.value?.channels.orEmpty()
            if (channels.isEmpty() || (!force && now - guideAt < 300_000)) return
            guideAt = now
            viewModelScope.launch { xtreamGuide(x, channels) }
            return
        }
        val now = System.currentTimeMillis()
        if (!force && now - guideAt < 60_000) return
        guideAt = now
        viewModelScope.launch { runCatching { api?.guide() }.getOrNull()?.let { _guide.value = it } }
    }

    /**
     * Now and next of every channel of an Xtream line, six requests at a time. A channel the server has no guide for
     * is left out of the next rounds for half an hour, so a line without a guide costs one round, not one every time.
     */
    private suspend fun xtreamGuide(x: com.nodo.tv.data.Xtream, channels: List<Channel>) {
        val now = System.currentTimeMillis()
        val ask = channels.filter { now - (xtNoGuide[it.key] ?: 0L) > 1_800_000 }
        val gate = kotlinx.coroutines.sync.Semaphore(6)
        val found = java.util.concurrent.ConcurrentHashMap<String, GuideEntry>()
        kotlinx.coroutines.coroutineScope {
            ask.forEach { ch ->
                launch {
                    gate.acquire()
                    try {
                        val e = runCatching { x.shortEpg(ch.id) }.getOrNull()
                        if (e != null) found[ch.key] = e else xtNoGuide[ch.key] = System.currentTimeMillis()
                    } finally {
                        gate.release()
                    }
                }
            }
        }
        if (found.isNotEmpty()) _guide.value = _guide.value + found
    }

    private val xtNoGuide = java.util.concurrent.ConcurrentHashMap<String, Long>()

    /** Another account: its channels share keys with the last one's (xt:<id>), so nothing of that guide may stay. */
    private fun forgetGuide() {
        _guide.value = emptyMap()
        _day.value = emptyMap()
        dayAt.clear()
        xtNoGuide.clear()
        guideAt = 0
    }

    // ---- the day of a channel, for the guide ----

    private val _day = MutableStateFlow<Map<String, List<com.nodo.tv.data.Program>>>(emptyMap())
    /** The next hours of the channels the guide showed, by key. */
    val day: StateFlow<Map<String, List<com.nodo.tv.data.Program>>> = _day
    private val dayAt = HashMap<String, Long>()

    /** Asks for a channel's next hours, once every five minutes at most. */
    fun loadDay(key: String) {
        val now = System.currentTimeMillis()
        if (now - (dayAt[key] ?: 0L) < 300_000) return
        dayAt[key] = now
        val x = xtream
        viewModelScope.launch {
            val list = runCatching {
                if (x != null) _lineup.value?.channels?.firstOrNull { it.key == key }?.let { x.programmes(it.id) } ?: emptyList()
                else api?.channelGuide(key, 192) // the week the node has
            }.getOrNull()
            if (list == null) dayAt.remove(key) else _day.value = _day.value + (key to list)
        }
    }

    private fun reloadAndReplay() {
        viewModelScope.launch {
            val x = xtream
            val l = runCatching { if (x != null) x.lineup() else api!!.lineup(null) }.getOrNull() ?: return@launch
            _lineup.value = l
            if (!l.watch && !_cutWatching.value) {
                device?.let { decide(l, it) }
                return@launch
            }
            val cur = l.channels.firstOrNull { it.key == _current.value?.key } ?: l.channels.firstOrNull() ?: return@launch
            _current.value = cur
            player?.play(cur)
        }
    }

    /** While watching or on the payment screen: notice revocations, config changes, payments and lineup changes. */
    private fun watchLoops() {
        val mine = loops
        loops = viewModelScope.launch {
            mine?.takeIf { it != coroutineContext[Job] }?.cancel()
            var tick = 0
            listenEvents()
            while (isActive) {
                kotlinx.coroutines.withTimeoutOrNull(30_000) { nudge.receive() }
                tick++
                val a = api ?: return@launch
                try {
                    val d = a.device()
                    val wasWatching = _lineup.value?.watch == true
                    device = d
                    store.mode = d.config.mode
                    if (!d.enabled) {
                        route(d)
                        return@launch
                    }
                    if (player?.reconfigure(d.config) == true) _current.value?.let { player?.play(it) }
                    // A payment that falls due while the family watches: the reminder comes up within the half
                    // minute, once nothing else is on screen, as when the app opens.
                    if (d.account?.screen != "recordatorio") reminderShown = false
                    else if (!reminderShown && plainWatch && _screen.value is Screen.Watch) {
                        reminderShown = true
                        _screen.value = Screen.Pay(runCatching { a.statement() }.getOrNull(), reminder = true, cutChannel = null)
                        continue
                    }
                    val l = a.lineup(_lineup.value?.version)
                    if (l != null) _lineup.value = l
                    val cur = _lineup.value
                    val canWatch = cur?.watch == true
                    if (canWatch != wasWatching || (_screen.value !is Screen.Watch && canWatch) ) {
                        if (_screen.value is Screen.Pay && (_screen.value as Screen.Pay).reminder) continue
                        decide(cur, d)
                        return@launch
                    }
                    if (tick % 20 == 0) sendReport()
                } catch (p: ApiProblem) {
                    if (p.status == 401) {
                        a.token = ""
                        route(register())
                        return@launch
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    // The server is away for a moment: keep playing what we have.
                }
            }
        }
    }

    fun toggleFavourite(key: String): Boolean {
        val now = _favourites.value.toMutableSet()
        val added = if (key in now) { now.remove(key); false } else { now.add(key); true }
        store.favourites = now
        _favourites.value = now
        return added
    }

    val kids: Boolean get() = device?.config?.kids == true && !_kidsOff.value
    val kidsEnabled: Boolean get() = device?.config?.kids == true

    private val _kidsPick = MutableStateFlow(store.kidsAdded to store.kidsRemoved)
    /** What the family changed in kids mode: added and taken-out channel keys. */
    val kidsPick: StateFlow<Pair<Set<String>, Set<String>>> = _kidsPick

    /** Puts a channel in kids mode or takes it out; returns whether it is in now. */
    fun toggleKidsChannel(ch: Channel): Boolean {
        val l = _lineup.value ?: return false
        val base = com.nodo.tv.data.Kids.defaults(l)
        val added = store.kidsAdded.toMutableSet()
        val removed = store.kidsRemoved.toMutableSet()
        val inNow = (ch.key in base && ch.key !in removed) || ch.key in added
        if (inNow) { added.remove(ch.key); if (ch.key in base) removed.add(ch.key) }
        else { removed.remove(ch.key); if (ch.key !in base) added.add(ch.key) }
        store.kidsAdded = added
        store.kidsRemoved = removed
        _kidsPick.value = added to removed
        return !inNow
    }

    /** Back to the operator's kids channels. */
    fun resetKids() {
        store.kidsAdded = emptySet()
        store.kidsRemoved = emptySet()
        _kidsPick.value = emptySet<String>() to emptySet()
    }

    fun leaveKids() {
        _kidsOff.value = true
    }

    fun enterKids() {
        _kidsOff.value = false
    }

    /** Bedtime: kids mode rests from the family's hour until 6 in the morning, unless an adult let it go on. */
    fun bedtime(now: java.util.Calendar = java.util.Calendar.getInstance()): Boolean {
        val at = store.kidsBed
        if (at.isEmpty() || !kids || store.bedOkUntil > now.timeInMillis) return false
        val p = at.split(":")
        val bed = (p.getOrNull(0)?.toIntOrNull() ?: return false) * 60 + (p.getOrNull(1)?.toIntOrNull() ?: 0)
        val mins = now.get(java.util.Calendar.HOUR_OF_DAY) * 60 + now.get(java.util.Calendar.MINUTE)
        return mins >= bed || mins < 6 * 60
    }

    private fun today(): String {
        val c = java.util.Calendar.getInstance()
        return "${c.get(java.util.Calendar.YEAR)}-${c.get(java.util.Calendar.DAY_OF_YEAR)}"
    }

    private fun usageToday() {
        if (store.kidsUsedDay != today()) {
            store.kidsUsedDay = today()
            store.kidsUsedSec = 0
            store.kidsExtraMin = 0
        }
    }

    /** Screen time left today in kids mode, in seconds; -1 without a limit. */
    fun kidsLeft(): Int {
        if (store.kidsLimit <= 0) return -1
        usageToday()
        return maxOf(0, (store.kidsLimit + store.kidsExtraMin) * 60 - store.kidsUsedSec)
    }

    fun timeUp(): Boolean = kids && kidsLeft() == 0

    /** Counts seconds of a channel playing in kids mode. */
    fun addKidsUsage(sec: Int) {
        if (!kids || store.kidsLimit <= 0) return
        usageToday()
        store.kidsUsedSec = store.kidsUsedSec + sec
    }

    /** An adult's PIN adds half an hour to today. */
    fun addKidsTime() {
        usageToday()
        store.kidsExtraMin = store.kidsExtraMin + 30
    }

    /** An adult's PIN lets kids mode go on until 6 in the morning. */
    fun unlockBedtime() {
        val c = java.util.Calendar.getInstance()
        if (c.get(java.util.Calendar.HOUR_OF_DAY) >= 6) c.add(java.util.Calendar.DAY_OF_MONTH, 1)
        c.set(java.util.Calendar.HOUR_OF_DAY, 6); c.set(java.util.Calendar.MINUTE, 0); c.set(java.util.Calendar.SECOND, 0)
        store.bedOkUntil = c.timeInMillis
    }



    /** The Prueba de red screen: measures the link to Nodo and sends the result to the panel. */
    fun runNetTest() {
        if (netJob?.isActive == true) return
        val x = xtream
        if (x != null) {
            runXtreamNetTest(x)
            return
        }
        val a = api ?: return
        netJob = viewModelScope.launch {
            try {
                netResult = NetTest.run(a) { _net.value = it }
                sendReport()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _net.value = (_net.value ?: NetProgress()).copy(phase = "error", error = (e as? ApiProblem)?.mensaje?.ifEmpty { null } ?: "No se pudo terminar la prueba: revise la conexión.")
            }
        }
    }

    /**
     * An Xtream server has no test file: round trips go to its API and the speed is read from the channel being
     * watched. The player lets go of the channel meanwhile, since many lines allow a single connection, and takes it
     * back at the end.
     */
    private fun runXtreamNetTest(x: com.nodo.tv.data.Xtream) {
        val ch = _current.value ?: _lineup.value?.channels?.firstOrNull()
        val url = ch?.deliveries?.firstOrNull { it.type == "http-ts" }?.url ?: ch?.deliveries?.firstOrNull()?.url
        if (url == null) {
            _net.value = NetProgress(via = "canal", phase = "error", error = "Ponga un canal primero: la prueba mide con él.")
            return
        }
        val watching = _current.value
        netJob = viewModelScope.launch {
            player?.stop()
            try {
                NetTest.run(x.probe(url, "NodoTV-Android/" + BuildConfig.VERSION_NAME)) { _net.value = it }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _net.value = (_net.value ?: NetProgress(via = "canal")).copy(phase = "error", error = e.message?.takeIf { it.isNotBlank() } ?: "No se pudo terminar la prueba: revise la conexión.")
            } finally {
                watching?.let { tune(it) }
            }
        }
    }

    fun closeNetTest() {
        netJob?.cancel()
        _net.value = null
    }

    private suspend fun sendReport() {
        val p = player
        val s = p?.stats ?: com.nodo.tv.player.PlayStats()
        val r = JSONObject()
            .put("opens", s.opens)
            .put("openMs", if (s.opens > 0) (s.openMsTotal / s.opens).toInt() else 0)
            .put("stalls", s.stalls)
            .put("recoveries", s.recoveries)
            .put("watchedMin", (s.watchedMs / 60000).toInt())
            .put("steady", device?.config?.wireless == true)
        netResult?.let { n -> r.put("downMbps", n.downMbps).put("rttMs", n.rttMs).put("jitterMs", n.jitterMs) }
        api?.report(r)
    }

    fun login(user: String, password: String) {
        if (user.isBlank() || password.isEmpty() || _busy.value) return
        _busy.value = true
        _loginError.value = ""
        viewModelScope.launch {
            try {
                val d = api!!.login(user.trim(), password)
                loops?.cancel()
                stopWatching() // a clean start: nothing of the previous session's channel or events is left
                route(d)
            } catch (p: ApiProblem) {
                _loginError.value = p.mensaje.ifEmpty {
                    when (p.status) {
                        401 -> "El usuario o la contraseña no son correctos."
                        429 -> "Demasiados intentos. Espere ${maxOf(1, p.retryAfter / 60)} minutos."
                        409 -> "Ese abonado ya usa todos sus equipos."
                        else -> "No se pudo habilitar ($p)."
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                _loginError.value = "No hay conexión con el servidor."
            } finally {
                _busy.value = false
            }
        }
    }

    fun logout() {
        if (xtream != null) {
            leaveXtream()
            return
        }
        viewModelScope.launch {
            val d = try {
                api!!.logout()
            } catch (_: Exception) {
                return@launch // a room TV cannot sign out (409), or the server is away: nothing changes
            }
            loops?.cancel()
            loops = viewModelScope.launch { route(d) }
        }
    }

    suspend fun statement(): Statement? = runCatching { api?.statement() }.getOrNull()

    fun setAudio(lang: String) {
        store.audio = lang
        player?.setAudio(lang)
        player?.setSubtitles(store.subtitles, lang)
    }

    fun setSubtitles(on: Boolean) {
        store.subtitles = on
        player?.setSubtitles(on, store.audio)
    }

    /**
     * Whether Nodo may open by itself when the box turns on. Since Android 10 an app opens from the background only
     * with "Mostrar sobre otras apps" granted (or as the home screen, [homeMode]); before, it always may.
     */
    fun canAutostart(): Boolean =
        android.os.Build.VERSION.SDK_INT < android.os.Build.VERSION_CODES.Q || android.provider.Settings.canDrawOverlays(getApplication())

    /** Opens the system screen where the viewer allows Nodo to open on power-on; false when the box has none. */
    fun askAutostart(): Boolean {
        val ctx = getApplication<Application>()
        val pkg = android.net.Uri.parse("package:" + ctx.packageName)
        val tries = listOf(
            android.content.Intent(android.provider.Settings.ACTION_MANAGE_OVERLAY_PERMISSION, pkg),
            android.content.Intent(android.provider.Settings.ACTION_MANAGE_OVERLAY_PERMISSION),
            android.content.Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkg),
        )
        for (i in tries) {
            if (runCatching { ctx.startActivity(i.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess) return true
        }
        return false
    }

    /** Operator mode on a box: Nodo as the home screen, so the box opens straight into TV. */
    fun homeMode(): Boolean {
        val pm = getApplication<Application>().packageManager
        val c = ComponentName(getApplication(), "com.nodo.tv.HomeMode")
        return pm.getComponentEnabledSetting(c) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED
    }

    fun setHomeMode(on: Boolean) {
        val pm = getApplication<Application>().packageManager
        val c = ComponentName(getApplication(), "com.nodo.tv.HomeMode")
        pm.setComponentEnabledSetting(
            c,
            if (on) PackageManager.COMPONENT_ENABLED_STATE_ENABLED else PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
            PackageManager.DONT_KILL_APP,
        )
    }

    fun stopPlayback() {
        player?.stop()
        _current.value = null
    }

    private fun stopWatching() {
        events?.cancel()
        stopPlayback()
        _cutWatching.value = false
    }

    /** The app went to the background (phones): stop the stream so it does not keep a screen busy. */
    fun pause() {
        if (_screen.value is Screen.Watch) player?.stop()
    }

    fun resume() {
        if (_screen.value is Screen.Watch) _current.value?.let { player?.play(it) }
    }

    override fun onCleared() {
        player?.release()
        player = null
    }

    // Last in the class: start() runs at once, and every property above must already hold its first value
    // (an init block higher up would run before the properties below it, which then overwrite what it set).
    init {
        start()
        viewModelScope.launch {
            Updater.failure.collect { f -> if (f.isNotEmpty()) _update.value?.let { _update.value = it.copy(progress = -1, error = f) } }
        }
    }
}
