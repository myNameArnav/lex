package io.github.mynamearnav.lex.data

import androidx.compose.runtime.Immutable

/**
 * One change to a title. Data asked for at version [since] or later has it already; until the server
 * took it that is never.
 * @param call tells it from other changes to the same title
 */
data class Mark(
    val played: Boolean? = null, val watchlist: Boolean? = null, val favorite: Boolean? = null, val position: Double? = null,
    val since: Int = Int.MAX_VALUE, val call: Int = 0,
)

/** Every title's changes, oldest first. They are kept apart, so that one can be taken back without the others. */
@Immutable
data class Marks(val all: Map<Long, List<Mark>> = emptyMap()) {
    fun add(id: Long, mark: Mark) = with(id) { it + mark }
    fun refused(id: Long, call: Int) = with(id) { marks -> marks.filter { it.call != call } }
    fun accepted(id: Long, call: Int, version: Int) = with(id) { marks -> marks.map { if (it.call == call) it.copy(since = version) else it } }

    private fun with(id: Long, change: (List<Mark>) -> List<Mark>): Marks {
        val marks = change(all[id].orEmpty())
        return Marks(if (marks.isEmpty()) all - id else all + (id to marks))
    }

    /** What changed about a title since version [asked], taken together. Null when nothing did. */
    fun of(id: Long, asked: Int): Mark? = all[id]?.filter { it.since > asked }?.reduceOrNull { before, mark ->
        Mark(mark.played ?: before.played, mark.watchlist ?: before.watchlist, mark.favorite ?: before.favorite, mark.position ?: before.position)
    }

    /** @param asked the repository's version when the item was asked for */
    fun on(item: Item, asked: Int): Item {
        val mark = of(item.id, asked) ?: return item
        val data = item.userData ?: UserData()
        val seen = mark.played
        return item.copy(
            userData = data.copy(played = seen ?: data.played, watchlist = mark.watchlist ?: data.watchlist, favorite = mark.favorite ?: data.favorite, position = mark.position ?: data.position),
            unplayedCount = if (item.isPlayable || seen == null) item.unplayedCount else if (seen) 0 else item.childCount,
        )
    }
}
