package io.github.mynamearnav.lex.ui.detail

import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.Marks
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Person
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.UserData
import io.github.mynamearnav.lex.ui.common.facts
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.length
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

// Changes that the server hasn't confirmed yet

/** An episode also changes with its season and its show. */
fun Marks.onEpisode(e: Item, asked: Int): Item {
    val own = on(e, asked)
    if (all[e.id]?.takeIf { it.since > asked }?.played != null) return own
    val seen = listOf(e.parentId, e.showId).firstNotNullOfOrNull { id -> all[id]?.takeIf { it.since > asked }?.played } ?: return own
    return own.copy(userData = own.userData?.copy(played = seen, position = 0.0) ?: UserData(played = seen))
}

fun Marks.onSeason(s: Item, asked: Int): Item {
    if (all[s.id]?.takeIf { it.since > asked } != null) return on(s, asked)
    val seen = all[s.showId]?.takeIf { it.since > asked }?.played ?: return s
    return s.copy(unplayedCount = if (seen) 0 else s.childCount)
}

// Episodes

sealed interface EpisodeLine {
    data class Here(val item: Item) : EpisodeLine
    data class Missing(val episode: GuideEpisode) : EpisodeLine
}

/** A season's episodes with the missing ones slotted in by number. */
fun mergeSeason(episodes: List<Item>, missing: List<GuideEpisode>, season: Int): List<EpisodeLine> {
    val gone = ArrayDeque(missing.filter { it.season == season }.sortedBy { it.episode })
    return buildList {
        for (e in episodes) {
            while (gone.isNotEmpty() && gone.first().episode < e.episode) add(EpisodeLine.Missing(gone.removeFirst()))
            add(EpisodeLine.Here(e))
        }
        gone.forEach { add(EpisodeLine.Missing(it)) }
    }
}

/** The library's seasons, and those only the guide has. Those have no id, and no episodes that play. */
fun allSeasons(show: Item, have: List<Item>, missing: List<GuideEpisode>): List<Item> {
    val numbers = have.map { it.season }.toSet()
    val absent = missing.map { it.season }.distinct().filter { it > 0 && it !in numbers }.map { Item(kind = "season", showId = show.id, showTitle = show.title, season = it) }
    // Specials come last: they are nobody's first stop.
    return (have + absent).sortedBy { if (it.season == 0) Int.MAX_VALUE else it.season }
}

fun Item.seasonName() = title.ifEmpty { if (season == 0) "Specials" else "Season $season" }

/** Air dates are calendar days where the show was broadcast, so they aren't shifted into the phone's time zone. */
fun day(date: String): String? = runCatching { LocalDate.parse(date).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM)) }.getOrNull()

fun airs(e: GuideEpisode, today: LocalDate): String {
    val at = runCatching { LocalDate.parse(e.airDate) }.getOrNull() ?: return "Air date not announced"
    return if (at == today) "Airs today" else if (at < today) "Not in your library" else "Airs ${day(e.airDate)}"
}

/** 8 episodes, 3 left */
fun left(total: Int, unplayed: Int) = when {
    total == 0 -> "No episodes yet"
    unplayed == 0 -> if (total == 1) "1 episode, watched" else "$total episodes, all watched"
    unplayed >= total -> if (total == 1) "1 episode" else "$total episodes"
    else -> "$total episodes, $unplayed left"
}

// Facts under the title

fun Item.mainFacts(p: Preferences, seasons: Int, duration: Double): String = facts(
    if (isEpisode) day(premiere) else year.takeIf { it > 0 }?.toString(),
    duration.takeIf { isPlayable && it > 0 }?.let(::length),
    if (isShow && seasons > 0) (if (seasons == 1) "1 season" else "$seasons seasons") else null,
    contentRating,
    rating.takeIf { it > 0 && !isSpoiler(p) }?.let { String.format(Locale.getDefault(), "%.1f/10", it) },
)

private val crew = listOf("Director" to "Directed by", "Creator" to "Created by", "Writer" to "Written by", "Screenplay" to "Written by")

/** Who made it: "Directed by" with the names. */
fun List<Person>.makers(): List<Pair<String, List<String>>> =
    crew.mapNotNull { (role, words) -> filter { it.role == role }.map { it.name }.takeIf { it.isNotEmpty() }?.let { words to it } }
        .groupBy({ it.first }, { it.second }).map { (words, names) -> words to names.flatten().distinct() }

/** Everyone else, with their place in the whole list, which is what their picture goes by. */
fun List<Person>.players(): List<IndexedValue<Person>> = withIndex().filter { (_, p) -> crew.none { it.first == p.role } }

// Files

/** Versions as Lex orders them, best first, but the parts of a split film in theirs. */
fun List<MediaFile>.ordered() = if (inParts()) sortedBy { it.part } else this
fun List<MediaFile>.inParts() = size > 1 && all { it.part > 0 }

/** What Play plays: the chosen version, if it is still there and can be read. Another part is no substitute for a part. */
fun List<MediaFile>.pick(chosen: Long): MediaFile? {
    val from = if (inParts()) this else filter { !it.unreadable }.ifEmpty { this }
    return from.firstOrNull { it.id == chosen } ?: from.firstOrNull()
}

private fun MediaFile.size() = when {
    width == 0 && height == 0 -> null
    width >= 3200 || height >= 2000 -> "4K"
    width >= 1800 || height >= 1000 -> "1080p"
    width >= 1200 || height >= 700 -> "720p"
    width >= 900 || height >= 540 -> "576p"
    else -> "${height}p"
}

private val codecs = mapOf("h264" to "H.264", "hevc" to "HEVC", "av1" to "AV1", "vp9" to "VP9", "mpeg4" to "MPEG-4", "mpeg2video" to "MPEG-2", "vc1" to "VC-1")

/** 1080p HDR10 HEVC */
fun MediaFile.picture() = listOf(size(), hdr, codecs[vcodec] ?: vcodec.uppercase()).filter { !it.isNullOrEmpty() }.joinToString(" ")

/** What tells one version from another. */
fun MediaFile.versionName(all: List<MediaFile>): String {
    fun name(f: MediaFile) = facts(if (f.part > 0) "Part ${f.part}" else f.edition, f.picture())
    return name(this).takeIf { mine -> mine.isNotEmpty() && all.none { it.id != id && name(it) == mine } } ?: name.ifEmpty { "Version ${all.indexOf(this) + 1}" }
}

/** English 5.1, Spanish stereo */
fun MediaFile.sound(): String = audio.map { a ->
    listOf(Languages.name(a.language), when (a.channels) { 0 -> ""; 1 -> "mono"; 2 -> "stereo"; 6 -> "5.1"; 8 -> "7.1"; else -> "${a.channels} channels" })
        .filter { it.isNotEmpty() }.joinToString(" ").replaceFirstChar { it.uppercase() }
}.filter { it.isNotEmpty() }.distinct().joinToString(", ")

fun List<Stream>.languages(): String {
    val named = map { Languages.name(it.language) }.filter { it.isNotEmpty() }.distinct()
    return if (named.isEmpty() && isNotEmpty()) "Language not named" else named.joinToString(", ")
}
