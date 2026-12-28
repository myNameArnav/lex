package io.github.mynamearnav.lex.ui.home

import io.github.mynamearnav.lex.data.HomeRow
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Mark
import io.github.mynamearnav.lex.data.Marks
import io.github.mynamearnav.lex.data.UserData
import org.junit.Assert.assertEquals
import org.junit.Test

class HomeRowsTest {
    private val film = Item(id = 1, kind = "movie", duration = 100.0, userData = UserData(position = 10.0))
    private val episode = Item(id = 2, kind = "episode", showId = 9, duration = 100.0, userData = UserData(position = 10.0))
    private val rows = listOf(HomeRow("continue", items = listOf(film, episode)), HomeRow("nextup", items = listOf(Item(id = 3, kind = "episode", showId = 9))), HomeRow("watchlist", items = listOf(film)), HomeRow("lib-1", items = listOf(film)))

    private fun shown(vararg marks: Pair<Long, Mark>) = rows.with(Marks(marks.associate { (id, mark) -> id to listOf(mark) }), 0).associate { row -> row.id to row.items.map { it.id } }

    @Test fun `forgotten progress leaves only the shelf of things to go on with`() =
        assertEquals(mapOf("continue" to listOf(2L), "nextup" to listOf(3L), "watchlist" to listOf(1L), "lib-1" to listOf(1L)), shown(1L to Mark(position = 0.0, since = 1)))

    @Test fun `a title taken off the watchlist stays elsewhere`() =
        assertEquals(mapOf("continue" to listOf(1L, 2L), "nextup" to listOf(3L), "lib-1" to listOf(1L)), shown(1L to Mark(watchlist = false, since = 1)))

    @Test fun `a watched show takes its episodes along`() =
        assertEquals(mapOf("continue" to listOf(1L), "watchlist" to listOf(1L), "lib-1" to listOf(1L)), shown(9L to Mark(played = true, since = 1)))

    @Test fun `a mark the server knows of changes nothing`() = assertEquals(rows, rows.with(Marks(mapOf(1L to listOf(Mark(position = 0.0, since = 0)))), 0))
}
