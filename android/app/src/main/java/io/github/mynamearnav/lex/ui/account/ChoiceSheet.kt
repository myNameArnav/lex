@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.account

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.RadioButton
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.ui.common.Side
import kotlinx.coroutines.launch

/** @param detail only where the name alone leaves a question */
data class Choice<T>(val value: T, val label: String, val detail: String? = null)

/** One of several, in a sheet that closes once it is picked. */
@Composable
fun <T> ChoiceSheet(title: String, choices: List<Choice<T>>, chosen: T, onDismiss: () -> Unit, mark: @Composable (Choice<T>) -> Unit = {}, onPick: (T) -> Unit) {
    val sheet = rememberBottomSheetState(SheetValue.Hidden, setOf(SheetValue.Hidden, SheetValue.Expanded))
    val scope = rememberCoroutineScope()
    var picked by remember { mutableStateOf(chosen) }
    val at = choices.indexOfFirst { it.value == chosen }
    ModalBottomSheet(onDismiss, sheetState = sheet, containerColor = MaterialTheme.colorScheme.surfaceContainer) {
        Text(title, Modifier.padding(horizontal = 24.dp).padding(bottom = 8.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
        LazyColumn(Modifier.selectableGroup(), rememberLazyListState(if (at > 6) at - 3 else 0)) {
            itemsIndexed(choices) { _, choice ->
                Row(
                    Modifier.fillMaxWidth().selectable(choice.value == picked, role = Role.RadioButton) {
                        picked = choice.value
                        scope.launch { sheet.hide() }.invokeOnCompletion {
                            if (it == null) { onDismiss(); if (choice.value != chosen) onPick(choice.value) }
                        }
                    }.heightIn(min = 52.dp).padding(horizontal = 24.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(choice.value == picked, null)
                    Column(Modifier.weight(1f).padding(start = Side)) {
                        Text(choice.label, style = MaterialTheme.typography.bodyLarge)
                        if (choice.detail != null) Text(choice.detail, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    mark(choice)
                }
            }
        }
    }
}
