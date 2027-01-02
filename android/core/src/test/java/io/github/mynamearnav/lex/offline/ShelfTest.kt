package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class ShelfTest {
    @get:Rule val folder = TemporaryFolder()
    private val film = Item(id = 4, kind = "movie", title = "Paper Lanterns")
    private fun detail(vararg files: MediaFile) = Detail(film, files = files.toList())

    @Test fun `downloads are still there next time`() {
        val shelf = Shelf(File(folder.root, "a-1"))
        val one = Download(detail(MediaFile(9, size = 100)), added = 2).renewed(detail(MediaFile(9, size = 100)))
        val two = Download(Detail(Item(id = 5, kind = "episode")), added = 1, hitch = Hitch.Space)
        shelf.write(one)
        shelf.write(two)
        shelf.video(4, 9).writeBytes(ByteArray(40))
        assertEquals(listOf(two, one), shelf.read())
        assertEquals(40, shelf.bytes(one))
        shelf.delete(4)
        assertEquals(listOf(two), shelf.read())
        assertFalse(shelf.of(4).exists())
    }

    @Test fun `a file the server replaced with another goes, with all that came with it`() {
        val shelf = Shelf(folder.root)
        val old = Download(Detail(film)).renewed(detail(MediaFile(9), MediaFile(19)))
        shelf.write(old)
        val kept = listOf(shelf.video(4, 19), shelf.subtitle(4, 19, 2, "vtt"), shelf.poster(4))
        val gone = listOf(shelf.video(4, 9), shelf.subtitle(4, 9, 2, "vtt"), File(shelf.fonts(4, 9).apply { mkdirs() }, "a.ttf"))
        (kept + gone).forEach { it.writeBytes(ByteArray(10)) }
        val now = old.renewed(detail(MediaFile(19)))
        shelf.tidy(now)
        assertEquals(kept, kept.filter { it.exists() })
        assertEquals(emptyList<File>(), gone.filter { it.exists() })
        assertEquals(1, shelf.read().size)
    }

    @Test fun `what nobody knows goes`() {
        val shelf = Shelf(folder.root)
        shelf.of(8).mkdirs()
        shelf.video(8, 1).writeBytes(ByteArray(10))
        assertEquals(emptyList<Download>(), shelf.read())
        assertFalse(shelf.of(8).exists())
    }

    @Test fun `the best version, the chosen one, or every part`() {
        val a = MediaFile(1, size = 10)
        val b = MediaFile(2, size = 20)
        assertEquals(listOf(1L), Download(Detail(film)).renewed(detail(a, b)).pieces.map { it.file })
        assertEquals(listOf(2L), Download(Detail(film), wanted = 2).renewed(detail(a, b)).pieces.map { it.file })
        val parts = Download(Detail(film)).renewed(detail(b.copy(part = 2), a.copy(part = 1)))
        assertEquals(listOf(1L, 2L), parts.pieces.map { it.file })
        assertEquals(30, parts.size)
    }

    @Test fun `what was begun goes on, unless its file is gone`() {
        val begun = Download(Detail(film), pieces = listOf(Piece(1, 10, "x")))
        assertEquals("x", begun.renewed(detail(MediaFile(1, size = 10))).pieces.single().etag)
        assertEquals(Piece(3, 30), begun.renewed(detail(MediaFile(3, size = 30))).pieces.single())
    }

    @Test fun `ready once the last piece and the subtitles are here`() {
        val d = Download(Detail(film), pieces = listOf(Piece(1, 10, "x", true), Piece(2, 10, "y")), complete = false)
        assertFalse(d.ready)
        assertFalse(d.with(Piece(2, 10, "y", true)).ready)
        assertTrue(d.with(Piece(2, 10, "y", true)).copy(complete = true).ready)
        assertFalse(Download(Detail(film), complete = true).ready)
    }

    @Test fun `how far it is`() {
        assertEquals(.5f, Moving(1, 50, 100).share)
        assertEquals(null, Moving(1, 50, 0).share)
    }
}
