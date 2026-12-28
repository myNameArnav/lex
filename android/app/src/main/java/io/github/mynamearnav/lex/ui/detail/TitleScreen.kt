package io.github.mynamearnav.lex.ui.detail

import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import io.github.mynamearnav.lex.ui.nav.TitleRoute

@Composable fun TitleScreen(route: TitleRoute) { Text(route.title) }
