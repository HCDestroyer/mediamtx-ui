package com.nodo.radio.tunnel

import org.json.JSONArray
import org.json.JSONObject
import java.net.URI

// The phone in a Nodo server's WireGuard tunnel, with the same join code a server gives another Nodo or a booth
// (Ajustes, Túneles; agent/internal/tunnel/config.go writes it, apps/radio-encoder/wg/link.go is the booth's side).

/** What the phone keeps of its tunnel: private storage, as the stations' passwords. */
data class Joined(
    val endpoint: String, // host:port of the server, from outside
    val serverKey: String,
    val privateKey: String,
    val address: String, // this phone in the tunnel, with the subnet
    val allowed: List<String>, // reached through it
    val registerUrl: String,
    val token: String,
    /** Made here and sent at registration; used once the server has taken it. */
    val pendingKey: String = "",
    val registered: Boolean = false,
) {
    private val register: URI get() = URI(registerUrl)
    /** The server inside the tunnel. */
    val server: String get() = register.host.orEmpty()
    /** Where the server passes a phone on to its booth (agent/internal/tunnel/relay.go). */
    val relayPort: Int get() = register.port
    val self: String get() = address.substringBefore('/')
}

private const val PREFIX = "nodo-wg1:"
/** The panel's QR has the code in a link, so that the phone's own camera opens this app with it. */
private const val LINK = "nodocabina://tunel?c="

/** Reads a code; null when it is not whole. The spaces and line breaks of a copy do not matter. */
fun parseJoinCode(s: String): Joined? {
    val t = s.filterNot { it.isWhitespace() }.removePrefix(LINK).replace("%3A", ":")
    if (!t.startsWith(PREFIX)) return null
    return runCatching {
        val o = JSONObject(String(unbase64(t.removePrefix(PREFIX))!!))
        val j = Joined(
            o.getString("e"), o.getString("s"), o.getString("k"), o.getString("a"), strings(o.getJSONArray("n")), o.getString("r"), o.getString("t"),
        )
        val good = isKey(j.serverKey) && isKey(j.privateKey) && Net.parse(j.address) != null && j.allowed.all { Net.parse(it) != null } &&
            j.registerUrl.startsWith("http://") && ipv4(j.server) != null && j.relayPort in 1..65535 && j.token.isNotEmpty() &&
            Regex("""[A-Za-z0-9.\-]+:\d{1,5}|\[[0-9A-Fa-f:]+]:\d{1,5}""").matches(j.endpoint)
        if (good) j else null
    }.getOrNull()
}

private fun strings(a: JSONArray) = List(a.length()) { a.getString(it) }
private fun isKey(s: String) = unbase64(s)?.size == 32

/** Standard or URL letters, with or without its "=": java.util's needs Android 8. */
fun unbase64(s: String): ByteArray? {
    val out = java.io.ByteArrayOutputStream(s.length * 3 / 4)
    var bits = 0
    var have = 0
    for (c in s.trimEnd('=')) {
        val v = when (c) {
            in 'A'..'Z' -> c - 'A'
            in 'a'..'z' -> c - 'a' + 26
            in '0'..'9' -> c - '0' + 52
            '+', '-' -> 62
            '/', '_' -> 63
            else -> return null
        }
        bits = bits shl 6 or v
        have += 6
        if (have >= 8) {
            have -= 8
            out.write(bits shr have and 255)
        }
    }
    return out.toByteArray()
}

/** The four numbers of an address as one; null when it is something else. */
fun ipv4(s: String): Long? {
    val p = s.split('.')
    if (p.size != 4) return null
    return p.fold(0L) { n, x -> n * 256 + (x.takeIf { it.length in 1..3 && it.all(Char::isDigit) }?.toLong()?.takeIf { it <= 255 } ?: return null) }
}

/** An IPv4 network. */
data class Net(val base: Long, val bits: Int) {
    private val mask: Long get() = if (bits == 0) 0 else (0xFFFFFFFFL shl (32 - bits)) and 0xFFFFFFFFL
    operator fun contains(ip: Long): Boolean = ip and mask == base
    fun overlaps(o: Net): Boolean = base in o || o.base in this
    override fun toString(): String = "${base shr 24}.${base shr 16 and 255}.${base shr 8 and 255}.${base and 255}/$bits"

    companion object {
        fun parse(s: String): Net? {
            val ip = ipv4(s.substringBefore('/')) ?: return null
            val bits = if ('/' in s) s.substringAfter('/').toIntOrNull()?.takeIf { it in 0..32 } ?: return null else 32
            return Net(ip, bits).let { it.copy(base = ip and it.mask) }
        }
    }
}

/** What of the server's networks goes through the tunnel, as the booth decides it: always the tunnel's own; not one with
 * the server's outside address in it, nor one this phone is on. */
fun routable(j: Joined, endpoint: String?, local: List<Net>): List<Net> {
    val own = Net.parse(j.address)!!
    val out = endpoint?.let(::ipv4)
    return listOf(own) + j.allowed.mapNotNull(Net::parse).filter { n -> n != own && (out == null || out !in n) && local.none { it.overlaps(n) } }
}

fun joinedToJson(j: Joined): String = JSONObject().put("endpoint", j.endpoint).put("serverKey", j.serverKey).put("privateKey", j.privateKey)
    .put("address", j.address).put("allowed", JSONArray(j.allowed)).put("registerUrl", j.registerUrl).put("token", j.token)
    .put("pendingKey", j.pendingKey).put("registered", j.registered).toString()

fun joinedFromJson(s: String): Joined? = runCatching {
    JSONObject(s).run {
        Joined(
            getString("endpoint"), getString("serverKey"), getString("privateKey"), getString("address"), strings(getJSONArray("allowed")),
            getString("registerUrl"), getString("token"), optString("pendingKey"), optBoolean("registered"),
        )
    }
}.getOrNull()
