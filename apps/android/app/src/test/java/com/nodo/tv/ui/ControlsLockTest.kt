package com.nodo.tv.ui

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ControlsLockTest {
    private fun run(holdMs: Long, hideMs: Long, test: suspend CoroutineScope.(ControlsLock, () -> Boolean) -> Unit) = runBlocking {
        val scope = CoroutineScope(coroutineContext + kotlinx.coroutines.Job())
        var saved = false
        try {
            test(ControlsLock(false, { saved = it }, scope, { false }, holdMs, hideMs)) { saved }
        } finally {
            scope.cancel()
        }
    }

    private suspend fun ControlsLock.hidden() = withTimeout(5000) { hint.first { it == null } }

    @Test fun heldLongEnoughItUnlocksAndTheNoticeGoes() = run(50, 50) { lock, saved ->
        lock.lock()
        assertTrue(lock.locked.value && saved())
        lock.hold(true)
        assertTrue(lock.holding.value)
        withTimeout(5000) { lock.locked.first { !it } }
        assertFalse(saved())
        assertFalse(lock.holding.value)
        lock.hold(false) // the finger comes up after it unlocked: nothing else happens
        assertEquals("Controles desbloqueados", lock.hint.value)
        lock.hidden()
    }

    @Test fun letGoBeforeItStaysLockedAndTheNoticeGoes() = run(60_000, 50) { lock, saved ->
        lock.lock()
        lock.hold(true)
        delay(200)
        assertNotNull("the notice stays while it is held", lock.hint.value)
        lock.hold(false)
        assertFalse(lock.holding.value)
        lock.hidden()
        assertTrue(lock.locked.value && saved())
    }

    @Test fun aTouchElsewhereDoesNotDisturbTheHold() = run(60_000, 50) { lock, _ ->
        lock.lock()
        lock.hold(true)
        val words = lock.hint.value
        lock.show()
        delay(200)
        assertEquals(words, lock.hint.value)
        assertTrue(lock.holding.value)
    }

    @Test fun aTouchShowsHowToUnlockAndTheNoticeGoes() = run(50, 50) { lock, _ ->
        lock.lock()
        lock.hidden()
        lock.show()
        assertNotNull(lock.hint.value)
        lock.hidden()
        assertTrue(lock.locked.value)
    }
}
