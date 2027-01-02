@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.detail

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.cardDetail
import io.github.mynamearnav.lex.data.cardTitle
import io.github.mynamearnav.lex.data.episodes
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.Confirm
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Sheet
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.downloads.canDownload

/**
 * Everything that can be done with a title.
 * @param here the title's own page is what is open, so there is no need for a way to it
 * @param file the version chosen there, or 0 for the best one
 */
@Composable
fun OptionsSheet(item: Item, here: Boolean = false, file: Long = 0, onDismiss: () -> Unit) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    // A whole show or season is only marked after a question, which comes once the sheet is gone.
    var asking by remember { mutableStateOf<Boolean?>(null) }
    asking?.let { on -> MarkDialog(item, on, onDismiss); return }

    Sheet(onDismiss) { close ->
        Row(Modifier.fillMaxWidth().padding(start = 24.dp, end = 24.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Artwork(if (item.updatedAt > 0) Images.poster(item) else null, "", Modifier.width(48.dp).aspectRatio(2f / 3), MaterialTheme.shapes.small)
            Column(Modifier.padding(start = 16.dp)) {
                Text(if (item.isSeason) item.showTitle.ifEmpty { item.seasonName() } else item.cardTitle(prefs), Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val detail = if (item.isSeason) item.seasonName() else item.cardDetail(prefs)
                if (detail.isNotEmpty()) Text(detail, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
        @Composable
        fun option(icon: Int, text: String, act: () -> Unit) = SheetRow(icon, text) { close { onDismiss(); act() } }

        val started = item.progress != null
        if (item.isPlayable) option(R.drawable.ic_play, if (started) "Resume" else "Play") { actions.play(item, file = file) }
        if (started) option(R.drawable.ic_rotate_ccw, "Start over") { actions.play(item, 0.0, file) }
        if (!here) option(R.drawable.ic_info, when (item.kind) { "episode" -> "About this episode"; "movie" -> "About this movie"; "season" -> "Open season"; else -> "Open show" }) { actions.open(item) }
        if (item.showId > 0 && !item.isShow) option(R.drawable.ic_tv, "Go to show") { actions.open(Item(id = item.showId, kind = "show", title = item.showTitle)) }
        if (item.isMovie || item.isShow) {
            val listed = item.userData?.watchlist == true
            val liked = item.userData?.favorite == true
            option(if (listed) R.drawable.ic_bookmark_fill else R.drawable.ic_bookmark, if (listed) "Remove from watchlist" else "Add to watchlist") { actions.setWatchlist(item, !listed) }
            option(if (liked) R.drawable.ic_heart_fill else R.drawable.ic_heart, if (liked) "Remove from favorites" else "Add to favorites") { actions.setFavorite(item, !liked) }
        }
        val saved = LocalDownloads.current[item.id]
        if (item.isPlayable && saved != null) SheetRow(R.drawable.ic_trash_2, if (saved.ready) "Delete download" else "Cancel download") { close { onDismiss(); actions.deleteDownloads(listOf(item.id)) } }
        else if (item.isPlayable && canDownload()) option(R.drawable.ic_download, "Download") { actions.download(listOf(item), file) }
        val mark = if (item.watched) "Mark as not watched" else "Mark as watched"
        if (item.isPlayable) option(R.drawable.ic_circle_check, mark) { actions.setPlayed(item, !item.watched) }
        else if (item.childCount > 0) SheetRow(R.drawable.ic_circle_check, mark) { close { asking = !item.watched } }
        if (started) option(R.drawable.ic_x, "Remove from Continue watching") { actions.forgetProgress(item) }
        Spacer(Modifier.height(12.dp))
    }
}

@Composable
private fun SheetRow(icon: Int, text: String, onClick: () -> Unit) = Row(
    Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onClick).heightIn(min = 56.dp).padding(horizontal = 24.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
) {
    Icon(painterResource(icon), null, Modifier.size(24.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    Text(text, Modifier.padding(start = 20.dp), style = MaterialTheme.typography.titleMedium)
}

/** Asks before a whole show or season is marked. */
@Composable
fun MarkDialog(item: Item, on: Boolean, onDismiss: () -> Unit) {
    val actions = LocalActions.current
    val what = if (item.isSeason) (if (item.season == 0) "the specials" else "season ${item.season}") else "“${item.title}”"
    Confirm(
        "Mark $what as ${if (on) "watched" else "not watched"}?",
        "This changes ${if (item.childCount == 1) "its 1 episode" else "all ${episodes(item.childCount)}"}. Lex forgets where you stopped in any of them, and this can’t be undone.",
        if (on) "Mark as watched" else "Mark as not watched", onDismiss,
    ) { actions.setPlayed(item, on) }
}
