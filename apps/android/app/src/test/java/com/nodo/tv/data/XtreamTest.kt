package com.nodo.tv.data

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class XtreamTest {
    @Test
    fun signInAcceptsOnlyActiveAccounts() {
        val acc = Xtream.parseAuth("""{"user_info":{"username":"ana","auth":1,"status":"Active"},"server_info":{}}""")
        assertEquals("ana", acc.user)
        for (body in listOf("""{"user_info":{"auth":0}}""", """{"user_info":{"auth":1,"status":"Expired"}}""", "<html>")) {
            try {
                Xtream.parseAuth(body)
                fail("should refuse $body")
            } catch (_: Xtream.Refused) {
            }
        }
    }

    @Test
    fun liveStreamsBecomeTheLineupWithTsAndHls() {
        val x = Xtream("http://10.0.0.1:8080", "ana maria", "p@ss")
        val l = Xtream.buildLineup(
            JSONArray("""[{"category_id":"3","category_name":"Noticias"}]"""),
            JSONArray("""[{"num":2,"name":"Canal 2","stream_id":"20","category_id":"3","stream_icon":"http://x/l.png"},
                {"num":1,"name":"Canal 1","stream_id":10,"category_id":3,"stream_type":"live"},
                {"num":5,"name":"Peli","stream_id":50,"stream_type":"movie"}]"""),
            x,
        )
        assertEquals(listOf("Canal 1", "Canal 2"), l.channels.map { it.name })
        assertEquals("Noticias", l.categories.single().name)
        assertEquals(3, l.channels[0].category)
        assertEquals("http://10.0.0.1:8080/live/ana%20maria/p%40ss/10.ts", l.channels[0].deliveries[0].url)
        assertEquals("hls", l.channels[0].deliveries[1].type)
        assertEquals("xt:20", l.channels[1].key)
    }

    @Test
    fun theShortGuideDecodesItsTitles() {
        val g = Xtream.parseShortEpg(JSONObject("""{"epg_listings":[
            {"title":"Tm90aWNpYXM=","description":"","start_timestamp":"100","stop_timestamp":"200"},
            {"title":"RGVwb3J0ZXM=","description":"","start_timestamp":"200","stop_timestamp":"300"}]}"""))!!
        assertEquals("Noticias", g.now?.title)
        assertEquals("Deportes", g.next?.title)
    }

    @Test
    fun theComboIsUpDownUpDownUpWithinFiveSeconds() {
        val c = SecretCombo()
        val keys = "ududu"
        keys.forEachIndexed { i, k -> assertEquals(i == 4, c.feed(k, i * 500L)) }
        val slow = SecretCombo()
        keys.forEachIndexed { i, k -> assertFalse(slow.feed(k, i * 2000L)) }
        val broken = SecretCombo()
        "udu".forEach { broken.feed(it, 0) }
        broken.feed('-', 0)
        assertFalse(broken.feed('d', 0) || broken.feed('u', 0))
        assertTrue("uududu".map { c.feed(it, 100) }.last())
    }
}

class ReachErrorTest {
    @org.junit.Test fun reachErrorsSayWhy() {
        org.junit.Assert.assertTrue(reachError(java.net.SocketTimeoutException()).contains("misma red"))
        org.junit.Assert.assertTrue(reachError(java.net.ConnectException("refused")).contains("No se llega"))
        org.junit.Assert.assertTrue(reachError(org.json.JSONException("x")).contains("no como un servidor Xtream"))
        org.junit.Assert.assertTrue(reachError(IllegalStateException("boom")).contains("IllegalStateException: boom"))
    }
}
