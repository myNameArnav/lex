package io.github.mynamearnav.lex.ui.common

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** Posters in as many columns as fit: three on a phone, or two with big text. [free] is the space a [Page] wants kept free. */
@Composable
fun PosterGrid(state: LazyGridState, free: PaddingValues, modifier: Modifier = Modifier, end: Dp = Side, scrolls: Boolean = true, content: LazyGridScope.() -> Unit) = LazyVerticalGrid(
    GridCells.Adaptive(when { hasBigText() -> 150.dp; isWide() -> 124.dp; else -> 102.dp }), modifier.fillMaxSize(), state,
    PaddingValues(start = Side, end = end + endInset(), top = free.calculateTopPadding(), bottom = free.calculateBottomPadding()),
    horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(16.dp), userScrollEnabled = scrolls, content = content,
)

/** Something across the whole width of a grid. */
fun LazyGridScope.wide(key: String, content: @Composable () -> Unit) = item(key, { GridItemSpan(maxLineSpan) }, key) { content() }
