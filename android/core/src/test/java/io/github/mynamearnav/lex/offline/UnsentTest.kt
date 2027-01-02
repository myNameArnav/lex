package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.UserData
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class UnsentTest {
    @get:Rule val folder = TemporaryFolder()
    private val file by lazy { File(folder.root, "unsent.json") }

    @Test fun `waits through a restart of the app`() {
        Unsent(file).add(Progress(7, 1, 300.0, 200.0, 1000))
        assertEquals(Progress(7, 1, 300.0, 200.0, 1000), Unsent(file)[7])
    }

    @Test fun `only the latest counts, with the longest time it was watched`() {
        val unsent = Unsent(file)
        unsent.add(Progress(7, 1, 300.0, 200.0, 1000))
        unsent.add(Progress(7, 1, 250.0, 20.0, 2000))
        assertEquals(listOf(Progress(7, 1, 250.0, 200.0, 2000)), unsent.all.toList())
    }

    @Test fun `what came while it was sent still waits`() {
        val unsent = Unsent(file)
        val first = Progress(7, 1, 300.0, 200.0, 1000)
        unsent.add(first)
        unsent.add(Progress(7, 1, 310.0, 210.0, 2000))
        unsent.sent(first)
        assertEquals(310.0, unsent[7]!!.position, 0.0)
        unsent.sent(unsent[7]!!)
        assertTrue(Unsent(file).all.isEmpty())
    }

    @Test fun `a damaged file is an empty one, and a clock set back is now`() {
        file.writeText("[{")
        assertNull(Unsent(file)[7])
        assertEquals(0.0, Progress(7, 1, 1.0, 1.0, 5000).ago(4000), 0.0)
        assertEquals(1.5, Progress(7, 1, 1.0, 1.0, 5000).ago(6500), 0.0)
    }

    @Test fun `progress on its way isn't a download`() {
        val shelf = Shelf(folder.root)
        shelf.unsent.add(Progress(7, 1, 300.0, 200.0, 1000))
        assertTrue(shelf.read().isEmpty())
        assertEquals(300.0, Shelf(folder.root).unsent[7]!!.position, 0.0)
    }

    @Test fun `the server's news keep the files that are here, and progress it doesn't know`() {
        val here = Download(Detail(Item(id = 7, title = "Old", userData = UserData(position = 300.0)), files = listOf(MediaFile(id = 1))), pieces = listOf(Piece(1, 10, "a", true)), complete = true, hitch = Hitch.Gone)
        val news = Detail(Item(id = 7, title = "New", userData = UserData(position = 50.0)), files = listOf(MediaFile(id = 2)))
        val seen = here.seen(news, waits = false)
        assertEquals(listOf(1L), seen.detail.files.map { it.id })
        assertEquals("New" to 50.0, seen.item.title to seen.item.position)
        assertEquals(Hitch.None, seen.hitch)
        assertEquals(300.0, here.seen(news, waits = true).item.position, 0.0)
    }

    @Test fun `someone finishes it without a connection`() {
        val d = Download(Detail(Item(id = 7, kind = "movie", duration = 600.0)))
        assertEquals(200.0, d.at(200.0, false, 5).item.position, 0.0)
        val done = d.at(0.0, true, 6)
        assertTrue(done.item.watched)
        assertEquals(6, done.item.userData!!.lastPlayed)
    }
}
