package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MessagesTest {
    private val now = 1_800_000_000L
    private val list = Json.messages(
        JSONObject(
            """{"messages":[
              {"id":1,"kind":"anuncio","title":"Bienvenida","maxPerDay":1,"image":"/nodo/v1/imagenes/0123456789abcdef0123456789abcdef"},
              {"id":2,"kind":"evento","title":"Final","channel":"deportes","eventAt":${now + 600},"maxPerDay":2},
              {"id":3,"kind":"banner","title":"Nuevo canal","maxPerDay":1,"kids":true}]}""",
        ),
        "http://10.0.0.1:8080",
    )

    @Test
    fun picturesAreFullAddresses() {
        assertEquals("http://10.0.0.1:8080/nodo/v1/imagenes/0123456789abcdef0123456789abcdef", list[0].image)
        assertEquals("", list[1].image)
    }

    @Test
    fun aBannerKeepsItsSecondsAndEachKindItsPlace() {
        val placed = Json.messages(JSONObject("""{"messages":[
          {"id":4,"kind":"banner","title":"Corte","maxPerDay":1,"seconds":30,"position":"arriba-derecha"},
          {"id":5,"kind":"recordatorio","title":"Pago","maxPerDay":1,"position":"abajo"},
          {"id":6,"kind":"anuncio","title":"Hola","maxPerDay":1,"position":"abajo"}]}"""))
        assertEquals(30, placed[0].seconds)
        assertEquals("arriba-derecha", placed[0].place)
        assertEquals("abajo", placed[1].place)
        assertEquals("centro", placed[2].place) // a switch-on notice is full screen, whatever it says
        assertEquals("abajo", list[2].place) // a banner without a place: at the bottom, as before
        assertEquals(0, list[2].seconds)
    }
    private val all = { _: String -> true }

    @Test
    fun theNoticeComesFirstOnlyAtSwitchOnAndEachKeepsToItsMaximum() {
        assertEquals(1L, Messages.next(list, emptyMap(), emptySet(), kids = false, booted = false, nowSec = now, hasChannel = all)?.message?.id)
        val p = Messages.next(list, emptyMap(), emptySet(), kids = false, booted = true, nowSec = now, hasChannel = all)!!
        assertEquals(2L, p.message.id)
        assertTrue("not begun yet: Recordarme", !p.begun)
        assertEquals(3L, Messages.next(list, mapOf(2L to 2), emptySet(), false, true, now, hasChannel = all)?.message?.id)
        assertNull(Messages.next(list, mapOf(2L to 2, 3L to 1), emptySet(), false, true, now, hasChannel = all))
    }

    @Test
    fun kidsModeAndMissingChannelsLeaveMessagesOut() {
        assertEquals(3L, Messages.next(list, emptyMap(), emptySet(), kids = true, booted = false, nowSec = now, hasChannel = all)?.message?.id)
        assertEquals(3L, Messages.next(list, emptyMap(), emptySet(), false, true, now) { false }?.message?.id)
    }

    @Test
    fun aRemindedEventComesBackWhenItBegins() {
        val p = Messages.next(list, mapOf(2L to 2, 3L to 1), setOf(2L), false, true, now + 700, hasChannel = all)!!
        assertEquals(2L, p.message.id)
        assertTrue(p.begun && p.reminded)
        assertNull(Messages.next(list, mapOf(2L to Messages.REMINDED, 3L to 1), setOf(2L), false, true, now + 700, hasChannel = all))
    }

    @Test
    fun aRepeatWaitsAnHourAndTheLeastSeenGoesFirst() {
        val many = Json.messages(JSONObject("""{"messages":[
              {"id":7,"kind":"recordatorio","title":"Factura","maxPerDay":3},
              {"id":8,"kind":"banner","title":"Mantenimiento","maxPerDay":3}]}"""), "http://tv.example")
        // Shown once a minute ago: the other one goes first, then nothing until the hour is up.
        assertEquals(8L, Messages.next(many, mapOf(7L to 1), emptySet(), false, true, now, mapOf(7L to now - 60), hasChannel = all)?.message?.id)
        assertNull(Messages.next(many, mapOf(7L to 1, 8L to 1), emptySet(), false, true, now, mapOf(7L to now - 60, 8L to now - 30), hasChannel = all))
        assertEquals(7L, Messages.next(many, mapOf(7L to 1, 8L to 1), emptySet(), false, true, now + 3600, mapOf(7L to now - 60, 8L to now - 30), hasChannel = all)?.message?.id)
    }

    @Test
    fun aSingleTimeMessageGoesFirstAndNeverComesBack() {
        val once = Json.messages(JSONObject("""{"messages":[
              {"id":7,"kind":"recordatorio","title":"Factura","maxPerDay":3},
              {"id":9,"kind":"recordatorio","title":"Corte programado","maxPerDay":1,"once":true}]}"""), "http://tv.example")
        assertTrue(once[1].once)
        assertEquals(9L, Messages.next(once, emptyMap(), emptySet(), false, true, now, hasChannel = all)?.message?.id)
        // Shown once, even another day (nothing counted today), it does not come again.
        assertEquals(7L, Messages.next(once, emptyMap(), emptySet(), false, true, now, done = setOf(9L), hasChannel = all)?.message?.id)
    }

    @Test
    fun aMessageWaitsForItsPictureButTheSwitchOnNoticeDoesNot() {
        val list = Json.messages(JSONObject("""{"messages":[
              {"id":4,"kind":"recordatorio","title":"Promo","maxPerDay":1,"once":true,"image":"/nodo/v1/imagenes/abc"},
              {"id":5,"kind":"anuncio","title":"Bienvenidos","maxPerDay":1,"image":"/nodo/v1/imagenes/def"}]}"""), "http://tv.example")
        val none: (TvMessage) -> Boolean = { false }
        // At start the notice opens even with its picture still on the way; the single-time card waits for its own.
        assertEquals(5L, Messages.next(list, emptyMap(), emptySet(), false, false, now, pictureReady = none, hasChannel = all)?.message?.id)
        assertNull(Messages.next(list, emptyMap(), emptySet(), false, true, now, pictureReady = none, hasChannel = all))
        assertEquals(4L, Messages.next(list, emptyMap(), emptySet(), false, true, now, hasChannel = all)?.message?.id)
        assertEquals("msg-abc", MessagePictures.file(java.io.File("/c"), list[0].image).name)
    }
}

class SseTest {
    @Test
    fun onlyEventLinesNameAnEvent() {
        assertEquals("mensajes", Sse.eventName("event: mensajes"))
        assertEquals("estado", Sse.eventName("event:estado"))
        assertNull(Sse.eventName(": ping"))
        assertNull(Sse.eventName("data: "))
        assertNull(Sse.eventName("retry: 5000"))
        assertNull(Sse.eventName("event: "))
    }
}
