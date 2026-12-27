package com.nodo.radio

import com.nodo.radio.core.BackGate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Back always gets out of the remote control, whatever its page does. */
class BackGateTest {
    private var now = 10_000L
    private val gate = BackGate { now }

    @Test fun thePageClosesWhatItHasOpenFirst() {
        val a = gate.press()!!
        assertFalse("it closed a window: stay", gate.answered(a, true))
        assertFalse("its time passes later, with nobody waiting", gate.late(a))
        now += 3000
        val b = gate.press()!!
        assertTrue("nothing left to close: leave", gate.answered(b, false))
    }

    @Test fun aPageThatDoesNotAnswer() {
        val a = gate.press()!!
        now += BackGate.WAIT
        assertTrue("the time is over", gate.late(a))
        assertFalse("and its answer, late, does nothing", gate.answered(a, false))
    }

    @Test fun pressedAgainWithoutAnAnswer() {
        val a = gate.press()!!
        now += 100
        assertNull("the second press leaves", gate.press())
        assertFalse("once", gate.late(a))
        assertFalse(gate.answered(a, false))
    }

    @Test fun aPageThatAlwaysSaysItClosedSomething() {
        var asked = 0
        while (true) {
            val q = gate.press() ?: break
            gate.answered(q, true)
            asked++
            now += 500
            assertTrue("it cannot hold the person", asked < 10)
        }
        assertEquals(4, asked)
        now += 5000
        assertNotNull("presses far apart start again", gate.press())
    }
}
