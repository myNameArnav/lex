package io.github.mynamearnav.lex.player

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences

/** What playback does without being asked: skipping what someone never watches, and going on with the next episode. */
class Autopilot(private val prefs: () -> Preferences) {
    sealed interface Move {
        /** @param to in seconds */
        data class Jump(val to: Double, val words: String) : Move
        data object Next : Move
    }

    var upNext by mutableStateOf<UpNext?>(null)
        private set
    /** Asks whether someone is still there, instead of playing on. */
    var asks by mutableStateOf(false)
        private set
    /** The credits can only be skipped when they don't lead to the next episode. */
    var declined by mutableStateOf(false)
        private set
    /** Skipped once. Whoever goes back to it wants to see it. */
    private var introDone = false
    /** How often in a row playback went on without anybody touching anything. */
    private var untouched = 0

    /** Someone is there. */
    fun touched() { untouched = 0 }

    fun introSkipped() { introDone = true }

    fun decline() {
        upNext = null
        declined = true
    }

    /** For a new title. How long nobody touched anything goes on counting only with [onItsOwn]. */
    fun startOver(onItsOwn: Boolean = false) {
        upNext = null
        asks = false
        declined = false
        introDone = false
        untouched = if (onItsOwn) untouched + 1 else 0
    }

    /** @return whether to go on with the next title. If not, it asks first. */
    fun mayGoOn(): Boolean {
        upNext = null
        asks = untouched >= PATIENCE
        return !asks
    }

    /**
     * To be called over and over while the film plays.
     * @param t where it is, and [passed] the time since the last call, in seconds
     * @param stay whether it is to end with this title
     */
    fun pass(t: Double, passed: Double, moments: Moments, next: Item?, stay: Boolean): Move? {
        val p = prefs()
        val intro = moments.intro
        if (p.autoSkipIntro && !introDone && intro != null && moments.skippable(t, false) === intro) {
            introDone = true
            return Move.Jump(intro.end, "Skipped the intro")
        }
        val at = moments.nextAt
        if (at != null && next != null) {
            if (declined || stay) upNext = null
            else return lead(t, passed, at, next, p, moments.credits != null)
        } else if (p.autoSkipCredits && !declined) {
            val credits = moments.skippable(t, true)?.takeIf { it.kind == "credits" } ?: return null
            declined = true
            return Move.Jump(moments.after(credits), "Skipped the credits")
        }
        return null
    }

    private fun lead(t: Double, passed: Double, at: Double, next: Item, p: Preferences, credits: Boolean): Move? {
        val offered = upNext
        if (t < at - 1) upNext = null
        else if (offered != null) return if (offered.pass(passed)) Move.Next else null
        else if (t >= at) {
            if (p.autoplayNext && p.autoSkipCredits && credits) return Move.Next
            upNext = UpNext(next, if (p.autoplayNext) Countdown(p.countdown) else null)
        }
        return null
    }

    private companion object {
        /** Titles that play on by themselves before it asks. */
        const val PATIENCE = 4
    }
}
