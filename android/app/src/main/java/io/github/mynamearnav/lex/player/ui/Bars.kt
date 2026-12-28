package io.github.mynamearnav.lex.player.ui

import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.navigationBarsIgnoringVisibility
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.ButtonDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.edit
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Stage
import io.github.mynamearnav.lex.player.Turn
import io.github.mynamearnav.lex.player.shownTitle
import io.github.mynamearnav.lex.ui.common.clock
import io.github.mynamearnav.lex.ui.common.number
import io.github.mynamearnav.lex.ui.common.shownTitle

/** Where controls may be: clear of the camera, and of Android's own bar at the edge. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun Modifier.safe(sides: WindowInsetsSides = WindowInsetsSides.Horizontal + WindowInsetsSides.Vertical) = windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.navigationBarsIgnoringVisibility).only(sides))

/** Neutral, and only as dark as white text needs over a bright film. Below the subtitles, which stay bright. */
@Composable
fun Shade() = Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Color.Black.copy(alpha = .7f), .3f to Color.Black.copy(alpha = .4f), .6f to Color.Black.copy(alpha = .4f), 1f to Color.Black.copy(alpha = .8f))))

/** All the controls that come and go together. */
@Composable
fun Bars(playback: Playback, item: Item?, controls: Controls, prefs: Preferences, turned: Turn, onSmall: (() -> Unit)?, onClose: () -> Unit) {
    val scrubbing = controls.scrub != null
    Box(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().safe()) {
            // While someone looks for a place, only what helps with that is there.
            Fades(!scrubbing, Modifier.align(Alignment.TopCenter)) { Top(playback, item, controls, prefs, onSmall, onClose) }
            Fades(!scrubbing, Modifier.align(Alignment.Center)) { Middle(playback, controls, prefs) }
            Bottom(playback, controls, scrubbing, Modifier.align(Alignment.BottomCenter))
        }
    }
}

@Composable
private fun Fades(shown: Boolean, modifier: Modifier, content: @Composable () -> Unit) =
    AnimatedVisibility(shown, modifier, enter = fadeIn(tween(160)), exit = fadeOut(tween(120))) { content() }

@Composable
fun FilmButton(@DrawableRes icon: Int, label: String, onClick: () -> Unit, modifier: Modifier = Modifier) =
    IconButton(onClick, modifier.size(48.dp)) { Icon(painterResource(icon), label, Modifier.size(24.dp), tint = Color.White) }

@Composable
private fun Top(playback: Playback, item: Item?, controls: Controls, prefs: Preferences, onSmall: (() -> Unit)?, onClose: () -> Unit) =
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        FilmButton(R.drawable.ic_chevron_down, "Close", onClose)
        Column(Modifier.weight(1f).padding(horizontal = 8.dp)) {
            val extra = playback.now?.extra
            val (name, second) = when {
                item == null -> "" to null
                extra != null -> extra.shownTitle() to item.title
                item.isEpisode -> item.showTitle to "${item.number()} · ${item.shownTitle(prefs)}"
                else -> item.shownTitle(prefs) to null
            }
            Text(name, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleMedium, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (second != null) Text(second, style = MaterialTheme.typography.bodyMedium, color = Color.White.copy(alpha = .8f), maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (playback.stage == Stage.On) {
            FilmButton(R.drawable.ic_lock_open, "Lock the screen", { controls.locked = true; controls.shown = false })
            if (onSmall != null) FilmButton(R.drawable.ic_picture_in_picture_2, "Picture-in-picture", onSmall)
            FilmButton(R.drawable.ic_captions, Panel.Tracks.title, { controls.open(Panel.Tracks) })
            FilmButton(R.drawable.ic_ellipsis_vertical, Panel.More.title, { controls.open(Panel.More) })
        }
    }

@Composable
private fun Middle(playback: Playback, controls: Controls, prefs: Preferences) {
    if (playback.stage != Stage.On || !playback.visible) return
    Row(horizontalArrangement = Arrangement.spacedBy(44.dp), verticalAlignment = Alignment.CenterVertically) {
        Skip(R.drawable.ic_rotate_ccw, prefs.skipBack, "Back ${prefs.skipBack} seconds") { controls.touch(); playback.skip(-prefs.skipBack) }
        Box(Modifier.size(72.dp).clip(CircleShape).clickable(onClickLabel = if (playback.playing) "Pause" else "Play") { controls.touch(); playback.toggle() }, Alignment.Center) {
            // The buttons keep their places while it loads.
            if (playback.buffering && playback.playing) Waiting()
            else AnimatedContent(
                playback.playing, Modifier, { fadeIn(tween(120)) + scaleIn(tween(160), .8f) togetherWith fadeOut(tween(90)) + scaleOut(tween(120), .8f) }, label = "play",
            ) { on -> Icon(painterResource(if (on) R.drawable.ic_pause_fill else R.drawable.ic_play_fill), if (on) "Pause" else "Play", Modifier.size(48.dp), tint = Color.White) }
        }
        Skip(R.drawable.ic_rotate_cw, prefs.skipForward, "Forward ${prefs.skipForward} seconds") { controls.touch(); playback.skip(prefs.skipForward) }
    }
}

@Composable
private fun Skip(@DrawableRes icon: Int, seconds: Int, label: String, onClick: () -> Unit) =
    Box(Modifier.size(60.dp).clip(CircleShape).clickable(onClick = onClick).semantics { contentDescription = label }, Alignment.Center) {
        Icon(painterResource(icon), null, Modifier.size(40.dp), tint = Color.White)
        // Part of the icon, so it doesn't grow with the phone's text.
        val size = with(androidx.compose.ui.platform.LocalDensity.current) { 11.dp.toSp() }
        Text("$seconds", Modifier.padding(top = 2.dp).clearAndSetSemantics {}, style = MaterialTheme.typography.labelMedium.copy(fontSize = size, lineHeight = size), color = Color.White)
    }

@Composable
private fun Bottom(playback: Playback, controls: Controls, scrubbing: Boolean, modifier: Modifier) {
    val now = playback.now
    val saved = LocalContext.current.graph.settings.saved
    var remaining by remember { mutableStateOf(saved.getBoolean("timeLeft", true)) }
    val time by rememberTime(playback, true)
    val shown = { controls.scrub ?: time }
    val duration = playback.duration
    fun letGo() {
        controls.scrub = null
        playback.scrub(false)
    }
    // Another film, or picture-in-picture, takes the bar from under the finger, which then never lets go.
    DisposableEffect(now, duration) { onDispose { if (controls.scrub != null) letGo() } }
    Column(modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        Box(Modifier.padding(horizontal = 10.dp)) {
            controls.scrub?.let { t -> Preview(t, duration, playback.trickplay, now?.chapters?.takeIf { it.size > 1 }?.lastOrNull { it.start <= t }?.title, Modifier.padding(bottom = 4.dp)) }
        }
        Column(Modifier.onSizeChanged { controls.height = it.height }) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(clock(shown()), Modifier.padding(start = 10.dp).clearAndSetSemantics {}, style = MaterialTheme.typography.bodyMedium.tabular, color = Color.White)
                if (playback.changing) Text("Changing…", Modifier.padding(start = 12.dp), style = MaterialTheme.typography.bodyMedium, color = Color.White.copy(alpha = .8f))
                Spacer(Modifier.weight(1f))
                val left = clock(duration - shown())
                Box(
                    Modifier.clip(MaterialTheme.shapes.small).clickable(onClickLabel = if (remaining) "Show the length" else "Show the time left") {
                        controls.touch()
                        remaining = !remaining
                        saved.edit { putBoolean("timeLeft", remaining) }
                    }.heightIn(min = 40.dp).padding(horizontal = 10.dp),
                    Alignment.Center,
                ) { if (duration > 0) Text(if (remaining) "−$left" else clock(duration), Modifier.semantics { contentDescription = if (remaining) "$left left" else "Length ${clock(duration)}" }, style = MaterialTheme.typography.bodyMedium.tabular, color = Color.White) }
            }
            SeekBar(
                shown, { playback.buffered() / 1000.0 }, duration, now?.chapters.orEmpty(), listOfNotNull(now?.moments?.intro, now?.moments?.credits),
                scrubbing,
                onHold = { t ->
                    if (controls.scrub == null) playback.scrub(true)
                    controls.scrub = t
                    playback.scrubTo(t)
                },
                onSeek = { t ->
                    playback.seek(t)
                    letGo()
                    controls.touch()
                },
                onCancel = ::letGo,
            )
            val next = now?.next
            if (next == null) Spacer(Modifier.height(8.dp))
            else Box(Modifier.fillMaxWidth().graphicsLayer { alpha = if (scrubbing) 0f else 1f }, Alignment.CenterEnd) {
                TextButton({ playback.next() }, colors = ButtonDefaults.textButtonColors(contentColor = Color.White)) {
                    Icon(painterResource(R.drawable.ic_skip_forward_fill), null, Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(if (next.isEpisode) "Next episode" else "Next")
                }
            }
        }
    }
}
