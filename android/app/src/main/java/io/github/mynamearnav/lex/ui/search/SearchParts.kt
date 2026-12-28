package io.github.mynamearnav.lex.ui.search

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.SearchPerson
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.ProgressLine
import io.github.mynamearnav.lex.ui.common.SectionTitle
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.card
import io.github.mynamearnav.lex.ui.common.endInset
import io.github.mynamearnav.lex.ui.common.facts
import io.github.mynamearnav.lex.ui.common.hasBigText
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.isWide
import io.github.mynamearnav.lex.ui.common.number
import io.github.mynamearnav.lex.ui.common.pressable
import io.github.mynamearnav.lex.ui.common.shownTitle
import io.github.mynamearnav.lex.ui.common.wide
import io.github.mynamearnav.lex.ui.home.cardWidth
import io.github.mynamearnav.lex.ui.library.PersonPicture

/** @param onOpen called when a result is opened, before it is */
@Composable
fun Results(found: Found, grid: LazyGridState, free: PaddingValues, onOpen: () -> Unit) {
    val actions = LocalActions.current
    val marks = LocalMarks.current
    val result = found.result
    LazyVerticalGrid(GridCells.Adaptive(340.dp), Modifier.fillMaxSize(), grid, free) {
        fun posters(key: String, title: String, all: List<Item>) {
            if (all.isNotEmpty()) wide(key) {
                Section(title) { items(all, { it.id }) { item -> PosterCard(marks.on(item, found.asked), "search", Modifier.width(cardWidth(false))) { art -> onOpen(); actions.open(item, art) } } }
            }
        }
        posters("movies", "Movies", result.movies)
        posters("shows", "Shows", result.shows)
        if (result.people.isNotEmpty()) wide("people") {
            Section("People") { items(result.people, { it.name }) { PersonCard(it) { onOpen(); actions.openPerson(it.name) } } }
        }
        if (result.episodes.isNotEmpty()) {
            wide("episodes") { SectionTitle("Episodes") }
            items(result.episodes, { it.id }, contentType = { "episode" }) { item -> EpisodeRow(marks.on(item, found.asked)) { onOpen(); actions.open(item) } }
        }
    }
}

@Composable
private fun Section(title: String, content: LazyListScope.() -> Unit) = Column(Modifier.padding(bottom = 16.dp)) {
    SectionTitle(title)
    LazyRow(contentPadding = PaddingValues(start = Side, end = Side + endInset()), horizontalArrangement = Arrangement.spacedBy(12.dp), content = content)
}

@Composable
private fun PersonCard(person: SearchPerson, onClick: () -> Unit) {
    val source = remember { MutableInteractionSource() }
    Column(Modifier.width(88.dp).pressable(source).clickable(source, null, onClickLabel = "Open", onClick = onClick), horizontalAlignment = Alignment.CenterHorizontally) {
        PersonPicture(person.image, person.name, Modifier.size(88.dp))
        Text(person.name, Modifier.padding(top = 8.dp), style = MaterialTheme.typography.titleSmall, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** An episode with its still, its name first, as that is what was searched for. */
@Composable
private fun EpisodeRow(item: Item, onClick: () -> Unit) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val source = remember { MutableInteractionSource() }
    val title = item.shownTitle(prefs)
    Row(
        Modifier.pressable(source).card(source, "Open", onClick) { actions.options(item) }.semantics { if (item.watched) stateDescription = "Watched" }.padding(start = Side, end = Side + endInset(), top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Artwork(if (item.isSpoiler(prefs)) Images.safeWide(item, 480) else Images.wide(item, 480), "", Modifier.width(128.dp).aspectRatio(16f / 9)) { item.progress?.let { ProgressLine(it) } }
        Column(Modifier.weight(1f).padding(start = 14.dp)) {
            Text(title, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(facts(item.showTitle, item.number()), Modifier.padding(top = 2.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        if (item.watched) Icon(painterResource(R.drawable.ic_check), null, Modifier.padding(start = 12.dp).size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
fun RecentSearch(q: String, onClick: () -> Unit, onForget: () -> Unit, modifier: Modifier = Modifier) =
    Row(modifier.fillMaxWidth().clickable(onClickLabel = "Search", onClick = onClick).padding(start = Side, end = 4.dp + endInset()).heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(painterResource(R.drawable.ic_history), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(q, Modifier.weight(1f).padding(horizontal = 14.dp), style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
        IconAction(R.drawable.ic_x, "Remove $q", onForget, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }

@Composable
fun genreColumns() = when {
    hasBigText() -> 1
    isWide() -> 4
    else -> 2
}

@Composable
fun GenreRow(genres: List<String>, columns: Int, onOpen: (String) -> Unit, modifier: Modifier = Modifier) =
    Row(modifier.fillMaxWidth().padding(start = Side, end = Side + endInset(), bottom = 10.dp).height(IntrinsicSize.Min), Arrangement.spacedBy(10.dp)) {
        for (genre in genres) Box(
            Modifier.weight(1f).fillMaxHeight().clip(MaterialTheme.shapes.medium).background(MaterialTheme.colorScheme.surfaceContainerHigh).clickable(onClickLabel = "Show titles") { onOpen(genre) }.heightIn(min = 56.dp).padding(horizontal = 16.dp, vertical = 8.dp),
            Alignment.CenterStart,
        ) { Text(genre, style = MaterialTheme.typography.titleMedium) }
        repeat(columns - genres.size) { Spacer(Modifier.weight(1f)) }
    }
