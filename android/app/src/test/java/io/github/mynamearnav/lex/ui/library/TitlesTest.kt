package io.github.mynamearnav.lex.ui.library

import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Mark
import io.github.mynamearnav.lex.data.Marks
import org.junit.Assert.assertEquals
import org.junit.Test

class TitlesTest {
    private fun page(vararg ids: Long, asked: Int = 0) = TitlePage(ids.map { Item(id = it, kind = "movie") }, asked)

    @Test fun `every title has a cell before it is loaded`() {
        val cells = Titles(Choice(), 130, mapOf(1 to page(*LongArray(PAGE) { 1000L + it }))).cells(Marks())
        assertEquals(130, cells.size)
        assertEquals(null, cells[59].item)
        assertEquals(1000L, cells[60].item?.id)
        assertEquals(null, cells[120].item)
        assertEquals(130, cells.map { it.key }.toSet().size)
    }

    @Test fun `a title that moved to the next page meanwhile is there once`() {
        val first = LongArray(PAGE) { it + 1L }
        val cells = Titles(Choice(), 62, mapOf(0 to page(*first), 1 to page(60, 61))).cells(Marks())
        assertEquals(61, cells.size)
        assertEquals(61, cells.last().at)
    }

    @Test fun `a watched title leaves the unwatched ones until newer data comes`() {
        val marks = Marks(mapOf(2L to listOf(Mark(played = true, since = 5))))
        fun ids(unwatched: Boolean, asked: Int) = Titles(Choice(unwatched = unwatched), 3, mapOf(0 to page(1, 2, 3, asked = asked))).cells(marks).map { it.item?.id }
        assertEquals(listOf(1L, 3L), ids(true, 4))
        assertEquals(listOf(1L, 2L, 3L), ids(false, 4))
        assertEquals(listOf(1L, 2L, 3L), ids(true, 5))
    }

    @Test fun `letters know where they start`() {
        assertEquals(listOf(Letter("#", 0), Letter("A", 2), Letter("C", 7), Letter("…", 8)), lettersOf(mapOf("c" to 1, "~" to 4, "a" to 5, "#" to 2)))
    }

    @Test fun `initials`() {
        assertEquals("AV", initials("Ada Moreno Vale"))
        assertEquals("P", initials("Pablo"))
        assertEquals("JD", initials("Jane (voice) Doe"))
        assertEquals("", initials(""))
    }
}
