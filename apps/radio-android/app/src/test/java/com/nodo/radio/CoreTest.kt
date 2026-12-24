package com.nodo.radio

import com.nodo.radio.core.Booth
import com.nodo.radio.core.Finder
import com.nodo.radio.core.answersFor
import com.nodo.radio.core.boothsFromJson
import com.nodo.radio.core.boothsToJson
import com.nodo.radio.core.cleanCode
import com.nodo.radio.core.pairProof
import com.nodo.radio.core.parseAddress
import com.nodo.radio.core.parseCloud
import com.nodo.radio.core.parseInvite
import com.nodo.radio.core.sameOrigin
import com.nodo.radio.core.validCode
import com.nodo.radio.core.with
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.NetworkInterface
import kotlin.concurrent.thread

class CoreTest {
    private val finger = "ab".repeat(32)

    /** The same values are in TestPairProof of apps/radio-encoder/booth: the two sides must agree. */
    @Test fun proofIsTheBooths() {
        assertEquals("2ca8252980ba7d19b3ce677aab15bf100d7829c86e6b221f83a968d7bd333736", pairProof("ABCDEFGH2345", "phone", finger, "11".repeat(16), "22".repeat(16)))
    }

    @Test fun readsTheQr() {
        val i = parseInvite("nodocabina://vincular?a=10.0.0.5%2C10.0.0.9&c=ABCDEFGH2345&n=CABINA+1&p=8097&v=1")!!
        assertEquals(listOf("10.0.0.5", "10.0.0.9"), i.addresses)
        assertEquals("ABCDEFGH2345", i.code)
        assertEquals("CABINA 1", i.name)
        assertEquals(8097, i.port)
    }

    @Test fun refusesOtherCodes() {
        for (s in listOf(
            "", "https://tv.example/", "nodocabina://otra?v=1", "nodocabina://vincular",
            "nodocabina://vincular?v=2&c=ABCDEFGH2345&p=8097&a=10.0.0.5",
            "nodocabina://vincular?v=1&c=CORTA&p=8097&a=10.0.0.5",
            "nodocabina://vincular?v=1&c=ABCDEFGH2345&p=0&a=10.0.0.5",
            "nodocabina://vincular?v=1&c=ABCDEFGH2345&p=8097&a=tv.example",
            "nodocabina://vincular?v=1&c=ABCDEFGH2345&p=8097&a=10.0.0.999",
        )) assertNull(s, parseInvite(s))
    }

    @Test fun takesWhatPeopleType() {
        assertTrue(validCode(cleanCode(" abcd-efgh 2345 ")))
        assertFalse(validCode(cleanCode("abcd")))
        assertEquals("10.0.0.5" to 8097, parseAddress(" 10.0.0.5 "))
        assertEquals("10.0.0.5" to 9000, parseAddress("https://10.0.0.5:9000/"))
        assertNull(parseAddress("10.0.0.5:puerto"))
        assertNull(parseAddress("cabina"))
        assertEquals("https://radio.tv.example/", parseCloud("radio.tv.example"))
        assertEquals("https://radio.tv.example:8443/", parseCloud("https://Radio.tv.example:8443/algo?x=1"))
        assertNull(parseCloud("http://radio.tv.example"))
        assertNull(parseCloud("https://ana:clave@tv.example"))
    }

    @Test fun onlyTheBoothsOwnPage() {
        assertTrue(sameOrigin("https://10.0.0.5:8097/api/state?x=1", "https://10.0.0.5:8097/"))
        assertTrue(sameOrigin("https://tv.example/a", "https://tv.example:443/"))
        assertFalse(sameOrigin("https://10.0.0.5:8098/", "https://10.0.0.5:8097/"))
        assertFalse(sameOrigin("http://10.0.0.5:8097/", "https://10.0.0.5:8097/"))
        assertFalse(sameOrigin("https://10.0.0.5:8097@tv.example/", "https://10.0.0.5:8097/"))
        assertFalse(sameOrigin("no", "no"))
    }

    @Test fun knowsItsBoothsAnswer() {
        assertTrue(answersFor("nodo-cabina " + finger.take(16), finger))
        assertFalse(answersFor("nodo-cabina " + "cd".repeat(8), finger))
        assertFalse(answersFor("nodo-cabina ", ""))
    }

    /** A booth that moved: it answers who asks the whole network, and another one's answer does not count. */
    @Test fun findsTheBoothAgain() {
        val out = NetworkInterface.getNetworkInterfaces().asSequence().filter { it.isUp && !it.isLoopback }.flatMap { it.interfaceAddresses }.any { it.broadcast != null }
        assumeTrue("no network", out)
        DatagramSocket(0).use { booth ->
            val answer = thread {
                runCatching {
                    while (true) {
                        val p = DatagramPacket(ByteArray(64), 64)
                        booth.receive(p)
                        if (String(p.data, 0, p.length) != "nodo-cabina?") continue
                        for (a in listOf("cd".repeat(8), finger.take(16))) {
                            val b = "nodo-cabina $a".toByteArray()
                            booth.send(DatagramPacket(b, b.size, p.socketAddress))
                        }
                    }
                }
            }
            assertNotNull(Finder.find(finger, booth.localPort))
            assertNull(Finder.find("ef".repeat(32), booth.localPort, 300))
            booth.close()
            answer.join(1000)
        }
    }

    @Test fun keepsBooths() {
        val a = Booth("1", "Cabina «A»", "10.0.0.5", 8097, finger, "token")
        val cloud = Booth("2", "Nube", cloud = "https://tv.example/")
        assertEquals(listOf(a, cloud), boothsFromJson(boothsToJson(listOf(a, cloud))))
        assertEquals(emptyList<Booth>(), boothsFromJson("roto"))
        val again = a.copy(id = "3", address = "10.0.0.6", token = "otro")
        assertEquals(listOf(cloud, again), listOf(a, cloud).with(again))
    }
}
