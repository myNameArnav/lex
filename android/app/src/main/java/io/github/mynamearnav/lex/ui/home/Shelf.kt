package io.github.mynamearnav.lex.ui.home

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.data.HomeRow
import io.github.mynamearnav.lex.ui.common.AppActions
import io.github.mynamearnav.lex.ui.common.CardPlaceholder
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.SectionTitle
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.WideCard
import io.github.mynamearnav.lex.ui.common.endInset
import io.github.mynamearnav.lex.ui.common.hasBigText
import io.github.mynamearnav.lex.ui.common.isWide
import io.github.mynamearnav.lex.ui.common.rememberSlow

private val HomeRow.isWide get() = kind == "landscape"

/** Leaves the next card half in view, so that a shelf looks like it goes on. */
@Composable
fun cardWidth(landscape: Boolean): Dp = when {
    landscape -> if (hasBigText()) 300.dp else if (isWide()) 264.dp else 236.dp
    hasBigText() -> 156.dp
    else -> if (isWide()) 132.dp else 116.dp
}

/** Where all of a shelf can be seen, for those that have such a place. */
private fun AppActions.all(row: HomeRow): (() -> Unit)? = when {
    row.id == "watchlist" -> { { openMyList(false) } }
    row.id == "favorites" -> { { openMyList(true) } }
    row.libraryId > 0 -> { { openLibrary(row.libraryId) } }
    else -> null
}

@Composable
fun Shelf(row: HomeRow, modifier: Modifier = Modifier) = Column(modifier.padding(bottom = 16.dp)) {
    val all = LocalActions.current.all(row)
    val list = rememberLazyListState()
    val width = cardWidth(row.isWide)
    list.StayAtStart(row.items.first().id)
    SectionTitle(row.title, Modifier.padding(end = endInset())) {
        if (all != null) TextButton(
            all, Modifier.offset(x = 12.dp).semantics { contentDescription = "See all of ${row.title}" },
            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onSurfaceVariant),
        ) { Text("See all") }
    }
    LazyRow(state = list, contentPadding = PaddingValues(start = Side, end = Side + endInset()), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        items(row.items, { it.id }, { row.kind }) {
            val card = Modifier.animateItem().width(width)
            if (row.isWide) WideCard(it, "home/${row.id}", card) else PosterCard(it, "home/${row.id}", card)
        }
    }
}

/**
 * A list holds on to the first item on screen, so something new at the front would stay hidden.
 * This shows it, unless someone has scrolled on.
 */
@Composable
private fun LazyListState.StayAtStart(first: Any) {
    val last = remember { arrayOf(first) }
    if (last[0] == first) return
    last[0] = first
    Snapshot.withoutReadObservation { if (firstVisibleItemIndex == 0 && firstVisibleItemScrollOffset == 0) requestScrollToItem(0) }
}

/** As big as what most people see here: something to go on with, and shelves. */
@Composable
fun HomePlaceholder(free: PaddingValues) {
    if (!rememberSlow()) return
    LazyColumn(Modifier.fillMaxSize(), contentPadding = free, userScrollEnabled = false) {
        item { ResumePlaceholder() }
        items(3) { i ->
            Column(Modifier.padding(bottom = 16.dp)) {
                SectionTitle(" ")
                val width = cardWidth(i == 0)
                LazyRow(contentPadding = PaddingValues(horizontal = Side), horizontalArrangement = Arrangement.spacedBy(12.dp), userScrollEnabled = false) {
                    items(8) { CardPlaceholder(Modifier.width(width), if (i == 0) 16f / 9 else 2f / 3) }
                }
            }
        }
    }
}
