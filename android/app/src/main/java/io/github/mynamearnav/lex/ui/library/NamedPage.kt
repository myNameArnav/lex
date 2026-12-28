package io.github.mynamearnav.lex.ui.library

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.ui.common.CardPlaceholder
import io.github.mynamearnav.lex.ui.common.Loaded
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.Page
import io.github.mynamearnav.lex.ui.common.PosterGrid
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.ui.common.wide

/** A page about someone or something with titles. Its [name] moves to the bar once the header is scrolled away. */
@Composable
fun <T> NamedPage(name: String, grid: LazyGridState, loader: Loader<T>, state: Loaded<T>, titles: Int?, header: @Composable (String) -> Unit, content: LazyGridScope.() -> Unit) {
    val actions = LocalActions.current
    val away by remember(grid) { derivedStateOf { grid.firstVisibleItemIndex > 0 } }
    Page(
        grid, onBack = actions::back, trouble = state.error, hasContent = titles != null, load = loader::load, refreshing = state.refreshing, onRefresh = loader::refresh,
        title = {
            AnimatedVisibility(away, enter = fadeIn(MaterialTheme.motionScheme.fastEffectsSpec()), exit = fadeOut(MaterialTheme.motionScheme.fastEffectsSpec())) {
                Text(name, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        },
    ) { free ->
        PosterGrid(grid, free) {
            wide("header") { header(name) }
            content()
        }
    }
}

/** Keeps its line while the number isn't known yet. */
@Composable
fun Count(titles: Int?) = Text(
    when (titles) { null, 0 -> " "; 1 -> "1 title"; else -> "$titles titles" }, Modifier.padding(top = 2.dp),
    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
)

/** Titles to come. */
fun LazyGridScope.gaps() = items(9, { "gap-$it" }, contentType = { "gap" }) { if (rememberSlow()) CardPlaceholder() }
