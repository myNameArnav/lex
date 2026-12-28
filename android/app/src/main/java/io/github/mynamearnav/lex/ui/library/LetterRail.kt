package io.github.mynamearnav.lex.ui.library

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.ui.common.endInset
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlin.math.roundToInt

/** The grid stays this far from the end, so that no poster lies below the letters. */
val RailWidth = 32.dp

/**
 * Letters along the edge to drag over, to get through a big library quickly.
 * @param at the place in the list that is at the top now
 */
@Composable
fun LetterRail(letters: List<Letter>, at: () -> Int, onPick: (Letter) -> Unit) = BoxWithConstraints(Modifier.padding(end = endInset()).fillMaxHeight(), Alignment.CenterEnd) {
    val feel = LocalHapticFeedback.current
    val pick by rememberUpdatedState(onPick)
    var held by remember { mutableStateOf<Int?>(null) }
    val here by remember(letters) { derivedStateOf { letters.indexOfLast { it.at <= at() }.coerceAtLeast(0) } }
    // Where not every letter fits, every second or third is written. All of them can still be reached.
    val step = (1..letters.size).firstOrNull { maxHeight / (letters.size / it + 1) >= 14.dp } ?: letters.size
    val cell = minOf(22.dp, maxHeight / letters.size)
    val size = with(LocalDensity.current) { 11.dp.toSp() }

    fun hold(index: Int) {
        if (held == index) return
        held = index
        feel.performHapticFeedback(HapticFeedbackType.SegmentTick)
        pick(letters[index])
    }
    Column(
        Modifier.width(RailWidth).systemGestureExclusion()
            .pointerInput(letters) {
                awaitEachGesture {
                    fun index(y: Float) = (y / this.size.height * letters.size).toInt().coerceIn(letters.indices)
                    awaitFirstDown().let { it.consume(); hold(index(it.position.y)) }
                    while (true) {
                        val change = awaitPointerEvent().changes.first()
                        change.consume()
                        if (!change.pressed) break
                        hold(index(change.position.y))
                    }
                    held = null
                }
            }
            .clearAndSetSemantics {
                contentDescription = "Go to a letter"
                stateDescription = letters[here].name
                progressBarRangeInfo = ProgressBarRangeInfo(here.toFloat(), 0f..letters.lastIndex.toFloat(), maxOf(0, letters.size - 2))
                setProgress { to -> pick(letters[to.roundToInt().coerceIn(letters.indices)]); true }
            },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        letters.forEachIndexed { i, letter ->
            Box(Modifier.size(RailWidth, cell), Alignment.Center) {
                val lit = i == (held ?: here)
                if (i % step == 0) Text(
                    letter.name, color = if (lit) MaterialTheme.colorScheme.primary else Lex.colors.faint,
                    style = MaterialTheme.typography.labelMedium.copy(fontSize = size, lineHeight = size), maxLines = 1, softWrap = false,
                )
            }
        }
    }
    // The letter under the finger, beside it, where it can be seen.
    val last = remember { mutableStateOf(0) }
    held?.let { last.value = it }
    AnimatedVisibility(held != null, Modifier.align(Alignment.TopEnd).offset(x = -RailWidth - 12.dp, y = (maxHeight - cell * letters.size) / 2 + cell * last.value + cell / 2 - 28.dp), enter = fadeIn(MaterialTheme.motionScheme.fastEffectsSpec()), exit = fadeOut(MaterialTheme.motionScheme.fastEffectsSpec())) {
        Box(Modifier.size(56.dp).background(MaterialTheme.colorScheme.inverseSurface, CircleShape), Alignment.Center) {
            Text(letters[last.value.coerceIn(letters.indices)].name, color = MaterialTheme.colorScheme.inverseOnSurface, style = MaterialTheme.typography.headlineSmall.copy(fontSize = with(LocalDensity.current) { 22.dp.toSp() }), maxLines = 1)
        }
    }
}
