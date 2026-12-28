package io.github.mynamearnav.lex.player.ui

import android.util.TypedValue
import androidx.annotation.OptIn
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.SubtitleView
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.text.StyledText
import io.github.mynamearnav.lex.player.text.StyledView

/**
 * Subtitles, over the film and not over the black around it.
 * @param covered pixels at the bottom that the controls take
 * @param beside pixels that a list takes at the right
 * @param sample shows a line when there is none, to judge the look by
 */
@OptIn(UnstableApi::class)
@Composable
fun SubtitleLayer(playback: Playback, prefs: Preferences, zoom: () -> Float, covered: Int, beside: Int, sample: Boolean, modifier: Modifier = Modifier) = BoxWithConstraints(modifier.fillMaxSize()) {
    val density = LocalDensity.current
    val context = LocalContext.current
    val (width, height) = with(density) { maxWidth.roundToPx() to maxHeight.roundToPx() }
    val film = playback.size.on(width, height, zoom())
    val box = IntSize(minOf(film.width, width), minOf(film.height, height))
    // Upright, the film may be well above the controls.
    val lift = maxOf(0, covered - (height - box.height) / 2).toFloat()
    val raised by animateFloatAsState(if (lift > 0) lift / box.height + .02f else 0f, tween(200), label = "raised")
    // The film's height says little about how far away the eyes are. The screen's does.
    val text = with(density) { minOf(minOf(width, height) * .06f, 40.dp.toPx()) } * SubtitleLook.scale(prefs)
    val cues = playback.tracks.cues
    val (styled, plain) = remember(cues) { cues.map { StyledText.line(it) to it }.partition { it.first != null }.let { (a, b) -> a.mapNotNull { it.first } to b.map { it.second } } }
    val style = remember(prefs) { SubtitleLook.style(context, prefs) }
    val shown = if (sample && cues.isEmpty()) listOf(Cue.Builder().setText("This is how subtitles look.").build()) else plain

    Box(Modifier.align(Alignment.Center).size(with(density) { box.width.toDp() }, with(density) { box.height.toDp() }).padding(end = with(density) { maxOf(0, beside - (width - box.width) / 2).toDp() })) {
        AndroidView(::SubtitleView, Modifier.fillMaxSize()) { v ->
            v.setStyle(style)
            v.setFixedTextSize(TypedValue.COMPLEX_UNIT_PX, text)
            v.setBottomPaddingFraction(maxOf(SubtitleLook.bottom(prefs), raised))
            v.setCues(SubtitleLook.arrange(shown, prefs, raised))
        }
    }
    // Styled ones are placed on the picture itself, also where it sticks out.
    AndroidView(
        { StyledView(it).apply { setClock { playback.position() - playback.tracks.offset } } },
        Modifier.asFilm(playback, zoom).graphicsLayer { translationY = -raised * box.height * .8f },
    ) { v ->
        v.setVideoSize(playback.size.width, playback.size.height)
        v.setScale(SubtitleLook.scale(prefs) / .8f)
        v.show(styled)
    }
}
