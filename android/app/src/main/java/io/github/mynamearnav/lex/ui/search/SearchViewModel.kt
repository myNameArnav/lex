package io.github.mynamearnav.lex.ui.search

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.SearchResult
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** @param asked the repository's version, for Marks.on */
data class Found(val query: String, val result: SearchResult, val asked: Int)

data class SearchState(
    /** What was found last. Stays while the next is looked for, and is gone once the field is empty. */
    val found: Found? = null,
    val error: Throwable? = null,
    val genres: List<String> = emptyList(),
)

class SearchViewModel(private val graph: Graph, saved: SavedStateHandle) : ViewModel() {
    val field = TextFieldState(saved.get<String>("q").orEmpty())
    private val _state = MutableStateFlow(SearchState())
    val state: StateFlow<SearchState> = _state
    /** Asked for by a button or a tap, so not worth waiting for more letters. */
    private var hurry = field.text.isNotEmpty()
    private var last: Job? = null

    init {
        val typed = snapshotFlow { field.text.toString() }.map { saved["q"] = it; it.trim() }.distinctUntilChanged()
        viewModelScope.launch {
            combine(typed, graph.repository.version) { q, _ -> q }.collectLatest { q ->
                if (q.isEmpty()) _state.update { it.copy(found = null, error = null) }
                else {
                    if (!hurry && q != _state.value.found?.query) delay(250)
                    hurry = false
                    look(q)
                }
            }
        }
        genres()
    }

    private fun genres() = viewModelScope.launch { runCatching { graph.api.genres() }.onSuccess { all -> _state.update { it.copy(genres = all) } } }

    private suspend fun look(q: String) {
        val asked = graph.repository.version.value
        try {
            val result = graph.api.search(q)
            _state.update { if (outdated(it, q, asked)) it else it.copy(found = Found(q, result, asked), error = null) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _state.update { if (outdated(it, q, asked)) it else it.copy(error = e) }
        }
    }

    /** Two can be on their way, as trying again doesn't wait for the other. */
    private fun outdated(now: SearchState, q: String, asked: Int) = q != field.text.toString().trim() || now.found.let { it != null && it.query == q && it.asked > asked }

    /** Looks for this at once. */
    fun search(q: String) {
        hurry = true
        field.setTextAndPlaceCursorAtEnd(q)
    }

    fun load(): Job {
        last?.cancel()
        return viewModelScope.launch {
            if (_state.value.genres.isEmpty()) genres()
            val q = field.text.toString().trim()
            if (q.isNotEmpty()) look(q)
        }.also { last = it }
    }

    /** Remembers a search once it has led to something. */
    fun useful() { _state.value.found?.let { graph.settings.searched(it.query) } }
}
