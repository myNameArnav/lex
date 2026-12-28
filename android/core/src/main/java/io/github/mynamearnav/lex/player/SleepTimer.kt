package io.github.mynamearnav.lex.player

import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** Ends playback after a while, or with the title that is on. */
class SleepTimer(private val clock: () -> Long = SystemClock::elapsedRealtime) {
    /** When it ends, on the clock of [SystemClock.elapsedRealtime]. Null when it is off. */
    var until by mutableStateOf<Long?>(null)
        private set
    var atEnd by mutableStateOf(false)
        private set
    val on get() = atEnd || until != null

    fun set(minutes: Int) {
        atEnd = false
        until = clock() + minutes * 60_000L
    }

    fun endOfTitle() {
        until = null
        atEnd = true
    }

    fun off() {
        until = null
        atEnd = false
    }

    /** Milliseconds, or null without a time. */
    fun left(): Long? = until?.let { maxOf(0, it - clock()) }

    /** Gets quieter first. */
    fun volume(): Float = left()?.let { (it / FADE).toFloat().coerceIn(0f, 1f) } ?: 1f

    /** Its time ran out while nothing played. Whoever plays on now is awake. */
    fun forgetPassed() { if (left() == 0L) off() }

    private companion object { const val FADE = 8000.0 }
}
