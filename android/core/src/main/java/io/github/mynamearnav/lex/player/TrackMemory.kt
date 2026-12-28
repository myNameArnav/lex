package io.github.mynamearnav.lex.player

import android.content.Context
import androidx.core.content.edit
import io.github.mynamearnav.lex.data.AccountStore
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.lexJson
import kotlinx.serialization.Serializable
import java.util.Locale

/** The languages and timing someone chose for a film or show. They count for its next episodes, and nothing else. */
class TrackMemory(context: Context, private val account: AccountStore, private val prefs: () -> Preferences) : Choices {
    @Serializable
    private data class Saved(val audioLang: String? = null, val subLang: String? = null, val subMode: String? = null, val subOffset: Long = 0, val at: Long = 0)

    private val saved = context.getSharedPreferences("tracks", Context.MODE_PRIVATE)

    private fun key(item: Item) = account.current.value?.let { "${it.url} ${it.userId} ${if (item.showId > 0) item.showId else item.id}" }.orEmpty()
    private fun read(key: String) = saved.getString(key, null)?.let { runCatching { lexJson.decodeFromString<Saved>(it) }.getOrNull() } ?: Saved()

    override fun wishes(item: Item): Wishes {
        val p = prefs()
        val s = read(key(item))
        return Wishes(s.audioLang ?: p.audioLang, s.subLang ?: p.subLang ?: Languages.toLex(Locale.getDefault().language).ifEmpty { "eng" }, s.subMode ?: p.subMode, s.subOffset)
    }

    override fun heard(item: Item, before: Wishes, track: Stream, all: List<Stream>) = remember(item, before, before.copy(audioLang = track.language))
    override fun read(item: Item, before: Wishes, track: Stream?, shown: Stream?) = remember(item, before, TrackChoice.remember(before, track))
    override fun shifted(item: Item, before: Wishes, ms: Long) = remember(item, before, before.copy(subOffset = ms))

    /** Keeps only what differs from [before], so that the rest still follows the preferences. */
    private fun remember(item: Item, before: Wishes, now: Wishes): Wishes {
        val key = key(item)
        val s = read(key)
        saved.edit {
            putString(key, lexJson.encodeToString(Saved.serializer(), s.copy(
                audioLang = if (now.audioLang != before.audioLang) now.audioLang else s.audioLang,
                subLang = if (now.subLang != before.subLang) now.subLang else s.subLang,
                subMode = if (now.subMode != before.subMode) now.subMode else s.subMode,
                subOffset = now.subOffset, at = System.currentTimeMillis(),
            )))
            if (saved.all.size > MAX) saved.all.keys.sortedBy { read(it).at }.take(saved.all.size - MAX).forEach(::remove)
        }
        return now
    }

    private companion object { const val MAX = 300 }
}
