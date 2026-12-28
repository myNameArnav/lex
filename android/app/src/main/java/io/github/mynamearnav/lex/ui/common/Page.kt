package io.github.mynamearnav.lex.ui.common

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animate
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.material3.rememberTopAppBarState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.ui.nav.LocalTabTaps
import io.github.mynamearnav.lex.ui.nav.Tab
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch

/** What a page has to keep clear of. Not the start: there is either nothing or the navigation rail, which does so itself. */
val PageInsets: WindowInsets @Composable get() = WindowInsets.safeDrawing.only(WindowInsetsSides.Vertical + WindowInsetsSides.End)

/** The camera or the buttons at the end, in landscape. Shelves scroll below it, the rest stays clear of it. */
@Composable
fun endInset(): Dp = PageInsets.asPaddingValues().calculateEndPadding(LocalLayoutDirection.current)

/** Text is set so big that things need more room, or a line of their own. */
@Composable
fun hasBigText(): Boolean = LocalDensity.current.fontScale > 1.4f

/** A tablet, or a phone on its side. */
@Composable
fun isWide(): Boolean = LocalConfiguration.current.screenWidthDp >= 600

/**
 * A page of artwork under a bar that leaves when scrolling down and is back when scrolling up.
 * [content] is given the space to keep free, for its contentPadding.
 *
 * @param scroll what the page scrolls with
 * @param toTop called when the button of [tab] is tapped again
 * @param trouble why the newest data isn't there. If [hasContent], that is said in one line, else the page has to
 * @param load loads again. Also called now and then while there is trouble
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Page(
    scroll: ScrollableState, title: @Composable () -> Unit, modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null, actions: @Composable RowScope.() -> Unit = {},
    tab: Tab? = null, toTop: suspend () -> Unit = {},
    trouble: Throwable? = null, hasContent: Boolean = true, load: () -> Job,
    refreshing: Boolean = false, onRefresh: () -> Unit,
    content: @Composable (PaddingValues) -> Unit,
) {
    val bar = TopAppBarDefaults.enterAlwaysScrollBehavior(scroll, rememberTopAppBarState(), { scroll.canScrollForward || scroll.canScrollBackward })
    suspend fun showBar() { if (bar.state.heightOffset != 0f) animate(bar.state.heightOffset, 0f) { at, _ -> bar.state.heightOffset = at } }
    // The bar only hears of scrolling by finger.
    LaunchedEffect(scroll) { snapshotFlow { scroll.canScrollBackward }.filter { !it }.collect { showBar() } }
    if (tab != null) {
        val taps = LocalTabTaps.current
        val top by rememberUpdatedState(toTop)
        LaunchedEffect(taps, tab) { taps.filter { it == tab }.collect { coroutineScope { launch { showBar() }; top() } } }
    }
    KeepTrying(trouble != null, load)

    Scaffold(
        modifier.nestedScroll(bar.nestedScrollConnection), contentWindowInsets = PageInsets, containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title, scrollBehavior = bar, actions = actions, windowInsets = WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End),
                navigationIcon = { if (onBack != null) IconAction(R.drawable.ic_arrow_left, "Back", onBack) },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background, scrolledContainerColor = MaterialTheme.colorScheme.background),
            )
        },
    ) { free ->
        val pull = rememberPullToRefreshState()
        val strip = trouble != null && hasContent
        PullToRefreshBox(refreshing, onRefresh, Modifier.fillMaxSize(), pull, indicator = {
            PullToRefreshDefaults.Indicator(
                pull, refreshing, Modifier.align(Alignment.TopCenter).padding(top = free.calculateTopPadding()),
                containerColor = MaterialTheme.colorScheme.surfaceContainerHigh, color = MaterialTheme.colorScheme.primary,
            )
        }) {
            content(PaddingValues(top = free.calculateTopPadding(), bottom = free.calculateBottomPadding() + 24.dp + if (strip) 48.dp else 0.dp))
            AnimatedVisibility(strip, Modifier.align(Alignment.BottomCenter), enter = fadeIn(MaterialTheme.motionScheme.defaultEffectsSpec()), exit = fadeOut(MaterialTheme.motionScheme.fastEffectsSpec())) {
                TroubleStrip(trouble, onRefresh, free.calculateBottomPadding())
            }
        }
    }
}

/** For a page without a list, which still can be pulled down to refresh. */
@Composable
fun Whole(free: PaddingValues, content: @Composable () -> Unit) =
    Box(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(free), Alignment.Center) { content() }

/** Says at the bottom that what is on the page may be old. Lies over the page, so nothing moves. */
@Composable
fun TroubleStrip(trouble: Throwable?, onRetry: () -> Unit, below: Dp) {
    val text = rememberLast(trouble)?.plainly().orEmpty()
    Row(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainerHigh).padding(start = Side, end = 4.dp + endInset(), bottom = below).heightIn(min = 48.dp).semantics { liveRegion = LiveRegionMode.Polite },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(painterResource(R.drawable.ic_wifi_off), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(text, Modifier.weight(1f).padding(start = 12.dp, end = 8.dp), style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
        TextButton(onRetry) { Text("Try again") }
    }
}

/** Keeps the last value while something that showed it fades away. */
@Composable
private fun <T : Any> rememberLast(value: T?): T? {
    val last = remember { arrayOfNulls<Any>(1) }
    if (value != null) last[0] = value
    @Suppress("UNCHECKED_CAST")
    return last[0] as T?
}

/** Loads again by itself every so often, so that a page is well again soon after the server is. */
@Composable
fun KeepTrying(trouble: Boolean, load: () -> Job) = Repeating(trouble, 15_000, load)

/** Loads again and again while [on] and the app is open, each time [millis] after the last answer. */
@Composable
fun Repeating(on: Boolean, millis: Long, load: () -> Job) {
    val owner = LocalLifecycleOwner.current
    val again by rememberUpdatedState(load)
    if (on) LaunchedEffect(owner) {
        owner.repeatOnLifecycle(Lifecycle.State.STARTED) { while (true) { delay(millis); again().join() } }
    }
}

/** Calls [then] when someone is back in the app after a few minutes, as things may have changed. */
@Composable
fun OnReturn(then: () -> Unit) {
    var left by remember { mutableLongStateOf(0) }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { left = android.os.SystemClock.elapsedRealtime() }
    LifecycleEventEffect(Lifecycle.Event.ON_START) { if (left > 0 && android.os.SystemClock.elapsedRealtime() - left > 120_000) then() }
}

/** Glides to the top, jumping closer first when that is far. */
suspend fun LazyListState.toTop() {
    if (firstVisibleItemIndex > 4) scrollToItem(4)
    animateScrollToItem(0)
}

suspend fun LazyGridState.toTop() {
    if (firstVisibleItemIndex > 24) scrollToItem(24)
    animateScrollToItem(0)
}
