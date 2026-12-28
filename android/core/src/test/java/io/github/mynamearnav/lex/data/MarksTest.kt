package io.github.mynamearnav.lex.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MarksTest {
    private val film = Item(id = 1, kind = "movie")
    private fun Marks.film(asked: Int = 0) = on(film, asked).userData ?: UserData()

    @Test fun `a refused change takes back only itself`() {
        val both = Marks().add(1, Mark(watchlist = true, call = 1)).add(1, Mark(favorite = true, call = 2))
        val one = both.refused(1, 1)
        assertEquals(UserData(favorite = true), one.film())
        assertEquals(UserData(), one.refused(1, 2).film())
        assertTrue(one.refused(1, 2).all.isEmpty())
    }

    @Test fun `a refused change leaves a newer one of the same kind`() {
        val marks = Marks().add(1, Mark(favorite = true, call = 1)).add(1, Mark(favorite = false, call = 2)).refused(1, 1)
        assertEquals(false, marks.of(1, 0)?.favorite)
    }

    @Test fun `an accepted change counts until newer data, one on its way always`() {
        val marks = Marks().add(1, Mark(watchlist = true, call = 1)).add(1, Mark(favorite = true, call = 2)).accepted(1, 1, 5)
        assertEquals(UserData(watchlist = true, favorite = true), marks.film(asked = 4))
        assertEquals(UserData(favorite = true), marks.film(asked = 5))
    }
}
