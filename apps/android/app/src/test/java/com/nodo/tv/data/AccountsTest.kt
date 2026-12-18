package com.nodo.tv.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountsTest {
    private val nodo = SavedAccount("nodo", "Casa", "http://10.0.0.1:9990", token = "t1")
    private val xt = SavedAccount("xtream", "demo · tv.example", "http://tv.example", "demo", "secret")

    @Test
    fun savesAndReadsBack() {
        val list = Accounts.upsert(Accounts.upsert(emptyList(), nodo), xt)
        assertEquals(listOf(xt, nodo), Accounts.parse(Accounts.encode(list)))
    }

    @Test
    fun theSameAccountIsReplacedAndMovesFirst() {
        val list = Accounts.upsert(listOf(xt, nodo), nodo.copy(server = "http://10.0.0.1:9990/", token = "t2", name = ""))
        assertEquals(2, list.size)
        assertEquals("t2", list[0].token)
        assertEquals("Casa", list[0].name) // a save without a name keeps the old one
        // Another user on the same Xtream server is another account; on a Nodo server it is not.
        assertEquals(3, Accounts.upsert(list, xt.copy(user = "other")).size)
    }

    @Test
    fun removesAndSkipsBrokenEntries() {
        assertEquals(listOf(nodo), Accounts.remove(listOf(xt, nodo), xt.key))
        assertTrue(Accounts.parse("not json").isEmpty())
        assertEquals(1, Accounts.parse("""[{"kind":"nodo","server":"http://a"},{"kind":"x","server":"b"},{"kind":"xtream"}]""").size)
    }
}
