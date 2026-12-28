package io.github.mynamearnav.lex.ui.library

import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import io.github.mynamearnav.lex.ui.nav.CollectionRoute

@Composable fun CollectionScreen(route: CollectionRoute) { Text(route.name) }
