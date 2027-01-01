package io.github.mynamearnav.lex.ui.mylist

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.ui.common.CardPlaceholder
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.OnReturn
import io.github.mynamearnav.lex.ui.common.Page
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.PosterGrid
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.Whole
import io.github.mynamearnav.lex.ui.common.TitleTabs
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.ui.common.toTop
import io.github.mynamearnav.lex.ui.nav.Tab

class MyListViewModel(graph: Graph) : ViewModel() {
    val watchlist = Loader(viewModelScope, graph.repository) { graph.api.watchlist() }
    val favorites = Loader(viewModelScope, graph.repository) { graph.api.favorites() }
}

/** What someone put aside to watch, and what they love. */
@Composable
fun MyListScreen(favoritesFirst: Boolean) {
    val vm = lexViewModel { MyListViewModel(it) }
    var favorites by rememberSaveable { mutableStateOf(favoritesFirst) }
    val watchlistGrid = rememberLazyGridState()
    val favoritesGrid = rememberLazyGridState()
    val loader = if (favorites) vm.favorites else vm.watchlist
    val grid = if (favorites) favoritesGrid else watchlistGrid
    val state by loader.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val items = remember(state, marks, favorites) {
        state.data?.items?.map { marks.on(it, state.asked) }?.filter { it.userData?.run { if (favorites) favorite else watchlist } == true }
    }

    OnReturn { vm.watchlist.load(); vm.favorites.load() }
    Page(
        grid, title = { TitleTabs(listOf("Watchlist", "Favorites"), if (favorites) 1 else 0, { favorites = it == 1 }) }, tab = Tab.MyList, toTop = grid::toTop,
        trouble = state.error, hasContent = items != null, load = loader::load, refreshing = state.refreshing, onRefresh = loader::refresh,
    ) { free ->
        val error = state.error
        when {
            items == null && error != null -> Whole(free) { Problem(error, loader::retry) }
            items?.isEmpty() == true -> Empty(favorites, Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(free))
            else -> PosterGrid(grid, free) {
                if (items == null) items(12, { "gap-$it" }, contentType = { "gap" }) { if (rememberSlow()) CardPlaceholder() }
                else items(items, { it.id }, contentType = { "title" }) { PosterCard(it, if (favorites) "favorites" else "watchlist", Modifier.animateItem()) }
            }
        }
    }
}

@Composable
private fun Empty(favorites: Boolean, modifier: Modifier) =
    if (favorites) Message(R.drawable.ic_heart, "No favorites yet", "Hold a poster and choose “Add to favorites” to keep it here.", modifier)
    else Message(R.drawable.ic_bookmark, "Nothing on your watchlist", "Found something for later? Hold its poster and choose “Add to watchlist”.", modifier)
