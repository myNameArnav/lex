@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.library

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.hasBigText
import io.github.mynamearnav.lex.ui.common.isWide

/** The order and the filters. They count at once, and the titles change behind the sheet. */
@Composable
fun ChoicesSheet(choice: Choice, genres: List<String>, onChoose: (Choice) -> Unit, onDismiss: () -> Unit) = ModalBottomSheet(
    onDismiss, sheetState = rememberBottomSheetState(SheetValue.Hidden, setOf(SheetValue.Hidden, SheetValue.Expanded)),
    containerColor = MaterialTheme.colorScheme.surfaceContainer,
) {
    Column(Modifier.verticalScroll(rememberScrollState()).padding(bottom = 16.dp)) {
        Heading("Sort by")
        Options(Sort.entries, choice.sort, { it.label }) { onChoose(choice.copy(sort = it)) }

        Heading("Show") {
            TextButton({ onChoose(choice.copy(unwatched = false, genre = null)) }, Modifier.offset(x = 12.dp).alpha(if (choice.filtered) 1f else 0f), enabled = choice.filtered) { Text("Clear") }
        }
        Row(
            Modifier.fillMaxWidth().toggleable(choice.unwatched, role = Role.Switch) { onChoose(choice.copy(unwatched = it)) }.heightIn(min = 48.dp).padding(horizontal = Side),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("Only unwatched", Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge)
            Switch(choice.unwatched, null)
        }

        if (genres.isNotEmpty()) {
            Heading("Genre")
            Options(listOf(null) + genres, choice.genre, { it ?: "Any" }) { onChoose(choice.copy(genre = it)) }
        }
    }
}

@Composable
private fun Heading(text: String, more: @Composable () -> Unit = {}) = Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = Side), Arrangement.SpaceBetween, Alignment.CenterVertically) {
    Text(text, Modifier.semantics { heading() }, style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    more()
}

/** One of a few, in two columns, or more or fewer as they fit. */
@Composable
private fun <T> Options(all: List<T>, chosen: T, name: (T) -> String, onChoose: (T) -> Unit) {
    val columns = when {
        hasBigText() -> 1
        isWide() -> 3
        else -> 2
    }
    Column(Modifier.selectableGroup().padding(horizontal = Side - 8.dp)) {
        for (row in all.chunked(columns)) Row(Modifier.fillMaxWidth()) {
            for (option in row) {
                val here = option == chosen
                Row(
                    Modifier.weight(1f).clip(MaterialTheme.shapes.small).selectable(here, role = Role.RadioButton) { onChoose(option) }.heightIn(min = 48.dp).padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(name(option), Modifier.weight(1f, false), color = if (here) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface, style = MaterialTheme.typography.bodyLarge)
                    if (here) Icon(painterResource(R.drawable.ic_check), null, Modifier.padding(start = 8.dp).size(20.dp), tint = MaterialTheme.colorScheme.primary)
                }
            }
            repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
        }
    }
}
