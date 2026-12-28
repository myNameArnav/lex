package io.github.mynamearnav.lex.ui.detail

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.coerceIn
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.nav.TitleRoute
import kotlinx.coroutines.launch

/**
 * The page of a film, show, season or episode. What the card knew is there from the first frame;
 * the rest fades in below or into room kept for it.
 */
@Composable
fun TitleScreen(route: TitleRoute) {
    val model = lexViewModel("title/${route.id}") { TitleModel(it, route.id) }
    val loaded by model.page.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val prefs = LocalPreferences.current
    val actions = LocalActions.current

    val detail = loaded.data
    val item = if (detail != null) marks.on(detail.item, loaded.asked)
        else marks.on(model.seen ?: Item(id = route.id, kind = route.kind, title = route.title, updatedAt = route.version), model.seenAt)
    var revealed by rememberSaveable { mutableStateOf(false) }
    var sheet by remember { mutableStateOf(false) }
    var asking by remember { mutableStateOf<Pair<Item, Boolean>?>(null) }
    var file by remember { mutableStateOf(model.chosenFile()) }
    val mark = { of: Item, on: Boolean -> if (of.isPlayable) actions.setPlayed(of, on) else asking = of to on }

    val page = TitlePage(
        item, detail, loaded.asked, route.art,
        next = (detail?.nextEpisode ?: firstLeft(detail))?.let { marks.onEpisode(it, loaded.asked) },
        file = detail?.files.orEmpty().ordered().pick(file),
        hidden = !revealed && item.isSpoiler(prefs),
        reveal = { revealed = true }, mark = mark, choose = { file = it; model.chooseFile(it) },
    )

    // Only what comes after the first frame fades in, and only once.
    val arrival = remember { Animatable(if (detail == null) 0f else 1f) }
    val fade = MaterialTheme.motionScheme.defaultEffectsSpec<Float>()
    LaunchedEffect(detail != null) { if (detail != null) arrival.animateTo(1f, fade) }
    val arriving = Modifier.graphicsLayer { alpha = arrival.value }

    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val bar = WindowInsets.statusBars.asPaddingValues().calculateTopPadding() + BarHeight
    // Above the episodes are the head or the artwork, the text about it, and the seasons.
    val episodes = rememberEpisodes(model, page) { at -> scope.launch { list.animateScrollToItem(at + 3, -with(density) { bar.roundToPx() }) } }
    // When Android ended the app in between, the page opens empty and would lose its place.
    val place = remember { if (detail == null) list.firstVisibleItemIndex to list.firstVisibleItemScrollOffset else 0 to 0 }
    val whole = detail != null && (episodes == null || episodes.lines != null)
    LaunchedEffect(whole) { if (whole && place != 0 to 0) list.scrollToItem(place.first, place.second) }
    val more: LazyListScope.() -> Unit = {
        if (detail == null) item("waiting") { loaded.error?.let { Problem(it, model.page::retry) } ?: WaitingStory() }
        else {
            item("about") { About(page, arriving) }
            episodes?.let { episodeList(it, arriving) }
            item("rest") { Rest(model, page, arriving) }
        }
        item("end") { Spacer(Modifier.windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)).height(24.dp)) }
    }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        if (maxWidth >= 600.dp) {
            val side = (maxWidth * .42f).coerceIn(290.dp, 440.dp)
            Row(Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End))) {
                Column(Modifier.width(side).fillMaxHeight()) {
                    TitleBar(page, solid = { false }, named = { false }, overArt = false) { sheet = true }
                    Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
                        Head(page, side, detail != null, loaded.error != null, arriving, posterWidth = if (this@BoxWithConstraints.maxHeight < 600.dp || side < 380.dp) 104.dp else 144.dp)
                        Spacer(Modifier.windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)).height(16.dp))
                    }
                }
                LazyColumn(Modifier.weight(1f).fillMaxHeight(), list) {
                    item("art") {
                        val width = this@BoxWithConstraints.maxWidth - side
                        Hero(page, Modifier.fillMaxWidth().padding(start = Side, top = 8.dp, end = Side, bottom = 8.dp), min(width / 16 * 9, this@BoxWithConstraints.maxHeight * .5f), framed = true)
                    }
                    more()
                }
            }
        } else {
            val art = min(maxWidth / 1.6f, maxHeight * .45f)
            var nameBottom by remember { mutableFloatStateOf(Float.MAX_VALUE) }
            val solid by remember(art, bar, density) { derivedStateOf { list.firstVisibleItemIndex > 0 || list.firstVisibleItemScrollOffset > with(density) { (art - bar).toPx() } } }
            val named by remember(bar, density) { derivedStateOf { list.firstVisibleItemIndex > 0 || nameBottom < with(density) { bar.toPx() } } }
            LazyColumn(Modifier.fillMaxSize(), list) {
                item("head") {
                    Column {
                        Hero(page, Modifier.fillMaxWidth(), art, framed = false)
                        Head(page, this@BoxWithConstraints.maxWidth, detail != null, loaded.error != null, arriving, over = PosterOverlap) { nameBottom = it }
                    }
                }
                more()
            }
            TitleBar(page, { solid }, { named }, overArt = true) { sheet = true }
            StatusBarOverArt(!solid)
        }
    }

    if (sheet) OptionsSheet(item, here = true, file = page.playFile) { sheet = false }
    asking?.let { (of, on) -> MarkDialog(of, on) { asking = null } }
}

private val PosterOverlap: Dp = 64.dp

/** A season has no next episode of its own. */
private fun firstLeft(d: Detail?): Item? = d?.takeIf { it.item.isSeason }?.children?.let { all -> all.firstOrNull { !it.watched } ?: all.firstOrNull() }
