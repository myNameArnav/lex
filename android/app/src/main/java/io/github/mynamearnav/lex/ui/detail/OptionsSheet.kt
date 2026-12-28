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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.cardDetail
import io.github.mynamearnav.lex.ui.common.cardTitle
import io.github.mynamearnav.lex.ui.common.episodes
import kotlinx.coroutines.launch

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
            Artwork(if (item.updatedAt > 0) Images.poster(item) else null, "", Modifier.width(48.dp).aspectRatio(2f / 3), MaterialTheme.shapes.extraSmall)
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
        val mark = if (item.watched) "Mark as not watched" else "Mark as watched"
        if (item.isPlayable) option(R.drawable.ic_circle_check, mark) { actions.setPlayed(item, !item.watched) }
        else if (item.childCount > 0) SheetRow(R.drawable.ic_circle_check, mark) { close { asking = !item.watched } }
        if (started) option(R.drawable.ic_x, "Remove from Continue Watching") { actions.forgetProgress(item) }
        Spacer(Modifier.height(12.dp))
    }
}

/** A sheet as tall as what is in it. What it is given to close it with runs its argument once the sheet has slid away. */
@Composable
private fun Sheet(onDismiss: () -> Unit, scrolls: Boolean = true, content: @Composable (close: (then: () -> Unit) -> Unit) -> Unit) {
    val state = rememberBottomSheetState(SheetValue.Hidden, setOf(SheetValue.Hidden, SheetValue.Expanded))
    val scope = rememberCoroutineScope()
    var closing by remember { mutableStateOf(false) }
    ModalBottomSheet(onDismiss, sheetState = state, containerColor = MaterialTheme.colorScheme.surfaceContainerLow) {
        Column(if (scrolls) Modifier.verticalScroll(rememberScrollState()) else Modifier) {
            content { then ->
                if (!closing) {
                    closing = true
                    scope.launch { state.hide() }.invokeOnCompletion { then() }
                }
            }
        }
    }
}

@Composable
private fun SheetRow(icon: Int, text: String, onClick: () -> Unit) = Row(
    Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onClick).heightIn(min = 52.dp).padding(horizontal = 24.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
) {
    Icon(painterResource(icon), null, Modifier.size(22.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    Text(text, Modifier.padding(start = 20.dp), style = MaterialTheme.typography.titleMedium)
}

/** One of several, such as seasons or versions. */
@Composable
fun <T> ChoiceSheet(title: String, all: List<T>, chosen: T, key: (T) -> Any, name: (T) -> String, detail: (T) -> String, onPick: (T) -> Unit, onDismiss: () -> Unit) = Sheet(onDismiss, scrolls = false) { close ->
    Text(title, Modifier.padding(horizontal = 24.dp).padding(bottom = 8.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
    val at = all.indexOfFirst { key(it) == key(chosen) }
    LazyColumn(state = rememberLazyListState(maxOf(0, at - 2))) {
        items(all, key) { one ->
            val on = key(one) == key(chosen)
            Row(
                Modifier.fillMaxWidth().selectable(on, role = Role.RadioButton) { close { onDismiss(); onPick(one) } }.heightIn(min = 60.dp).padding(horizontal = 24.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(name(one), style = MaterialTheme.typography.titleMedium)
                    Text(detail(one), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (on) Icon(painterResource(R.drawable.ic_check), null, Modifier.padding(start = Side).size(22.dp), tint = MaterialTheme.colorScheme.primary)
            }
        }
        item { Spacer(Modifier.height(12.dp)) }
    }
}

/** Asks before a whole show or season is marked. */
@Composable
fun MarkDialog(item: Item, on: Boolean, onDismiss: () -> Unit) {
    val actions = LocalActions.current
    val what = if (item.isSeason) (if (item.season == 0) "the specials" else "season ${item.season}") else "“${item.title}”"
    AlertDialog(
        onDismiss, { TextButton({ actions.setPlayed(item, on); onDismiss() }) { Text(if (on) "Mark as watched" else "Mark as not watched") } },
        dismissButton = { TextButton(onDismiss) { Text("Cancel") } },
        title = { Text("Mark $what as ${if (on) "watched" else "not watched"}?", style = MaterialTheme.typography.headlineSmall) },
        text = { Text("This changes ${if (item.childCount == 1) "its 1 episode" else "all ${episodes(item.childCount)}"}. Lex forgets where you stopped in any of them, and this can’t be undone.", style = MaterialTheme.typography.bodyMedium) },
        containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
    )
}
