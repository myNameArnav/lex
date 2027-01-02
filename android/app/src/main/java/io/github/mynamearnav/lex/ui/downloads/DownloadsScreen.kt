@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class)

package io.github.mynamearnav.lex.ui.downloads

import android.text.format.Formatter
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.data.isSpoiler
import io.github.mynamearnav.lex.data.left
import io.github.mynamearnav.lex.data.length
import io.github.mynamearnav.lex.data.number
import io.github.mynamearnav.lex.data.shownTitle
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.offline.Download
import io.github.mynamearnav.lex.offline.Hitch
import io.github.mynamearnav.lex.ui.account.PageWidth
import io.github.mynamearnav.lex.ui.account.SwitchRow
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.PageInsets
import io.github.mynamearnav.lex.ui.common.ProgressLine
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.io.IOException

/** What is on this phone and on its way there, and the room it takes. */
@Composable
fun DownloadsScreen() {
    val context = LocalContext.current
    val graph = context.graph
    val actions = LocalActions.current
    val all by graph.downloads.all.collectAsStateWithLifecycle()
    val wifiOnly by graph.downloads.wifiOnly.collectAsStateWithLifecycle()
    val moving by graph.downloads.moving.collectAsStateWithLifecycle()
    val reached by graph.downloads.reached.collectAsStateWithLifecycle()
    val space by produceState<Pair<Long, Long>?>(null, all, moving == null) { do { value = graph.downloads.space(); delay(3000) } while (moving != null) }
    val net by rememberNet()
    val scope = rememberCoroutineScope()
    var deleting by remember { mutableStateOf<List<Item>>(emptyList()) }
    val copies by graph.downloads.copies.collectAsStateWithLifecycle()
    LaunchedEffect(Unit) { graph.downloads.refresh() }
    // Otherwise the phone only asks now and then.
    LifecycleStartEffect(Unit) {
        val asking = scope.launch {
            while (true) {
                if (!graph.downloads.busy && graph.downloads.all.value.orEmpty().any { it.copies.isNotEmpty() }) try { if (graph.downloads.ask().isNotEmpty()) graph.downloads.wake() } catch (_: IOException) { }
                delay(5000)
            }
        }
        onStopOrDispose { asking.cancel() }
    }
    val list = all.orEmpty()
    val onTheWay = list.filter { !it.ready }
    val here = remember(list) { list.filter { it.ready }.shelves() }

    Scaffold(
        contentWindowInsets = PageInsets, containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                { Text("Downloads", Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge) },
                navigationIcon = { IconAction(R.drawable.ic_arrow_left, "Back", actions::back) },
                actions = { if (list.size > 1) TextButton({ deleting = list.map { it.item } }) { Text("Delete all") } },
                colors = TopAppBarDefaults.topAppBarColors(MaterialTheme.colorScheme.background, MaterialTheme.colorScheme.background),
            )
        },
    ) { free ->
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = free.calculateTopPadding(), bottom = free.calculateBottomPadding() + 24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            val row = Modifier.widthIn(max = PageWidth).fillMaxWidth()
            item("space") {
                Column(row) {
                    // The line is there from the start, so that nothing moves once the numbers are.
                    Text(
                        space?.let { (used, left) -> facts(if (list.isEmpty()) null else "${Formatter.formatShortFileSize(context, used)} used", "${Formatter.formatShortFileSize(context, left)} free on this phone") } ?: " ",
                        Modifier.padding(horizontal = Side).padding(bottom = 4.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    SwitchRow("Download on Wi-Fi only", wifiOnly) { graph.downloads.setWifiOnly(it) }
                }
            }
            if (all != null && list.isEmpty()) item("empty") {
                Message(R.drawable.ic_download, "Nothing downloaded yet", "Open a movie or an episode and tap Download to keep it on this phone.", row)
            }
            if (onTheWay.isNotEmpty()) {
                item("way") { Head("Not finished", row) }
                items(onTheWay, { it.id }) { d ->
                    DownloadRow(d, d.words(moving?.id == d.id, reached[d.id], net, wifiOnly, copies[d.id]), Modifier.animateItem().then(row), named = true, share = copies[d.id]?.let { (it.percent / 100).toFloat() } ?: reached[d.id]?.share) { deleting = listOf(d.item) }
                }
            }
            for ((name, downloads) in here) {
                item("head/$name") { Head(name.ifEmpty { "Movies" }, Modifier.animateItem().then(row)) }
                items(downloads, { it.id }) { d -> DownloadRow(d, d.words(false, null, net, wifiOnly), Modifier.animateItem().then(row), named = false) { deleting = listOf(d.item) } }
            }
        }
    }
    if (deleting.isNotEmpty()) DeleteDownloads(deleting) { deleting = emptyList() }
}

/** Movies under an empty name, then every show with its episodes in order. */
internal fun List<Download>.shelves(): List<Pair<String, List<Download>>> {
    val (episodes, movies) = partition { it.item.isEpisode }
    return listOf("" to movies.sortedBy { it.item.title }).filter { it.second.isNotEmpty() } +
        episodes.groupBy { it.item.showTitle }.toSortedMap(String.CASE_INSENSITIVE_ORDER).map { (show, of) -> show.ifEmpty { "Episodes" } to of.sortedWith(compareBy({ it.item.season }, { it.item.episode })) }
}

@Composable
private fun Head(text: String, modifier: Modifier) = Text(text, modifier.padding(horizontal = Side).padding(top = 24.dp, bottom = 4.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)

/** @param named says which show an episode is from */
@Composable
private fun DownloadRow(d: Download, words: String, modifier: Modifier, named: Boolean, share: Float? = null, onDelete: () -> Unit) {
    val graph = LocalContext.current.graph
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val scope = rememberCoroutineScope()
    val item = d.item
    val name = item.shownTitle(prefs)
    Row(modifier.combinedClickable(onClickLabel = if (d.ready) "Play" else "Open", onLongClickLabel = "Options", onLongClick = { actions.options(item) }) { if (d.ready) actions.play(item) else actions.open(item) }.heightIn(min = 72.dp).padding(start = Side, end = 4.dp, top = 8.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        if (item.isEpisode) Artwork(graph.downloads.wide(d).takeIf { !item.isSpoiler(prefs) }, "", Modifier.width(96.dp).aspectRatio(16f / 9), MaterialTheme.shapes.small) { item.progress?.let { ProgressLine(it) } }
        else Artwork(graph.downloads.poster(d), "", Modifier.width(56.dp).aspectRatio(2f / 3), MaterialTheme.shapes.small) { item.progress?.let { ProgressLine(it) } }
        Column(Modifier.weight(1f).padding(start = 12.dp)) {
            if (named && item.isEpisode) Text(item.showTitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(if (!item.isEpisode) name else if (item.isSpoiler(prefs)) item.number() else "${item.number()}  $name", style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            val stuck = d.hitch != Hitch.None && !d.ready
            Text(
                if (d.ready) facts(if (item.watched) "Watched" else item.left() ?: item.duration.takeIf { it > 0 }?.let(::length), words, if (d.hitch == Hitch.Gone) "No longer on your server" else null) else words, Modifier.padding(top = 2.dp),
                style = MaterialTheme.typography.bodyMedium, color = if (stuck) Lex.colors.warning else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (!d.ready && !stuck) LinearProgressIndicator({ share ?: 0f }, Modifier.padding(top = 8.dp).fillMaxWidth().height(4.dp), color = Lex.colors.brand, trackColor = MaterialTheme.colorScheme.outlineVariant, drawStopIndicator = {})
            if (stuck && d.hitch != Hitch.Gone) TextButton({ scope.launch { graph.downloads.retry(d.id) } }, contentPadding = PaddingValues(0.dp)) { Text("Try again") }
        }
        Spacer(Modifier.width(4.dp))
        IconAction(if (d.ready) R.drawable.ic_trash_2 else R.drawable.ic_x, if (d.ready) "Delete $name" else "Cancel $name", onDelete, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
