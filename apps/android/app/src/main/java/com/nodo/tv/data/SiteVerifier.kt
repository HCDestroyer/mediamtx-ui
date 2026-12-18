package com.nodo.tv.data

import org.bouncycastle.crypto.params.Ed25519PublicKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer
import org.bouncycastle.util.encoders.Base64
import org.json.JSONObject

/**
 * Checks the signed site descriptor: the app only talks to a Nodo server that signs with one of the operator's keys,
 * written into the app at build time. A build without keys (a test build) accepts any Nodo and says so.
 */
object SiteVerifier {
    sealed interface Result {
        data class Ok(val site: Site, val verified: Boolean) : Result
        /** Not a Nodo server, or not the operator's. */
        data class Rejected(val reason: String) : Result
    }

    /** Two days either way: a box with a wrong clock still connects, an old copy of the descriptor does not. */
    private const val MAX_SKEW_SECONDS = 2 * 24 * 3600L

    fun check(body: ByteArray, signature: String, keys: List<String>, now: Long, allowUnsigned: Boolean): Result {
        val site = runCatching { Json.site(JSONObject(String(body))) }.getOrNull()
            ?: return Result.Rejected("no es un servidor Nodo")
        if (keys.isEmpty()) {
            return if (allowUnsigned) Result.Ok(site, false) else Result.Rejected("esta app no tiene las claves del operador")
        }
        val sig = runCatching { Base64.decode(signature.trim()) }.getOrNull()
        if (sig == null || sig.size != 64) return Result.Rejected("el servidor no firmó su descripción")
        val ok = keys.any { k ->
            val pub = runCatching { Base64.decode(k.trim()) }.getOrNull()
            pub != null && pub.size == 32 && runCatching {
                Ed25519Signer().run {
                    init(false, Ed25519PublicKeyParameters(pub, 0))
                    update(body, 0, body.size)
                    verifySignature(sig)
                }
            }.getOrDefault(false)
        }
        if (!ok) return Result.Rejected("la firma no es del operador")
        // A clock before 2025 is a box that has not set its time yet: skip the age check rather than refuse.
        if (now > 1_735_689_600L && site.time > 0 && kotlin.math.abs(now - site.time) > MAX_SKEW_SECONDS) {
            return Result.Rejected("la descripción del servidor es vieja; revise la hora del equipo")
        }
        return Result.Ok(site, true)
    }

    fun keys(compiled: String): List<String> = compiled.split(',', ' ', '\n').map { it.trim() }.filter { it.isNotEmpty() }
}
