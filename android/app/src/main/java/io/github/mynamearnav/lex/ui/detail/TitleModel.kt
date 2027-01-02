package io.github.mynamearnav.lex.ui.detail

import androidx.compose.runtime.Immutable
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.ui.common.Loaded
import io.github.mynamearnav.lex.ui.common.Loader
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

/** An episode the show's guide lists and the library lacks, aired or not. */
@Immutable @Serializable
data class GuideEpisode(val season: Int = 0, val episode: Int = 0, val title: String = "", val airDate: String = "")
@Serializable data class Guide(val guide: Boolean = false, val episodes: List<GuideEpisode> = emptyList())

class TitleModel(private val graph: Graph, val id: Long) : ViewModel() {
    /** What the card that was tapped knew, and when. */
    val seen: Item? = graph.repository.seen(id)
    val seenAt = graph.repository.version.value

    val page = Loader<Detail>(viewModelScope, graph.repository) { graph.api.detail(id) }

    private val seasons = HashMap<Long, Loader<List<Item>>>()
    /** The episodes of a season, loaded once someone looks at it. */
    fun season(id: Long) = seasons.getOrPut(id) { Loader(viewModelScope, graph.repository) { graph.api.detail(id).children } }

    private val _missing = MutableStateFlow(emptyList<GuideEpisode>())
    val missing: StateFlow<List<GuideEpisode>> = _missing
    private val _collection = MutableStateFlow(Loaded<List<Item>>())
    val collection: StateFlow<Loaded<List<Item>>> = _collection

    init {
        // It also has a page without the server.
        graph.downloads.ready(id)?.let { page.fill(it.detail) }
        viewModelScope.launch {
            val first = page.state.mapNotNull { it.data }.first()
            // Both are extras: a page without them is still whole.
            if (first.item.isShow) launch { runCatching { graph.api.get<Guide>("/api/items/$id/missing") }.onSuccess { _missing.value = it.episodes } }
            first.collection?.let { c -> launch { Loader(viewModelScope, graph.repository) { graph.api.collection(c.id).items }.state.collect { _collection.value = it } } }
            if (first.item.metaStatus == 0) {
                // Lex is still looking the title up.
                delay(8000)
                page.load()
            }
        }
    }

    /** The version of a film someone chose on this phone, or 0. */
    fun chosenFile(): Long = graph.settings.saved.getLong("version/$id", 0)
    fun chooseFile(file: Long) = graph.settings.saved.edit().putLong("version/$id", file).apply()
}
