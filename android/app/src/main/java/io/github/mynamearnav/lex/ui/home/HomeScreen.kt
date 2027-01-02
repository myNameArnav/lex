package io.github.mynamearnav.lex.ui.home

import androidx.activity.compose.ReportDrawnWhen
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.core.R as Icons
import io.github.mynamearnav.lex.data.Home
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.OnReturn
import io.github.mynamearnav.lex.ui.common.Page
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.Repeating
import io.github.mynamearnav.lex.ui.common.Whole
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.toTop
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.downloads.canDownload
import io.github.mynamearnav.lex.ui.nav.Tab
import kotlinx.coroutines.launch

class HomeViewModel(graph: Graph) : ViewModel() {
    val loader = Loader(viewModelScope, graph.repository) { graph.repository.home() }

    init {
        viewModelScope.launch { graph.repository.savedHome()?.let(loader::fill) }
    }
}

@Composable
fun HomeScreen() {
    val vm = lexViewModel { HomeViewModel(it) }
    val state by vm.loader.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val list = rememberLazyListState()
    val home = state.data
    val rows = remember(home, marks, state.asked) { home?.rows?.with(marks, state.asked) }

    rows?.firstOrNull()?.let { list.StayAtStart(it.id) }
    OnReturn { vm.loader.load() }
    // Titles come in one by one while Lex goes through a library for the first time.
    Repeating(home != null && home.libraries.any { it.lastScan == 0L }, 5_000, vm.loader::load)
    ReportDrawnWhen { home != null || state.error != null }

    Page(
        list, title = { Wordmark() }, actions = { DownloadsButton(); AccountButton() }, tab = Tab.Home, toTop = list::toTop,
        trouble = state.error, hasContent = home != null, load = vm.loader::load, refreshing = state.refreshing, onRefresh = vm.loader::refresh,
    ) { free ->
        val error = state.error
        when {
            rows != null && rows.isNotEmpty() -> LazyColumn(Modifier.fillMaxSize(), list, free) {
                val first = rows[0].takeIf { it.id == "continue" }
                if (first != null) item("resume", "resume") { ResumeCard(first.items[0], Modifier.animateItem()) }
                val rest = if (first == null) rows else listOfNotNull(first.copy(items = first.items.drop(1)).takeIf { it.items.isNotEmpty() }) + rows.drop(1)
                items(rest, { it.id }, { it.kind }) { Shelf(it, Modifier.animateItem()) }
            }
            home != null -> Whole(free) { NothingYet(home) }
            error != null -> Whole(free) { Problem(error, vm.loader::retry) }
            else -> HomePlaceholder(free)
        }
    }
}

@Composable
private fun NothingYet(home: Home) = when {
    home.libraries.isEmpty() -> Message(Icons.drawable.ic_library, "No libraries yet", "An admin of this server can add a library, or give you access to one, in Lex on the web.")
    home.libraries.any { it.lastScan == 0L } -> Message(Icons.drawable.ic_library, "Looking through your library", "Titles show up here as Lex finds them.")
    else -> Message(Icons.drawable.ic_library, "Nothing to watch yet", "Movies and shows show up here once they’re in your library’s folders.")
}

@Composable
private fun Wordmark() = Image(
    painterResource(R.drawable.wordmark), null, Modifier.height(24.dp).semantics { heading(); contentDescription = "Lex" },
    colorFilter = ColorFilter.tint(MaterialTheme.colorScheme.onSurface),
)

/** Also there for what was downloaded before, whatever the server can do now. */
@Composable
private fun DownloadsButton() {
    if (canDownload() || LocalDownloads.current.isNotEmpty()) IconAction(Icons.drawable.ic_download, "Downloads", LocalActions.current::openDownloads)
}

@Composable
private fun AccountButton() {
    val actions = LocalActions.current
    val account by LocalContext.current.graph.account.current.collectAsStateWithLifecycle()
    val name = account?.userName.orEmpty()
    IconButton(actions::openAccount, Modifier.semantics { contentDescription = "Your account, $name" }) {
        Box(Modifier.size(32.dp).background(MaterialTheme.colorScheme.surfaceContainerHighest, CircleShape), Alignment.Center) {
            // The circle has one size, so the letter does too.
            val size = with(LocalDensity.current) { 16.dp.toSp() }
            Text(name.take(1).uppercase(), Modifier.clearAndSetSemantics {}, style = MaterialTheme.typography.labelLarge.copy(fontSize = size, lineHeight = size), color = MaterialTheme.colorScheme.onSurface)
        }
    }
}
