package io.github.mynamearnav.lex.ui.common

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.createSavedStateHandle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.LexRepository
import io.github.mynamearnav.lex.graph
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * Something from the server on its way to the screen. [data] stays while it is loaded again, also
 * when that fails, so a page that has something to show is never blank.
 */
@Immutable
data class Loaded<T>(
    val data: T? = null,
    /** The repository's version when [data] was asked for. For Marks.on. */
    val asked: Int = 0,
    val error: Throwable? = null,
    /** Someone pulled to refresh. */
    val refreshing: Boolean = false,
)

/** Loads at once, and again whenever something on the server changed. */
class Loader<T>(private val scope: CoroutineScope, private val repository: LexRepository, first: Loaded<T> = Loaded(), private val fetch: suspend () -> T) {
    private val _state = MutableStateFlow(first)
    val state: StateFlow<Loaded<T>> = _state
    private var job: Job? = null

    init {
        load()
        scope.launch { repository.version.drop(1).collect { load() } }
    }

    fun refresh() {
        _state.update { it.copy(refreshing = true) }
        load()
    }

    /** After an error on an empty page. */
    fun retry() {
        _state.update { it.copy(error = null) }
        load()
    }

    /** Puts something there until the server answers, such as what it said last time. */
    fun fill(data: T) = _state.update { if (it.data == null) it.copy(data = data, asked = 0) else it }

    fun load(): Job {
        job?.cancel()
        return scope.launch {
            val asked = repository.version.value
            try {
                val data = fetch()
                _state.value = Loaded(data, asked)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _state.update { it.copy(error = e, refreshing = false) }
            }
        }.also { job = it }
    }
}

/** The same, for one that also keeps its choices when Android ends the app in the background. */
@Composable
inline fun <reified VM : ViewModel> lexViewModelSaving(crossinline make: (Graph, SavedStateHandle) -> VM): VM {
    val graph = LocalContext.current.graph
    return viewModel(factory = viewModelFactory { initializer { make(graph, createSavedStateHandle()) } })
}

/** A view model that is given the app's parts. */
@Composable
inline fun <reified VM : ViewModel> lexViewModel(key: String? = null, crossinline make: (Graph) -> VM): VM {
    val graph = LocalContext.current.graph
    return viewModel(key = key, factory = viewModelFactory { initializer { make(graph) } })
}
