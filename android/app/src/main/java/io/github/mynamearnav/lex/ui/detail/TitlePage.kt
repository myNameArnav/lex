package io.github.mynamearnav.lex.ui.detail

import io.github.mynamearnav.lex.ui.theme.OnArt
import androidx.compose.animation.EnterExitState
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowInsetsControllerCompat
import androidx.activity.compose.LocalActivity
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPageScope
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.LocalSharedScope
import io.github.mynamearnav.lex.data.shownTitle

/** Everything the parts of a title's page share. */
@Immutable
class TitlePage(
    /** With the latest changes. Until [detail] is there, only what the card knew. */
    val item: Item,
    val detail: Detail?,
    /** The version [detail] was asked for at, for Marks. */
    val asked: Int,
    /** The key of the artwork that flies here. */
    val art: String?,
    /** What Play plays on a show's page. */
    val next: Item?,
    val file: MediaFile?,
    /** Its name, story and still would give something away. */
    val hidden: Boolean,
    val reveal: () -> Unit,
    val mark: (Item, Boolean) -> Unit,
    val choose: (Long) -> Unit,
) {
    /** 0 when there is only one, which Lex then finds itself. */
    val playFile: Long get() = if (detail?.files.orEmpty().size > 1) file?.id ?: 0 else 0
    /** A film's own picture is its poster; an episode's is its still. */
    val posterFlies get() = !item.isEpisode
}

@Composable
fun TitlePage.name(): String = if (hidden && item.episode == 0) "" else if (hidden) item.shownTitle(LocalPreferences.current) else item.title.ifEmpty { if (item.isSeason) item.seasonName() else item.shownTitle(LocalPreferences.current) }

val BarHeight = 56.dp

/** Back and more. They lie on the artwork until the page scrolls past it, then on a bar with the title. */
@Composable
fun TitleBar(page: TitlePage, solid: () -> Boolean, named: () -> Boolean, overArt: Boolean, onMore: () -> Unit) {
    val actions = LocalActions.current
    val effects = MaterialTheme.motionScheme.fastEffectsSpec<Float>()
    val back = MaterialTheme.colorScheme.background
    val cover by animateFloatAsState(if (solid()) 1f else 0f, effects, label = "bar")
    val title by animateFloatAsState(if (named()) 1f else 0f, effects, label = "title")
    val tint by animateColorAsState(if (overArt && !solid()) Color.White else MaterialTheme.colorScheme.onSurface, MaterialTheme.motionScheme.fastEffectsSpec(), label = "icons")

    // Artwork flies above the page. The buttons stay above the artwork.
    val shared = LocalSharedScope.current
    val scope = LocalPageScope.current
    // With a colour of its own it stays part of the page, or it would fade apart from what it covers.
    val above = if (shared == null || scope == null || solid() || !overArt) Modifier else with(shared) { with(scope) { Modifier.renderInSharedTransitionScopeOverlay(zIndexInOverlay = 1f).animateEnterExit(fadeIn(MaterialTheme.motionScheme.defaultEffectsSpec()), fadeOut(MaterialTheme.motionScheme.fastEffectsSpec())) } }

    @Composable
    fun button(icon: Int, label: String, onClick: () -> Unit) = Box(contentAlignment = Alignment.Center) {
        if (overArt) Box(Modifier.size(40.dp).graphicsLayer { alpha = 1 - cover }.background(OnArt.shade, CircleShape))
        IconAction(icon, label, onClick, Modifier.size(48.dp), tint)
    }
    Row(
        above.fillMaxWidth().drawBehind { drawRect(back, alpha = cover) }.then(if (overArt) Modifier.statusBarsPadding() else Modifier).heightIn(min = BarHeight).padding(horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        button(R.drawable.ic_arrow_left, "Back", actions::back)
        Text(
            page.name(), Modifier.weight(1f).padding(horizontal = 8.dp).graphicsLayer { alpha = title }.clearAndSetSemantics {},
            style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis,
        )
        button(R.drawable.ic_ellipsis_vertical, "More options", onMore)
    }
}

/** The page that last decided about the status bar. Two are there during a transition, and only this one may put it back. */
private var decided: Any? = null

/** White status bar icons while they are on artwork, which has a dark fade there. */
@Composable
fun StatusBarOverArt(over: Boolean) {
    val window = LocalActivity.current?.window ?: return
    val view = LocalView.current
    val dark = MaterialTheme.colorScheme.background.luminance() < .5f
    val me = remember { Any() }
    val open = LocalPageScope.current?.transition?.targetState?.let { it == EnterExitState.Visible } ?: true
    val bar = remember(window) { WindowInsetsControllerCompat(window, view) }
    LaunchedEffect(open, over, dark) {
        if (open) { decided = me; bar.isAppearanceLightStatusBars = !dark && !over }
        else if (decided === me) bar.isAppearanceLightStatusBars = !dark
    }
    DisposableEffect(dark) { onDispose { if (decided === me) { decided = null; bar.isAppearanceLightStatusBars = !dark } } }
}
