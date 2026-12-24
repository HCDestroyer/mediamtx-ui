package com.nodo.radio.tunnel

import com.nodo.radio.mobile.base64
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class JoinCodeTest {
    // The code of apps/radio-encoder/booth/tunnel_test.go: well formed, and nothing answers there.
    private val json = """{"e":"tv.example:51820","s":"HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw=","k":"YAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=","a":"10.255.0.2/24","n":["10.255.0.0/24","192.168.10.0/24"],"r":"http://10.255.0.1:51820/nodo-wg/register","t":"secreto"}"""

    private fun code(s: String = json) = "nodo-wg1:" + base64(s.toByteArray()).trimEnd('=').replace('+', '-').replace('/', '_')

    @Test fun readsACode() {
        val c = code()
        val j = parseJoinCode(" " + c.take(40) + "\n " + c.drop(40) + " ")!!
        assertEquals("10.255.0.1", j.server)
        assertEquals("10.255.0.2", j.self)
        assertEquals(51820, j.relayPort)
        assertFalse(j.registered)
        assertEquals(j.copy(registered = true, pendingKey = "x"), joinedFromJson(joinedToJson(j.copy(registered = true, pendingKey = "x"))))
        assertEquals(j, parseJoinCode("nodocabina://tunel?c=" + c.replace(":", "%3A")))
    }

    @Test fun refusesWhatIsNotWhole() {
        for (bad in listOf(
            "", "hola", "nodo-wg1:!!", code().dropLast(30), code().replace("nodo-wg1", "nodo-wg2"), code(json.replace("ykw=", "")),
            code(json.replace("http://10.255.0.1", "https://10.255.0.1")), code(json.replace("http://10.255.0.1", "http://tv.example")),
            code(json.replace("10.255.0.2/24", "10.255.0.2/99")), code(json.replace("tv.example:51820", "tv.example")),
            code(json.replace("tv.example:51820", "a b\\n:1")), code(json.replace("secreto", "")),
        )) assertNull(bad, parseJoinCode(bad))
    }

    @Test fun decodes() {
        for (n in 0..5) {
            val b = ByteArray(n) { (it * 77 + 200).toByte() }
            assertTrue(b.contentEquals(unbase64(base64(b))!!))
        }
        assertNull(unbase64("a b"))
    }

    @Test fun choosesWhatGoesThrough() {
        val j = parseJoinCode(code())!!.copy(allowed = listOf("10.255.0.0/24", "172.22.96.0/20", "192.168.10.0/24", "192.168.1.0/24"))
        // As in the booth (TestRoutable): not the server's own outside network, not this phone's.
        assertEquals(listOf("10.255.0.0/24", "192.168.10.0/24"), routable(j, "172.22.109.111", listOf(Net.parse("192.168.1.0/24")!!)).map { it.toString() })
        assertEquals(4, routable(j, null, emptyList()).size)
        assertTrue(ipv4("10.255.0.9")!! in Net.parse("10.255.0.1/24")!!)
        assertFalse(ipv4("10.255.1.9")!! in Net.parse("10.255.0.1/24")!!)
        assertTrue(ipv4("255.255.255.255")!! in Net.parse("0.0.0.0/0")!!)
        for (no in listOf("tv.example", "1.2.3", "1.2.3.256", "1.2.3.+4", "")) assertNull(no, ipv4(no))
    }
}
