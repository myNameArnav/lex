package io.github.mynamearnav.lex.ui.library

import androidx.compose.runtime.Immutable
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Marks
import io.github.mynamearnav.lex.ui.common.ALL_LIBRARIES
import kotlinx.serialization.Serializable

enum class Sort(val label: String, val key: String, val descending: Boolean) {
    Added("Recently added", "latest", true),
    Name("A to Z", "title", false),
    Release("Release date", "premiere", true),
    Rating("Rating", "rating", true),
    Watched("Recently watched", "played", true),
    Random("Random", "random", false),
}

/** What to show of the library, and in which order. */
@Immutable @Serializable
data class Choice(
    /** 0 until it is known which there are. */
    val library: Long = 0, val sort: Sort = Sort.Added, val unwatched: Boolean = false, val genre: String? = null,
    /** Keeps a random order the same on every page. */
    val seed: Int = 0,
) {
    val filtered get() = unwatched || genre != null
    val filter get() = if (unwatched) "unplayed" else null
    val libraryId get() = library.takeIf { it != ALL_LIBRARIES }
}

/** How many titles are asked for at once. */
const val PAGE = 60

/** @param asked the repository's version it was asked for at */
class TitlePage(val items: List<Item>, val asked: Int)

/** A place in the grid. [item] is null while it is loading. @param at its place in the server's list */
@Immutable
data class Cell(val key: Any, val at: Int, val item: Item?)

/** A letter, and the place in the server's list of the first title that starts with it. */
@Immutable
data class Letter(val name: String, val at: Int)

/** The titles of a library as far as they are loaded. [total] is null until the first answer. */
@Immutable
data class Titles(val choice: Choice, val total: Int? = null, val pages: Map<Int, TitlePage> = emptyMap(), val letters: List<Letter> = emptyList()) {
    /**
     * One for every title, loaded or not, so the grid has its full height from the start. The list can
     * change on the server between two pages, so a title that comes twice is left out the second time.
     */
    fun cells(marks: Marks): List<Cell> {
        val cells = ArrayList<Cell>(total ?: 0)
        val seen = HashSet<Long>()
        for (at in 0 until (total ?: 0)) {
            val page = pages[at / PAGE]
            if (page == null) { cells += Cell("gap-$at", at, null); continue }
            val item = page.items.getOrNull(at % PAGE) ?: continue
            if (!seen.add(item.id)) continue
            val now = marks.on(item, page.asked)
            if (choice.unwatched && now.watched && !item.watched) continue
            cells += Cell(item.id, at, now)
        }
        return cells
    }
}

/** Lex counts titles by first letter: # for digits and signs, a to z, and ~ for other scripts, in this order. */
fun lettersOf(counts: Map<String, Int>): List<Letter> {
    var at = 0
    return (listOf("#") + ('a'..'z').map { "$it" } + "~").mapNotNull { key ->
        val count = counts[key] ?: 0
        if (count == 0) null else Letter(if (key == "~") "…" else key.uppercase(), at).also { at += count }
    }
}
