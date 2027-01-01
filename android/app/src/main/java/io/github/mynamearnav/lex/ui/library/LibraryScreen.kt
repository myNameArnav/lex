package io.github.mynamearnav.lex.ui.library

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.items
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
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.ui.common.ALL_LIBRARIES
import io.github.mynamearnav.lex.ui.common.CardPlaceholder
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.OnReturn
import io.github.mynamearnav.lex.ui.common.Page
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.PosterGrid
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.Whole
import io.github.mynamearnav.lex.ui.common.Repeating
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.TitleTabs
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.ui.common.lexViewModelSaving
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.ui.common.toTop
import io.github.mynamearnav.lex.ui.common.wide
import io.github.mynamearnav.lex.ui.nav.Tab
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

/** @param id 0 for the last one shown */
@Composable
fun LibraryScreen(id: Long, genre: String? = null) {
    val vm = lexViewModelSaving { graph, saved -> LibraryViewModel(graph, saved, id, genre) }
    val state by vm.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val titles = state.titles
    val cells = remember(titles, marks) { titles.cells(marks) }
    // Another choice starts at the top.
    val grid = rememberSaveable(titles.choice, saver = LazyGridState.Saver) { LazyGridState() }
    var sheet by rememberSaveable { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    OnReturn { vm.load() }
    Repeating(state.libraries?.any { it.id == state.choice.library && it.lastScan == 0L } == true, 5_000, vm::load)
    val places by rememberUpdatedState(cells)
    LaunchedEffect(grid) {
        snapshotFlow {
            val shown = grid.layoutInfo.visibleItemsInfo
            // The first place in the grid is the row with the choices.
            val first = places.getOrNull((shown.firstOrNull()?.index ?: 0) - 1) ?: places.firstOrNull()
            val last = places.getOrNull((shown.lastOrNull()?.index ?: 0) - 1) ?: first
            if (first == null || last == null) null else first.at..last.at
        }.distinctUntilChanged().collect { if (it != null) vm.show(it) }
    }

    // Their place is kept from the start, so that the posters don't move when the letters come.
    val room = titles.choice.sort == Sort.Name && (titles.total ?: 0) >= LibraryViewModel.LETTERS_FROM
    Page(
        grid, title = { LibraryTabs(state) { vm.choose(state.choice.copy(library = it)) } }, tab = Tab.Library, toTop = grid::toTop,
        trouble = state.error, hasContent = titles.total != null, load = vm::load, refreshing = state.refreshing, onRefresh = vm::refresh,
    ) { free ->
        val error = state.error
        when {
            state.libraries?.isEmpty() == true -> Whole(free) { Message(R.drawable.ic_library, "No libraries yet", "An admin of this server can add a library, or give you access to one, in Lex on the web.") }
            titles.total == null && error != null -> Whole(free) { Problem(error, vm::retry) }
            else -> PosterGrid(grid, free, end = if (room) RailWidth else Side) {
                wide("choices") { ChoicesRow(titles, state.choice, cells.size) { sheet = true } }
                if (titles.total == null) items(24, { "wait-$it" }, contentType = { "gap" }) { if (rememberSlow(100)) CardPlaceholder() }
                else if (cells.isEmpty()) wide("empty") { Empty(state) { vm.choose(state.choice.copy(unwatched = false, genre = null)) } }
                items(cells, { it.key }, contentType = { if (it.item == null) "gap" else "title" }) { cell ->
                    if (cell.item == null) CardPlaceholder() else PosterCard(cell.item, "library", Modifier.animateItem())
                }
            }
        }
        if (room && titles.letters.isNotEmpty() && cells.isNotEmpty()) Box(Modifier.padding(free).fillMaxWidth(), Alignment.CenterEnd) {
            LetterRail(
                titles.letters, at = { places.getOrNull(grid.firstVisibleItemIndex - 1)?.at ?: 0 },
                onPick = { letter ->
                    val to = places.indexOfFirst { it.at >= letter.at }
                    if (to >= 0) scope.launch { grid.scrollToItem(if (to == 0) 0 else to + 1) }
                },
            )
        }
    }
    if (sheet) ChoicesSheet(state.choice, state.genres, vm::choose) { sheet = false }
}

@Composable
private fun LibraryTabs(state: LibraryState, onOpen: (Long) -> Unit) {
    val libraries = state.libraries.orEmpty()
    if (libraries.isEmpty()) return Text("Library")
    val ids = libraries.map { it.id } + if (libraries.size > 1) listOf(ALL_LIBRARIES) else emptyList()
    val names = libraries.map { it.name } + if (libraries.size > 1) listOf("All") else emptyList()
    TitleTabs(names, ids.indexOf(state.choice.library).coerceAtLeast(0), { onOpen(ids[it]) })
}

/** How many titles there are, and in which order. The order opens the sheet with all choices. */
@Composable
private fun ChoicesRow(titles: Titles, choice: Choice, count: Int, onOpen: () -> Unit) = Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
    val shown = titles.choice
    Text(
        if (titles.total == null) "" else facts(if (count == 1) "1 title" else "%,d titles".format(count), if (shown.unwatched) "Unwatched" else null, shown.genre),
        Modifier.weight(1f).padding(end = 8.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis,
    )
    TextButton(
        onOpen, Modifier.offset(x = 12.dp).semantics { contentDescription = "Sort and filter. Now ${choice.sort.label}" },
        colors = ButtonDefaults.textButtonColors(contentColor = if (choice.filtered) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface),
    ) {
        Icon(painterResource(R.drawable.ic_sliders_horizontal), null, Modifier.size(20.dp))
        Spacer(Modifier.width(8.dp))
        Text(choice.sort.label, maxLines = 1)
    }
}

@Composable
private fun Empty(state: LibraryState, onClear: () -> Unit) {
    val library = state.libraries?.firstOrNull { it.id == state.choice.library }
    when {
        state.titles.choice.filtered -> Message(R.drawable.ic_sliders_horizontal, "No titles like that", null, action = "Show all titles", onAction = onClear)
        library?.lastScan == 0L -> Message(R.drawable.ic_library, "Looking through this library", "Titles show up here as Lex finds them.")
        else -> Message(R.drawable.ic_library, "Nothing here yet", "Titles show up here once they’re in this library’s folders.")
    }
}
