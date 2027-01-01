package io.github.mynamearnav.lex.ui.library

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.wide
import io.github.mynamearnav.lex.ui.nav.CollectionRoute

class CollectionViewModel(graph: Graph, id: Long) : ViewModel() {
    val loader = Loader(viewModelScope, graph.repository) { graph.api.collection(id) }
}

/** Films that belong together, in the order they came out. */
@Composable
fun CollectionScreen(route: CollectionRoute) {
    val vm = lexViewModel { CollectionViewModel(it, route.id) }
    val state by vm.loader.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val films = state.data?.items
    val name = state.data?.collection?.name?.ifEmpty { null } ?: route.name
    NamedPage(name, rememberLazyGridState(), vm.loader, state, titles = films?.size, header = { shown ->
        Column(Modifier.fillMaxWidth().padding(bottom = 8.dp)) {
            Text(shown, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium)
            Count(films?.size)
        }
    }) {
        val error = state.error
        if (films == null) {
            if (error is Refusal && error.code == 404) wide("empty") { Gone() }
            else if (error != null) wide("problem") { Problem(error, vm.loader::retry) } else gaps()
        } else if (films.isEmpty()) wide("empty") { Gone() }
        else items(films, { it.id }, contentType = { "title" }) { PosterCard(marks.on(it, state.asked), "collection", Modifier.animateItem()) }
    }
}

@Composable
private fun Gone() = Message(R.drawable.ic_film, "Nothing here", "The titles of this collection are no longer in your library.")
