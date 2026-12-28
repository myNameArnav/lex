package io.github.mynamearnav.lex.ui.home

import io.github.mynamearnav.lex.data.HomeRow
import io.github.mynamearnav.lex.data.Marks

/**
 * The shelves with what someone just changed laid over them. A title whose change takes it off a
 * shelf is gone at once, and so is a shelf with nothing left on it.
 */
fun List<HomeRow>.with(marks: Marks, asked: Int): List<HomeRow> {
    if (marks.all.isEmpty()) return this
    return mapNotNull { row ->
        val items = row.items.mapNotNull { item ->
            val now = marks.on(item, asked)
            val mark = marks.all[item.id]?.takeIf { it.since > asked }
            val showWatched = marks.all[item.showId]?.takeIf { it.since > asked }?.played == true
            now.takeIf {
                when (row.id) {
                    "continue" -> now.position > 0 && !showWatched
                    "nextup" -> !now.watched && !showWatched
                    "watchlist" -> mark?.watchlist != false
                    "favorites" -> mark?.favorite != false
                    else -> true
                }
            }
        }
        if (items.isEmpty()) null else row.copy(items = items)
    }
}
