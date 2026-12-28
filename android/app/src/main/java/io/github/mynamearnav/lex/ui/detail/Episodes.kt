package io.github.mynamearnav.lex.ui.detail

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PrimaryScrollableTabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.Badge
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.OnCard
import io.github.mynamearnav.lex.ui.common.Placeholder
import io.github.mynamearnav.lex.ui.common.PlayMark
import io.github.mynamearnav.lex.ui.common.ProgressLine
import io.github.mynamearnav.lex.ui.common.SecondButton
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.card
import io.github.mynamearnav.lex.ui.common.sharedArt
import io.github.mynamearnav.lex.ui.common.facts
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.left
import io.github.mynamearnav.lex.ui.common.length
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.ui.common.shownTitle
import io.github.mynamearnav.lex.ui.theme.Lex
import java.time.LocalDate

/** The seasons of a show and the episodes of the one that is open. */
@Immutable
class Episodes(
    val seasons: List<Item>,
    val open: Item,
    /** Null until they are loaded. */
    val lines: List<EpisodeLine>?,
    val error: Throwable?,
    val next: Item?,
    val pick: (Item) -> Unit,
    val mark: (Item, Boolean) -> Unit,
    val retry: () -> Unit,
    /** Scrolls to an episode, by its place in [lines]. */
    val goTo: (Int) -> Unit,
)

/** Null on pages without episodes. */
@Composable
fun rememberEpisodes(model: TitleModel, page: TitlePage, goTo: (Int) -> Unit): Episodes? {
    val detail = page.detail ?: return null
    val marks = LocalMarks.current
    if (page.item.isSeason) {
        val lines = detail.children.map { EpisodeLine.Here(marks.onEpisode(it, page.asked)) }
        return Episodes(emptyList(), page.item.counted(lines), lines, null, page.next, {}, page.mark, {}, goTo)
    }
    if (!page.item.isShow) return null
    val missing by model.missing.collectAsStateWithLifecycle()
    val seasons = allSeasons(page.item, detail.children.map { marks.onSeason(it, page.asked) }, missing)
    // Stays where someone is, also when the next episode moves on to another season.
    var number by rememberSaveable { mutableIntStateOf(page.next?.season ?: seasons.firstOrNull()?.season ?: 0) }
    val open = seasons.firstOrNull { it.season == number } ?: seasons.firstOrNull() ?: return null
    val loader = remember(open.id) { if (open.id > 0) model.season(open.id) else null }
    val loaded = loader?.state?.collectAsState()?.value
    val here = if (loader == null) emptyList() else loaded?.data?.map { marks.onEpisode(it, loaded.asked) }
    val lines = here?.let { mergeSeason(it, missing, open.season) }
    val counted = lines?.let { open.counted(it) } ?: open
    return Episodes(seasons.map { if (it === open) counted else it }, counted, lines, loaded?.error, page.next, { number = it.season }, page.mark, { loader?.retry() }, goTo)
}

/** Counts what is on the page, which knows of a change before the season does. */
private fun Item.counted(lines: List<EpisodeLine>): Item {
    val here = lines.filterIsInstance<EpisodeLine.Here>()
    return if (here.isEmpty()) this else copy(childCount = here.size, unplayedCount = here.count { !it.item.watched })
}

fun LazyListScope.episodeList(e: Episodes, modifier: Modifier) {
    item("seasons") { SeasonHead(e, modifier.padding(top = 12.dp)) }
    val lines = e.lines
    when {
        lines != null -> items(lines, { if (it is EpisodeLine.Here) it.item.id else "missing/${(it as EpisodeLine.Missing).episode.let { m -> "${m.season}/${m.episode}" }}" }) {
            when (it) {
                is EpisodeLine.Here -> EpisodeRow(it.item, it.item.id == e.next?.id && !it.item.watched, modifier)
                is EpisodeLine.Missing -> MissingRow(it.episode, modifier)
            }
        }
        e.error != null -> item("season-problem") {
            Column(modifier.padding(horizontal = Side, vertical = 16.dp)) {
                Text(e.error.plainly(), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                SecondButton("Try again", e.retry, Modifier.padding(top = 12.dp))
            }
        }
        else -> items(e.open.childCount, { "waiting/$it" }) { WaitingRow() }
    }
}

/** More seasons than fit in a row that anyone wants to scroll. */
private const val MANY = 8

@Composable
private fun SeasonHead(e: Episodes, modifier: Modifier) = Column(modifier) {
    val at = e.seasons.indexOfFirst { it.season == e.open.season }
    var choosing by remember { mutableStateOf(false) }
    when {
        e.seasons.size > MANY -> Row(
            Modifier.padding(horizontal = Side - 8.dp).clip(MaterialTheme.shapes.small).clickable(role = Role.DropdownList) { choosing = true }.heightIn(min = 48.dp).padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(e.open.seasonName(), Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
            Icon(painterResource(R.drawable.ic_chevron_down), "Choose a season", Modifier.padding(start = 6.dp).size(22.dp))
        }
        e.seasons.size > 1 -> PrimaryScrollableTabRow(at, containerColor = Color.Transparent, edgePadding = 0.dp, divider = {}, minTabWidth = 0.dp) {
            e.seasons.forEachIndexed { i, s ->
                Tab(i == at, { e.pick(s) }, selectedContentColor = MaterialTheme.colorScheme.onSurface, unselectedContentColor = MaterialTheme.colorScheme.onSurfaceVariant) {
                    Box(Modifier.heightIn(min = 48.dp).padding(horizontal = 16.dp), Alignment.Center) { Text(s.seasonName(), style = MaterialTheme.typography.titleMedium, maxLines = 1) }
                }
            }
        }
        else -> Box(Modifier.heightIn(min = 40.dp).padding(horizontal = Side), Alignment.CenterStart) {
            Text(if (e.seasons.isEmpty()) "Episodes" else e.open.seasonName(), Modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)
        }
    }
    Row(Modifier.fillMaxWidth().padding(start = Side, end = 4.dp).heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(left(e.open.childCount, e.open.unplayedCount), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        // Further down than the first screenful it needs a way there.
        val next = e.lines?.indexOfFirst { it is EpisodeLine.Here && it.item.id == e.next?.id } ?: -1
        if (next > 4) TextButton({ e.goTo(next) }) { Text("Go to episode ${e.next?.episode}") }
        if (e.open.childCount > 0) SeasonMenu(e)
    }
    if (choosing) ChoiceSheet(
        "Seasons", e.seasons, e.open, { it.season },
        name = { it.seasonName() }, detail = { if (it.childCount == 0) "Not in your library" else left(it.childCount, it.unplayedCount) }, onPick = e.pick,
    ) { choosing = false }
}

@Composable
private fun SeasonMenu(e: Episodes) = Box {
    var open by remember { mutableStateOf(false) }
    IconAction(R.drawable.ic_ellipsis_vertical, "Options for ${e.open.seasonName()}", { open = true }, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    DropdownMenu(open, { open = false }, shape = MaterialTheme.shapes.large, containerColor = MaterialTheme.colorScheme.surfaceContainerHigh) {
        @Composable
        fun entry(text: String, on: Boolean) = DropdownMenuItem({ Text(text, style = MaterialTheme.typography.titleSmall) }, { open = false; e.mark(e.open, on) })
        if (e.open.unplayedCount > 0) entry("Mark season as watched", true)
        if (e.open.unplayedCount < e.open.childCount) entry("Mark season as not watched", false)
    }
}

private val StillWidth = 128.dp

@Composable
fun BoxScope.StillMark() = PlayMark(Modifier.align(Alignment.Center).size(32.dp))

/** The picture plays, the rest opens the episode's page. */
@Composable
private fun EpisodeRow(item: Item, next: Boolean, modifier: Modifier) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val hidden = item.isSpoiler(prefs)
    val name = item.shownTitle(prefs)
    val source = remember { MutableInteractionSource() }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Column(
        modifier.fillMaxWidth().card(source, "Open", { actions.open(item, "title/${item.showId}/${item.id}") }, { actions.options(item) })
            .semantics(mergeDescendants = true) { customActions = listOf(CustomAccessibilityAction("Play") { actions.play(item); true }) }
            .padding(horizontal = Side, vertical = 10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Artwork(
                if (hidden) Images.safeWide(item, 480) else Images.wide(item, 480), "",
                Modifier.sharedArt("title/${item.showId}/${item.id}").width(StillWidth).aspectRatio(16f / 9).clickable(remember { MutableInteractionSource() }, ripple(), onClickLabel = "Play") { actions.play(item) }.semantics { contentDescription = "Play $name" },
            ) {
                OnCard {
                    StillMark()
                    Badge(item)
                    item.progress?.let { ProgressLine(it) }
                }
            }
            Column(Modifier.padding(start = 14.dp).weight(1f)) {
                Text(if (hidden) name else "${item.episode}. $name", style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val rest = facts(item.left() ?: item.duration.takeIf { it > 0 }?.let(::length), if (item.watched) "Watched" else null)
                Text(buildAnnotatedString {
                    if (next) withStyle(SpanStyle(color = MaterialTheme.colorScheme.primary)) { append("Up next") }
                    if (next && rest.isNotEmpty()) append("\u00a0· ")
                    append(rest)
                }, Modifier.padding(top = 2.dp), style = MaterialTheme.typography.bodyMedium, color = quiet)
            }
        }
        if (!hidden && item.overview.isNotEmpty()) Story(item.overview)
    }
}

/** Two lines. A tap on them shows the rest, if there is more. */
@Composable
private fun Story(text: String) {
    var open by rememberSaveable { mutableStateOf(false) }
    var long by remember(text) { mutableStateOf(false) }
    Text(
        text,
        Modifier.padding(top = 8.dp).widthIn(max = 640.dp).then(if (long || open) Modifier.clickable(remember { MutableInteractionSource() }, null, onClickLabel = if (open) "Show less" else "Show all of it") { open = !open } else Modifier),
        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = if (open) Int.MAX_VALUE else 2, overflow = TextOverflow.Ellipsis,
        onTextLayout = { if (!open) long = it.hasVisualOverflow },
    )
}

@Composable
private fun MissingRow(episode: GuideEpisode, modifier: Modifier) = Row(
    modifier.fillMaxWidth().padding(horizontal = Side, vertical = 10.dp).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically,
) {
    val today = remember { LocalDate.now() }
    val faint = Lex.colors.faint
    val prefs = LocalPreferences.current
    Column(Modifier.weight(1f)) {
        Text(if (prefs.hideSpoilers || episode.title.isEmpty()) "Episode ${episode.episode}" else "${episode.episode}. ${episode.title}", style = MaterialTheme.typography.titleSmall, color = faint, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Text(airs(episode, today), style = MaterialTheme.typography.bodySmall, color = faint)
    }
}

@Composable
private fun WaitingRow() = Column(Modifier.fillMaxWidth().padding(horizontal = Side, vertical = 10.dp).alpha(if (rememberSlow()) 1f else 0f)) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Placeholder(Modifier.width(StillWidth).aspectRatio(16f / 9))
        Column(Modifier.padding(start = 14.dp)) {
            Placeholder(Modifier.width(140.dp).height(14.dp), MaterialTheme.shapes.extraSmall)
            Placeholder(Modifier.padding(top = 10.dp).width(70.dp).height(12.dp), MaterialTheme.shapes.extraSmall)
        }
    }
    Spacer(Modifier.height(48.dp))
}
