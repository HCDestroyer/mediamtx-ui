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

class RemindersTest {
    @Test fun remindersToggleComeDueOnceAndExpire() {
        val now = 1_800_000_000L
        val r = GuideReminder("noticias", now + 3600, "Noticiero")
        val (on, set) = Reminders.toggle(emptyList(), r)
        assertTrue(set)
        val saved = Reminders.decode(Reminders.encode(on), now)
        assertEquals(listOf(r), saved)
        assertEquals(null, Reminders.due(saved, now, { true }))
        assertEquals(r, Reminders.due(saved, now + 3590, { true })) // 30 s before
        assertEquals(null, Reminders.due(saved, now + 3600, { it != "noticias" })) // the channel is gone
        assertTrue(Reminders.decode(Reminders.encode(saved), now + 3600 + 601).isEmpty()) // ten minutes after: gone
        val (off, still) = Reminders.toggle(saved, r)
        assertTrue(!still && off.isEmpty())
        assertTrue(Reminders.asMessage(r).id < 0)
        assertTrue(Reminders.decode("no es json", now).isEmpty())
    }

    @Test fun aChannelsWeekSplitsByDay() {
        val tz = java.util.TimeZone.getTimeZone("America/Guatemala")
        val c = java.util.Calendar.getInstance(tz).apply { set(2026, 11, 18, 22, 30, 0) }
        val now = c.timeInMillis / 1000
        val p = { h: Long, title: String -> Program(title, "", now + h * 3600, now + h * 3600 + 3600) }
        val days = GuideDays.split(listOf(Program("Antes", "", now - 7200, now - 3600), Program("Ahora", "", now - 1800, now + 1800), p(1, "Noche"), p(2, "Madrugada"), p(26, "Pasado")), now, tz)
        assertEquals(listOf(listOf("Ahora", "Noche"), listOf("Madrugada"), listOf("Pasado")), days.map { d -> d.map { it.title } })
    }
}
