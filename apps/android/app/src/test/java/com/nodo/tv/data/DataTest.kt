package com.nodo.tv.data

import org.bouncycastle.crypto.generators.Ed25519KeyPairGenerator
import org.bouncycastle.crypto.params.Ed25519KeyGenerationParameters
import org.bouncycastle.crypto.params.Ed25519PrivateKeyParameters
import org.bouncycastle.crypto.params.Ed25519PublicKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer
import org.bouncycastle.util.encoders.Base64
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.security.SecureRandom

class DataTest {
    private fun keyPair(): Pair<Ed25519PrivateKeyParameters, String> {
        val g = Ed25519KeyPairGenerator().apply { init(Ed25519KeyGenerationParameters(SecureRandom())) }
        val kp = g.generateKeyPair()
        return kp.private as Ed25519PrivateKeyParameters to Base64.toBase64String((kp.public as Ed25519PublicKeyParameters).encoded)
    }

    private fun sign(k: Ed25519PrivateKeyParameters, body: ByteArray): String =
        Base64.toBase64String(Ed25519Signer().run { init(true, k); update(body, 0, body.size); generateSignature() })

    private val now = 1_797_000_000L
    private fun body(time: Long = now) =
        """{"v":1,"name":"Cable Ejemplo","time":$time,"api":"/nodo/v1","deliveries":["http-ts","hls"],"recommended":"http-ts","key":"ab"}""".toByteArray()

    @Test
    fun theAppTalksOnlyToAServerSignedByTheOperator() {
        val (priv, pub) = keyPair()
        val (other, otherPub) = keyPair()
        val b = body()
        val ok = SiteVerifier.check(b, sign(priv, b), listOf(otherPub, pub), now, allowUnsigned = false)
        assertTrue(ok is SiteVerifier.Result.Ok && ok.verified && ok.site.name == "Cable Ejemplo")
        // Another key, a changed body, no signature: refused.
        assertTrue(SiteVerifier.check(b, sign(other, b), listOf(pub), now, false) is SiteVerifier.Result.Rejected)
        val changed = b.copyOf().also { it[10] = 'X'.code.toByte() }
        assertTrue(SiteVerifier.check(changed, sign(priv, b), listOf(pub), now, false) is SiteVerifier.Result.Rejected)
        assertTrue(SiteVerifier.check(b, "", listOf(pub), now, false) is SiteVerifier.Result.Rejected)
        // An old copy is refused, unless the box has not set its clock yet.
        val old = body(now - 5 * 24 * 3600)
        assertTrue(SiteVerifier.check(old, sign(priv, old), listOf(pub), now, false) is SiteVerifier.Result.Rejected)
        assertTrue(SiteVerifier.check(old, sign(priv, old), listOf(pub), 1_000_000L, false) is SiteVerifier.Result.Ok)
        // A build without keys: only a test build connects, and says it did not verify.
        val test = SiteVerifier.check(b, "", emptyList(), now, allowUnsigned = true)
        assertTrue(test is SiteVerifier.Result.Ok && !test.verified)
        assertTrue(SiteVerifier.check(b, "", emptyList(), now, allowUnsigned = false) is SiteVerifier.Result.Rejected)
        assertTrue(SiteVerifier.check("<html>".toByteArray(), "", listOf(pub), now, false) is SiteVerifier.Result.Rejected)
        assertEquals(listOf("a", "b"), SiteVerifier.keys(" a, b\n"))
    }

    @Test
    fun serverAddressesAreNormalised() {
        assertEquals("http://10.0.0.1:8080", serverOrigin(" 10.0.0.1:8080/ "))
        assertEquals("https://nodo.cable.gt", serverOrigin("https://nodo.cable.gt/tv/"))
        assertEquals("", serverOrigin("  "))
        assertEquals("http://h:1/nodo/v1/live/x.ts", resolve("http://h:1", "/nodo/v1/live/x.ts"))
        assertEquals("udp://@239.1.1.1:1234", resolve("http://h:1", "udp://@239.1.1.1:1234"))
    }

    @Test
    fun multicastIsTriedOnlyInsideTheOperatorsNetworks() {
        val ip = InetAddress.getByName("10.20.3.4").address
        assertTrue(DeviceInfo.inCidr(ip, "10.20.0.0/16"))
        assertFalse(DeviceInfo.inCidr(ip, "10.21.0.0/16"))
        assertTrue(DeviceInfo.inCidr(ip, "0.0.0.0/0"))
        assertTrue(DeviceInfo.inCidr(ip, "10.20.3.4"))
        assertFalse(DeviceInfo.inCidr(ip, "nonsense"))
        assertEquals("239.1.1.1" to 1234, DeviceInfo.group("udp://@239.1.1.1:1234"))
        assertEquals("239.1.1.2" to 5000, DeviceInfo.group("rtp://@239.1.1.2:5000"))
        assertNull(DeviceInfo.group("udp://@239.1.1.1"))
    }

    @Test
    fun theLineupIsReadAndUnknownFieldsAreIgnored() {
        val l = Json.lineup(
            JSONObject(
                """{"apiVersion":1,"version":"v1","watch":false,"cut":true,"future":{"x":1},
                "categories":[{"id":2,"name":"Deportes","sort":2},{"id":1,"name":"Noticias","sort":1}],
                "channels":[{"num":10,"id":23,"key":"dep","name":"Deportes","category":2,"audio":["spa"],"subtitles":[],
                  "deliveries":[{"type":"http-ts","url":"http://h/nodo/v1/live/T/23.ts"}]},
                 {"num":2,"id":17,"key":"local","name":"Local","audio":["spa","eng"],"subtitles":["spa"],
                  "deliveries":[{"type":"multicast","url":"udp://@239.10.0.2:1234","networks":["10.20.0.0/16"]}]}]}""",
            ),
        )
        assertFalse(l.watch)
        assertTrue(l.cut)
        assertEquals(listOf("Noticias", "Deportes"), l.categories.map { it.name })
        assertEquals(listOf(2, 10), l.channels.map { it.num })
        assertEquals(listOf("10.20.0.0/16"), l.channels[0].deliveries[0].networks)
        val p = Json.problem(429, """{"code":"pantallas_ocupadas","mensaje":"Ya se está viendo en 2 pantallas."}""", 0)
        assertEquals("pantallas_ocupadas", p.code)
        assertEquals("", Json.problem(500, "oops", 0).mensaje)
    }
}
