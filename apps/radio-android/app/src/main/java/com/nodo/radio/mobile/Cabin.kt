package com.nodo.radio.mobile

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import android.os.Process
import com.nodo.radio.BuildConfig
import com.nodo.radio.tunnel.Tunnel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class MicState { CLOSED, OPENING, OPEN, SILENCED, FAILED }

data class CabinState(
    val station: Station? = null,
    /** What the person wants; link says how it goes. */
    val onAir: Boolean = false,
    val link: Link = Link.Off,
    val server: ServerView? = null,
    val shape: Shape? = null,
    val slow: Boolean = false,
    val mic: MicState = MicState.CLOSED,
    val voice: Float = 0f, // peaks, 0 to 1
    val air: Float = 0f,
    val deck: Deck.View = Deck.View(),
    val knobs: Knobs = Knobs(),
    val clean: Boolean = false,
    val title: String = "",
    val headphones: Boolean = false,
    val taken: Boolean = false,
    val listen: Boolean = false, // the return is wanted
    val hearing: Boolean = false, // and it sounds
    val saving: Boolean = false,
    val saved: String = "", // the name of the last file, once it is whole
)

/**
 * The booth inside the phone. There is one in the app: the screen commands it, the service keeps it alive, and a thread
 * of its own makes the sound, 20 ms at a time.
 */
class Cabin private constructor(private val context: Context) {
    private val prefs = context.getSharedPreferences("cabin", Context.MODE_PRIVATE)
    private val _state = MutableStateFlow(CabinState())
    val state: StateFlow<CabinState> = _state
    val deck = Deck(context, SoundStore(context))
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val main = Handler(Looper.getMainLooper())

    @Volatile private var knobs = Knobs(
        music = prefs.getFloat("music", 1f), duck = prefs.getBoolean("duck", true), level = prefs.getBoolean("level", true),
    )
    @Volatile private var clean = prefs.getBoolean("clean", false)
    @Volatile private var mic: Mic? = null
    @Volatile private var micFailed = false
    @Volatile private var out: Out? = null
    @Volatile private var running = false
    @Volatile private var thread: Thread? = null
    private var station: Station? = null
    private var onAir = false
    private var shown = false
    private var link: Link = Link.Off
    private var server: ServerView? = null
    private var typed = "" // the title someone wrote
    private var listen = false
    private var work: Job? = null
    @Volatile private var ears: Ears? = null
    private var recorder: Recorder? = null
    private var wantFile = false
    private var saved = ""
    private val back = Return(context)
    private val tunnel = Tunnel.of(context)
    private val voicePeak = Peak()
    private val airPeak = Peak()

    /** The encoder and who gets its packets, for as long as the phone is on the air. */
    private class Out(val shape: Shape, val encoder: Encoder, val sender: Sender) {
        @Volatile var recorder: Recorder? = null
    }

    private val network = object : ConnectivityManager.NetworkCallback() {
        private var last: Network? = null
        private var by = emptyList<Boolean>()

        override fun onAvailable(n: Network) {
            val other = last != null && last != n
            last = n
            by = emptyList()
            if (other) moved()
        }

        /** In the tunnel the network is always the same one; what carries it changes. */
        override fun onCapabilitiesChanged(n: Network, c: NetworkCapabilities) {
            val now = CARRIERS.map(c::hasTransport)
            if (n != last || now.none { it }) return
            val other = by.isNotEmpty() && by != now
            by = now
            if (other) moved()
        }

        private fun moved() {
            out?.sender?.moved()
            main.post { if (shown && !onAir) ask() }
        }
    }

    /** Where a station is reached now. */
    private fun way(s: Station): Station = tunnel.joined?.takeIf { s.tunnel }?.let { s.copy(host = it.server, tls = false) } ?: s

    private fun holdTunnel(s: Station) = if (s.tunnel || tunnel.reaches(s.host)) tunnel.hold(HOLDER) else tunnel.release(HOLDER)

    /** Whether the phone should be on the air now. */
    val wanted: Boolean get() = onAir

    // ---- What the screen asks. All of it on the main thread.

    /** The screen of a station opens: the desk works, on or off the air. */
    fun open(s: Station) {
        if (onAir && station?.id != s.id) cut()
        if (station?.id != s.id) { server = null; saved = "" }
        station = s
        shown = true
        holdTunnel(s)
        startSound()
        if (!onAir) ask()
        show()
    }

    /** The screen goes. On the air, or with music playing, the booth goes on. */
    fun leave() {
        shown = false
        rest()
    }

    private fun rest() {
        if (!shown && !onAir) {
            deck.stop()
            setMic(false)
            listen = false
            work?.cancel()
            stopSound()
        }
    }

    fun goOnAir() {
        if (onAir) return
        val s = way(station ?: return)
        onAir = true
        link = Link.Connecting
        saved = ""
        startSound()
        AirService.start(context)
        work?.cancel()
        work = scope.launch {
            val agent = AGENT
            when (val c = withContext(Dispatchers.IO) { RadioApi(s, agent).check() }) {
                is Checked.No -> if (c.why == Why.PASSWORD || c.why == Why.NO_STATION) {
                    refused(c.why)
                    return@launch
                }
                is Checked.Ok -> heard(c.view)
                Checked.Other -> {}
            }
            val shape = shapeFor(s.quality, station?.shape)
            var mine: Out? = null
            val o = try {
                val e = encoderFor(shape)
                // One cut a moment ago may still have something to say: it is not about this one.
                val sender = Sender(s, shape, agent, { packingFor(shape, e.skip) }) { l -> main.post { if (out === mine) linked(l) } }
                Out(shape, e, sender)
            } catch (_: Exception) { // MediaCodec and the libraries, each with its own
                refused(Why.ENCODER)
                return@launch
            }
            mine = o
            out = o
            o.sender.start()
            if (wantFile) save(true)
            follow(s, agent)
        }
        show()
    }

    fun cut() {
        if (!onAir) return
        onAir = false
        work?.cancel()
        out?.sender?.stop()
        out = null // the sound's thread closes the encoder
        endFile()
        link = Link.Off
        AirService.stop(context)
        if (shown) ask() else rest()
        show()
    }

    fun setMic(on: Boolean) {
        ears?.claim()
        knobs = knobs.copy(mic = on)
        micFailed = false
        if (on && onAir) AirService.start(context) // it may have started without the right to the microphone
        show()
    }

    fun change(f: (Knobs) -> Knobs) {
        knobs = f(knobs).copy(mic = knobs.mic)
        prefs.edit().putFloat("music", knobs.music).putBoolean("duck", knobs.duck).putBoolean("level", knobs.level).apply()
        show()
    }

    fun setClean(on: Boolean) {
        clean = on
        prefs.edit().putBoolean("clean", on).apply()
        show()
    }

    fun setTitle(t: String) { typed = t.trim().take(200); show() }
    fun setListen(on: Boolean) { listen = on; ears?.claim(); show() }

    /** The station's settings changed: they serve the next time it goes on the air. */
    fun changed(s: Station) {
        val was = station?.takeIf { it.id == s.id } ?: return
        station = s
        if (!onAir && way(was).let { it.origin to it.mount } != way(s).let { it.origin to it.mount }) {
            holdTunnel(s)
            server = null
            ask()
        }
        show()
    }

    fun save(on: Boolean) {
        wantFile = on
        val o = out
        if (on && o != null && recorder == null) {
            recorder = Recorder.open(context, station?.name.orEmpty(), o.shape, o.encoder.skip)
            o.recorder = recorder
        } else if (!on) endFile()
        show()
    }

    private fun endFile() {
        val r = recorder ?: return
        out?.recorder = null
        recorder = null
        r.finish { name -> main.post { saved = name; show() } }
    }

    // ---- What the server says.

    private fun refused(why: Why) {
        cut()
        link = Link.Refused(why)
        show()
    }

    private fun linked(l: Link) {
        if (!onAir) return
        if (l is Link.Refused) refused(l.why) else { link = l; show() }
    }

    private fun heard(v: ServerView) {
        server = v
        val s = station ?: return
        // While this phone is the one on the air, what the server hears is this phone.
        val like = v.shape?.let { if (it.kbps == 0 && it.codec == s.shape?.codec) it.copy(kbps = s.shape.kbps) else it }
        val shape = if (like != null && v.mine != true) like else s.shape
        val booth = v.input.ifEmpty { s.booth } // one added by an older panel's code did not know its name
        if (shape != s.shape || booth != s.booth) {
            station = s.copy(shape = shape, booth = booth)
            StationStore(context).let { st -> st.save(st.load().map { if (it.id == s.id) it.copy(shape = shape, booth = booth) else it }) }
        }
    }

    /** Off the air, asks from time to time who is, and how the station sounds. */
    private fun ask() {
        val s = way(station ?: return)
        work?.cancel()
        work = scope.launch {
            while (true) {
                val c = withContext(Dispatchers.IO) { RadioApi(s, AGENT).check() }
                if (c is Checked.Ok) heard(c.view) else server = null
                if (c is Checked.No && c.why != Why.NETWORK) link = Link.Refused(c.why)
                else if (link is Link.Refused && c is Checked.Ok) link = Link.Off
                show()
                delay(if (c is Checked.Ok) 5000 else 20_000)
            }
        }
    }

    /** On the air: keeps the title up to date and asks whether it is this phone that sounds. */
    private suspend fun follow(s: Station, agent: String) {
        val api = RadioApi(s, agent)
        var told: Pair<Long, String>? = null
        var asked = 0L
        while (true) {
            val on = link as? Link.On
            if (on != null) {
                val title = deck.title ?: typed
                val want = on.since to title
                if (told != want && (title.isNotEmpty() || told != null)) {
                    if (withContext(Dispatchers.IO) { api.title(title) }) told = want
                }
                if (System.currentTimeMillis() - asked > 5000) {
                    val c = withContext(Dispatchers.IO) { api.check() }
                    if (c is Checked.Ok) heard(c.view)
                    asked = System.currentTimeMillis()
                }
            } else asked = 0
            delay(1000)
        }
    }

    // ---- What is heard, and what is shown.

    /** Without headphones, with the microphone open, the speaker would go back into it. */
    private fun mayHear() = ears.let { it != null && !it.taken && (it.headphones || !knobs.mic) }

    private fun show() {
        if (Looper.myLooper() != Looper.getMainLooper()) { main.post { show() }; return }
        val s = station
        // One's own voice coming back late is impossible to speak over: on the air, only what others send is heard.
        val mine = onAir && server?.mine != false
        if (s != null && running && listen && mayHear() && !mine) {
            val path = server?.listen.orEmpty()
            back.play(way(s).origin + if (path.isEmpty()) "/${s.mount}" else "$path?burst=300", AGENT)
        } else back.stop()
        val o = out
        val m = mic
        _state.value = CabinState(
            station = s, onAir = onAir, link = link, server = server, shape = o?.shape,
            slow = o != null && System.currentTimeMillis() - o.sender.droppedAt < 60_000,
            mic = when {
                !knobs.mic -> MicState.CLOSED
                micFailed -> MicState.FAILED
                m == null -> MicState.OPENING
                m.silenced -> MicState.SILENCED
                else -> MicState.OPEN
            },
            voice = voicePeak.take(), air = airPeak.take(), deck = deck.view(), knobs = knobs, clean = clean, title = typed,
            headphones = ears?.headphones == true, taken = ears?.taken == true, listen = listen, hearing = back.playing,
            saving = recorder != null || (wantFile && !onAir), saved = saved,
        )
    }

    // ---- The sound.

    private fun startSound() {
        if (running) return
        running = true
        ears = Ears(context) { show() }.apply { open() }
        val net = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        runCatching { net.registerDefaultNetworkCallback(network) }
        thread = Thread({ sound() }, "cabin").apply { start() }
    }

    private fun stopSound() {
        if (!running) return
        running = false
        thread = null
        back.stop()
        ears?.close()
        ears = null
        tunnel.release(HOLDER)
        val net = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        runCatching { net.unregisterNetworkCallback(network) }
        show()
    }

    private fun sound() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_AUDIO)
        val me = Thread.currentThread()
        val mixer = Mixer()
        val music = FloatArray(BLOCK * 2)
        val carts = FloatArray(BLOCK * 2)
        val air = FloatArray(BLOCK * 2)
        val own = FloatArray(BLOCK * 2)
        val speaker = OwnSound()
        val micro = MicKeeper()
        var enc: Out? = null
        var due = System.nanoTime()
        var n = 0
        while (thread === me || (running && thread == null)) {
            val k = knobs
            // The microphone sets the pace while it is open; without it, the clock.
            val voice = micro.next(k.mic)
            val now = System.nanoTime()
            if (voice == null) {
                due += BLOCK_NS
                if (due < now - 5 * BLOCK_NS) due = now
                if (due > now) Thread.sleep((due - now) / 1_000_000, ((due - now) % 1_000_000).toInt())
            } else due = now
            music.fill(0f)
            carts.fill(0f)
            deck.fill(music, carts)
            voice?.let(voicePeak::add)
            mixer.mix(k, voice, music, carts, air, own)
            airPeak.add(air)
            val o = out
            if (enc !== o) {
                enc?.encoder?.close()
                enc = o
            }
            if (enc != null) try {
                for (p in enc.encoder.encode(air)) {
                    enc.sender.offer(p)
                    enc.recorder?.add(p)
                }
            } catch (_: RuntimeException) { // the phone took its AAC encoder away
                main.post { if (onAir) refused(Why.ENCODER) }
            }
            if (!mayHear()) own.fill(0f)
            speaker.play(own)
            if (++n % 5 == 0) main.post { show() }
        }
        micro.close()
        enc?.encoder?.close()
        speaker.close()
    }

    /** Opens and closes the microphone away from the sound's thread, which would stop while Android does it. */
    private inner class MicKeeper {
        private var wanted = false
        private var tail = 0
        private var misses = 0
        private var cleaned = false
        @Volatile private var opened: Mic? = null
        @Volatile private var opening = false
        private var gone = false // guarded by this

        fun next(want: Boolean): FloatArray? {
            if (want) tail = 3 else if (tail > 0) tail-- // its last moment, while the volume goes down
            wanted = want || tail > 0
            val m = opened
            if (m == null) {
                if (wanted && !opening && !micFailed) open()
                return null
            }
            if (!wanted || cleaned != clean) {
                drop(m)
                return null
            }
            val b = m.read()
            if (b != null) misses = 0 else if (++misses > 25) { misses = 0; drop(m) }
            return b
        }

        private fun open() {
            opening = true
            cleaned = clean
            Thread({
                val m = Mic.open(cleaned)
                val late = synchronized(this) {
                    if (!gone) {
                        if (m == null) micFailed = true
                        opened = m
                        mic = m
                    }
                    opening = false
                    gone
                }
                if (late) m?.close() // the booth closed meanwhile: it must not keep the microphone
            }, "mic").start()
        }

        private fun drop(m: Mic) {
            opened = null
            mic = null
            Thread({ m.close() }, "mic").start()
        }

        fun close() = synchronized(this) {
            gone = true
            opened?.let(::drop)
            Unit
        }
    }

    companion object {
        private const val BLOCK_NS = 20_000_000L
        private const val HOLDER = "cabin"
        private val CARRIERS = listOf(NetworkCapabilities.TRANSPORT_WIFI, NetworkCapabilities.TRANSPORT_CELLULAR, NetworkCapabilities.TRANSPORT_ETHERNET)
        val AGENT = "Nodo Radio Android/" + BuildConfig.VERSION_NAME

        @Volatile private var one: Cabin? = null
        fun of(context: Context): Cabin = one ?: synchronized(this) { one ?: Cabin(context.applicationContext).also { one = it } }
    }
}
