package io.github.mynamearnav.lex.ui.downloads

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.cardTitle
import io.github.mynamearnav.lex.data.episodes
import io.github.mynamearnav.lex.data.number
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.offline.Download
import io.github.mynamearnav.lex.offline.Hitch
import io.github.mynamearnav.lex.ui.common.Confirm
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.theme.Lex

/** Whether this server lets an app keep its films. */
@Composable
fun canDownload(): Boolean {
    val caps by LocalContext.current.graph.preferences.caps.collectAsStateWithLifecycle()
    return caps.offline
}

/** How far a download got, or null before it began. */
@Composable
private fun shareOf(id: Long): Float? {
    val reached by LocalContext.current.graph.downloads.reached.collectAsStateWithLifecycle()
    return reached[id]?.share
}

/** Whether the server has yet to make the copy. */
@Composable
private fun converts(id: Long): Boolean {
    val copies by LocalContext.current.graph.downloads.copies.collectAsStateWithLifecycle()
    return id in copies
}

/** Nothing yet, on its way, stuck, or here. */
@Composable
fun DownloadMark(d: Download?, quiet: Color = MaterialTheme.colorScheme.onSurfaceVariant) = when {
    d == null -> Icon(painterResource(R.drawable.ic_download), null, Modifier.size(24.dp), tint = quiet)
    d.ready -> Icon(painterResource(R.drawable.ic_download), null, Modifier.size(24.dp), tint = MaterialTheme.colorScheme.primary)
    d.hitch != Hitch.None -> Icon(painterResource(R.drawable.ic_triangle_alert), null, Modifier.size(24.dp), tint = Lex.colors.warning)
    else -> {
        val share = shareOf(d.id) ?: 0f
        CircularProgressIndicator({ share }, Modifier.size(24.dp), color = MaterialTheme.colorScheme.primary, strokeWidth = 3.dp, trackColor = MaterialTheme.colorScheme.outlineVariant)
    }
}

/** A word below the mark. */
@Composable
fun downloadWord(d: Download?): String = when {
    d == null -> "Download"
    d.ready -> "Downloaded"
    d.hitch != Hitch.None -> "Stopped"
    converts(d.id) -> "Converting"
    else -> shareOf(d.id)?.let { "${(it * 100).toInt()}%" } ?: "Waiting"
}

/** What a tap on a download does: begins it, shows how it is doing, or offers to delete it. */
@Composable
fun rememberDownloadTap(item: Item, file: Long = 0): () -> Unit {
    val actions = LocalActions.current
    val d = LocalDownloads.current[item.id]
    var asking by remember { mutableStateOf(false) }
    if (asking) DeleteDownloads(listOf(item)) { asking = false }
    return { if (d == null) actions.download(listOf(item), file) else if (d.ready) asking = true else actions.openDownloads() }
}

/** In a row of a list. */
@Composable
fun DownloadButton(item: Item, modifier: Modifier = Modifier) {
    val d = LocalDownloads.current[item.id]
    if (d == null && !canDownload()) return
    val tap = rememberDownloadTap(item)
    val says = "${downloadWord(d)}, ${item.cardTitle(LocalPreferences.current)} ${item.number()}"
    IconButton(tap, modifier.semantics { contentDescription = says }) { DownloadMark(d) }
}

/** All of a season that is in the library. */
@Composable
fun SeasonDownload(name: String, episodes: List<Item>) {
    val actions = LocalActions.current
    val downloads = LocalDownloads.current
    val here = episodes.filter { it.id in downloads }
    if (episodes.isEmpty() || here.isEmpty() && !canDownload()) return
    val missing = episodes.filter { it.id !in downloads }
    val left = missing.filter { !it.watched }
    var choosing by remember { mutableStateOf(false) }
    var asking by remember { mutableStateOf(false) }
    Box(contentAlignment = Alignment.Center) {
        IconButton({
            if (missing.isEmpty()) asking = true
            else if (here.isEmpty() && left.size in listOf(0, missing.size)) actions.download(missing)
            else choosing = true
        }, Modifier.semantics { contentDescription = when { missing.isNotEmpty() -> "Download $name"; here.all { downloads[it.id]?.ready == true } -> "$name is downloaded"; else -> "$name is in your downloads" } }) {
            Icon(painterResource(R.drawable.ic_download), null, Modifier.size(24.dp), tint = if (missing.isEmpty()) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        DropdownMenu(choosing, { choosing = false }, shape = MaterialTheme.shapes.medium, containerColor = MaterialTheme.colorScheme.surfaceContainerHigh) {
            @Composable
            fun entry(text: String, act: () -> Unit) = DropdownMenuItem({ Text(text, style = MaterialTheme.typography.titleSmall) }, { choosing = false; act() })
            entry(if (here.isEmpty()) "Download all ${episodes(missing.size)}" else "Download the other ${episodes(missing.size)}") { actions.download(missing) }
            if (left.isNotEmpty() && left.size < missing.size) entry("Download ${episodes(left.size)} you haven’t watched") { actions.download(left) }
            if (here.isNotEmpty()) entry("Delete ${episodes(here.size)} from this phone") { asking = true }
        }
    }
    if (asking) DeleteDownloads(here) { asking = false }
}

@Composable
fun DeleteDownloads(items: List<Item>, onDismiss: () -> Unit) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val one = items.singleOrNull()
    Confirm(
        if (one != null) "Delete this download?" else "Delete ${items.size} downloads?",
        (if (one == null) "They are" else "“${if (one.isEpisode) "${one.cardTitle(prefs)} ${one.number()}" else one.cardTitle(prefs)}” is") + " only deleted from this phone, not from your server.",
        "Delete", onDismiss,
    ) { actions.deleteDownloads(items.map { it.id }) }
}
