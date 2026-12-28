package io.github.mynamearnav.lex.player.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Segment
import io.github.mynamearnav.lex.player.Names
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlin.math.abs

/** Everything along the film: how far it is, what is loaded, where chapters begin, and which parts are intro and credits. */
@Composable
fun SeekBar(
    time: () -> Double, buffered: () -> Double, duration: Double, chapters: List<Chapter>, segments: List<Segment>,
    held: Boolean, onHold: (Double) -> Unit, onSeek: (Double) -> Unit, onCancel: () -> Unit, modifier: Modifier = Modifier,
) {
    val feel = LocalHapticFeedback.current
    val grown by animateFloatAsState(if (held) 1f else 0f, MaterialTheme.motionScheme.fastSpatialSpec(), label = "held")
    val hold by rememberUpdatedState(onHold)
    val seek by rememberUpdatedState(onSeek)
    val cancel by rememberUpdatedState(onCancel)
    val brand = Lex.colors.brand
    val now by rememberUpdatedState(time)
    // A screen reader says each change, so it hears of jumps, and otherwise only now and then.
    var spoken by remember { mutableDoubleStateOf(time()) }
    LaunchedEffect(Unit) {
        var last = now()
        snapshotFlow { now() }.collect {
            if (abs(it - last) > 2 || abs(it - spoken) >= 30) spoken = it
            last = it
        }
    }
    Canvas(
        modifier.fillMaxWidth().height(48.dp)
            .semantics {
                contentDescription = "Position"
                stateDescription = "${Names.spoken(spoken)} of ${Names.spoken(duration)}"
                progressBarRangeInfo = ProgressBarRangeInfo(spoken.toFloat(), 0f..duration.toFloat().coerceAtLeast(1f))
                setProgress { seek(it.toDouble()); true }
            }
            .pointerInput(duration, chapters) {
                if (duration <= 0) return@pointerInput
                awaitEachGesture {
                    val down = awaitFirstDown()
                    down.consume()
                    val edge = THUMB.toPx()
                    fun at(x: Float) = ((x - edge) / (size.width - 2 * edge)).coerceIn(0f, 1f) * duration
                    fun chapter(t: Double) = chapters.indexOfLast { it.start <= t }
                    var to = at(down.position.x)
                    hold(to)
                    val finished = horizontalDrag(down.id) {
                        it.consume()
                        val before = chapter(to)
                        to = at(it.position.x)
                        if (chapter(to) != before) feel.performHapticFeedback(HapticFeedbackType.SegmentTick)
                        hold(to)
                    }
                    if (finished) seek(to) else cancel()
                }
            },
    ) {
        if (duration <= 0) return@Canvas
        val edge = THUMB.toPx()
        val long = size.width - 2 * edge
        val thick = (4 + 4 * grown).dp.toPx()
        fun x(t: Double) = edge + (t / duration).coerceIn(0.0, 1.0).toFloat() * long
        track(edge, long, thick, chapters.drop(1).filter { it.start > 1 }.map { x(it.start) }) {
            val top = center.y - thick / 2
            fun part(from: Float, to: Float, colour: Color) = drawRect(colour, Offset(from, top), Size((to - from).coerceAtLeast(0f), thick))
            part(edge, edge + long, Color.White.copy(alpha = .24f))
            for (s in segments) part(x(s.start), x(s.end), Color.White.copy(alpha = .2f))
            part(x(time()), x(buffered()), Color.White.copy(alpha = .26f))
            part(edge, x(time()), brand)
        }
        drawCircle(brand, (6 + 4 * grown).dp.toPx(), Offset(x(time()), center.y))
    }
}

private val THUMB = 10.dp

/** Draws within a rounded line that has small gaps where chapters begin. */
private fun DrawScope.track(start: Float, long: Float, thick: Float, cuts: List<Float>, draw: DrawScope.() -> Unit) {
    val gap = 2.dp.toPx()
    val path = Path()
    var from = start
    for (cut in cuts + (start + long + gap / 2)) {
        val to = cut - gap / 2
        if (to > from) path.addRoundRect(RoundRect(Rect(from, center.y - thick / 2, to, center.y + thick / 2), CornerRadius(if (from == start || to >= start + long) thick / 2 else 1.dp.toPx())))
        from = cut + gap / 2
    }
    clipPath(path) { draw() }
}
