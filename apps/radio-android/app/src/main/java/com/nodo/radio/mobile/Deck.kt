package com.nodo.radio.mobile

import android.content.Context

/** The music, one after another, and the carts over it. The sound's thread takes from it; the screen commands it. */
class Deck(private val context: Context, private val store: SoundStore) {
    private val lock = Any()
    private var list = store.music()
    private var pads = store.carts()
    private var at = 0
    private var now: Playing? = null
    private var next: Playing? = null
    private var paused = false
    private val firing = arrayOfNulls<Playing>(SoundStore.CARTS)
    private var broken = emptySet<String>()
    @Volatile var repeat = false

    data class View(
        val music: List<Sound> = emptyList(), val at: Int = 0, val playing: Boolean = false, val ms: Long = 0, val lengthMs: Long = 0,
        val carts: List<Sound?> = List(SoundStore.CARTS) { null }, val firing: Set<Int> = emptySet(), val broken: Set<String> = emptySet(), val repeat: Boolean = false,
    )

    fun view(): View = synchronized(lock) {
        val n = now
        View(list, at, n != null && !paused, n?.ms ?: 0, n?.lengthMs ?: list.getOrNull(at)?.ms ?: 0, pads, firing.indices.filter { firing[it] != null }.toSet(), broken, repeat)
    }

    /** What music is heard, for the title; null when none. */
    val title: String? get() = synchronized(lock) { now?.takeIf { !paused }?.sound?.name }
    val busy: Boolean get() = synchronized(lock) { (now != null && !paused) || firing.any { it != null } }

    /** Fills a block of music and one of carts, both silent when they come. */
    fun fill(music: FloatArray, carts: FloatArray) = synchronized(lock) {
        now?.takeIf { !paused }?.let { p ->
            p.mixInto(music)
            if (next == null && p.lengthMs > 0 && p.lengthMs - p.ms < 4000) next = after()?.let { Playing(context, list[it]) }
            if (p.done) {
                if (p.failed) broken = broken + p.sound.uri
                p.close()
                val to = after()
                now = next ?: to?.takeIf { list[it].uri !in broken }?.let { Playing(context, list[it]) }
                next = null
                if (now != null && to != null) at = to else at = 0
            }
        }
        for (i in firing.indices) firing[i]?.let { p ->
            p.mixInto(carts)
            if (p.done) {
                if (p.failed) broken = broken + p.sound.uri
                p.close()
                firing[i] = null
            }
        }
    }

    private fun after(): Int? = when {
        at + 1 < list.size -> at + 1
        repeat && list.isNotEmpty() -> 0
        else -> null
    }

    fun toggle() = synchronized(lock) {
        when {
            now != null -> paused = !paused
            list.isNotEmpty() -> start(at)
        }
    }

    fun play(i: Int) = synchronized(lock) { if (i in list.indices) start(i) }
    fun skip() = synchronized(lock) { after()?.let(::start) ?: stopMusic() }

    private fun start(i: Int) {
        stopMusic()
        at = i
        broken = broken - list[i].uri
        now = Playing(context, list[i])
    }

    private fun stopMusic() {
        now?.close()
        next?.close()
        now = null
        next = null
        paused = false
        at = 0
    }

    fun fire(i: Int) = synchronized(lock) {
        val on = firing[i]
        if (on != null) {
            on.close()
            firing[i] = null
        } else pads[i]?.let {
            broken = broken - it.uri
            firing[i] = Playing(context, it)
        }
    }

    fun add(l: List<Sound>) = synchronized(lock) { list = list + l; keep() }

    fun remove(i: Int) = synchronized(lock) {
        if (i !in list.indices) return@synchronized
        if (now != null && i == at) { if (list.size > 1) skip() else stopMusic() }
        else {
            next?.close() // what comes next may no longer be it
            next = null
        }
        // skip() left the deck on the sound after this one, or stopped at the first.
        list = list.filterIndexed { j, _ -> j != i }
        if (at > i) at--
        if (at !in list.indices) at = 0
        keep()
    }

    fun cart(i: Int, s: Sound?) = synchronized(lock) {
        firing[i]?.close()
        firing[i] = null
        pads = pads.mapIndexed { j, was -> if (j == i) s else was }
        keep()
    }

    private fun keep() = store.save(list, pads)

    fun stop() = synchronized(lock) {
        stopMusic()
        for (i in firing.indices) { firing[i]?.close(); firing[i] = null }
    }
}
