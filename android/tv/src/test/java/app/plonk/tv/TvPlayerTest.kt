package app.plonk.tv

import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.TrackChoice
import io.github.mynamearnav.lex.player.Wishes
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TvPlayerTest {
    private val lex = Wishes(audioLang = "jpn", subLang = "ger", subMode = "always")
    private val english = Stream(index = 2, type = "subtitle", language = "eng", textSub = true)
    private val signs = english.copy(index = 3, title = "Signs & Songs")
    private val forced = english.copy(index = 4, forced = true)
    private val spanish = english.copy(index = 5, language = "spa")

    @Test fun `what was chosen for Lex counts until something is chosen on the TV`() {
        assertEquals(lex, Settings.wishes(lex, null, null, false))
        // Empty is a choice too: each film's own language.
        assertEquals("", Settings.wishes(lex, "", null, false).audioLang)
    }

    @Test fun `languages are kept as the player names them and asked for as Lex does`() {
        val w = Settings.wishes(lex, "fr", "es", false)
        assertEquals(Wishes("fre", "spa", "always"), w)
        assertEquals(spanish, TrackChoice.subtitle(listOf(english, spanish), null, w))
    }

    @Test fun `off still shows the lines in another language, none doesn't`() {
        val sound = Stream(index = 1, type = "audio", language = "eng")
        val all = listOf(english, forced)
        assertEquals(forced, TrackChoice.subtitle(all, sound, Settings.wishes(lex, null, "off", false)))
        assertNull(TrackChoice.subtitle(all, sound, Settings.wishes(lex, null, "none", false)))
        assertNull(TrackChoice.subtitle(listOf(english), sound, Settings.wishes(lex, null, "en", true)))
    }

    @Test fun `picking signs and songs keeps to those, and off doesn't show them`() {
        val sound = Stream(index = 1, type = "audio", language = "eng")
        val all = listOf(english, signs)
        assertEquals(signs, TrackChoice.subtitle(all, sound, Settings.wishes(lex, null, "en", true)))
        assertNull(TrackChoice.subtitle(all, sound, Settings.wishes(lex, null, "off", false)))
    }

    @Test fun `subtitles for a moment say what was just said`() {
        assertEquals(spanish, transcript(listOf(english, spanish), "spa", "eng"))
        assertEquals(english, transcript(listOf(signs, english), "jpn", "eng"))
        assertNull(transcript(listOf(signs, forced, spanish), "jpn", "eng"))
    }

    @Test fun `goes back a little after a long break`() {
        assertEquals(listOf(0, 5, 10), listOf(59_000L, 60_000L, 600_000L).map(::rewind))
    }

    @Test fun `subtitles that are pictures keep their size beside a menu, as long as they fit`() {
        fun beside(b: Look.Box) = Look.resize(Look.widen(b, 0.5f), 1f, 0f)
        // Half as wide on half the screen.
        assertEquals(Look.Box(0.25f, 0.8f, 0.5f, 0.1f), beside(Look.Box(0.375f, 0.8f, 0.25f, 0.1f)))
        // Too wide, so it gets smaller without changing its shape.
        assertEquals(Look.Box(0f, 0.85f, 1f, 0.05f), beside(Look.Box(0f, 0.8f, 1f, 0.1f)))
    }

    private fun chapter(start: Long, title: String, end: Long = 0) = Chapter(start, end, title, Chapter.kind(title))

    @Test fun `chapters get an order and an end`() {
        val all = Chapter.tidy(listOf(chapter(90_000, "Credits"), chapter(0, "Intro"), chapter(30_000, "Scene 2"), chapter(200_000, "Beyond the end")), 100_000)
        assertEquals(listOf(30_000L, 90_000L, 100_000L), all.map { it.end })
        assertEquals(90_000L, Chapter.closing(all))
        assertTrue(all[0].skippable(all))
        // After the closing credits there is only the end.
        assertFalse(all[2].skippable(all))
        assertEquals(30_000L, Chapter.beside(all, 10_000, 1))
        assertEquals(0L, Chapter.beside(all, 31_000, -1))
    }

    @Test fun `a long opening is the first scene`() {
        assertEquals(Chapter.Kind.PLAIN, Chapter.tidy(listOf(chapter(0, "Opening"), chapter(400_000, "Two")), 900_000)[0].kind)
    }

    @Test fun `asks whether anyone is there after three titles and an hour and a half`() {
        val a = Attention()
        a.touched(0)
        assertFalse(a.movedOn(100 * 60_000L))
        assertFalse(a.movedOn(110 * 60_000L))
        assertTrue(a.movedOn(120 * 60_000L))
        a.touched(120 * 60_000L)
        assertFalse(a.movedOn(121 * 60_000L))
    }
}
