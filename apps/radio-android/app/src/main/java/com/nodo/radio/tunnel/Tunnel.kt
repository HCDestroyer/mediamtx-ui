package com.nodo.radio.tunnel

import android.content.Context
import android.net.VpnService
import android.os.SystemClock
import com.wireguard.android.backend.BackendException
import com.wireguard.android.backend.GoBackend
import com.wireguard.config.Config
import com.wireguard.config.InetEndpoint
import com.wireguard.config.InetNetwork
import com.wireguard.config.Interface
import com.wireguard.config.Peer
import com.wireguard.crypto.Key
import com.wireguard.crypto.KeyPair
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.Inet4Address
import java.net.InetAddress
import java.net.NetworkInterface
import java.net.URL
import kotlin.coroutines.coroutineContext

/** What keeps the tunnel from working. */
enum class Trouble { NO_NAME, REFUSED, NO_ANSWER, FAILED }

data class TunnelState(
    val joined: Joined? = null,
    /** Someone needs it now: it is up or on its way. */
    val wanted: Boolean = false,
    val up: Boolean = false,
    /** The server answered in the last three minutes. */
    val connected: Boolean = false,
    /** Android has to be told by the person that this app may have a tunnel. */
    val consent: Boolean = false,
    val trouble: Trouble? = null,
)

/**
 * The phone's tunnel to its Nodo server. Android gives it to this app alone: the rest of the phone goes on as always.
 * It is up only while something needs it. The tunnel itself is WireGuard's own library.
 */
class Tunnel private constructor(private val context: Context) {
    private val prefs = context.getSharedPreferences("tunnel", Context.MODE_PRIVATE)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val backend by lazy { GoBackend(context) }
    private val _state = MutableStateFlow(TunnelState(joinedFromJson(prefs.getString("joined", "") ?: "")))
    val state: StateFlow<TunnelState> = _state
    private val holders = mutableSetOf<String>()
    private var work: Job? = null
    private val poke = Channel<Unit>(Channel.CONFLATED)

    private object Name : com.wireguard.android.backend.Tunnel {
        override fun getName() = "nodo-radio"
        override fun onStateChange(s: com.wireguard.android.backend.Tunnel.State) = Unit
    }

    // ---- For the screens and the booth, on the main thread.

    val joined: Joined? get() = _state.value.joined

    fun join(j: Joined) {
        keep(j)
        say { it.copy(connected = false, trouble = null) }
        if (holders.isNotEmpty()) again()
    }

    fun leave() {
        val was = work
        work = null
        scope.launch {
            was?.cancelAndJoin()
            prefs.edit().remove("joined").apply()
            _state.value = TunnelState()
        }
    }

    /** Whoever needs the tunnel says so, under its own name, until release. */
    fun hold(who: String) {
        if (joined == null || !holders.add(who)) return
        if (work == null) again() else say { it.copy(wanted = true) }
    }

    fun release(who: String) {
        if (!holders.remove(who) || holders.isNotEmpty()) return
        scope.launch {
            delay(5000) // from one screen to another it stays up
            if (holders.isEmpty()) {
                val was = work
                work = null
                was?.cancelAndJoin()
                if (work == null) say { it.copy(wanted = false) }
            }
        }
    }

    /** The person has answered Android's question, or the network changed. */
    fun retry() { poke.trySend(Unit) }

    /** Whether an address is only reached, or better reached, through the tunnel. */
    fun reaches(host: String): Boolean {
        val j = joined ?: return false
        val ip = ipv4(host) ?: return false
        return routable(j, j.endpoint.substringBeforeLast(':'), localNetworks(j)).any { ip in it }
    }

    /** Waits until the server answers; false when it does not in time. */
    suspend fun ready(ms: Long): Boolean = withTimeoutOrNull(ms) { state.first { it.connected } } != null

    private fun again() {
        val was = work
        say { it.copy(wanted = true) }
        work = scope.launch(Dispatchers.IO) {
            was?.cancelAndJoin()
            run()
        }
    }

    // ---- The work, one job at a time.

    private fun keep(j: Joined) {
        prefs.edit().putString("joined", joinedToJson(j)).apply()
        say { it.copy(joined = j) }
    }

    private fun say(f: (TunnelState) -> TunnelState) = _state.update(f)

    private suspend fun run() {
        var fails = 0
        var since = 0L // when it was last brought up
        var pending = false // it runs with the key not yet confirmed
        try {
            while (true) {
                coroutineContext.ensureActive()
                val j = joined ?: return
                if (VpnService.prepare(context) != null) { // the first time, or another app took the only place there is
                    say { it.copy(consent = true, up = false, connected = false) }
                    pause(2000)
                    continue
                }
                if (!_state.value.up || backend.getState(Name) != com.wireguard.android.backend.Tunnel.State.UP) {
                    val t = up(j, if (pending && j.pendingKey.isNotEmpty()) j.pendingKey else j.privateKey)
                    say { it.copy(consent = false, up = t == null, trouble = t) }
                    since = SystemClock.elapsedRealtime()
                    if (t != null) {
                        pause(backoff(fails++))
                        continue
                    }
                }
                if (!j.registered) {
                    val t = register(j)
                    if (t == null) {
                        delay(SWITCH)
                        coroutineContext.ensureActive()
                        val made = joined ?: return
                        keep(made.copy(privateKey = made.pendingKey, pendingKey = "", registered = true))
                        pending = false
                        fails = 0
                        down()
                    } else {
                        // The server may already have the pending key (the app closed between its answer and the
                        // change): the two take turns until one gets through.
                        if (++fails % 3 == 0) {
                            pending = !pending
                            down()
                        }
                        say { it.copy(trouble = t) }
                        pause(backoff(fails))
                    }
                    continue
                }
                val quiet = quiet(j)
                say { it.copy(connected = quiet < STALE, trouble = if (quiet < STALE) null else if (SystemClock.elapsedRealtime() - since > 15_000) Trouble.NO_ANSWER else it.trouble) }
                // The server's name may point somewhere else now.
                if (quiet > STALE && SystemClock.elapsedRealtime() - since > STALE) down()
                pause(if (quiet < STALE) 3000 else 700)
            }
        } finally {
            withContext(NonCancellable) { down() }
        }
    }

    private fun backoff(fails: Int) = minOf(30_000L, 1000L shl minOf(fails, 5))

    private suspend fun pause(ms: Long) { withTimeoutOrNull(ms) { poke.receive() } }

    private fun down() {
        runCatching { backend.setState(Name, com.wireguard.android.backend.Tunnel.State.DOWN, null) }
        say { it.copy(up = false, connected = false) }
    }

    private fun up(j: Joined, key: String): Trouble? {
        val host = j.endpoint.substringBeforeLast(':').trim('[', ']')
        val ip = try {
            InetAddress.getAllByName(host).let { all -> all.firstOrNull { it is Inet4Address } ?: all.first() }.hostAddress!!
        } catch (_: IOException) {
            return Trouble.NO_NAME
        }
        return try {
            val face = Interface.Builder().setKeyPair(KeyPair(Key.fromBase64(key))).addAddress(InetNetwork.parse(j.address)).setMtu(MTU)
                .includeApplication(context.packageName).build()
            val peer = Peer.Builder().setPublicKey(Key.fromBase64(j.serverKey)).setPersistentKeepalive(25)
                .setEndpoint(InetEndpoint.parse((if (':' in ip) "[$ip]" else ip) + ":" + j.endpoint.substringAfterLast(':')))
                .addAllowedIps(routable(j, ip, localNetworks(j)).map { InetNetwork.parse(it.toString()) }).build()
            backend.setState(Name, com.wireguard.android.backend.Tunnel.State.UP, Config.Builder().setInterface(face).addPeer(peer).build())
            null
        } catch (_: BackendException) {
            Trouble.FAILED
        } catch (e: Exception) { // the library's own for a bad configuration, and Android's when the app is not in front
            if (e is kotlinx.coroutines.CancellationException) throw e
            Trouble.FAILED
        }
    }

    /** Milliseconds since the server last answered. */
    private fun quiet(j: Joined): Long = runCatching {
        val at = backend.getStatistics(Name).peer(Key.fromBase64(j.serverKey))?.latestHandshakeEpochMillis ?: 0
        if (at == 0L) Long.MAX_VALUE else (System.currentTimeMillis() - at).coerceAtLeast(0)
    }.getOrDefault(Long.MAX_VALUE)

    /** Gives the server a key made here, which takes the place of the one in the code. */
    private fun register(from: Joined): Trouble? {
        var j = from
        if (j.pendingKey.isEmpty()) {
            j = j.copy(pendingKey = KeyPair().privateKey.toBase64())
            keep(j)
        }
        val body = JSONObject().put("token", j.token).put("publicKey", KeyPair(Key.fromBase64(j.pendingKey)).publicKey.toBase64()).put("networks", JSONArray())
        return try {
            val c = URL(j.registerUrl).openConnection() as HttpURLConnection
            try {
                c.connectTimeout = 6000
                c.readTimeout = 6000
                c.instanceFollowRedirects = false
                c.requestMethod = "POST"
                c.setRequestProperty("Content-Type", "application/json")
                c.setRequestProperty("Connection", "close")
                c.doOutput = true
                c.outputStream.use { it.write(body.toString().toByteArray()) }
                when (c.responseCode) {
                    200 -> null
                    403 -> Trouble.REFUSED
                    else -> Trouble.NO_ANSWER
                }
            } finally {
                c.disconnect()
            }
        } catch (_: IOException) {
            Trouble.NO_ANSWER
        }
    }

    private fun localNetworks(j: Joined): List<Net> = runCatching {
        NetworkInterface.getNetworkInterfaces().toList().filter { it.isUp && !it.isLoopback }.flatMap { i ->
            i.interfaceAddresses.filter { it.address is Inet4Address && !it.address.isLinkLocalAddress && it.address.hostAddress != j.self }
                .mapNotNull { Net.parse("${it.address.hostAddress}/${it.networkPrefixLength}") }
        }
    }.getOrDefault(emptyList())

    companion object {
        private const val MTU = 1420 // the server's (agent/internal/tunnel)
        private const val STALE = 180_000L
        private const val SWITCH = 2000L // the server takes the new key a second after answering

        @Volatile private var one: Tunnel? = null
        fun of(context: Context): Tunnel = one ?: synchronized(this) { one ?: Tunnel(context.applicationContext).also { one = it } }
    }
}
