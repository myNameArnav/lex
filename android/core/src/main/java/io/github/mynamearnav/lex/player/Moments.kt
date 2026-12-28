package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Segment
import kotlin.math.max

/** When during a title to offer what: skipping the intro or the credits, and the next episode. In seconds. */
class Moments(segments: List<Segment>, chapters: List<Chapter>, private val duration: Double, hasNext: Boolean, countdown: Int) {
    val intro: Segment? = segments.firstOrNull { it.kind == "intro" && it.end > it.start }
    val credits: Segment? = segments.firstOrNull { it.kind == "credits" && it.end > it.start } ?: named(chapters)

    /** When to offer what comes next. Null when nothing does. */
    val nextAt: Double? = when {
        !hasNext || duration <= 0 -> null
        credits != null -> credits.start
        else -> max(0.0, duration - max(20, countdown + 5))
    }

    /** What a skip button would skip at [t]. The credits only [withCredits]: an offered next episode is the better way on. */
    fun skippable(t: Double, withCredits: Boolean): Segment? =
        intro?.takeIf { t in it } ?: credits?.takeIf { withCredits && t in it }

    /** Where skipping leads. Credits that run to the end lead there, others to the scene after them. */
    fun after(s: Segment): Double = if (s.kind == "credits" && s.end >= duration - 5) duration else s.end

    private operator fun Segment.contains(t: Double) = t >= start - .5 && t < end - 1.5

    private fun named(chapters: List<Chapter>): Segment? {
        val i = chapters.indexOfFirst { duration > 0 && it.start > duration * .7 && CREDITS.containsMatchIn(it.title) }
        if (i < 0) return null
        val c = chapters[i]
        return Segment("credits", c.start, if (c.end > c.start) c.end else chapters.getOrNull(i + 1)?.start ?: duration)
    }

    private companion object { val CREDITS = Regex("credit|outro|\\bending|\\bed\\b", RegexOption.IGNORE_CASE) }
}

/** Runs down while the film plays, and tells once when it is over. */
class Countdown(seconds: Int) {
    var left = seconds.toDouble()
        private set

    /** @return whether the time is up */
    fun pass(seconds: Double): Boolean {
        left = max(0.0, left - seconds)
        return left == 0.0
    }
}

/** Adds up quick skips in one direction, to say "30 seconds" after three times ten. */
class SkipCounter(private val pause: Long = 900) {
    private var total = 0
    private var last = Long.MIN_VALUE / 2

    /** @param by seconds, negative for back. @return how far it has been so far, always positive */
    fun add(by: Int, now: Long): Int {
        val goesOn = now - last <= pause && (total > 0) == (by > 0)
        total = if (goesOn) total + by else by
        last = now
        return kotlin.math.abs(total)
    }

    /** Whether another tap would still add to it. */
    fun goesOn(now: Long) = now - last <= pause
}
