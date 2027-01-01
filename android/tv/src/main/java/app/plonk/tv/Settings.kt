package app.plonk.tv

import android.content.Context
import androidx.annotation.OptIn
import androidx.core.content.edit
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.Choices
import io.github.mynamearnav.lex.player.Wishes
import io.github.mynamearnav.lex.player.partial
import io.github.mynamearnav.lex.player.wishes

/**
 * What someone chose on the TV, kept for every film. Until then, what they chose for Lex counts.
 * How subtitles look is in [Look].
 */
@OptIn(UnstableApi::class)
class Settings(c: Context, private val lex: () -> Preferences) : Choices {
    private val saved = c.getSharedPreferences("settings", Context.MODE_PRIVATE)

    /** Quieter loud scenes, and louder quiet ones. */
    var night
        get() = saved.getBoolean("night", false)
        set(on) = saved.edit { putBoolean("night", on) }
    /** Speech louder than the rest. */
    var voices
        get() = saved.getBoolean("voices", false)
        set(on) = saved.edit { putBoolean("voices", on) }
    /** Whether intros are skipped without asking. */
    var skips
        get() = if (saved.contains("skip")) saved.getBoolean("skip", false) else lex().autoSkipIntro
        set(on) = saved.edit { putBoolean("skip", on) }

    /** The same for credits with more of the film after them. */
    val skipsCredits get() = if (saved.contains("skip")) skips else lex().autoSkipCredits

    override fun wishes(item: Item) = wishes(lex().wishes(), saved.getString(AUDIO, null), saved.getString(SUBTITLES, null), saved.getBoolean(PARTIAL, false))

    override fun heard(item: Item, before: Wishes, track: Stream, all: List<Stream>): Wishes {
        // Whoever picks what the file would have played anyway wants other films to keep to their own language too.
        val own = track.index == (all.firstOrNull { it.default } ?: all.firstOrNull())?.index
        if (own) saved.edit { putString(AUDIO, "") }
        else if (known(track)) saved.edit { putString(AUDIO, tag(track)) }
        return before.copy(audioLang = wishes(item).audioLang)
    }

    override fun read(item: Item, before: Wishes, track: Stream?, shown: Stream?): Wishes {
        // Turning off the ones for the parts in another language leaves nothing.
        if (track == null) saved.edit { putString(SUBTITLES, if (shown?.forced == true) NONE else OFF); remove(PARTIAL) }
        else if (known(track)) saved.edit { putString(SUBTITLES, tag(track)); putBoolean(PARTIAL, track.partial) }
        return wishes(item).copy(audioLang = before.audioLang, subOffset = before.subOffset)
    }

    /** It belongs to one file, so the next one starts without it. */
    override fun shifted(item: Item, before: Wishes, ms: Long) = before.copy(subOffset = ms)

    companion object {
        private const val AUDIO = "audio"
        private const val SUBTITLES = "subtitles"
        private const val PARTIAL = "partial"
        /** In place of a language: no subtitles, except for the parts in another language than the film; or none at all. */
        private const val OFF = "off"
        private const val NONE = "none"

        /** @param audio a language, empty for each film's own, or null when nobody chose one */
        fun wishes(lex: Wishes, audio: String?, subtitles: String?, partial: Boolean): Wishes {
            val sound = lex.copy(audioLang = audio?.let(Languages::toLex) ?: lex.audioLang)
            return when (subtitles) {
                null -> sound
                OFF -> sound.copy(subMode = "forced")
                NONE -> sound.copy(subMode = "off")
                else -> sound.copy(subLang = Languages.toLex(subtitles), subMode = if (partial) "partial" else "always")
            }
        }

        private fun known(s: Stream) = s.language.isNotEmpty() && s.language != C.LANGUAGE_UNDETERMINED
        private fun tag(s: Stream): String = Util.normalizeLanguageCode(s.language)
    }
}
