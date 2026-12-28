package io.github.mynamearnav.lex.ui.library

import androidx.core.content.edit
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Library
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.ui.common.ALL_LIBRARIES
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.launch
import kotlin.random.Random

data class LibraryState(
    val choice: Choice,
    /** What is on screen: the titles for [choice], or for a moment still those of the one before. */
    val titles: Titles,
    val libraries: List<Library>? = null,
    val genres: List<String> = emptyList(),
    val error: Throwable? = null,
    val refreshing: Boolean = false,
)

/** @param id the library that was asked for, or 0 for the last one */
class LibraryViewModel(private val graph: Graph, private val saved: SavedStateHandle, id: Long, genre: String?) : ViewModel() {
    private val api = graph.api
    private val version = graph.repository.version
    private val phone = graph.settings.saved

    private val _state: MutableStateFlow<LibraryState>
    val state: StateFlow<LibraryState> get() = _state

    /** The places on screen. Only what is near them is loaded. */
    private var seen = 0..0
    private val loading = HashMap<Int, Job>()
    private var opening: Job? = null

    init {
        val before = saved.get<String>("choice")?.let { runCatching { lexJson.decodeFromString<Choice>(it) }.getOrNull() }
        val choice = before ?: Choice(
            if (id != 0L) id else phone.getLong("library", 0),
            if (genre != null) Sort.Added else Sort.entries.firstOrNull { it.name == phone.getString("librarySort", "") && it != Sort.Random } ?: Sort.Added,
            genre = genre,
        )
        // With the number of titles the grid can go back to where it was before they are loaded.
        val total = if (before == null) null else saved.get<Int>("total")?.takeIf { it > 0 }
        _state = MutableStateFlow(LibraryState(choice, Titles(choice, total)))
        viewModelScope.launch {
            graph.repository.savedHome()?.libraries?.takeIf { it.isNotEmpty() }?.let { found(it, sure = false) }
            launch { runCatching { api.libraries() }.onSuccess { found(it) }.onFailure { e -> if (_state.value.libraries == null) _state.update { it.copy(error = e) } } }
        }
        if (choice.library != 0L) open(choice, keep = total != null)
        viewModelScope.launch { version.drop(1).collect { near() } }
    }

    /**
     * Which libraries there are. The one to show may be gone, or not chosen yet.
     * @param sure false for those of last time, which may lack a new one
     */
    private fun found(libraries: List<Library>, sure: Boolean = true) {
        _state.update { it.copy(libraries = libraries) }
        val now = _state.value.choice
        val there = libraries.any { it.id == now.library } || now.library == ALL_LIBRARIES && libraries.size > 1
        if (!there && (sure || now.library == 0L)) libraries.firstOrNull()?.let { open(now.copy(library = it.id)) }
    }

    fun choose(to: Choice) {
        // Choosing random once more shuffles again.
        val choice = if (to.sort == Sort.Random && (to.seed == 0 || to == _state.value.choice)) to.copy(seed = Random.nextInt(1, Int.MAX_VALUE)) else to
        if (choice == _state.value.choice) return
        open(if (choice.library != _state.value.choice.library) choice.copy(genre = null) else choice)
    }

    private fun open(choice: Choice, keep: Boolean = false) {
        val old = _state.value
        saved["choice"] = lexJson.encodeToString(Choice.serializer(), choice)
        // A look at one genre says nothing about where to start next time.
        if (choice.genre == null) phone.edit { putLong("library", choice.library).putString("librarySort", choice.sort.name) }
        _state.update { it.copy(choice = choice, error = null) }
        cancelAll()
        if (choice.library != old.choice.library || old.genres.isEmpty()) loadGenres(choice)
        if (keep) return
        opening = viewModelScope.launch {
            // The old titles stay for a moment, as the new ones mostly are there at once.
            val slow = launch { delay(250); _state.update { it.copy(titles = Titles(choice)) } }
            seen = 0..0
            load(0, choice) { slow.cancel() }
            slow.cancel()
        }
    }

    private fun loadGenres(choice: Choice) = viewModelScope.launch {
        runCatching { api.genres(choice.libraryId) }.onSuccess { found -> _state.update { if (it.choice.library == choice.library) it.copy(genres = found) else it } }
    }

    private fun cancelAll() {
        opening?.cancel()
        loading.values.forEach { it.cancel() }
        loading.clear()
    }

    /** Says what is on screen, by place in the server's list. */
    fun show(places: IntRange) {
        seen = places
        near()
    }

    /** Loads the pages around what is on screen that are missing or old, and forgets about those that were scrolled past. */
    private fun near() {
        val titles = _state.value.titles
        val total = titles.total ?: return
        if (titles.choice != _state.value.choice) return
        val pages = maxOf(0, seen.first - PAGE / 2) / PAGE..(minOf(total - 1, seen.last + PAGE / 2)).coerceAtLeast(0) / PAGE
        loading.keys.filter { it !in pages }.forEach { loading.remove(it)?.cancel() }
        for (page in pages) {
            val have = titles.pages[page]
            if (loading[page] == null && (have == null || have.asked < version.value)) loading[page] = viewModelScope.launch {
                val done = load(page, titles.choice)
                loading.remove(page)
                // Something may have changed in the meantime.
                if (done) near()
            }
        }
    }

    private suspend fun load(page: Int, choice: Choice, first: () -> Unit = {}): Boolean {
        val asked = version.value
        try {
            val answer = api.items(choice.libraryId, choice.sort.key, choice.sort.descending, choice.genre, choice.filter, page * PAGE, PAGE, choice.seed.takeIf { it != 0 })
            first()
            _state.update {
                if (it.choice != choice) return@update it
                val before = it.titles.takeIf { t -> t.choice == choice } ?: Titles(choice)
                it.copy(titles = before.copy(total = answer.total, pages = before.pages + (page to TitlePage(answer.items, asked))), error = null)
            }
            saved["total"] = answer.total
            if (choice.sort == Sort.Name && answer.total >= LETTERS_FROM) loadLetters(choice)
            return true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            _state.update { if (it.choice == choice) it.copy(error = e) else it }
            return false
        }
    }

    private var lettersFor: Pair<Choice, Int>? = null
    private fun loadLetters(choice: Choice) {
        val now = choice to version.value
        if (lettersFor == now) return
        lettersFor = now
        viewModelScope.launch {
            runCatching { api.letters(choice.libraryId, choice.genre, choice.filter) }.onSuccess { counts ->
                _state.update { if (it.titles.choice == choice) it.copy(titles = it.titles.copy(letters = lettersOf(counts))) else it }
            }.onFailure { lettersFor = null }
        }
    }

    /** Asks again for what is on screen; the rest follows when it is scrolled to. */
    fun load(): Job = viewModelScope.launch {
        runCatching { api.libraries() }.onSuccess { found(it) }.onFailure { e -> if (e is CancellationException) throw e else _state.update { it.copy(error = e) } }
        val now = _state.value
        if (now.choice.library == 0L) return@launch
        if (now.titles.total == null || now.titles.choice != now.choice) { load(0, now.choice); return@launch }
        // Only pages near the screen are kept, as the others can't be told from new ones by version.
        val shown = seen.first / PAGE..seen.last / PAGE
        _state.update { it.copy(titles = it.titles.copy(pages = it.titles.pages.filterKeys { page -> page in shown })) }
        shown.map { launch { load(it, now.choice) } }.joinAll()
    }

    fun refresh() {
        _state.update { it.copy(refreshing = true) }
        viewModelScope.launch {
            load().join()
            _state.update { it.copy(refreshing = false) }
        }
    }

    fun retry() {
        _state.update { it.copy(error = null) }
        load()
    }

    companion object {
        /** A library this big gets letters to jump to. */
        const val LETTERS_FROM = 60
    }
}
