package io.github.mynamearnav.lex.ui.detail

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.left
import io.github.mynamearnav.lex.data.number
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.Badge
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Placeholder
import io.github.mynamearnav.lex.ui.common.ProgressLine
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.pageHere
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.ui.common.sharedArt
import io.github.mynamearnav.lex.ui.downloads.DownloadMark
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.downloads.canDownload
import io.github.mynamearnav.lex.ui.downloads.downloadWord
import io.github.mynamearnav.lex.ui.downloads.rememberDownloadTap
import io.github.mynamearnav.lex.ui.theme.Lex
import io.github.mynamearnav.lex.ui.theme.LexCorner
import io.github.mynamearnav.lex.ui.theme.LexCornerShape

/**
 * The wide picture. [framed] beside other things; else it fills the top of the screen, with a fade
 * under the status bar, and one into the page.
 */
@Composable
fun Hero(page: TitlePage, modifier: Modifier, height: Dp, framed: Boolean) {
    val item = page.item
    val image = when {
        item.updatedAt == 0L -> null
        page.hidden -> if (item.showId > 0) Images.safeWide(item, 1280) else null
        item.isEpisode -> Images.wide(item, 1280)
        else -> Images.backdrop(item)
    }
    // Cards have it smaller. The still among a show's episodes is 480 wide, others 640.
    val meanwhile = remember(image, page.hidden) { if (image == null) emptyList() else listOf(640, 480).map { if (page.hidden) Images.safeWide(item, it) else Images.wide(item, it) } }
    val here = pageHere()
    // Leaves a card with its corners, and loses them on the way.
    val shape = if (framed) LexCornerShape else if (page.posterFlies || here.value == 1f) RectangleShape else RoundedCornerShape(LexCorner * (1 - here.value))
    val flies = if (page.posterFlies) Modifier else Modifier.sharedArt(page.art, if (framed) LexCorner else 0.dp)
    val back = MaterialTheme.colorScheme.background
    Box(modifier) {
        Artwork(image, "", flies.fillMaxWidth().height(height), shape, meanwhile = meanwhile) {
            if (!framed) Box(Modifier.fillMaxSize().graphicsLayer { alpha = if (page.posterFlies) 1f else here.value }) {
                Box(Modifier.fillMaxWidth().height(120.dp).background(Brush.verticalGradient(listOf(Color.Black.copy(alpha = .5f), Color.Transparent))))
                Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(height * .45f).background(Brush.verticalGradient(listOf(back.copy(alpha = 0f), back))))
            }
            if (!page.posterFlies && page.art != null) CardMarks(item, still = page.art.startsWith("title/")) { 1 - here.value }
        }
    }
}

/** What lay on the card, going away as its picture leaves it. */
@Composable
private fun CardMarks(item: Item, still: Boolean = false, alpha: () -> Float) = Box(Modifier.fillMaxSize().graphicsLayer { this.alpha = alpha() }) {
    if (still) StillMark()
    Badge(item)
    item.progress?.let { ProgressLine(it) }
}

/**
 * Poster, name and facts, the main button and the smaller ones.
 * @param over how far the poster reaches up over what is above
 * @param namePlaced told where the name ends in the window, in pixels
 */
@Composable
fun Head(page: TitlePage, width: Dp, loaded: Boolean, failed: Boolean, arriving: Modifier, over: Dp = 0.dp, posterWidth: Dp = 112.dp, namePlaced: (Float) -> Unit = {}) {
    val item = page.item
    val type = MaterialTheme.typography
    val name = page.name()
    val measurer = rememberTextMeasurer()
    val beside = width - Side * 2 - posterWidth - 16.dp
    // A long name gets the whole width, and smaller letters, instead of a tall narrow column.
    val fits = with(LocalDensity.current) { remember(name, beside, this, type) { measurer.measure(name, type.headlineLarge, constraints = Constraints(maxWidth = beside.roundToPx().coerceAtLeast(1))).fits() } }
    val place = Modifier.onGloballyPositioned { namePlaced(it.positionInWindow().y + it.size.height) }

    Column(Modifier.padding(horizontal = Side)) {
        if (item.isEpisode) Column(Modifier.padding(top = 4.dp)) {
            ShowLink(page)
            Name(name, place)
            Facts(page, loaded, arriving)
        } else {
            Row(Modifier.raised(over)) {
                val here = pageHere()
                Artwork(if (item.updatedAt > 0) Images.poster(item) else null, name, Modifier.sharedArt(page.art).width(posterWidth).aspectRatio(2f / 3), meanwhile = listOf(Images.poster(item))) {
                    if (page.art != null) CardMarks(item) { 1 - here.value }
                }
                Column(Modifier.padding(start = 16.dp, top = over).then(if (over == 0.dp) Modifier.heightIn(min = posterWidth * 1.5f) else Modifier), if (over == 0.dp) Arrangement.Center else Arrangement.Top) {
                    if (item.isSeason) ShowLink(page)
                    if (fits) Name(name, place)
                    Facts(page, loaded, arriving)
                }
            }
            if (!fits) Name(name, place.padding(top = 12.dp), type.headlineSmall)
        }
        Spacer(Modifier.height(16.dp))
        MainAction(page, loaded, failed, arriving)
        Spacer(Modifier.height(8.dp))
        MoreActions(page)
    }
}

private fun TextLayoutResult.fits() = lineCount <= 3 && (0 until lineCount - 1).none { line -> getLineEnd(line).let { end -> end in 1 until layoutInput.text.length && !layoutInput.text[end - 1].isWhitespace() && layoutInput.text[end - 1].isLetterOrDigit() } }

/** Moves up over what is above it, and takes that much less room. */
private fun Modifier.raised(by: Dp) = layout { measurable, constraints ->
    val it = measurable.measure(constraints)
    layout(it.width, it.height - by.roundToPx()) { it.place(0, -by.roundToPx()) }
}

@Composable
private fun Name(name: String, modifier: Modifier, style: TextStyle = MaterialTheme.typography.headlineLarge) =
    Text(name, modifier.semantics { heading() }, style = style, maxLines = 4, overflow = TextOverflow.Ellipsis)

@Composable
private fun ShowLink(page: TitlePage) {
    val item = page.item
    val actions = LocalActions.current
    if (item.showId == 0L || item.showTitle.isEmpty()) return
    val show = page.detail?.show ?: Item(id = item.showId, kind = "show", title = item.showTitle)
    Row(Modifier.heightIn(min = 48.dp).clip(MaterialTheme.shapes.small).clickable(onClickLabel = "Open show", role = Role.Button) { actions.open(show) }, verticalAlignment = Alignment.CenterVertically) {
        Text(item.showTitle, Modifier.weight(1f, fill = false), style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.primary, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Icon(painterResource(R.drawable.ic_chevron_right), null, Modifier.padding(start = 2.dp).size(20.dp), tint = MaterialTheme.colorScheme.primary)
    }
}

@Composable
private fun Facts(page: TitlePage, loaded: Boolean, arriving: Modifier) {
    val item = page.item
    val style = MaterialTheme.typography.bodyMedium
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val seasons = page.detail?.children.orEmpty().count { it.isSeason && it.season > 0 }
    Spacer(Modifier.height(4.dp))
    if (item.isEpisode && item.episode > 0) Text(if (item.season == 0) "Special ${item.episode}" else "Season ${item.season}, episode ${item.episode}" + if (item.episodeEnd > item.episode) "–${item.episodeEnd}" else "", style = style, color = MaterialTheme.colorScheme.onSurface)
    Text(item.mainFacts(LocalPreferences.current, seasons, page.file?.duration ?: item.duration), style = style, color = quiet)
    // Its line is there before the genres are, so that nothing below moves.
    if (!item.isEpisode && !item.isSeason && (!loaded || item.genres.isNotEmpty())) Text(item.genres.take(3).joinToString(", "), arriving, style = style, color = quiet)
}

/** Play, with what it plays and how much of it is left. The room for it is there from the start. */
@Composable
private fun MainAction(page: TitlePage, loaded: Boolean, failed: Boolean, arriving: Modifier) {
    val actions = LocalActions.current
    val item = page.item
    val what = if (item.isPlayable) item else page.next
    Box(Modifier.fillMaxWidth().heightIn(min = ButtonHeight), Alignment.CenterStart) {
        when {
            loaded && item.isPlayable && page.file == null -> Trouble("This title’s file is no longer in your library.")
            page.file?.unreadable == true -> Trouble("Lex can’t read this file. It may be damaged, or still being copied.")
            what != null -> PlayButton(
                (if (what.progress != null) "Resume" else "Play") + if (what === item) "" else " ${what.number()}", what.left(), what.progress,
                if (item.isPlayable) Modifier else arriving,
            ) { actions.play(what, null, if (what === item) page.playFile else 0) }
            loaded -> Text("No episodes yet.", style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            !failed && rememberSlow() -> Placeholder(Modifier.fillMaxWidth().height(ButtonHeight), ButtonShape)
        }
    }
}

private val ButtonHeight = 56.dp
private val ButtonShape = LexCornerShape

@Composable
private fun PlayButton(text: String, left: String?, progress: Float?, modifier: Modifier, onClick: () -> Unit) {
    val ink = Lex.colors.onBrand
    Box(modifier.fillMaxWidth().clip(ButtonShape).background(Lex.colors.brand).clickable(remember { MutableInteractionSource() }, ripple(color = ink), role = Role.Button, onClick = onClick)) {
        Row(Modifier.fillMaxWidth().heightIn(min = ButtonHeight).padding(horizontal = 16.dp, vertical = 8.dp), Arrangement.Center, Alignment.CenterVertically) {
            Icon(painterResource(R.drawable.ic_play_fill), null, Modifier.size(20.dp), tint = ink)
            Text(text, Modifier.padding(start = 8.dp), color = ink, style = MaterialTheme.typography.titleMedium, maxLines = 1)
            if (left != null) Text(left, Modifier.padding(start = 8.dp).weight(1f, fill = false), color = ink.copy(alpha = .78f), style = MaterialTheme.typography.bodyMedium)
        }
        if (progress != null) Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(4.dp).background(ink.copy(alpha = .2f))) {
            Box(Modifier.fillMaxWidth(progress.coerceAtLeast(.02f)).fillMaxHeight().background(ink.copy(alpha = .85f)))
        }
    }
}

@Composable
private fun Trouble(text: String) = Row(verticalAlignment = Alignment.CenterVertically) {
    Icon(painterResource(R.drawable.ic_triangle_alert), null, Modifier.size(20.dp), tint = Lex.colors.warning)
    Text(text, Modifier.padding(start = 12.dp), style = MaterialTheme.typography.bodyMedium)
}

/** Each has its own part of the row, so that none moves when the last one comes or goes. */
@Composable
private fun MoreActions(page: TitlePage) {
    val actions = LocalActions.current
    val item = page.item
    val canRestart = item.progress != null && page.file?.unreadable != true
    val restart = { actions.play(item, 0.0, page.playFile) }
    val listed = item.isMovie || item.isShow
    // One or two of them, or large letters: they lie beside each other from the edge.
    val inRow = !listed || LocalDensity.current.fontScale > 1.3f
    val all: @Composable (Modifier) -> Unit = { cell ->
        if (listed) {
            Toggle(R.drawable.ic_bookmark, R.drawable.ic_bookmark_fill, "Watchlist", item.userData?.watchlist == true, cell, inRow) { actions.setWatchlist(item, it) }
            Toggle(R.drawable.ic_heart, R.drawable.ic_heart_fill, "Favorite", item.userData?.favorite == true, cell, inRow) { actions.setFavorite(item, it) }
        }
        Toggle(R.drawable.ic_circle_check, R.drawable.ic_circle_check, "Watched", item.watched, cell, inRow) { page.mark(item, it) }
        val saved = LocalDownloads.current[item.id]
        if (item.isPlayable && (saved != null || canDownload() && page.file != null)) {
            val color = if (saved?.ready == true) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant
            Action({ DownloadMark(saved) }, downloadWord(saved), color, inRow, cell.clip(MaterialTheme.shapes.small).clickable(role = Role.Button, onClick = rememberDownloadTap(item, page.playFile)))
        }
        if (canRestart) Action(R.drawable.ic_rotate_ccw, "Start over", MaterialTheme.colorScheme.onSurfaceVariant, inRow, cell.clip(MaterialTheme.shapes.small).clickable(role = Role.Button, onClick = restart))
        else if (!inRow) Spacer(cell)
    }
    if (inRow) FlowRow(Modifier.offset(x = (-8).dp)) { all(Modifier) }
    else Row(Modifier.fillMaxWidth().widthIn(max = 520.dp)) { all(Modifier.weight(1f)) }
}

@Composable
private fun Toggle(icon: Int, filled: Int, label: String, on: Boolean, modifier: Modifier, inRow: Boolean, set: (Boolean) -> Unit) {
    val feel = LocalHapticFeedback.current
    val color by animateColorAsState(if (on) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant, MaterialTheme.motionScheme.fastEffectsSpec(), label = label)
    Action(if (on) filled else icon, label, color, inRow, modifier.clip(MaterialTheme.shapes.small).toggleable(on, role = Role.Checkbox) { feel.performHapticFeedback(if (it) HapticFeedbackType.ToggleOn else HapticFeedbackType.ToggleOff); set(it) })
}

@Composable
private fun Action(icon: Int, label: String, color: Color, inRow: Boolean, modifier: Modifier) =
    Action({ Icon(painterResource(icon), null, Modifier.size(24.dp), tint = color) }, label, color, inRow, modifier)

/** An icon with its name beside it, or below. */
@Composable
private fun Action(icon: @Composable () -> Unit, label: String, color: Color, inRow: Boolean, modifier: Modifier) =
    if (inRow) Row(modifier.heightIn(min = 48.dp).padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        icon()
        Text(label, Modifier.padding(start = 8.dp, end = 4.dp), style = MaterialTheme.typography.titleSmall, color = color)
    } else Column(modifier.heightIn(min = 60.dp).padding(vertical = 8.dp, horizontal = 2.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        icon()
        Text(label, Modifier.padding(top = 4.dp), style = MaterialTheme.typography.labelMedium, color = color, textAlign = TextAlign.Center, maxLines = 2)
    }
