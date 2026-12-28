package io.github.mynamearnav.lex.ui.detail

import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Mark
import io.github.mynamearnav.lex.data.Marks
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.MediaInfo
import io.github.mynamearnav.lex.data.Person
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.UserData
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.LocalDate

class TitleFactsTest {
    private fun episode(n: Int, id: Long = n.toLong()) = Item(id = id, kind = "episode", season = 1, episode = n, parentId = 50, showId = 60, duration = 100.0, userData = UserData(position = 20.0))

    @Test fun missingEpisodesGoWhereTheyBelong() {
        val lines = mergeSeason(listOf(episode(2), episode(4)), listOf(GuideEpisode(1, 5), GuideEpisode(1, 1), GuideEpisode(2, 3), GuideEpisode(1, 3)), 1)
        assertEquals(listOf(1, 2, 3, 4, 5), lines.map { when (it) { is EpisodeLine.Here -> it.item.episode; is EpisodeLine.Missing -> it.episode.episode } })
    }

    @Test fun seasonsOnlyTheGuideHasAreAddedAndSpecialsComeLast() {
        val all = allSeasons(Item(id = 60), listOf(Item(id = 1, season = 0), Item(id = 2, season = 1)), listOf(GuideEpisode(3, 1), GuideEpisode(3, 2), GuideEpisode(1, 9), GuideEpisode(0, 1)))
        assertEquals(listOf(1, 3, 0), all.map { it.season })
        assertEquals("Season 3", all[1].seasonName())
    }

    @Test fun anEpisodeChangesWithItsSeasonUntilTheServerKnows() {
        val marks = Marks(mapOf(50L to listOf(Mark(played = true, since = 4))))
        val marked = marks.onEpisode(episode(1), 3)
        assertEquals(true, marked.watched)
        assertEquals(0.0, marked.position, 0.0)
        assertEquals(false, marks.onEpisode(episode(1), 4).watched)
    }

    @Test fun anEpisodesOwnChangeCountsMoreThanItsShows() {
        val marks = Marks(mapOf(60L to listOf(Mark(played = true, since = 9)), 1L to listOf(Mark(played = false, since = 9))))
        assertEquals(false, marks.onEpisode(episode(1), 1).watched)
        assertEquals(true, marks.onEpisode(episode(2), 1).watched)
        assertEquals(0, marks.onSeason(Item(id = 50, kind = "season", showId = 60, childCount = 4, unplayedCount = 3), 1).unplayedCount)
    }

    @Test fun airDates() {
        val today = LocalDate.of(2026, 12, 28)
        assertEquals("Airs today", airs(GuideEpisode(airDate = "2026-12-28"), today))
        assertEquals("Not in your library", airs(GuideEpisode(airDate = "2026-12-27"), today))
        assertEquals("Air date not announced", airs(GuideEpisode(), today))
        assertEquals("Airs ${day("2027-01-03")}", airs(GuideEpisode(airDate = "2027-01-03"), today))
    }

    @Test fun picksAVersionThatCanBeRead() {
        val files = listOf(MediaFile(id = 1, unreadable = true), MediaFile(id = 2), MediaFile(id = 3))
        assertEquals(2L, files.pick(0)?.id)
        assertEquals(3L, files.pick(3)?.id)
        assertEquals(2L, files.pick(1)?.id)
        assertEquals(1L, files.take(1).pick(0)?.id)
        assertNull(emptyList<MediaFile>().pick(0))
    }

    @Test fun partsAreNoSubstituteForEachOther() {
        val files = listOf(MediaFile(id = 2, part = 2), MediaFile(id = 1, part = 1, unreadable = true)).ordered()
        assertEquals(listOf(1, 2), files.map { it.part })
        assertEquals(1L, files.pick(0)?.id)
    }

    @Test fun versionsAreToldApart() {
        val a = MediaFile(id = 1, edition = "Original", width = 1280, height = 720, vcodec = "h264", name = "a.mkv")
        val b = a.copy(id = 2, edition = "Short Cut", name = "b.mkv")
        val twin = b.copy(id = 3, name = "c.mkv")
        assertEquals("Original\u00a0· 720p H.264", a.versionName(listOf(a, b)))
        assertEquals("c.mkv", twin.versionName(listOf(a, b, twin)))
    }

    @Test fun makersAndPlayers() {
        val cast = listOf(Person("A", "Director"), Person("B", "Hero"), Person("C", "Writer"), Person("C", "Screenplay"), Person("D", "Director"))
        assertEquals(listOf("Directed by" to listOf("A", "D"), "Written by" to listOf("C")), cast.makers())
        assertEquals(listOf(1), cast.players().map { it.index })
    }

    @Test fun soundIsNamedOnce() {
        val file = MediaFile(info = MediaInfo(listOf(Stream(type = "audio", language = "eng", channels = 6), Stream(type = "audio", language = "eng", channels = 6), Stream(type = "audio", channels = 2))))
        assertEquals("English 5.1, Stereo", file.sound())
    }
}
