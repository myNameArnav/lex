package io.github.mynamearnav.lex.ui.detail

import android.text.format.Formatter
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Extra
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Person
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Placeholder
import io.github.mynamearnav.lex.ui.common.PlayMark
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.SecondButton
import io.github.mynamearnav.lex.ui.common.SectionTitle
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.data.isSpoiler
import io.github.mynamearnav.lex.data.length
import io.github.mynamearnav.lex.ui.common.pressable
import io.github.mynamearnav.lex.ui.common.rememberSlow
import io.github.mynamearnav.lex.data.shownTitle

private val TextWidth = 640.dp

/** The version, the story and who made it. */
@Composable
fun About(page: TitlePage, modifier: Modifier) {
    val item = page.item
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Column(modifier.padding(horizontal = Side).widthIn(max = TextWidth)) {
        Version(page)
        Spacer(Modifier.height(8.dp))
        if (page.hidden) {
            Text("The name and story of this episode are hidden until you’ve watched it.", style = MaterialTheme.typography.bodyMedium, color = quiet)
            SecondButton("Reveal details", page.reveal, Modifier.padding(top = 12.dp), R.drawable.ic_eye)
        } else {
            if (item.tagline.isNotEmpty()) Text(item.tagline, Modifier.padding(bottom = 4.dp), style = MaterialTheme.typography.titleMedium)
            when {
                item.overview.isNotEmpty() -> LongText(item.overview)
                item.metaStatus == 0 -> Text("Lex is still looking this up.", style = MaterialTheme.typography.bodyMedium, color = quiet)
            }
        }
        val makers = item.cast.makers()
        if (makers.isNotEmpty()) Makers(makers, Modifier.padding(top = 12.dp))
    }
}

/** Where the story will be. */
@Composable
fun WaitingStory() = Column(Modifier.padding(horizontal = Side, vertical = 12.dp).widthIn(max = TextWidth).alpha(if (rememberSlow()) 1f else 0f), Arrangement.spacedBy(12.dp)) {
    for (part in listOf(1f, .94f, .6f)) Placeholder(Modifier.fillMaxWidth(part).height(16.dp), MaterialTheme.shapes.extraSmall)
}

@Composable
private fun LongText(text: String) {
    var open by rememberSaveable { mutableStateOf(false) }
    var long by remember(text) { mutableStateOf(false) }
    Column(
        Modifier.animateContentSize(MaterialTheme.motionScheme.defaultSpatialSpec())
            .then(if (long || open) Modifier.clickable(remember { MutableInteractionSource() }, null, onClickLabel = if (open) "Show less" else "Show all of it") { open = !open } else Modifier),
    ) {
        Text(
            text, style = MaterialTheme.typography.bodyLarge, maxLines = if (open) Int.MAX_VALUE else 4, overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!open) long = it.hasVisualOverflow },
        )
        if (long || open) Box(Modifier.heightIn(min = 40.dp), Alignment.CenterStart) { Text(if (open) "Less" else "More", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary) }
    }
}

@Composable
private fun Makers(makers: List<Pair<String, List<String>>>, modifier: Modifier) {
    val actions = LocalActions.current
    val link = TextLinkStyles(SpanStyle(color = MaterialTheme.colorScheme.onSurface))
    Column(modifier, Arrangement.spacedBy(4.dp)) {
        for ((words, names) in makers) Text(buildAnnotatedString {
            append("$words ")
            names.forEachIndexed { i, name ->
                if (i > 0) append(if (i == names.lastIndex) " and " else ", ")
                withLink(LinkAnnotation.Clickable(name, link) { actions.openPerson(name) }) { append(name) }
            }
        }, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Which of several files Play plays. */
@Composable
private fun Version(page: TitlePage) {
    val files = page.detail?.files.orEmpty().ordered()
    val file = page.file
    if (files.size < 2 || file == null) return
    var choosing by remember { mutableStateOf(false) }
    val what = if (files.inParts()) "Part" else "Version"
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clip(MaterialTheme.shapes.small).clickable(role = Role.DropdownList) { choosing = true }, verticalAlignment = Alignment.CenterVertically) {
        Text(what, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(file.versionName(files), Modifier.weight(1f).padding(horizontal = 12.dp), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.End, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Icon(painterResource(R.drawable.ic_chevron_down), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (choosing) {
        val context = LocalContext.current
        ChoiceSheet(
            if (files.inParts()) "Parts" else "Versions", files, file, { it.id },
            name = { it.versionName(files) },
            detail = { if (it.unreadable) "Can’t be read" else listOfNotNull(if (it.duration > 0) length(it.duration) else null, Formatter.formatShortFileSize(context, it.size)).joinToString("\u00a0· ") },
            onPick = { page.choose(it.id) },
        ) { choosing = false }
    }
}

/** Everything below the story, or below the episodes. */
@Composable
fun Rest(model: TitleModel, page: TitlePage, modifier: Modifier) = Column(modifier) {
    val detail = page.detail ?: return@Column
    val item = page.item
    if (item.isEpisode) Neighbours(page)
    val cast = item.cast.players()
    if (cast.isNotEmpty() && !page.hidden) Cast(item, cast)
    if (detail.extras.isNotEmpty()) Extras(item, detail.extras)
    val together by model.collection.collectAsStateWithLifecycle()
    val others = together.data.orEmpty().filter { it.id != item.id }
    val collection = detail.collection
    if (collection != null && others.isNotEmpty()) {
        val actions = LocalActions.current
        val marks = LocalMarks.current
        val name = collection.name.let { if (it.contains("collection", true)) it else "$it collection" }
        Shelf(name, more = { TextButton({ actions.openCollection(collection.id, collection.name) }) { Text("See all") } }) {
            items(others, { it.id }) { PosterCard(marks.on(it, together.asked), "title/${item.id}/collection", Modifier.width(116.dp)) }
        }
    }
    if (page.file != null) FileFacts(page)
}

@Composable
private fun Shelf(title: String, more: @Composable () -> Unit = {}, content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit) {
    SectionTitle(title, Modifier.padding(top = 16.dp)) { more() }
    LazyRow(contentPadding = PaddingValues(start = Side, end = Side, top = 4.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), content = content)
}

@Composable
private fun Cast(item: Item, cast: List<IndexedValue<Person>>) {
    val actions = LocalActions.current
    Shelf("Cast and crew") {
        items(cast, { it.index }) { (index, person) ->
            val source = remember { MutableInteractionSource() }
            Column(
                Modifier.width(88.dp * LocalDensity.current.fontScale.coerceIn(1f, 1.5f)).pressable(source).clickable(source, null, role = Role.Button) { actions.openPerson(person.name) }, horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Artwork(if (person.image.isEmpty()) null else Images.person(item, index), person.name.initials(), Modifier.size(76.dp), CircleShape)
                Text(person.name, Modifier.padding(top = 8.dp), style = MaterialTheme.typography.titleSmall, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(person.role, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

private fun String.initials() = split(' ').filter { it.isNotEmpty() }.let { if (it.size > 1) listOf(it.first(), it.last()) else it }.joinToString("") { it.take(1) }

@Composable
private fun Extras(item: Item, extras: List<Extra>) {
    val actions = LocalActions.current
    val trailers = extras.all { it.type == "trailer" }
    val shelf = if (!trailers) "Extras" else if (extras.size == 1) "Trailer" else "Trailers"
    Shelf(shelf) {
        items(extras, { it.id }) { extra ->
            val source = remember { MutableInteractionSource() }
            Column(Modifier.width(220.dp).pressable(source).clickable(source, null, onClickLabel = "Play", role = Role.Button) { actions.play(item, 0.0, extra.id) }) {
                Artwork(Images.extra(extra), "", Modifier.fillMaxWidth().aspectRatio(16f / 9)) { PlayMark(Modifier.align(Alignment.Center)) }
                val name = extra.title.ifEmpty { "Extra" }
                if (name != shelf) Text(name, Modifier.padding(top = 8.dp), style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (extra.duration > 0) Text(length(extra.duration), Modifier.padding(top = if (name == shelf) 8.dp else 0.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** The episodes before and after. They take this page's place, so Back still leads out. */
@Composable
private fun Neighbours(page: TitlePage) {
    val detail = page.detail ?: return
    val actions = LocalActions.current
    val season = (detail.season ?: return).let { if (it.showTitle.isEmpty()) it.copy(showTitle = page.item.showTitle, showId = page.item.showId) else it }
    SectionTitle(if (page.item.season == 0) "More specials" else "More from season ${page.item.season}", Modifier.padding(top = 16.dp)) {
        TextButton({ actions.open(season) }) { Text("All episodes") }
    }
    Row(Modifier.padding(start = Side, end = Side, top = 4.dp).widthIn(max = 560.dp), Arrangement.spacedBy(12.dp)) {
        for ((label, episode) in listOf("Previous" to detail.prev, "Next" to detail.next)) {
            if (episode == null) { Spacer(Modifier.weight(1f)); continue }
            val source = remember { MutableInteractionSource() }
            val hidden = episode.isSpoiler(LocalPreferences.current)
            Column(Modifier.weight(1f).pressable(source).clickable(source, null, onClickLabel = "Open", role = Role.Button) { actions.open(episode, instead = true) }) {
                Artwork(if (hidden) Images.safeWide(episode, 480) else Images.wide(episode, 480), "", Modifier.fillMaxWidth().aspectRatio(16f / 9))
                Text(
                    if (episode.season == page.item.season) label else "$label, season ${episode.season}", Modifier.padding(top = 8.dp),
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text((if (hidden) "" else "${episode.episode}. ") + episode.shownTitle(LocalPreferences.current), style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

@Composable
private fun FileFacts(page: TitlePage) {
    val file = page.file ?: return
    val context = LocalContext.current
    val size = Formatter.formatShortFileSize(context, file.size)
    SectionTitle("File", Modifier.padding(top = 16.dp))
    Column(Modifier.padding(horizontal = Side).widthIn(max = TextWidth), Arrangement.spacedBy(8.dp)) {
        when {
            file.unreadable -> Text("Lex can’t read this file.", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            file.info == null -> Text("Lex hasn’t looked into this file yet. It does so the first time it’s played.", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            else -> {
                Fact("Picture", file.picture())
                Fact("Sound", file.sound().ifEmpty { "None" })
                Fact("Subtitles", file.subtitles.orEmpty().languages().ifEmpty { "None" })
            }
        }
        Fact("Size", size)
    }
}

@Composable
private fun Fact(name: String, value: String) = Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}) {
    Text(name, Modifier.width(with(LocalDensity.current) { 84.sp.toDp() }), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    Text(value, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
}
