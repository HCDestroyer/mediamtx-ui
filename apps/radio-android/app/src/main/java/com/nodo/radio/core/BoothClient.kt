package com.nodo.radio.core

import org.json.JSONObject
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.URL
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

fun fingerOf(cert: ByteArray): String = hex(MessageDigest.getInstance("SHA-256").digest(cert))

/** Takes one certificate only, the booth's. Without one yet (pairing) it notes the certificate it sees, and the code's
 * proofs decide. */
private class OneCertificate(private val pinned: String?) : X509TrustManager {
    @Volatile var seen = ""
    override fun checkServerTrusted(chain: Array<out X509Certificate>, authType: String) {
        val finger = fingerOf(chain[0].encoded)
        if (pinned != null && finger != pinned) throw CertificateException("another certificate")
        if (seen.isNotEmpty() && finger != seen) throw CertificateException("the certificate changed")
        seen = finger
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>, authType: String) = throw CertificateException()
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

sealed class PairResult {
    data class Paired(val booth: Booth) : PairResult()
    data object NotFound : PairResult()
    data object WrongCode : PairResult()
    data object Closed : PairResult()
}

/** What a booth says to a phone that asks whether it is welcome. */
data class Welcome(val welcome: Boolean, val tunnel: String?)

/** Where the server of the tunnel passes a phone on to its booth, with HTTP CONNECT. */
data class Relay(val host: String, val port: Int)

/** The app's own requests to a booth; everything else is the booth's page in a WebView. */
class BoothClient(private val address: String, private val port: Int, pinned: String? = null, private val relay: Relay? = null) {
    private val trust = OneCertificate(pinned)
    private val factory = SSLContext.getInstance("TLS").apply { init(null, arrayOf(trust), null) }.socketFactory

    private fun call(method: String, path: String, body: JSONObject? = null, token: String? = null): Pair<Int, String> {
        val c = URL("https://$address:$port$path").openConnection(relay?.let { Proxy(Proxy.Type.HTTP, InetSocketAddress(it.host, it.port)) } ?: Proxy.NO_PROXY) as HttpsURLConnection
        c.sslSocketFactory = factory
        c.setHostnameVerifier { host, _ -> host == address } // the certificate itself is what is checked
        c.connectTimeout = if (relay == null) 2500 else 6000
        c.readTimeout = 5000
        c.instanceFollowRedirects = false
        c.requestMethod = method
        token?.let { c.setRequestProperty("Cookie", "$COOKIE=$it") }
        try {
            if (body != null) {
                c.doOutput = true
                c.setRequestProperty("Content-Type", "application/json")
                c.outputStream.use { it.write(body.toString().toByteArray()) }
            }
            val status = c.responseCode
            val stream = if (status < 400) c.inputStream else c.errorStream
            return status to (stream?.use { String(it.readNBytesUpTo(64 * 1024)) } ?: "")
        } finally {
            c.disconnect()
        }
    }

    /** Null when the booth is not here. */
    fun session(token: String): Welcome? = try {
        val (status, body) = call("GET", "/api/session", token = token)
        if (status == 200) JSONObject(body).let { if (it.optBoolean("remote")) Welcome(it.getBoolean("in"), if (it.has("tunnel")) it.getString("tunnel") else null) else null } else null
    } catch (_: IOException) {
        null
    } catch (_: org.json.JSONException) {
        null
    }

    fun pair(code: String, phoneName: String, boothName: String): PairResult = try {
        val nonce = newNonce()
        val (status, body) = call("POST", "/api/pair/hello", JSONObject().put("nonce", nonce))
        if (status != 200) PairResult.Closed
        else {
            val hello = JSONObject(body)
            val theirs = hello.getString("nonce")
            // The booth proves itself first: to anyone else, this phone's proof would be a chance to guess the code.
            if (hello.getString("proof") != pairProof(code, "booth", trust.seen, nonce, theirs)) PairResult.WrongCode
            else {
                val (st, answer) = call(
                    "POST", "/api/pair",
                    JSONObject().put("nonce", nonce).put("proof", pairProof(code, "phone", trust.seen, nonce, theirs)).put("name", phoneName),
                )
                if (st != 200) PairResult.WrongCode
                else JSONObject(answer).let {
                    PairResult.Paired(Booth(newNonce(), it.optString("name").ifEmpty { boothName }.ifEmpty { address }, address, port, trust.seen, it.getString("token")))
                }
            }
        }
    } catch (_: IOException) {
        PairResult.NotFound
    } catch (_: org.json.JSONException) {
        PairResult.NotFound
    }

    companion object {
        const val COOKIE = "nodo_booth"
    }
}

private fun java.io.InputStream.readNBytesUpTo(most: Int): ByteArray {
    val out = java.io.ByteArrayOutputStream()
    val b = ByteArray(8192)
    while (out.size() < most) {
        val n = read(b)
        if (n < 0) break
        out.write(b, 0, n)
    }
    return out.toByteArray()
}
