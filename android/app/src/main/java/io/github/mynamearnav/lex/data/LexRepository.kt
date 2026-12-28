package io.github.mynamearnav.lex.data

import android.content.Context
import android.util.LruCache
import androidx.compose.runtime.Immutable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext
import java.io.File

/**
 * Titles, and what someone did with them.
 *
 * A change shows at once on every screen: it goes into [marks], which screens lay over what the
 * server sent. Once the server has it, [version] goes up, and screens read their data again.
 * A screen notes the version it asked at, so a mark no longer counts once newer data has it.
 */
class LexRepository(context: Context, private val api: LexApi) {
    private val cache = File(context.cacheDir, "home.json")
    private val _marks = MutableStateFlow(Marks())
    val marks: StateFlow<Marks> = _marks
    private val _version = MutableStateFlow(0)
    /** Goes up when what the server has changed. Collect it to load again. */
    val version: StateFlow<Int> = _version

    private val seen = LruCache<Long, Item>(60)
    /** A title as its card showed it, so that its page has something to show at once. */
    fun seen(id: Long): Item? = seen[id]
    fun saw(item: Item) { seen.put(item.id, item) }

    /** Something else changed the server, such as playback. */
    fun changed() { _version.update { it + 1 } }

    /** The home page as it was last time, to show while the new one loads. */
    suspend fun savedHome(): Home? = withContext(Dispatchers.IO) { runCatching { lexJson.decodeFromString<Home>(cache.readText()) }.getOrNull() }

    suspend fun home(): Home {
        val text = api.home()
        return withContext(Dispatchers.Default) {
            lexJson.decodeFromString<Home>(text).also { withContext(Dispatchers.IO) { runCatching { cache.writeText(text) } } }
        }
    }

    suspend fun setPlayed(item: Item, on: Boolean) = mark(item.id, { it.copy(played = on, position = 0.0) }) { api.setPlayed(item.id, on) }
    suspend fun setWatchlist(item: Item, on: Boolean) = mark(item.id, { it.copy(watchlist = on) }) { api.setWatchlist(item.id, on) }
    suspend fun setFavorite(item: Item, on: Boolean) = mark(item.id, { it.copy(favorite = on) }) { api.setFavorite(item.id, on) }
    suspend fun forgetProgress(item: Item) = mark(item.id, { it.copy(position = 0.0) }) { api.forgetProgress(item.id) }

    /** Throws when the server doesn't accept it, after taking it back on screen. */
    private suspend fun mark(id: Long, change: (Mark) -> Mark, tell: suspend () -> Unit) {
        val before = _marks.value.all[id]
        _marks.update { it.put(id, change(it.all[id] ?: Mark()).copy(since = Int.MAX_VALUE)) }
        try {
            tell()
        } catch (e: Throwable) {
            _marks.update { it.put(id, before) }
            throw e
        }
        _marks.update { m -> m.all[id]?.let { m.put(id, it.copy(since = _version.value + 1)) } ?: m }
        changed()
    }

    fun clear() {
        cache.delete()
        seen.evictAll()
        _marks.value = Marks()
    }
}

/** What someone changed about a title. Data asked for at version [since] or later has it already. */
data class Mark(val played: Boolean? = null, val watchlist: Boolean? = null, val favorite: Boolean? = null, val position: Double? = null, val since: Int = 0)

@Immutable
data class Marks(val all: Map<Long, Mark> = emptyMap()) {
    fun put(id: Long, mark: Mark?) = Marks(if (mark == null) all - id else all + (id to mark))

    /** @param asked the repository's version when the item was asked for */
    fun on(item: Item, asked: Int): Item {
        val mark = all[item.id]?.takeIf { it.since > asked } ?: return item
        val data = item.userData ?: UserData()
        val seen = mark.played
        return item.copy(
            userData = data.copy(played = seen ?: data.played, watchlist = mark.watchlist ?: data.watchlist, favorite = mark.favorite ?: data.favorite, position = mark.position ?: data.position),
            unplayedCount = if (item.isPlayable || seen == null) item.unplayedCount else if (seen) 0 else item.childCount,
        )
    }
}
