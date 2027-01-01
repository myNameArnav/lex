package io.github.mynamearnav.lex.player.ui

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEvent
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs

/** What fingers on the film can do. */
interface PlayerGestures {
    fun tap()
    /** @param side -1 for back, 1 for forward */
    fun skip(side: Int)
    /** Whether a single tap at that side goes on adding to a skip. */
    fun skipping(side: Int): Boolean
    /** @return whether holding does anything now */
    fun hold(): Boolean
    fun release()
    /** @param by how much wider the fingers are than before */
    fun pinch(by: Float)
    fun pinched()
    /** @param side -1 for brightness, 1 for volume. @param by part of the height, up is positive */
    fun slide(side: Int, by: Float)
    fun slid()
    /** @param by pixels */
    fun pull(by: Float)
    /** @param speed pixels a second */
    fun pulled(speed: Float)
}

private enum class Doing { Nothing, Holding, Pinching, Sliding, Pulling, Ignoring }

/**
 * One detector for all of them, as they start alike. Leaves alone what starts at the edges, where
 * Android's own gestures are.
 */
@Composable
fun Modifier.playerGestures(g: PlayerGestures): Modifier {
    val to by rememberUpdatedState(g)
    val scope = rememberCoroutineScope()
    return pointerInput(Unit) {
        var waiting: Job? = null
        var lastTap = 0L
        var lastSide = 0
        awaitEachGesture {
            val down = awaitFirstDown()
            val start = down.position
            val edge = EDGE.toPx()
            val inside = start.y > edge && start.y < size.height - edge && start.x > edge / 2 && start.x < size.width - edge / 2
            val side = when { start.x < size.width * .36f -> -1; start.x > size.width * .64f -> 1; else -> 0 }
            var doing = Doing.Nothing
            var spread = 0f
            var last = start.y
            var lastAt = down.uptimeMillis
            var speed = 0f
            while (true) {
                val event = if (doing == Doing.Nothing) orLong(viewConfiguration.longPressTimeoutMillis - (lastAt - down.uptimeMillis)) else awaitPointerEvent()
                if (event == null) {
                    doing = if (to.hold()) Doing.Holding else Doing.Ignoring
                    continue
                }
                val finger = event.changes.firstOrNull { it.id == down.id } ?: event.changes.first()
                if (event.changes.count { it.pressed } > 1 && doing in setOf(Doing.Nothing, Doing.Pinching)) {
                    val now = event.calculateCentroidSize()
                    if (doing == Doing.Pinching && spread > 0) to.pinch(now / spread)
                    spread = now
                    doing = Doing.Pinching
                } else if (doing == Doing.Nothing) {
                    val (x, y) = finger.position - start
                    if (abs(x) > viewConfiguration.touchSlop || abs(y) > viewConfiguration.touchSlop) {
                        doing = if (!inside || abs(x) > abs(y)) Doing.Ignoring else if (side != 0) Doing.Sliding else Doing.Pulling
                        last = finger.position.y
                    }
                } else if (doing == Doing.Sliding) {
                    to.slide(side, (last - finger.position.y) / (size.height * .75f))
                    last = finger.position.y
                } else if (doing == Doing.Pulling) {
                    to.pull(finger.position.y - last)
                    val took = finger.uptimeMillis - lastAt
                    if (took > 0 && finger.pressed) speed = (finger.position.y - last) * 1000 / took
                    last = finger.position.y
                }
                lastAt = finger.uptimeMillis
                event.changes.forEach { it.consume() }
                // Only now, as a quick finger covers much of its way with the last event.
                if (event.changes.none { it.pressed }) break
            }
            when (doing) {
                Doing.Holding -> to.release()
                Doing.Pinching -> to.pinched()
                Doing.Sliding -> to.slid()
                Doing.Pulling -> to.pulled(speed)
                Doing.Ignoring -> {}
                Doing.Nothing -> {
                    val twice = side != 0 && side == lastSide && down.uptimeMillis - lastTap < viewConfiguration.doubleTapTimeoutMillis
                    lastTap = down.uptimeMillis
                    lastSide = side
                    if (twice || side != 0 && to.skipping(side)) {
                        waiting?.cancel()
                        to.skip(side)
                    } else if (side == 0) to.tap()
                    // At the sides a second tap may follow, and then the first shouldn't have done anything.
                    else waiting = scope.launch { delay(viewConfiguration.doubleTapTimeoutMillis - 40); to.tap() }
                }
            }
        }
    }
}

/** The next event, or null once the finger has rested for that long. */
private suspend fun AwaitPointerEventScope.orLong(millis: Long): PointerEvent? = if (millis <= 0) null else withTimeoutOrNull(millis) { awaitPointerEvent() }

private val EDGE = 32.dp
