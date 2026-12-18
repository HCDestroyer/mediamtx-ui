package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test

class KidsNetTest {
    private fun lineup(kidsCategory: Boolean) = Json.lineup(
        JSONObject(
            """{"apiVersion":1,"version":"v1",
            "categories":[{"id":1,"name":"Infantiles","sort":1,"kids":$kidsCategory},{"id":2,"name":"Noticias","sort":2}],
            "channels":[{"num":1,"id":1,"key":"cartoon","name":"Cartoon","category":1,"deliveries":[]},
              {"num":2,"id":2,"key":"kids2","name":"Kids 2","category":1,"deliveries":[]},
              {"num":3,"id":3,"key":"news","name":"Noticias","category":2,"deliveries":[]},
              {"num":4,"id":4,"key":"nature","name":"Naturaleza","deliveries":[]}]}""",
        ),
    )

    @Test
    fun kidsChannelsStartFromTheOperatorAndTheFamilyDecides() {
        val l = lineup(true)
        assertEquals(listOf("cartoon", "kids2"), Kids.channels(l, emptySet(), emptySet()).map { it.key })
        // The family takes one out and adds another, in the lineup's order.
        assertEquals(listOf("cartoon", "nature"), Kids.channels(l, setOf("nature"), setOf("kids2")).map { it.key })
        // No kids category at all: every channel is offered to start with.
        assertEquals(4, Kids.channels(lineup(false), emptySet(), setOf()).size)
    }

    @Test
    fun theNetworkTestSummaryLeavesOutTheFirstRoundTrip() {
        val r = NetTest.summarize(listOf(300.0, 20.0, 30.0, 20.0, 30.0), 2_500_000, 1.0)
        assertEquals(30, r.rttMs) // median of 20, 30, 20, 30 (upper middle)
        assertEquals(10, r.jitterMs)
        assertEquals(20.0, r.downMbps, 0.001)
        assertEquals("buena", r.verdict)
        assertEquals("lenta", NetTest.summarize(listOf(10.0, 10.0), 250_000, 1.0).verdict)
    }
}
