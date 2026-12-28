package io.github.mynamearnav.lex.player.ui

import io.github.mynamearnav.lex.ui.theme.LexSheetCorner
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Turn
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.Side
import kotlin.math.roundToInt

/**
 * A list beside the film, or below it when the phone is upright. Part of the same window: a sheet in
 * one of its own would bring Android's bars back.
 */
@Composable
fun PanelLayer(playback: Playback, controls: Controls, prefs: Preferences, turned: Turn, onTurn: (Turn) -> Unit) = BoxWithConstraints(Modifier.fillMaxSize()) {
    val wide = maxWidth > maxHeight
    var last by remember { mutableStateOf(Panel.More) }
    controls.panel?.let { last = it }
    val spec = MaterialTheme.motionScheme.defaultSpatialSpec<IntOffset>()
    AnimatedVisibility(
        controls.panel != null, Modifier.align(if (wide) Alignment.CenterEnd else Alignment.BottomCenter),
        enter = if (wide) slideInHorizontally(spec) { it } else slideInVertically(spec) { it },
        exit = (if (wide) slideOutHorizontally(tween(180)) { it } else slideOutVertically(tween(180)) { it }) + fadeOut(tween(180)),
    ) {
        var down by remember { mutableFloatStateOf(0f) }
        val drag = rememberDraggableState { down = (down + it).coerceAtLeast(0f) }
        Surface(
            (if (wide) Modifier.fillMaxHeight().widthIn(max = 380.dp).fillMaxWidth() else Modifier.fillMaxWidth().widthIn(max = 560.dp).heightIn(max = this@BoxWithConstraints.maxHeight * .7f))
                .onSizeChanged { controls.beside = if (wide) it.width else 0 }.offset { IntOffset(0, down.roundToInt()) }.semantics { paneTitle = last.title },
            RoundedCornerShape(topStart = LexSheetCorner, topEnd = if (wide) 0.dp else LexSheetCorner, bottomStart = if (wide) LexSheetCorner else 0.dp), MaterialTheme.colorScheme.surfaceContainerLow,
        ) {
            Column(if (wide) Modifier.safe(WindowInsetsSides.End + WindowInsetsSides.Vertical) else Modifier.safe(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom)) {
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 56.dp)
                        .draggable(drag, Orientation.Vertical, enabled = !wide, onDragStopped = { v -> if (down > 160 || v > 1500) controls.panel = null; down = 0f })
                        .padding(start = if (controls.nested) 4.dp else Side, end = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (controls.nested) IconAction(R.drawable.ic_arrow_left, "Back", controls::back)
                    Text(last.title, Modifier.weight(1f).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
                    IconAction(R.drawable.ic_x, "Close", { controls.panel = null })
                }
                AnimatedContent(last, transitionSpec = { fadeIn(tween(160, 60)) togetherWith fadeOut(tween(60)) }, label = "panel") { panel ->
                    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(bottom = 16.dp)) { Contents(panel, playback, controls, prefs, turned, onTurn) }
                }
            }
        }
    }
}

@Composable
private fun ColumnScope.Contents(panel: Panel, playback: Playback, controls: Controls, prefs: Preferences, turned: Turn, onTurn: (Turn) -> Unit) = when (panel) {
    Panel.Tracks -> TracksPanel(playback, controls)
    Panel.More -> MorePanel(playback, controls, prefs, turned)
    Panel.Speed -> SpeedPanel(playback)
    Panel.Quality -> QualityPanel(playback)
    Panel.Sleep -> SleepPanel(playback, controls)
    Panel.Chapters -> ChaptersPanel(playback, controls)
    Panel.Look -> LookPanel(playback, prefs)
    Panel.Version -> VersionPanel(playback, controls)
    Panel.Turning -> TurningPanel(turned) { onTurn(it); controls.panel = null }
    Panel.Info -> InfoPanel(playback)
}

/** One of several to choose from. Rows keep room for the tick, so that choosing moves nothing. */
@Composable
fun Choice(name: String, detail: String?, chosen: Boolean, onChoose: () -> Unit) = Row(
    Modifier.fillMaxWidth().selectable(chosen, role = Role.RadioButton, onClick = onChoose).heightIn(min = 56.dp).padding(horizontal = Side, vertical = 8.dp),
    Arrangement.spacedBy(16.dp), Alignment.CenterVertically,
) {
    val ink = if (chosen) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface
    Column(Modifier.weight(1f)) {
        Text(name, style = MaterialTheme.typography.titleMedium, color = ink)
        if (!detail.isNullOrEmpty()) Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    Box(Modifier.size(24.dp)) { if (chosen) Icon(painterResource(R.drawable.ic_check), null, Modifier.fillMaxSize(), tint = ink) }
}

/** Leads to another list, and says what is chosen there. */
@Composable
fun Way(@DrawableRes icon: Int, name: String, value: String?, onClick: () -> Unit) = Row(
    Modifier.fillMaxWidth().clickable(onClick = onClick).heightIn(min = 56.dp).padding(horizontal = Side, vertical = 8.dp),
    Arrangement.spacedBy(16.dp), Alignment.CenterVertically,
) {
    Icon(painterResource(icon), null, Modifier.size(24.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    Text(name, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
    if (value != null) Text(value, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
fun Heading(text: String) = Text(text, Modifier.padding(start = Side, end = Side, top = 16.dp, bottom = 4.dp).semantics { heading() }, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
