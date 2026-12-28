package io.github.mynamearnav.lex.player.ui

import android.graphics.Rect
import android.view.SurfaceView
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import io.github.mynamearnav.lex.player.Playback
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** How large the film is on a screen: all of it with [zoom] 0, and no black left with 1. */
fun VideoSize.on(width: Int, height: Int, zoom: Float): IntSize {
    val w = if (this.width > 0) this.width * pixelWidthHeightRatio else 16f
    val h = if (this.height > 0) this.height.toFloat() else 9f
    val fit = min(width / w, height / h)
    val scale = fit + (max(width / w, height / h) - fit) * zoom
    return IntSize((w * scale).roundToInt(), (h * scale).roundToInt())
}

/** A box of the film's size in the middle. What sticks out is cut off. */
fun Modifier.asFilm(playback: Playback, zoom: () -> Float) = layout { measurable, constraints ->
    val size = playback.size.on(constraints.maxWidth, constraints.maxHeight, zoom())
    val placeable = measurable.measure(Constraints.fixed(size.width, size.height))
    layout(constraints.maxWidth, constraints.maxHeight) { placeable.place((constraints.maxWidth - size.width) / 2, (constraints.maxHeight - size.height) / 2) }
}

/** The film itself. A surface of its own saves power and shows HDR, which a texture doesn't. */
@OptIn(UnstableApi::class)
@Composable
fun VideoLayer(playback: Playback, zoom: () -> Float, moved: (Rect) -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val surface = remember { SurfaceView(context) }
    DisposableEffect(playback) {
        playback.exo.setVideoSurfaceView(surface)
        onDispose { playback.exo.clearVideoSurfaceView(surface) }
    }
    Box(modifier.fillMaxSize().clipToBounds(), Alignment.Center) {
        AndroidView({ surface }, Modifier.asFilm(playback, zoom).onGloballyPositioned { at ->
            val b = at.boundsInWindow()
            moved(Rect(b.left.roundToInt(), b.top.roundToInt(), b.right.roundToInt(), b.bottom.roundToInt()))
        })
    }
}
