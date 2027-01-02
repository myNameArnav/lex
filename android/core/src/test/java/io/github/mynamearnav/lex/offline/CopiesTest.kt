package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.MediaInfo
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.player.TrackChoice
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CopiesTest {
    private val picture = Stream(0, "video", "hevc", width = 3840, height = 2160, hdr = "HDR10")
    private val dts = Stream(1, "audio", "dts", language = "eng", channels = 6)
    private val ac3 = Stream(2, "audio", "ac3", language = "eng", channels = 6)
    private val subs = Stream(3, "subtitle", "subrip", language = "ger", textSub = true)
    private val film = MediaFile(9, size = 4_000_000_000, duration = 3200.0, bitrate = 10_000_000, width = 3840, height = 2160, vcodec = "hevc", hdr = "HDR10", subtitles = listOf(subs), info = MediaInfo(listOf(picture, dts, ac3, subs)))
    private val fine = Verdict()
    private fun says(vararg kinds: String) = Verdict(causes = kinds.map(Verdict::Cause))

    @Test fun `the original, if it plays`() {
        assertEquals(Way(), film.way(0, fine, ac3, hears = true, converts = true))
        // It is over the limit away from home, or the server never sends originals to players.
        assertEquals(Way(), film.way(0, says("bitrate", "setting", "track"), ac3, hears = true, converts = true))
    }

    @Test fun `only what has to be is converted`() {
        assertEquals(Way(0, 1), film.way(0, says("audio"), dts, hears = false, converts = true))
        assertEquals(Way(0, 1), film.way(0, says("audio"), dts, hears = false, converts = false))
        assertEquals(Way(0, 2), film.way(0, says("container"), ac3, hears = true, converts = true))
        assertEquals(Way(8000, 2), film.way(0, says("video"), ac3, hears = true, converts = true))
        assertEquals(Way(1500, 2), film.way(1500, says("container", "video"), ac3, hears = true, converts = true))
        // Better a picture that may stutter than none.
        assertEquals(Way(), film.way(0, says("video"), ac3, hears = true, converts = false))
    }

    @Test fun `a smaller copy has to be smaller`() {
        assertEquals(Way(4000, 2), film.way(4000, fine, ac3, hears = true, converts = true))
        val small = film.copy(bitrate = 4_100_000)
        assertEquals(Way(), small.way(4000, fine, ac3, hears = true, converts = true))
        assertEquals(Way(0, 1), small.way(4000, fine, dts, hears = false, converts = true))
        assertEquals(Way(4000, -1), film.way(4000, fine, null, hears = true, converts = true))
        // Without a bitrate the size tells: 10 Mbit/s.
        assertTrue(film.copy(bitrate = 0).isLargerThan(8000))
        assertFalse(film.copy(bitrate = 0).isLargerThan(10_000))
    }

    @Test fun `another track in the same language will do`() {
        val hears = { s: Stream -> s.codec == "ac3" }
        assertEquals(ac3, TrackChoice.playable(listOf(dts, ac3), dts, hears))
        assertEquals(dts, TrackChoice.playable(listOf(dts, ac3.copy(language = "ger")), dts, hears))
        assertEquals(dts, TrackChoice.playable(listOf(dts, ac3.copy(title = "Director's commentary")), dts, hears))
        assertEquals(null, TrackChoice.playable(emptyList(), null, hears))
    }

    @Test fun `a copy has one sound, and its subtitles beside it`() {
        val now = film.copied(Piece(9, size = 400_000_000, kbps = 1500, audio = 1), Found(854, 480, 2, "aac"), listOf(subs))
        assertEquals(listOf("h264", "aac"), now.info!!.streams.map { it.codec })
        assertEquals(1, now.audio.single().index)
        assertEquals(2, now.audio.single().channels)
        assertEquals(listOf(480, 854, 400_000_000L, "", "h264", 1_000_000L), listOf(now.height, now.width, now.size, now.hdr, now.vcodec, now.bitrate))
        assertTrue(now.subtitles!!.single().external)
        // The picture stays as it is.
        val sound = film.copied(Piece(9, size = 3_900_000_000, kbps = 0, audio = 1), Found(3840, 2160, 6, "aac"), emptyList())
        assertEquals(listOf("hevc", "aac"), sound.info!!.streams.map { it.codec })
        assertEquals("HDR10", sound.hdr)
        assertEquals(emptyList<Stream>(), sound.subtitles)
    }

    @Test fun `what is asked for stays, and is thought over after a failure`() {
        val detail = Detail(Item(id = 4, kind = "movie"), files = listOf(film))
        val new = Download(detail, kbps = 1500)
        assertEquals(listOf(film), new.fresh(detail))
        val d = new.renewed(detail, mapOf(9L to Way(1500, 1)))
        assertEquals(Piece(9, kbps = 1500, audio = 1), d.pieces.single())
        assertEquals(d.pieces, d.copies)
        assertEquals(0, d.size)
        assertEquals(emptyList<MediaFile>(), d.fresh(detail))
        assertEquals(d, d.renewed(detail))
        assertEquals(emptyList<Piece>(), d.copy(hitch = Hitch.Refused).copies)
        assertEquals(listOf(film), d.copy(hitch = Hitch.Refused).again().fresh(detail))
        // An original that was begun goes on.
        val original = Download(detail, pieces = listOf(Piece(9, 10, "x")), hitch = Hitch.Refused)
        assertEquals("x", original.again().pieces.single().etag)
    }

    @Test fun `downloads from before are originals`() {
        val old = lexJson.decodeFromString<Download>("""{"detail":{"item":{"id":4}},"pieces":[{"file":9,"size":10,"etag":"x","done":true}],"complete":true}""")
        assertFalse(old.pieces.single().copied)
        assertTrue(old.ready)
    }
}
