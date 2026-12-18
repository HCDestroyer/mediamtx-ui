package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class GuideTest {
    @Test fun aChannelsDayComesInOrderWithoutEmptyTitles() {
        val list = Json.channelGuide(JSONObject("""{"key":"noticias","programmes":[
            {"title":"Cocina","start":1800003600,"end":1800007200},
            {"title":"Matutino","description":"Las noticias","start":1800000000,"end":1800003600},
            {"title":"","start":1800007200,"end":1800010800}]}"""))
        assertEquals(listOf("Matutino", "Cocina"), list.map { it.title })
        assertEquals("Las noticias", list[0].description)
        assertTrue(Json.channelGuide(JSONObject("""{"key":"x"}""")).isEmpty())
    }
}
