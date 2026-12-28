package io.github.mynamearnav.lex.player.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.layout
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.player.Trickplay
import io.github.mynamearnav.lex.data.clock
import io.github.mynamearnav.lex.ui.theme.Lex

/** What is at the place a finger points to: a picture if there is one, the time, and the chapter. */
@Composable
fun Preview(t: Double, duration: Double, trickplay: Trickplay?, chapter: String?, modifier: Modifier = Modifier) = Column(
    // Centred over the finger, but never off the bar.
    modifier.layout { measurable, constraints ->
        val p = measurable.measure(constraints.copy(minWidth = 0))
        layout(constraints.maxWidth, p.height) {
            val x = (t / duration.coerceAtLeast(1.0) * constraints.maxWidth).toInt() - p.width / 2
            p.place(x.coerceIn(0, maxOf(0, constraints.maxWidth - p.width)), 0)
        }
    },
    horizontalAlignment = Alignment.CenterHorizontally,
) {
    if (trickplay != null) {
        val info = trickplay.info
        val tile = info.at(t)
        SideEffect { for (n in listOf(tile.sheet, tile.sheet + 1, tile.sheet - 1)) trickplay.load(n) }
        val wide = 190.dp
        val shape = MaterialTheme.shapes.small
        // An upright film gets the same area.
        val ratio = info.height / info.width.toFloat()
        val size = if (ratio > 1) Modifier.size(wide * .6f, wide * .6f * ratio) else Modifier.size(wide, wide * ratio)
        Canvas(size.clip(shape).background(Lex.colors.placeholder).border(1.dp, Color.White.copy(alpha = .3f), shape)) {
            trickplay.sheet(tile.sheet)?.let {
                drawImage(it.asImageBitmap(), IntOffset(tile.x, tile.y), IntSize(info.width, info.height), dstSize = IntSize(this.size.width.toInt(), this.size.height.toInt()), filterQuality = FilterQuality.Medium)
            }
        }
    }
    Text(clock(t), Modifier.padding(top = 4.dp), style = MaterialTheme.typography.titleMedium.tabular, color = Color.White)
    if (chapter != null) Text(chapter, Modifier.widthIn(max = 220.dp), style = MaterialTheme.typography.bodySmall, color = Color.White.copy(alpha = .8f), maxLines = 1, overflow = TextOverflow.Ellipsis)
}
