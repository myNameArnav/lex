package io.github.mynamearnav.lex.ui.search

import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.ALL_LIBRARIES
import io.github.mynamearnav.lex.ui.common.KeepTrying
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.PageInsets
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.SectionTitle
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.TroubleStrip
import io.github.mynamearnav.lex.ui.common.lexViewModelSaving
import io.github.mynamearnav.lex.ui.nav.LocalTabTaps
import io.github.mynamearnav.lex.ui.nav.Tab
import kotlinx.coroutines.flow.filter

@Composable
fun SearchScreen() {
    val vm = lexViewModelSaving { graph, saved -> SearchViewModel(graph, saved) }
    val state by vm.state.collectAsStateWithLifecycle()
    val focus = remember { FocusRequester() }
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    val taps = LocalTabTaps.current
    val activity = LocalActivity.current
    // True from the first visit, and through a rotation while typing.
    var typing by rememberSaveable { mutableStateOf(true) }

    // Read now, as the field says it has no focus before this runs.
    val open = remember { typing }

    LaunchedEffect(Unit) { if (open) { focus.requestFocus(); keyboard?.show() } }
    LaunchedEffect(taps) { taps.filter { it == Tab.Search }.collect { focus.requestFocus(); keyboard?.show() } }
    DisposableEffect(Unit) { onDispose { if (activity?.isChangingConfigurations != true) typing = false } }
    KeepTrying(state.error != null, vm::load)

    fun done() { focusManager.clearFocus(); keyboard?.hide() }
    val hideOnScroll = remember {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput) done()
                return Offset.Zero
            }
        }
    }

    Scaffold(
        Modifier.nestedScroll(hideOnScroll), contentWindowInsets = PageInsets, containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            SearchField(
                vm.field, focus, onSearch = ::done, onHeard = { done(); vm.search(it) },
                Modifier.background(MaterialTheme.colorScheme.background).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End)).padding(start = Side, end = Side, top = 8.dp, bottom = 8.dp).fillMaxWidth()
                    .onFocusChanged { if (it.isFocused) typing = true else if (activity?.isChangingConfigurations != true) typing = false },
            )
        },
    ) { inner ->
        val free = PaddingValues(top = inner.calculateTopPadding(), bottom = inner.calculateBottomPadding() + 24.dp)
        val found = state.found
        val error = state.error
        val empty = vm.field.text.isBlank()
        Box(Modifier.fillMaxSize()) {
            when {
                empty -> Start(state.genres, free, vm::search, ::done)
                found == null -> if (error != null) Problem(error, { vm.load() }, Modifier.padding(free))
                found.result.isEmpty -> Message(R.drawable.ic_search, "Nothing for “${found.query}”", "Check the spelling, or try just the first letters.", Modifier.padding(free))
                else -> {
                    // Another search starts at the top.
                    val grid = rememberSaveable(found.query, saver = LazyGridState.Saver) { LazyGridState() }
                    Results(found, grid, free) { done(); vm.useful() }
                }
            }
            if (error != null && found != null && !empty) Box(Modifier.align(Alignment.BottomCenter)) { TroubleStrip(error, { vm.load() }, inner.calculateBottomPadding()) }
        }
    }
}

/** Before anything is typed: what was searched before, and genres to look around in. */
@Composable
private fun Start(genres: List<String>, free: PaddingValues, onSearch: (String) -> Unit, onLeave: () -> Unit) {
    val actions = LocalActions.current
    val settings = LocalContext.current.graph.settings
    val recent by settings.searches.collectAsStateWithLifecycle()
    val columns = genreColumns()
    LazyColumn(Modifier.fillMaxSize(), rememberLazyListState(), free) {
        if (recent.isNotEmpty()) {
            item("recent", "title") {
                SectionTitle("Recent searches", Modifier.animateItem()) {
                    TextButton({
                        settings.forgetSearches()
                        actions.say("Recent searches cleared", "Undo") { recent.asReversed().forEach(settings::searched) }
                    }, Modifier.offset(x = 12.dp), colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onSurfaceVariant)) { Text("Clear all") }
                }
            }
            items(recent, { "q-$it" }, { "recent" }) { q -> RecentSearch(q, { onLeave(); onSearch(q) }, { settings.forgetSearch(q) }, Modifier.animateItem()) }
        }
        if (genres.isNotEmpty()) {
            item("genres", "title") { SectionTitle("Genres", Modifier.animateItem().padding(top = if (recent.isEmpty()) 0.dp else 12.dp)) }
            items(genres.chunked(columns), { "g-${it[0]}" }, { "genre" }) { row -> GenreRow(row, columns, { onLeave(); actions.openLibrary(ALL_LIBRARIES, it) }, Modifier.animateItem()) }
        }
    }
}
