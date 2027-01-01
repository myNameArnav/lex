package io.github.mynamearnav.lex.ui.account

import io.github.mynamearnav.lex.ui.common.ChoiceSheet
import io.github.mynamearnav.lex.player.ui.PlainSubtitles
import io.github.mynamearnav.lex.player.ui.SubtitleLook
import io.github.mynamearnav.lex.ui.theme.OnArt
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.SliderState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.PageInsets
import io.github.mynamearnav.lex.ui.common.Side
import kotlinx.serialization.json.JsonPrimitive
import kotlin.math.roundToInt

private enum class Look { Color, Background, Edge }

/** How subtitles look, on a picture that stays in view while they change. */
@Composable
fun SubtitlePage(onBack: () -> Unit) {
    val prefs = LocalPreferences.current
    val set = rememberSetter()
    var ask by rememberSaveable { mutableStateOf<Look?>(null) }
    val sizes = SubtitleLook.sizes.map { it.first }
    // While a finger is on a slider only the picture follows. The server hears of where it ends.
    val size = remember(prefs.subSize) { SliderState(sizes.indexOf(prefs.subSize).coerceAtLeast(0).toFloat(), sizes.size - 2, 0f..sizes.lastIndex.toFloat()) }
    val height = remember(prefs.subPos) { SliderState(prefs.subPos.toFloat().coerceIn(2f, 40f), trackRange = 2f..40f) }
    val shown = prefs.with("subSize", JsonPrimitive(sizes[size.value.roundToInt()])).with("subPos", JsonPrimitive(height.value.roundToInt()))

    BoxWithConstraints {
        // In landscape a picture that stayed, or a large one, would leave no room for anything else.
        val stays = maxHeight > 560.dp
        SettingsPage("Subtitle appearance", onBack, fixed = { if (stays) Preview(shown) }) {
            if (!stays) Preview(shown, 320.dp)
            Column(Modifier.padding(horizontal = Side).padding(top = 20.dp), Arrangement.spacedBy(12.dp)) {
                Setting("Size", SubtitleLook.sizes[size.value.roundToInt()].second, size) { set("subSize", JsonPrimitive(sizes[size.value.roundToInt()])) }
                Setting("Height", "${height.value.roundToInt()}%", height) { set("subPos", JsonPrimitive(height.value.roundToInt())) }
            }
            Column(Modifier.padding(top = 8.dp)) {
                ValueRow("Color", SubtitleColors.firstOrNull { it.value == prefs.subColor }?.label ?: "White", end = { Swatch(prefs.subColor) }) { ask = Look.Color }
                RowLine()
                ValueRow("Background", if (prefs.subBg) SubtitleBackgrounds.firstOrNull { it.value == prefs.subBgOpacity }?.label ?: "${(prefs.subBgOpacity * 100).roundToInt()}%" else "None") { ask = Look.Background }
                RowLine()
                ValueRow("Edge", SubtitleEdges.firstOrNull { it.value == prefs.subEdge }?.label ?: "Automatic") { ask = Look.Edge }
            }
        }
    }

    val close = { ask = null }
    when (ask) {
        null -> Unit
        Look.Color -> ChoiceSheet("Color", SubtitleColors, prefs.subColor, close, { Swatch(it.value) }) { set("subColor", JsonPrimitive(it)) }
        Look.Background -> ChoiceSheet("Background", SubtitleBackgrounds, if (prefs.subBg) prefs.subBgOpacity else 0.0, close) {
            if (it > 0) set("subBgOpacity", JsonPrimitive(it))
            set("subBg", JsonPrimitive(it > 0))
        }
        Look.Edge -> ChoiceSheet("Edge", SubtitleEdges, prefs.subEdge, close) { set("subEdge", JsonPrimitive(it)) }
    }
}

@Composable
private fun Swatch(color: String) = Box(Modifier.size(24.dp).clip(CircleShape).background(Color(SubtitleLook.colour(color))).border(1.dp, MaterialTheme.colorScheme.outline, CircleShape))

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Setting(label: String, value: String, state: SliderState, onDone: () -> Unit) = Column {
    Row(Modifier.fillMaxWidth().clearAndSetSemantics {}, Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Text(label, style = MaterialTheme.typography.titleMedium)
        Text(value, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    Slider(state, { state.value = it }, Modifier.semantics { contentDescription = label; stateDescription = value }, onValueChangeFinished = onDone,
        thumb = { Box(Modifier.size(20.dp).background(MaterialTheme.colorScheme.primary, CircleShape)) },
        track = { SliderDefaults.Track(it, Modifier.height(4.dp), drawStopIndicator = null, drawTick = { _, _ -> }, thumbTrackGapSize = 0.dp, colors = SliderDefaults.colors(activeTrackColor = MaterialTheme.colorScheme.primary)) })
}

/** Something from the library in the background, because subtitles look different on a plain colour. */
@Composable
private fun Preview(prefs: Preferences, width: Dp = PageWidth) {
    val repository = LocalContext.current.graph.repository
    val picture by produceState<LexImage?>(null) { value = (repository.savedHome() ?: runCatching { repository.home() }.getOrNull())?.rows?.firstNotNullOfOrNull { row -> row.items.firstOrNull { it.isMovie } }?.let { Images.backdrop(it, 960) } }
    Box(
        Modifier.widthIn(max = width).windowInsetsPadding(PageInsets.only(WindowInsetsSides.End)).padding(horizontal = Side).padding(top = 4.dp)
            .fillMaxWidth().aspectRatio(16f / 9).clip(MaterialTheme.shapes.medium).background(OnArt.ground).clearAndSetSemantics { contentDescription = "Preview" },
        Alignment.BottomCenter,
    ) {
        AsyncImage(picture, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        // As large as on a whole screen, so in proportion larger than the player would draw it on this small one.
        PlainSubtitles(listOf(SubtitleLook.sample), prefs, with(LocalDensity.current) { 20.dp.toPx() } * SubtitleLook.scale(prefs), 0f)
    }
}
