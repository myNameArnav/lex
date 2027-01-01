package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Segment
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.TrackChoice.Found
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MomentsTest {
    private val intro = Segment("intro", 12.0, 37.0)
    private val credits = Segment("credits", 126.0, 146.0)

    @Test fun `intro shows from half a second before to a bit before its end`() {
        val m = Moments(listOf(credits, intro), emptyList(), 146.0, true, 10)
        assertNull(m.skippable(11.4, false))
        assertEquals(intro, m.skippable(11.5, false))
        assertEquals(intro, m.skippable(35.4, false))
        assertNull(m.skippable(35.5, false))
        assertEquals(37.0, m.after(intro), 0.0)
    }

    @Test fun `credits are only skipped when they don't lead to the next episode`() {
        val m = Moments(listOf(credits), emptyList(), 146.0, true, 10)
        assertEquals(126.0, m.nextAt!!, 0.0)
        assertNull(m.skippable(130.0, false))
        assertEquals(credits, m.skippable(130.0, true))
        assertEquals(146.0, m.after(credits), 0.0)
    }

    @Test fun `a scene after the credits isn't skipped`() {
        val m = Moments(listOf(Segment("credits", 600.0, 700.0)), emptyList(), 734.0, false, 10)
        assertEquals(700.0, m.after(m.credits!!), 0.0)
        assertNull(m.nextAt)
    }

    @Test fun `without credits the next one is offered before the end`() {
        assertEquals(980.0, Moments(emptyList(), emptyList(), 1000.0, true, 10).nextAt!!, 0.0)
        assertEquals(965.0, Moments(emptyList(), emptyList(), 1000.0, true, 30).nextAt!!, 0.0)
        assertNull(Moments(emptyList(), emptyList(), 0.0, true, 10).nextAt)
    }

    @Test fun `credits can come from a late chapter's name`() {
        val chapters = listOf(Chapter(0.0, 100.0, "Credits of old"), Chapter(100.0, 800.0, "Middle"), Chapter(800.0, 0.0, "End credits"), Chapter(900.0, 1000.0, "Scene"))
        val found = Moments(emptyList(), chapters, 1000.0, false, 10).credits!!
        assertEquals(800.0, found.start, 0.0)
        assertEquals(900.0, found.end, 0.0)
        assertNull(Moments(emptyList(), listOf(Chapter(800.0, 900.0, "Wedding night")), 1000.0, false, 10).credits)
        assertNull(Moments(emptyList(), listOf(Chapter(800.0, 900.0, "United")), 1000.0, false, 10).credits)
        assertEquals(800.0, Moments(emptyList(), listOf(Chapter(800.0, 900.0, "ED")), 1000.0, false, 10).credits!!.start, 0.0)
    }

    @Test fun `the countdown is up once`() {
        val c = Countdown(1)
        assertFalse(c.pass(.75))
        assertTrue(c.pass(.25))
        assertEquals(0.0, c.left, 0.0)
    }

    @Test fun `quick skips add up, and turning round starts over`() {
        val s = SkipCounter()
        assertEquals(10, s.add(10, 1000))
        assertEquals(20, s.add(10, 1500))
        assertTrue(s.goesOn(2400))
        assertEquals(30, s.add(10, 2400))
        assertEquals(10, s.add(-10, 2500))
        assertFalse(s.goesOn(3500))
        assertEquals(10, s.add(-10, 3500))
    }
}

class AutopilotTest {
    private fun prefs(vararg set: Pair<String, JsonPrimitive>) = Preferences(JsonObject(mapOf(*set)))
    private val next = Item(id = 2)
    private val moments = Moments(listOf(Segment("intro", 10.0, 40.0), Segment("credits", 900.0, 1000.0)), emptyList(), 1000.0, true, 5)

    @Test fun `counts down to the next title from its credits on`() {
        val a = Autopilot { prefs("countdown" to JsonPrimitive(5)) }
        assertNull(a.pass(890.0, 1.0, moments, next, false))
        assertNull(a.upNext)
        assertNull(a.pass(900.0, 1.0, moments, next, false))
        assertEquals(5.0, a.upNext!!.left!!, 0.0)
        repeat(4) { assertNull(a.pass(901.0 + it, 1.0, moments, next, false)) }
        assertEquals(Pilot.Move.Next, a.pass(905.0, 1.0, moments, next, false))
    }

    @Test fun `going back or declining takes the offer away`() {
        val a = Autopilot { prefs("countdown" to JsonPrimitive(5)) }
        a.pass(900.0, 1.0, moments, next, false)
        a.pass(500.0, 1.0, moments, next, false)
        assertNull(a.upNext)
        a.pass(900.0, 1.0, moments, next, false)
        a.decline()
        assertNull(a.pass(901.0, 1.0, moments, next, false))
        assertNull(a.upNext)
    }

    @Test fun `without autoplay the offer waits`() {
        val a = Autopilot { prefs("autoplayNext" to JsonPrimitive(false)) }
        repeat(60) { assertNull(a.pass(900.0 + it, 1.0, moments, next, false)) }
        assertNull(a.upNext!!.left)
    }

    @Test fun `skips the intro only once`() {
        val a = Autopilot { prefs("autoSkipIntro" to JsonPrimitive(true)) }
        assertEquals(40.0, (a.pass(10.0, 1.0, moments, next, false) as Pilot.Move.Jump).to, 0.0)
        assertNull(a.pass(10.0, 1.0, moments, next, false))
    }

    @Test fun `asks after four titles that nobody touched`() {
        val a = Autopilot { prefs() }
        repeat(4) { assertTrue(a.mayGoOn()); a.startOver(onItsOwn = true) }
        assertFalse(a.mayGoOn())
        assertTrue(a.asks)
        a.touched()
        assertTrue(a.mayGoOn())
    }
}

class TrackChoiceTest {
    private fun audio(i: Int, language: String, default: Boolean = false) = Stream(i, "audio", "aac", language = language, default = default)
    private fun text(i: Int, language: String, forced: Boolean = false, words: Boolean = true) = Stream(i, "subtitle", "subrip", language = language, forced = forced, textSub = words)

    @Test fun `audio follows the language, then the file`() {
        val all = listOf(audio(1, "jpn"), audio(2, "eng", true))
        assertEquals(1, TrackChoice.audio(all, "jpn")!!.index)
        assertEquals(2, TrackChoice.audio(all, "fre")!!.index)
        assertEquals(2, TrackChoice.audio(all, "")!!.index)
        assertNull(TrackChoice.audio(emptyList(), "eng"))
    }

    @Test fun `automatic subtitles come with foreign sound or when forced`() {
        val all = listOf(text(3, "eng"), text(4, "spa"))
        val w = Wishes(subLang = "eng", subMode = "auto")
        assertNull(TrackChoice.subtitle(all, audio(1, "eng"), w))
        assertEquals(3, TrackChoice.subtitle(all, audio(1, "jpn"), w)!!.index)
        assertNull("unknown sound", TrackChoice.subtitle(all, audio(1, ""), w))
        assertEquals(5, TrackChoice.subtitle(all + text(5, "eng", forced = true), audio(1, "eng"), w)!!.index)
    }

    @Test fun `always prefers full text over forced and pictures`() {
        val w = Wishes(subLang = "eng", subMode = "always")
        val all = listOf(text(2, "eng", forced = true), text(3, "eng", words = false), text(4, "eng"))
        assertEquals(4, TrackChoice.subtitle(all, audio(1, "eng"), w)!!.index)
        assertEquals(3, TrackChoice.subtitle(all.dropLast(1), audio(1, "eng"), w)!!.index)
        assertNull(TrackChoice.subtitle(listOf(text(2, "spa")), audio(1, "eng"), w))
        assertNull(TrackChoice.subtitle(all, audio(1, "eng"), w.copy(subMode = "off")))
    }

    @Test fun `complete subtitles come before signs and songs`() {
        val signs = Stream(index = 1, type = "subtitle", language = "eng", title = "Signs & Songs", textSub = true)
        val full = signs.copy(index = 2, title = "Full")
        assertEquals(full, TrackChoice.subtitle(listOf(signs, full), null, Wishes(subMode = "always")))
        assertEquals(signs, TrackChoice.subtitle(listOf(signs), null, Wishes(subMode = "always")))
        assertFalse(full.copy(title = "Designed for songbirds").partial)
    }

    @Test fun `a format Lex may not convert is said in plain words`() {
        val e = Refusal(409, "video must be transcoded (video codec hevc10 not supported) but transcoding is disabled")
        val said = Names.refusal(e, "TV")
        assertTrue(said, said.startsWith("This TV can’t show the video format of this title (HEVC)"))
        assertEquals("Can’t reach your Lex server.", Names.refusal(java.io.IOException(), "TV"))
    }

    @Test fun `choices are remembered as the web does`() {
        val w = Wishes(subLang = "eng", subMode = "auto")
        assertEquals("off", TrackChoice.remember(w, null).subMode)
        assertEquals(w.copy(subMode = "always", subLang = "spa"), TrackChoice.remember(w, text(1, "spa")))
        assertEquals(w, TrackChoice.remember(w, text(1, "eng", forced = true)))
        assertEquals("auto", TrackChoice.remember(w.copy(subMode = "off"), text(1, "eng", forced = true)).subMode)
    }

    @Test fun `the player's tracks are found by number, count or language`() {
        val all = listOf(audio(1, "eng"), audio(2, "ger"), audio(4, "eng"))
        assertEquals(listOf(1, 4), TrackChoice.match(all, listOf(Found("2", "en"), Found("0:5", "en"))).map { it?.index })
        assertEquals("numbers that say nothing", listOf(1, 2, 4), TrackChoice.match(all, listOf(Found("101", "en"), Found("102", "de"), Found("103", "en"))).map { it?.index })
        assertEquals("one was left out", listOf(2, 4), TrackChoice.match(all, listOf(Found("77", "de"), Found("78", "en"))).map { it?.index })
    }
}

class TrickplayTest {
    private val info = TrickplayInfo(5.0, 240, 100, 10, 10, 178, 1)

    @Test fun `finds the picture on its sheet`() {
        assertEquals(TrickplayInfo.Tile(1, 0, 0), info.at(0.0))
        assertEquals(TrickplayInfo.Tile(1, 240, 100), info.at(55.0))
        assertEquals(TrickplayInfo.Tile(1, 2160, 900), info.at(499.9))
        assertEquals(TrickplayInfo.Tile(2, 0, 0), info.at(500.0))
    }

    @Test fun `stays within what there is`() {
        assertEquals(info.at(177 * 5.0), info.at(99_999.0))
        assertEquals(info.at(0.0), info.at(-3.0))
        assertFalse(TrickplayInfo().usable)
    }
}
