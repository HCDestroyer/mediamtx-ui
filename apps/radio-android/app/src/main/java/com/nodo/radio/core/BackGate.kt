package com.nodo.radio.core

/**
 * What the Back button does over a booth's page, which may have something of its own to close first. The page only
 * delays the way out, it never blocks it: with no answer in time, or pressed again and again, Back leaves.
 */
class BackGate(private val now: () -> Long) {
    private var asked = 0 // questions made, to know which one an answer is for
    private var waiting = false
    private var row = 0
    private var last = 0L

    /** A press. The number of the question to ask the page, or null to leave right away. */
    fun press(): Int? {
        val t = now()
        row = if (t - last < IN_A_ROW) row + 1 else 1
        last = t
        if (waiting || row >= PRESSES) {
            waiting = false // and an answer that comes later finds nobody waiting
            return null
        }
        waiting = true
        return ++asked
    }

    /** The page's answer to a question; true when it is time to leave. */
    fun answered(question: Int, closedSomething: Boolean): Boolean {
        if (!waiting || question != asked) return false // late: that press already did its part
        waiting = false
        return !closedSomething
    }

    /** The time for an answer is over; true when it is time to leave. */
    fun late(question: Int): Boolean = answered(question, false)

    companion object {
        /** How long the page has to answer. */
        const val WAIT = 600L
        private const val IN_A_ROW = 1500L
        /** A page needs two or three at most: close a window, close the menu, go to its first page. */
        private const val PRESSES = 5
    }
}
