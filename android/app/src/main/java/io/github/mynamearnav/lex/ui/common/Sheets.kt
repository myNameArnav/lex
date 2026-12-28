@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.common

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.RadioButton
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
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import kotlinx.coroutines.launch

/** A sheet as tall as what is in it. What it is given to close it with runs its argument once the sheet has slid away. */
@Composable
fun Sheet(onDismiss: () -> Unit, scrolls: Boolean = true, content: @Composable (close: (then: () -> Unit) -> Unit) -> Unit) {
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

/** @param detail only where the name alone leaves a question */
data class Choice<T>(val value: T, val label: String, val detail: String? = null)

/** One of several, in a sheet that closes once it is picked. @param mark goes before the tick */
@Composable
fun <T> ChoiceSheet(title: String, choices: List<Choice<T>>, chosen: T, onDismiss: () -> Unit, mark: @Composable (Choice<T>) -> Unit = {}, onPick: (T) -> Unit) = Sheet(onDismiss, scrolls = false) { close ->
    var picked by remember { mutableStateOf(chosen) }
    Text(title, Modifier.padding(horizontal = 24.dp).padding(bottom = 8.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
    LazyColumn(Modifier.selectableGroup(), rememberLazyListState(maxOf(0, choices.indexOfFirst { it.value == chosen } - 2)), PaddingValues(bottom = 12.dp)) {
        items(choices) { choice ->
            val on = choice.value == picked
            Row(
                Modifier.fillMaxWidth().selectable(on, role = Role.RadioButton) {
                    picked = choice.value
                    close { onDismiss(); if (choice.value != chosen) onPick(choice.value) }
                }.heightIn(min = 60.dp).padding(horizontal = 24.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(choice.label, style = MaterialTheme.typography.titleMedium)
                    if (choice.detail != null) Text(choice.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                mark(choice)
                Box(Modifier.padding(start = Side).size(24.dp)) { if (on) Icon(painterResource(R.drawable.ic_check), null, tint = MaterialTheme.colorScheme.primary) }
            }
        }
    }
}

@Composable
fun Confirm(title: String, text: String, action: String, onDismiss: () -> Unit, onConfirm: () -> Unit) = AlertDialog(
    onDismiss, { TextButton({ onDismiss(); onConfirm() }) { Text(action) } }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } },
    title = { Text(title, style = MaterialTheme.typography.titleLarge) }, text = { Text(text) }, containerColor = MaterialTheme.colorScheme.surfaceContainer,
)
