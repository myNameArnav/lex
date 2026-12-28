package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.Stream

/** What someone wants to hear and read. Languages as Lex names them, empty for the file's own. */
data class Wishes(val audioLang: String = "", val subLang: String = "eng", /** off, auto or always */ val subMode: String = "auto", /** milliseconds later */ val subOffset: Long = 0)

/** The same choices as Lex on the web (web/static/js/player/tracks.js). */
object TrackChoice {
    fun audio(tracks: List<Stream>, language: String): Stream? =
        tracks.firstOrNull { language.isNotEmpty() && it.language == language } ?: tracks.firstOrNull { it.default } ?: tracks.firstOrNull()

    fun subtitle(tracks: List<Stream>, audio: Stream?, wishes: Wishes): Stream? {
        val want = wishes.subLang
        fun full() = tracks.filter { it.language == want || it.language.isEmpty() }.let { all ->
            all.firstOrNull { it.textSub && !it.forced } ?: all.firstOrNull { !it.forced } ?: all.firstOrNull()
        }
        if (wishes.subMode == "off") return null
        if (wishes.subMode == "always") return full()
        val spoken = audio?.language.orEmpty()
        tracks.firstOrNull { it.forced && it.language.isNotEmpty() && (it.language == spoken || it.language == want) }?.let { return it }
        return if (want.isNotEmpty() && spoken.isNotEmpty() && spoken != want) full() else null
    }

    /** What to remember for the title once someone picked [track], or null for none. Forced ones only undo "off". */
    fun remember(now: Wishes, track: Stream?): Wishes = when {
        track == null -> now.copy(subMode = "off")
        track.forced -> if (now.subMode == "off") now.copy(subMode = "auto") else now
        else -> now.copy(subMode = "always", subLang = track.language.ifEmpty { now.subLang })
    }

    /** A track as the player knows it. */
    data class Found(val id: String?, val language: String?)

    /**
     * Which of the file's [streams] each of the player's tracks is. The player numbers them as the
     * container does, which is mostly one more than Lex's index. It also leaves out what it can't read.
     */
    fun match(streams: List<Stream>, found: List<Found>): List<Stream?> {
        val byNumber = found.map { f -> f.id?.substringAfterLast(':')?.toIntOrNull()?.let { n -> streams.firstOrNull { it.index == n - 1 && same(it, f) } } }
        if (byNumber.none { it == null } && byNumber.distinct().size == found.size) return byNumber
        if (streams.size == found.size) return streams
        var from = 0
        return found.map { f ->
            val i = (from..<streams.size).firstOrNull { same(streams[it], f) }
            if (i != null) from = i + 1
            i?.let(streams::get)
        }
    }

    private fun same(s: Stream, f: Found): Boolean {
        val theirs = f.language?.takeIf { it.isNotEmpty() && it != "und" } ?: return true
        return s.language.isEmpty() || s.language == "und" || Languages.toLex(theirs) == s.language
    }
}
