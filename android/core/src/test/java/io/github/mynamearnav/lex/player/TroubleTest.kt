package io.github.mynamearnav.lex.player

import androidx.media3.common.PlaybackException
import io.github.mynamearnav.lex.data.Stream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.EOFException
import java.io.IOException

class TroubleTest {
    private val io = PlaybackException.ERROR_CODE_IO_UNSPECIFIED

    @Test fun `a film that ends too early isn't a lost connection`() {
        assertTrue(Trouble.damaged(listOf(IOException(), EOFException())))
        assertFalse(Trouble.damaged(listOf(IOException())))
        assertEquals(Trouble.Unplayable, Trouble.of(0, io, damaged = true))
        assertEquals(Trouble.Away, Trouble.of(0, io, damaged = false))
        assertEquals(Trouble.Away, Trouble.of(0, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED, false))
        assertEquals(Trouble.Unplayable, Trouble.of(0, PlaybackException.ERROR_CODE_DECODING_FAILED, false))
    }

    @Test fun `a proxy without Lex behind it isn't an unplayable film, and a busy Lex isn't away`() {
        for (code in listOf(502, 504)) assertEquals(Trouble.Away, Trouble.of(code, PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS, false))
        assertEquals(Trouble.Busy, Trouble.of(503, PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS, false))
        assertEquals(Trouble.Stopped, Trouble.of(410, PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS, false))
        assertEquals(Trouble.Unplayable, Trouble.of(500, PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS, false))
    }

    @Test fun `seeking stays within the film, if its length is known`() {
        assertEquals(99.5, within(500.0, 100.0), 0.0)
        assertEquals(0.0, within(-5.0, 100.0), 0.0)
        assertEquals(500.0, within(500.0, 0.0), 0.0)
        assertEquals(0.0, within(3.0, .2), 0.0)
    }

    @Test fun `Lex doesn't hear of the end of a part`() {
        assertEquals(919.0, lastSafe(1000.0, null), 1e-9)
        assertEquals(1300.0 - 121, lastSafe(1300.0, null), 1e-9)
        assertEquals(7200.0 - 301, lastSafe(7200.0, null), 1e-9)
        assertEquals(797.0, lastSafe(1000.0, 800.0), 0.0)
        // Lex doesn't believe in credits that early either.
        assertEquals(919.0, lastSafe(1000.0, 100.0), 1e-9)
    }
}

class PlanTest {
    private val text = Stream(index = 1, type = "subtitle", codec = "subrip", textSub = true)
    private val disc = Stream(index = 2, type = "subtitle", codec = "dvd_subtitle")
    private val beside = Stream(index = 3, type = "subtitle", codec = "dvd_subtitle", external = true)

    @Test fun `pictures are only seen in an original, or drawn in`() {
        assertTrue(Plan(hls = false).shows(disc))
        assertFalse(Plan(hls = true).shows(disc))
        assertTrue(Plan(hls = true, burnSubs = true).shows(disc))
        assertFalse(Plan(hls = false).shows(beside))
        assertTrue(Plan(hls = true).shows(text))
    }
}

class SleepTimerTest {
    private var now = 0L
    private val timer = SleepTimer { now }

    @Test fun `it fades, and is loud again once it is off`() {
        timer.set(1)
        assertEquals(1f, timer.volume(), 0f)
        now = 56_000
        assertEquals(.5f, timer.volume(), 0f)
        timer.off()
        assertEquals(1f, timer.volume(), 0f)
    }

    @Test fun `one that ran out during a pause is forgotten, a running one isn't`() {
        timer.set(1)
        now = 59_000
        timer.forgetPassed()
        assertTrue(timer.on)
        now = 90_000
        timer.forgetPassed()
        assertFalse(timer.on)
    }
}
