package com.nodo.tv.data

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class UpdateTest {
    private val sum = "ab".repeat(32)

    @Test fun theStatusCarriesTheUpdateOnOffer() {
        val d = Json.device(JSONObject("""{"id":1,"code":"AB","state":"pendiente","app":{"package":"com.nodo.tv","versionCode":7,
            "versionName":"0.7.0","size":123,"sha256":"${sum.uppercase()}","url":"/nodo/v1/app.apk"}}"""))
        val u = d.app!!
        assertEquals("com.nodo.tv", u.pkg)
        assertEquals(7L, u.versionCode)
        assertEquals(sum, u.sha256) // compared in lower case with the downloaded file's hash
        assertNull(Json.device(JSONObject("""{"id":1,"code":"AB","state":"pendiente"}""")).app)
    }

    @Test fun onlyANewerVersionOfTheSameAppIsOffered() {
        val u = AppUpdate("com.nodo.tv", 7, "0.7.0", 123, sum, "/nodo/v1/app.apk")
        assertTrue(u.newerThan("com.nodo.tv", 6))
        assertFalse(u.newerThan("com.nodo.tv", 7))
        assertFalse(u.newerThan("com.nodo.tv", 8))
        assertFalse(u.newerThan("com.nodo.tv.debug", 6)) // a test build never takes the real app's update, nor the reverse
        assertFalse(u.copy(sha256 = "").newerThan("com.nodo.tv", 6))
    }
}
