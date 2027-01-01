package io.github.mynamearnav.lex.data

import android.content.Context
import android.util.LruCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext
import java.io.File
import java.util.concurrent.atomic.AtomicInteger

/**
 * Titles, and what someone did with them.
 *
 * A change shows at once on every screen: it goes into [marks], which screens lay over what the
 * server sent. Once the server has it, [version] goes up, and screens read their data again.
 * A screen notes the version it asked at, so a mark no longer counts once newer data has it.
 */
class LexRepository(context: Context, private val api: LexApi, account: AccountStore) {
    private val cache = HomeCache(File(context.cacheDir, "home.json")) { account.current.value?.signedInAt }
    private val _marks = MutableStateFlow(Marks())
    val marks: StateFlow<Marks> = _marks
    private val _version = MutableStateFlow(0)
    /** Goes up when what the server has changed. Collect it to load again. */
    val version: StateFlow<Int> = _version

    private val calls = AtomicInteger()

    private val seen = LruCache<Long, Item>(60)
    /** A title as its card showed it, so that its page has something to show at once. */
    fun seen(id: Long): Item? = seen[id]
    fun saw(item: Item) { seen.put(item.id, item) }

    /** Something else changed the server, such as playback. */
    fun changed() { _version.update { it + 1 } }

    /** The home page as it was last time, to show while the new one loads. */
    suspend fun savedHome(): Home? = withContext(Dispatchers.IO) { runCatching { cache.read()?.let { lexJson.decodeFromString<Home>(it) } }.getOrNull() }

    suspend fun home(): Home {
        val keep = cache.keeper()
        val text = api.home()
        val home = withContext(Dispatchers.Default) { lexJson.decodeFromString<Home>(text) }
        withContext(Dispatchers.IO) { keep(text) }
        return home
    }

    suspend fun setPlayed(item: Item, on: Boolean, position: Double = 0.0) = mark(item.id, Mark(played = on, position = position)) { api.setPlayed(item.id, on, position) }
    suspend fun setWatchlist(item: Item, on: Boolean) = mark(item.id, Mark(watchlist = on)) { api.setWatchlist(item.id, on) }
    suspend fun setFavorite(item: Item, on: Boolean) = mark(item.id, Mark(favorite = on)) { api.setFavorite(item.id, on) }
    suspend fun forgetProgress(item: Item) = mark(item.id, Mark(position = 0.0)) { api.forgetProgress(item.id) }

    /** Throws when the server doesn't accept it, after taking just this change back on screen. */
    private suspend fun mark(id: Long, change: Mark, tell: suspend () -> Unit) {
        val mark = change.copy(call = calls.incrementAndGet())
        _marks.update { it.add(id, mark) }
        try {
            tell()
        } catch (e: Throwable) {
            _marks.update { it.refused(id, mark.call) }
            throw e
        }
        _marks.update { it.accepted(id, mark.call, _version.value + 1) }
        changed()
    }

    fun clear() {
        cache.clear()
        seen.evictAll()
        _marks.value = Marks()
    }
}
