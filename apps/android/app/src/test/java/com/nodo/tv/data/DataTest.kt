package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress

class DataTest {
    @Test
    fun theAppConnectsToAnyNodoServer() {
        val b = """{"v":1,"name":"Cable Ejemplo","time":1797000000,"api":"/nodo/v1","deliveries":["http-ts","hls"],"recommended":"http-ts","key":"ab"}"""
        assertEquals("Cable Ejemplo", SiteDescriptor.parse(b.toByteArray())?.name)
        // Not a Nodo server (a web page, an empty answer): no descriptor.
        assertNull(SiteDescriptor.parse("<html>".toByteArray()))
        assertNull(SiteDescriptor.parse(ByteArray(0)))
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
