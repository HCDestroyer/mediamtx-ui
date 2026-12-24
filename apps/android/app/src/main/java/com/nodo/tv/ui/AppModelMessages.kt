package com.nodo.tv.ui

import androidx.media3.common.util.UnstableApi
import com.nodo.tv.data.MessagePick
import com.nodo.tv.data.Messages
import com.nodo.tv.data.TvMessage

// The operator's messages: how many times each showed today on this device, the single-time ones and the
// reminded events, kept in the Store. Moved out of AppModel (one file per subject).

/** Today on this device, as the key of the day's counts ("2026-357"). */
internal fun msgToday(): String {
    val c = java.util.Calendar.getInstance()
    return "${c.get(java.util.Calendar.YEAR)}-${c.get(java.util.Calendar.DAY_OF_YEAR)}"
}

/** How many times each message showed today on this device, and when it last did (unix seconds). */
@UnstableApi
internal fun AppModel.messagesToday(): Map<Long, Pair<Int, Long>> {
    val (day, rest) = store.msgSeen.split("|", limit = 2).let { it[0] to it.getOrElse(1) { "" } }
    if (day != msgToday()) return emptyMap()
    return rest.split(",").mapNotNull { e ->
        val f = e.split(":")
        val id = f.getOrNull(0)?.toLongOrNull() ?: return@mapNotNull null
        if (f.size < 2) return@mapNotNull null
        id to ((f[1].toIntOrNull() ?: 0) to (f.getOrNull(2)?.toLongOrNull() ?: 0L))
    }.toMap()
}

@UnstableApi
fun AppModel.messagesSeen(): Map<Long, Int> = messagesToday().mapValues { it.value.first }

@UnstableApi
fun AppModel.messagesLastShown(): Map<Long, Long> = messagesToday().mapValues { it.value.second }

@UnstableApi
fun AppModel.messagesOnce(): Set<Long> = store.msgOnce.split(",").mapNotNull { it.toLongOrNull() }.toSet()

@UnstableApi
fun AppModel.messagesReminded(): Set<Long> = store.msgRemind.split(",").mapNotNull { it.toLongOrNull() }.toSet()

/** Marks a message shown (a reminded event counts as done for the day) and tells the panel. */
@UnstableApi
fun AppModel.messageShown(p: MessagePick) {
    if (p.message.id < 0) return // a reminder of the guide: nothing to count
    val seen = messagesToday().toMutableMap()
    val times = if (p.reminded) Messages.REMINDED else (seen[p.message.id]?.first ?: 0) + 1
    seen[p.message.id] = times to System.currentTimeMillis() / 1000
    store.msgSeen = msgToday() + "|" + seen.entries.joinToString(",") { "${it.key}:${it.value.first}:${it.value.second}" }
    if (p.message.once) store.msgOnce = (messagesOnce() + p.message.id).toList().takeLast(200).joinToString(",")
    countMessage(p.message, "visto")
}

@UnstableApi
fun AppModel.remindMessage(m: TvMessage) {
    store.msgRemind = (messagesReminded() + m.id).toList().takeLast(20).joinToString(",")
}
