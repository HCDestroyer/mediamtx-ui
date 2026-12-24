package com.nodo.radio.core

import java.net.URI
import java.net.URLDecoder
import java.security.SecureRandom
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

// How a phone pairs with a booth (apps/radio-encoder/booth/remote.go). The booth has a certificate of its own, that
// nobody signs; the code on the computer's screen proves, to both, that the certificate this phone sees is the booth's.

/** What the QR carries, or what someone types: where the booth is and the code. */
data class Invite(val code: String, val addresses: List<String>, val port: Int, val name: String)

const val DEFAULT_PORT = 8097
private const val CODE = 12

/** The booth's codes have no 0, 1, I nor O. Dashes, spaces and small letters are how people type them. */
fun cleanCode(s: String): String = s.uppercase().filter { it.isLetterOrDigit() }

fun validCode(s: String): Boolean = s.length == CODE && s.all { it in 'A'..'Z' || it in '0'..'9' }

private val IPV4 = Regex("""(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})""")

private fun isAddress(s: String) = IPV4.matchEntire(s)?.groupValues?.drop(1)?.all { it.toInt() <= 255 } == true

/** Reads nodocabina://vincular?v=1&c=CODE&p=PORT&a=ip,ip&n=NAME. */
fun parseInvite(link: String): Invite? {
    val u = runCatching { URI(link.trim()) }.getOrNull() ?: return null
    if (u.scheme != "nodocabina" || u.host != "vincular") return null
    val q = (u.rawQuery ?: return null).split('&').mapNotNull {
        val (k, v) = it.split('=', limit = 2).takeIf { p -> p.size == 2 } ?: return@mapNotNull null
        k to (runCatching { URLDecoder.decode(v, "UTF-8") }.getOrNull() ?: return null)
    }.toMap()
    val code = cleanCode(q["c"].orEmpty())
    val port = q["p"]?.toIntOrNull()?.takeIf { it in 1..65535 } ?: return null
    val addresses = q["a"].orEmpty().split(',').filter(::isAddress).take(8)
    if (q["v"] != "1" || !validCode(code) || addresses.isEmpty()) return null
    return Invite(code, addresses, port, q["n"].orEmpty().filter { !it.isISOControl() }.take(40))
}

/** An address as people type it: "192.168.1.20" or "192.168.1.20:8097". */
fun parseAddress(s: String): Pair<String, Int>? {
    val (ip, port) = s.trim().removePrefix("https://").removeSuffix("/").split(':').let { it[0] to it.getOrNull(1) }
    if (!isAddress(ip)) return null
    val p = if (port == null) DEFAULT_PORT else port.toIntOrNull()?.takeIf { it in 1..65535 } ?: return null
    return ip to p
}

/** A cloud booth is opened as in a browser, always over https: its password and the microphone need it. */
fun parseCloud(s: String): String? {
    val t = s.trim().let { if ("://" in it) it else "https://$it" }
    val u = runCatching { URI(t) }.getOrNull() ?: return null
    if (u.scheme != "https" || u.host.isNullOrEmpty() || '.' !in u.host || u.userInfo != null) return null
    return "https://" + u.host.lowercase() + (if (u.port > 0) ":${u.port}" else "") + "/"
}

fun hex(b: ByteArray): String = b.joinToString("") { "%02x".format(it) }

fun newNonce(): String = hex(ByteArray(16).also { SecureRandom().nextBytes(it) })

/** One side's proof that it knows the code, tied to the certificate it shows ("booth") or sees ("phone"). */
fun pairProof(code: String, side: String, finger: String, phoneNonce: String, boothNonce: String): String {
    val mac = Mac.getInstance("HmacSHA256")
    mac.init(SecretKeySpec(code.toByteArray(), "HmacSHA256"))
    return hex(mac.doFinal("$side\n$finger\n$phoneNonce\n$boothNonce".toByteArray()))
}

/** Whether two addresses are of the same site: scheme, host and port. */
fun sameOrigin(a: String, b: String): Boolean {
    fun of(s: String) = runCatching { URI(s.substringBefore('?').substringBefore('#')) }.getOrNull()
        ?.let { u -> u.host?.let { Triple(u.scheme, it.lowercase(), if (u.port > 0) u.port else if (u.scheme == "https") 443 else 80) } }
    return of(a).let { it != null && it == of(b) }
}
