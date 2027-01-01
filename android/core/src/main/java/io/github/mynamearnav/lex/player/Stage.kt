package io.github.mynamearnav.lex.player

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Extra
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile

/** Where playback is. What the film itself does while it is on is in [Playback]'s other fields. */
sealed interface Stage {
    data object Idle : Stage
    data object Starting : Stage
    /** Lex converts for others. This one starts by itself when it is its turn. */
    data class Queued(val limit: Int) : Stage
    data object On : Stage
    data object Ended : Stage
    /** @param again whether another try makes sense */
    data class Failed(val title: String, val text: String, val again: Boolean = true) : Stage
}

/** What is playing. Changes as a whole, apart from the plan. */
class Now(val item: Item, val detail: Detail, val file: MediaFile, val extra: Extra?, plan: Plan, val moments: Moments, val chapters: List<Chapter>) {
    var plan by mutableStateOf(plan)
    val next: Item? = if (extra == null) detail.next else null
    /** What Lex may hear of where this is. */
    fun reported(at: Double) = if (extra == null && detail.partAfter(file) != null) minOf(at, lastSafe(file.duration, moments.credits?.start)) else at
    /** The other cuts of a film, when there are some. */
    val versions get() = if (extra == null && !detail.isInParts()) detail.files.filter { !it.unreadable } else emptyList()
}

/** What comes next, and in how many seconds it starts by itself. Null when it waits to be asked. */
class UpNext(val item: Item, private val countdown: Countdown?) {
    var left by mutableStateOf(countdown?.left)
        private set

    /** @return whether to start it */
    fun pass(seconds: Double): Boolean {
        val over = countdown?.pass(seconds) == true
        left = countdown?.left
        return over
    }
}
