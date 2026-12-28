package io.github.mynamearnav.lex.ui.detail

import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import io.github.mynamearnav.lex.data.Item

@Composable fun OptionsSheet(item: Item, onDismiss: () -> Unit) { Text(item.title) }
