package io.github.mynamearnav.lex.player

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences

/** Goes by what someone chose for Lex on the web and on phones: skips what they never watch, and counts down to the next episode. */
class Autopilot(private val prefs: () -> Preferences) : Pilot {
    override var upNext by mutableStateOf<UpNext?>(null)
        private set
    override var asks by mutableStateOf(false)
        private set
    /** The credits can only be skipped when they don't lead to the next episode. */
    override var declined by mutableStateOf(false)
        private set
    override val goesOn get() = prefs().autoplayNext
    /** Skipped once. Whoever goes back to it wants to see it. */
    private var introDone = false
    /** How often in a row playback went on without anybody touching anything. */
    private var untouched = 0

    override fun touched() { untouched = 0 }

    override fun introSkipped() { introDone = true }

    override fun decline() {
        upNext = null
        declined = true
    }

    /** For a new title. How long nobody touched anything goes on counting only with [onItsOwn]. */
    override fun startOver(onItsOwn: Boolean) {
        upNext = null
        asks = false
        declined = false
        introDone = false
        untouched = if (onItsOwn) untouched + 1 else 0
    }

    override fun mayGoOn(): Boolean {
        upNext = null
        asks = untouched >= PATIENCE
        return !asks
    }

    override fun pass(t: Double, passed: Double, moments: Moments, next: Item?, stay: Boolean): Pilot.Move? {
        val p = prefs()
        val intro = moments.intro
        if (p.autoSkipIntro && !introDone && intro != null && moments.skippable(t, false) === intro) {
            introDone = true
            return Pilot.Move.Jump(intro.end, "Skipped the intro")
        }
        val at = moments.nextAt
        if (at != null && next != null) {
            if (declined || stay) upNext = null
            else return lead(t, passed, at, next, p, moments.credits != null)
        } else if (p.autoSkipCredits && !declined) {
            val credits = moments.skippable(t, true)?.takeIf { it.kind == "credits" } ?: return null
            declined = true
            return Pilot.Move.Jump(moments.after(credits), "Skipped the credits")
        }
        return null
    }

    private fun lead(t: Double, passed: Double, at: Double, next: Item, p: Preferences, credits: Boolean): Pilot.Move? {
        val offered = upNext
        if (t < at - 1) upNext = null
        else if (offered != null) return if (offered.pass(passed)) Pilot.Move.Next else null
        else if (t >= at) {
            if (p.autoplayNext && p.autoSkipCredits && credits) return Pilot.Move.Next
            upNext = UpNext(next, if (p.autoplayNext) Countdown(p.countdown) else null)
        }
        return null
    }

    private companion object {
        /** Titles that play on by themselves before it asks. */
        const val PATIENCE = 4
    }
}
