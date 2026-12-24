package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class RadioTest {
    @Test
    fun stationsResolveOnTheNode() {
        val l = RadioJson.stations(
            JSONObject("""{"radios":[{"id":3,"key":"radio:3","name":"Radio Uno","logo":"/nodo/v1/logos/a.png","genre":"Noticias","kids":true,"url":"/nodo/v1/radio/t/3"},{"id":4,"name":"Sin dirección"}]}"""),
            "http://tv.example",
        )
        assertEquals(1, l.size)
        assertEquals(RadioStation("radio:3", "Radio Uno", "http://tv.example/nodo/v1/logos/a.png", "Noticias", true, "http://tv.example/nodo/v1/radio/t/3"), l[0])
    }

    @Test
    fun nowPlayingByKey() {
        val now = RadioJson.now(JSONObject("""{"now":{"radio:3":"Café Tacvba - Eres","radio:4":" "}}"""))
        assertEquals(mapOf("radio:3" to "Café Tacvba - Eres"), now)
        assertTrue(RadioJson.now(JSONObject("{}")).isEmpty())
    }
}
