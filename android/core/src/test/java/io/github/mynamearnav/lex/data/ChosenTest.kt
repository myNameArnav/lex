package io.github.mynamearnav.lex.data

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChosenTest {
    private fun prefs(vararg all: Pair<String, JsonPrimitive>) = Preferences(JsonObject(mapOf(*all)))
    private val on = JsonPrimitive(true)
    private val off = JsonPrimitive(false)

    @Test fun `a refused choice goes back, but not one made after it`() {
        val two = Chosen().set(1, "countdown", JsonPrimitive(5)).set(2, "countdown", JsonPrimitive(30))
        assertEquals(30, two.refused(1).accepted(2).shown.countdown)
        assertEquals(5, two.accepted(1).refused(2).shown.countdown)
        assertEquals(10, two.refused(1).refused(2).shown.countdown)
    }

    @Test fun `a refused choice leaves other keys alone`() =
        assertTrue(Chosen().set(1, "hideSpoilers", on).set(2, "autoSkipIntro", on).refused(2).shown.run { hideSpoilers && !autoSkipIntro })

    @Test fun `an older answer doesn't undo what was chosen since`() {
        val start = Chosen(prefs("hideSpoilers" to off))
        val asked = start.version
        val waiting = start.set(1, "hideSpoilers", on)
        assertTrue(waiting.received(prefs("hideSpoilers" to off), asked).shown.hideSpoilers)
        assertTrue(waiting.accepted(1).received(prefs("hideSpoilers" to off), asked).shown.hideSpoilers)
    }

    @Test fun `a newer answer counts`() {
        val done = Chosen().set(1, "hideSpoilers", on).accepted(1)
        assertFalse(done.received(prefs("hideSpoilers" to off), done.version).shown.hideSpoilers)
    }

    @Test fun `positions saved as words still count`() {
        assertEquals(5.0, prefs("subPos" to JsonPrimitive("low")).subPos, 0.0)
        assertEquals(18.0, prefs("subPos" to JsonPrimitive("high")).subPos, 0.0)
        assertEquals(10.0, prefs("subPos" to JsonPrimitive("normal")).subPos, 0.0)
        assertEquals(24.0, prefs("subPos" to JsonPrimitive(24)).subPos, 0.0)
        assertEquals(10.0, prefs().subPos, 0.0)
    }
}
