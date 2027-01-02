@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.downloads

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.episodes
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.offline.Way
import io.github.mynamearnav.lex.offline.copySize
import io.github.mynamearnav.lex.offline.isLargerThan
import io.github.mynamearnav.lex.player.Names
import io.github.mynamearnav.lex.ui.common.Sheet
import java.io.IOException

/** What can be had of a title, or that it couldn't be found out. */
private class Offer(val files: List<Pair<MediaFile, Way>>?)

/** The original, or a smaller copy that the server makes first. @param onPick gets how large the picture may be in kbit/s, or 0 for the original */
@Composable
fun DownloadSheet(items: List<Item>, file: Long, onDismiss: () -> Unit, onPick: (Int) -> Unit) = Sheet(onDismiss) { close ->
    val graph = LocalContext.current.graph
    val caps by graph.preferences.caps.collectAsStateWithLifecycle()
    val one = items.singleOrNull()
    val offer by produceState(if (one == null) Offer(null) else null, one?.id, file) {
        if (one != null) value = Offer(try { graph.downloads.offer(one.id, file).ifEmpty { null } } catch (_: IOException) { null })
    }
    val files = offer?.files
    Column(Modifier.padding(bottom = 16.dp)) {
        Text(if (one != null) "Download" else "Download ${episodes(items.size)}", Modifier.padding(horizontal = 24.dp).padding(bottom = 8.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge)

        @Composable
        fun option(name: String, detail: String, enabled: Boolean, kbps: Int) = Column(
            Modifier.fillMaxWidth().clickable(enabled, role = Role.Button) { close { onDismiss(); onPick(kbps) } }.heightIn(min = 60.dp).padding(horizontal = 24.dp, vertical = 8.dp).alpha(if (enabled) 1f else .5f),
            Arrangement.Center, Alignment.Start,
        ) {
            Text(name, style = MaterialTheme.typography.titleMedium)
            // The line is there from the start, so that nothing moves once it is known.
            Text(detail, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }

        val unplayable = files.orEmpty().any { it.second.kbps > 0 }
        option("Original", when {
            offer == null -> " "
            files == null -> if (one != null) "As it is on your server" else "As they are on your server"
            unplayable -> "This phone can’t play its video format"
            else -> facts(Names.version(files.first().first.copy(edition = "")), Names.size(files.sumOf { it.first.size }), if (files.any { it.second.copied }) "sound converted for this phone" else null)
        }, !unplayable, 0)
        for (kbps in SMALLER) {
            val seconds = files?.sumOf { it.first.duration }?.takeIf { it > 0 } ?: items.sumOf { it.duration }
            val smaller = files == null || unplayable || files.any { it.first.isLargerThan(kbps) }
            val height = listOfNotNull(heightOf(kbps), caps.maxTranscodeHeight.takeIf { it > 0 }, files?.maxOf { it.first.height }?.takeIf { it > 0 }).min()
            option(Names.quality(kbps), when {
                offer == null -> " "
                !smaller -> "The original is no larger than this"
                else -> facts(if (files == null) "Up to ${height}p" else "${height}p", if (seconds > 0) "${if (files == null) "at most" else "about"} ${Names.size(copySize(kbps, seconds))}" else null)
            }, smaller, kbps)
        }
        Text("Your server makes the smaller copies while nobody is watching. That can take hours.", Modifier.padding(horizontal = 24.dp, vertical = 8.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

private val SMALLER = listOf(8000, 4000, 1500)
/** As the server scales them (heightForBitrate in internal/stream/decide.go). */
private fun heightOf(kbps: Int) = when { kbps >= 8000 -> 1080; kbps >= 3000 -> 720; else -> 480 }
