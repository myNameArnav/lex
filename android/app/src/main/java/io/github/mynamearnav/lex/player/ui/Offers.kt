package io.github.mynamearnav.lex.player.ui

import io.github.mynamearnav.lex.ui.theme.OnArt
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Segment
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Stage
import io.github.mynamearnav.lex.player.UpNext
import io.github.mynamearnav.lex.player.shownTitle
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.MainButton
import io.github.mynamearnav.lex.ui.common.SecondButton
import io.github.mynamearnav.lex.data.isSpoiler
import io.github.mynamearnav.lex.data.number
import io.github.mynamearnav.lex.data.shownTitle
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.delay
import kotlin.math.ceil

/** What the film offers at the right moment: skipping a part, and the next episode. They stay put when the controls come and go. */
@Composable
fun Offers(playback: Playback, controls: Controls, prefs: Preferences, modifier: Modifier) = BoxWithConstraints(modifier.fillMaxSize()) {
    var skippable by remember { mutableStateOf<Segment?>(null) }
    LaunchedEffect(playback) { while (true) { skippable = playback.skippable(); delay(200) } }
    val free = controls.panel == null && controls.scrub == null && !controls.locked && playback.stage == Stage.On && !playback.stillThere
    // Above the seek bar also while that is hidden.
    val bar = with(LocalDensity.current) { controls.height.toDp() }
    val place = Modifier.align(Alignment.BottomEnd).padding(start = 24.dp, end = 24.dp, bottom = bar + 12.dp)
    val enter = fadeIn(tween(200)) + slideInVertically(tween(240)) { it / 6 }

    var segment by remember { mutableStateOf(Segment()) }
    skippable?.let { segment = it }
    AnimatedVisibility(free && skippable != null && playback.upNext == null, place, enter, fadeOut(tween(160))) {
        Button(
            { playback.skip(segment) }, Modifier.heightIn(min = 48.dp), shape = MaterialTheme.shapes.medium,
            colors = ButtonDefaults.buttonColors(OnArt.ink, OnArt.ground),
        ) { Text(if (segment.kind == "intro") "Skip intro" else "Skip credits") }
    }

    // On a phone on its side the card would cover the play button.
    val narrow = controls.shown && maxWidth > maxHeight && maxHeight < 560.dp
    var offer by remember { mutableStateOf<UpNext?>(null) }
    playback.upNext?.let { offer = it }
    AnimatedVisibility(free && playback.upNext != null, place, enter, fadeOut(tween(160))) { offer?.let { NextCard(it, narrow, prefs, playback::next, playback::declineNext) } }
}

@Composable
private fun NextCard(offer: UpNext, narrow: Boolean, prefs: Preferences, onPlay: () -> Unit, onCancel: () -> Unit) =
    Row(
        Modifier.widthIn(max = if (narrow) 236.dp else 420.dp).background(MaterialTheme.colorScheme.surfaceContainerLow, MaterialTheme.shapes.extraLarge).padding(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val next = offer.item
        AnimatedVisibility(!narrow, enter = fadeIn(tween(160)) + expandHorizontally(tween(200)), exit = fadeOut(tween(100)) + shrinkHorizontally(tween(200))) {
            Artwork(if (next.isSpoiler(prefs)) Images.safeWide(next, 480) else Images.wide(next, 480), next.number(), Modifier.padding(end = 12.dp).width(148.dp).aspectRatio(16 / 9f), MaterialTheme.shapes.medium)
        }
        Column(Modifier.weight(1f, fill = false)) {
            // Read out once, and not with every second.
            Column(Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
                Text("Up next", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text("${next.number()} · ${next.shownTitle(prefs)}", style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurface, maxLines = if (narrow) 1 else 2, overflow = TextOverflow.Ellipsis)
            }
            FlowRow(Modifier.padding(top = 4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                val left = offer.left
                Button(onPlay, Modifier.heightIn(min = 40.dp), shape = MaterialTheme.shapes.medium, colors = ButtonDefaults.buttonColors(Lex.colors.brand, Lex.colors.onBrand), contentPadding = ButtonDefaults.TextButtonContentPadding) {
                    // As wide as with two digits, so that Cancel doesn't move.
                    Box {
                        if (left != null) Text("Play in 00", Modifier.semantics { }, color = Color.Transparent, maxLines = 1, style = MaterialTheme.typography.labelLarge.tabular)
                        Text(if (left == null) "Play now" else "Play in ${ceil(left).toInt()}", maxLines = 1, style = MaterialTheme.typography.labelLarge.tabular)
                    }
                }
                TextButton(onCancel, colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onSurface)) { Text("Cancel", maxLines = 1) }
            }
        }
    }

/** Everything that stops the film, in words, and what can be done about it. */
@Composable
fun Interruptions(playback: Playback, item: Item?, prefs: Preferences, onClose: () -> Unit, modifier: Modifier) {
    val stage = playback.stage
    when {
        playback.stillThere -> Notice("Still watching?", item?.let { if (it.isEpisode) it.showTitle else it.title }, modifier) {
            MainButton("Keep watching", playback::next, icon = R.drawable.ic_play_fill)
            SecondButton("I’m done", onClose)
        }
        stage is Stage.Failed -> Notice(stage.title, stage.text, modifier, R.drawable.ic_triangle_alert) {
            if (stage.again) MainButton("Try again", playback::again)
            SecondButton("Close", onClose)
        }
        playback.offline -> Notice("Can’t reach your Lex server", "Playback continues once it’s back.", modifier, R.drawable.ic_wifi_off) { SecondButton("Close", onClose) }
        stage is Stage.Queued -> Notice(
            "Waiting for Lex", "Lex needs to convert this for your phone, but it’s busy with ${if (stage.limit == 1) "another video" else "${stage.limit} others"}. Yours starts as soon as there’s room.", modifier, R.drawable.ic_clock,
        ) { SecondButton("Close", onClose) }
        stage == Stage.Ended -> {
            val next = playback.now?.next
            Notice(if (next != null) "Finished" else item?.let { if (it.isEpisode) "That was the last episode" else it.shownTitle(prefs) } ?: "Finished", if (next != null || item == null || !item.isEpisode) null else item.showTitle, modifier) {
                if (next != null) MainButton(if (next.isEpisode) "Play ${next.number()}" else "Play next", playback::next, icon = R.drawable.ic_play_fill)
                SecondButton("Watch again", playback::again, icon = R.drawable.ic_rotate_ccw)
                if (next == null) MainButton("Done", onClose) else SecondButton("Close", onClose)
            }
        }
    }
}

@Composable
private fun Notice(title: String, text: String?, modifier: Modifier, icon: Int? = null, actions: @Composable () -> Unit) =
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = .84f)).then(modifier), Alignment.Center) {
        Column(Modifier.padding(horizontal = 32.dp).semantics { liveRegion = LiveRegionMode.Polite }, Arrangement.Center, Alignment.CenterHorizontally) {
            if (icon != null) {
                Icon(painterResource(icon), null, Modifier.size(28.dp), tint = Color.White.copy(alpha = .8f))
                Spacer(Modifier.height(12.dp))
            }
            Text(title, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineSmall, color = Color.White, textAlign = TextAlign.Center)
            if (text != null) Text(text, Modifier.padding(top = 4.dp).widthIn(max = 420.dp), style = MaterialTheme.typography.bodyLarge, color = Color.White.copy(alpha = .8f), textAlign = TextAlign.Center)
            FlowRow(Modifier.padding(top = 20.dp), Arrangement.spacedBy(12.dp, Alignment.CenterHorizontally), Arrangement.spacedBy(8.dp)) { actions() }
        }
    }
