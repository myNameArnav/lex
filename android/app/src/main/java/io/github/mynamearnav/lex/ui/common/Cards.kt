package io.github.mynamearnav.lex.ui.common

import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil3.SingletonImageLoader
import coil3.compose.AsyncImage
import coil3.memory.MemoryCache
import coil3.request.ImageRequest
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.theme.Lex
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * A picture from the server. If there is none, its [name] in quiet letters.
 * @param meanwhile smaller sizes of it that may be in memory, to show until it is there. Artwork that flies from a card needs its card's.
 */
@Composable
fun Artwork(image: LexImage?, name: String, modifier: Modifier = Modifier, shape: Shape = MaterialTheme.shapes.medium, scale: ContentScale = ContentScale.Crop, meanwhile: List<LexImage> = emptyList(), over: @Composable BoxScope.() -> Unit = {}) {
    var missing by remember(image) { mutableStateOf(image == null) }
    Box(modifier.clip(shape).background(Lex.colors.placeholder)) {
        if (missing) Text(
            name, Modifier.align(Alignment.Center).padding(10.dp),
            style = MaterialTheme.typography.titleSmall, color = Lex.colors.faint, textAlign = TextAlign.Center, maxLines = 4, overflow = TextOverflow.Ellipsis,
        )
        else AsyncImage(if (meanwhile.isEmpty()) image else rememberRequest(image, meanwhile), null, Modifier.fillMaxSize(), contentScale = scale, onError = { missing = true })
        over()
    }
}

@Composable
private fun rememberRequest(image: LexImage?, meanwhile: List<LexImage>): ImageRequest {
    val context = LocalContext.current
    return remember(image, meanwhile) {
        val memory = SingletonImageLoader.get(context).memoryCache
        val base = context.graph.account.current.value?.url?.toHttpUrlOrNull()
        val key = meanwhile.firstNotNullOfOrNull { small -> base?.resolve(small.path)?.let { MemoryCache.Key(it.toString()) }?.takeIf { memory?.get(it) != null } }
        ImageRequest.Builder(context).data(image).placeholderMemoryCacheKey(key).build()
    }
}

/** How far along something is, along the bottom edge of its artwork. */
@Composable
fun BoxScope.ProgressLine(progress: Float) = Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(4.dp).background(Color.Black.copy(alpha = .55f))) {
    Box(Modifier.fillMaxWidth(progress.coerceAtLeast(.02f)).fillMaxHeight().background(Lex.colors.brand))
}

/** Watched, or how many episodes are left. */
@Composable
fun BoxScope.Badge(item: Item) {
    val quiet = Color(0xD90C0D10)
    if (item.watched) Icon(
        painterResource(R.drawable.ic_check), null,
        Modifier.align(Alignment.TopEnd).padding(6.dp).size(22.dp).background(quiet, CircleShape).padding(4.dp), tint = Color(0xFFE9EBF0),
    )
    else if (!item.isPlayable && item.unplayedCount > 0) Text(
        "${item.unplayedCount}",
        Modifier.align(Alignment.TopEnd).padding(6.dp).background(quiet, CircleShape).padding(horizontal = 8.dp, vertical = 3.dp),
        style = MaterialTheme.typography.labelSmall, color = Color(0xFFE9EBF0),
    )
}

/** Shrinks a little under a finger, so that a tap feels like one. */
@Composable
fun Modifier.pressable(source: MutableInteractionSource): Modifier {
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed) .965f else 1f, MaterialTheme.motionScheme.fastSpatialSpec(), label = "press")
    return graphicsLayer { scaleX = scale; scaleY = scale }
}

/** Tap to open, hold for options. */
@Composable
fun Modifier.card(source: MutableInteractionSource, tapLabel: String?, onClick: () -> Unit, onLongClick: () -> Unit): Modifier {
    val feel = LocalHapticFeedback.current
    return combinedClickable(source, null, onClickLabel = tapLabel, onLongClickLabel = "Options", onLongClick = { feel.performHapticFeedback(HapticFeedbackType.LongPress); onLongClick() }, onClick = onClick)
}

private fun Item.spoken() = when {
    watched -> "Watched"
    progress != null -> left().orEmpty()
    else -> ""
}

/**
 * A title as its poster. Give it a width.
 * @param shelf names where it is, for [sharedArt], such as "home/lib-1"
 */
@Composable
fun PosterCard(item: Item, shelf: String, modifier: Modifier = Modifier, detail: String? = null, onClick: ((String) -> Unit)? = null) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val source = remember { MutableInteractionSource() }
    val key = "$shelf/${item.id}"
    Column(
        modifier.pressable(source).card(source, "Open", { onClick?.invoke(key) ?: actions.open(item, key) }, { actions.options(item) })
            .semantics(mergeDescendants = true) { item.spoken().let { if (it.isNotEmpty()) stateDescription = it } },
    ) {
        Artwork(Images.poster(item), item.title, Modifier.sharedArt(key).fillMaxWidth().aspectRatio(2f / 3)) {
            OnCard {
                Badge(item)
                item.progress?.let { ProgressLine(it) }
            }
        }
        CardText(item.cardTitle(prefs), detail ?: item.cardDetail(prefs))
    }
}

/**
 * A title as a wide picture. Give it a width. Tapping it plays, as these are things to go on with.
 * Its options button leads to the rest.
 */
@Composable
fun WideCard(item: Item, shelf: String, modifier: Modifier = Modifier, onClick: ((String) -> Unit)? = null) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val source = remember { MutableInteractionSource() }
    val key = "$shelf/${item.id}"
    Column(
        modifier.pressable(source).card(source, if (onClick == null) "Play" else "Open", { onClick?.invoke(key) ?: actions.play(item) }, { actions.options(item) })
            .semantics(mergeDescendants = true) { item.spoken().let { if (it.isNotEmpty()) stateDescription = it } },
    ) {
        Artwork(if (item.isSpoiler(prefs)) Images.safeWide(item) else Images.wide(item), item.cardTitle(prefs), Modifier.sharedArt(key).fillMaxWidth().aspectRatio(16f / 9)) {
            OnCard {
                if (onClick == null) PlayMark(Modifier.align(Alignment.Center))
                Badge(item)
                item.progress?.let { ProgressLine(it) }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.weight(1f)) { CardText(item.cardTitle(prefs), item.cardDetail(prefs)) }
            IconAction(R.drawable.ic_ellipsis_vertical, "Options for ${item.cardTitle(prefs)}", { actions.options(item) }, tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** Says that a tap plays. */
@Composable
fun PlayMark(modifier: Modifier = Modifier) = Box(modifier.size(40.dp).background(Color(0xB30C0D10), CircleShape), Alignment.Center) {
    Icon(painterResource(R.drawable.ic_play_fill), null, Modifier.size(18.dp), tint = Color.White)
}

@Composable
private fun CardText(title: String, detail: String) = Column {
    Spacer(Modifier.height(8.dp))
    Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurface, maxLines = 1, overflow = TextOverflow.Ellipsis)
    Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
}
