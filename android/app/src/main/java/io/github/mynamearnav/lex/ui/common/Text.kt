package io.github.mynamearnav.lex.ui.common

import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences
import kotlin.math.roundToInt

/** Parts of a line of facts. The spaces don't break, so that a dot never starts a line. */
fun facts(vararg parts: String?): String = parts.filter { !it.isNullOrEmpty() }.joinToString("\u00a0· ")

/** 1 h 52 min */
fun length(seconds: Double): String {
    val m = maxOf(1, (seconds / 60).roundToInt())
    return when {
        m < 60 -> "$m min"
        m % 60 == 0 -> "${m / 60} h"
        else -> "${m / 60} h ${m % 60} min"
    }.replace(' ', '\u00a0')
}

/** 1:02:09 */
fun clock(seconds: Double): String {
    val s = maxOf(0, seconds.toLong())
    return if (s >= 3600) "%d:%02d:%02d".format(s / 3600, s / 60 % 60, s % 60) else "%d:%02d".format(s / 60, s % 60)
}

/** S1 E2, or S1 E2–3 for a double episode. */
fun Item.number(): String = "S$season\u00a0E$episode" + if (episodeEnd > episode) "–$episodeEnd" else ""

/** Whether an episode's name, description and still would give something away. */
fun Item.isSpoiler(p: Preferences) = p.hideSpoilers && isEpisode && !watched

fun Item.shownTitle(p: Preferences) = if (isSpoiler(p)) "Episode $episode" else title.ifEmpty { if (isEpisode) "Episode $episode" else "Untitled" }

/** The first line under a card. */
fun Item.cardTitle(p: Preferences) = if (isEpisode && showTitle.isNotEmpty()) showTitle else shownTitle(p)

/** The second. */
fun Item.cardDetail(p: Preferences): String = when {
    isEpisode -> facts(number(), left() ?: if (isSpoiler(p)) null else title)
    isMovie -> facts(year.takeIf { it > 0 }?.toString(), left() ?: duration.takeIf { it > 0 }?.let(::length))
    isShow -> facts(year.takeIf { it > 0 }?.toString(), if (unplayedCount in 1..<childCount) "$unplayedCount left" else null)
    else -> episodes(childCount)
}

/** 14 min left, when it was started. */
fun Item.left(): String? = progress?.let { "${length(duration - position)} left" }

fun episodes(n: Int) = if (n == 1) "1 episode" else "$n episodes"
