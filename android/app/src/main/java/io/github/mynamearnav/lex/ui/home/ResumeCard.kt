package io.github.mynamearnav.lex.ui.home

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Placeholder
import io.github.mynamearnav.lex.ui.common.PlaceholderLine
import io.github.mynamearnav.lex.ui.common.ProgressLine
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.card
import io.github.mynamearnav.lex.ui.common.cardTitle
import io.github.mynamearnav.lex.ui.common.endInset
import io.github.mynamearnav.lex.ui.common.facts
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.isWide
import io.github.mynamearnav.lex.ui.common.left
import io.github.mynamearnav.lex.ui.common.number
import io.github.mynamearnav.lex.ui.common.pressable
import io.github.mynamearnav.lex.ui.theme.Lex

/** What was watched last, ready to go on with. The next one takes its place when it is done with. */
@Composable
fun ResumeCard(item: Item, modifier: Modifier = Modifier) {
    val enter = MaterialTheme.motionScheme.defaultEffectsSpec<Float>()
    val exit = MaterialTheme.motionScheme.fastEffectsSpec<Float>()
    AnimatedContent(item, modifier, { fadeIn(enter) togetherWith fadeOut(exit) }, contentKey = { it.id }, label = "resume") { Resume(it) }
}

@Composable
private fun Resume(item: Item) {
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val source = remember { MutableInteractionSource() }
    val spoiler = item.isSpoiler(prefs)
    val title = item.cardTitle(prefs)
    val detail = if (item.isEpisode) facts(item.number(), if (spoiler) null else item.title) else item.year.takeIf { it > 0 }?.toString()
    ResumeLayout(
        Modifier.pressable(source).card(source, "Play", { actions.play(item) }, { actions.options(item) }).semantics(mergeDescendants = true) {},
        artwork = { modifier ->
            Artwork(if (spoiler) Images.safeWide(item, 1280) else Images.wide(item, 1280), title, modifier, MaterialTheme.shapes.large) { Going(item) }
        },
        text = {
            Column(Modifier.weight(1f)) {
                Text(title, style = if (isWide()) MaterialTheme.typography.headlineSmall else MaterialTheme.typography.titleLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (detail != null) Text(detail, Modifier.padding(top = 2.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            IconAction(R.drawable.ic_ellipsis_vertical, "Options for $title", { actions.options(item) }, Modifier.offset(x = 12.dp), MaterialTheme.colorScheme.onSurfaceVariant)
        },
    )
}

/** Below the artwork on a phone, beside it where there is more width than height. */
@Composable
private fun ResumeLayout(modifier: Modifier, artwork: @Composable (Modifier) -> Unit, text: @Composable RowScope.() -> Unit) {
    val around = Modifier.padding(start = Side, end = Side + endInset(), top = 4.dp, bottom = 20.dp)
    if (isWide()) Row(modifier.then(around).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        artwork(Modifier.width(360.dp).aspectRatio(16f / 9))
        Spacer(Modifier.width(24.dp))
        text()
    } else Column(modifier.then(around)) {
        artwork(Modifier.fillMaxWidth().aspectRatio(16f / 9))
        Row(Modifier.padding(top = 10.dp), verticalAlignment = Alignment.CenterVertically) { text() }
    }
}

@Composable
private fun BoxScope.Going(item: Item) {
    Row(
        Modifier.align(Alignment.BottomStart).fillMaxWidth().background(Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = .8f)))).padding(start = 12.dp, end = 12.dp, top = 40.dp, bottom = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(44.dp).background(Lex.colors.brand, CircleShape), Alignment.Center) {
            Icon(painterResource(R.drawable.ic_play_fill), null, Modifier.size(20.dp), tint = Lex.colors.onBrand)
        }
        item.left()?.let { Text(it, Modifier.padding(start = 12.dp), color = Color.White, style = MaterialTheme.typography.labelLarge, maxLines = 1) }
    }
    item.progress?.let { ProgressLine(it) }
}

@Composable
fun ResumePlaceholder() = ResumeLayout(Modifier, { Placeholder(it, MaterialTheme.shapes.large) }) {
    Column(Modifier.weight(1f)) {
        PlaceholderLine(MaterialTheme.typography.titleLarge, .5f)
        Spacer(Modifier.height(2.dp))
        PlaceholderLine(MaterialTheme.typography.bodyMedium, .35f)
    }
    Spacer(Modifier.size(48.dp))
}
