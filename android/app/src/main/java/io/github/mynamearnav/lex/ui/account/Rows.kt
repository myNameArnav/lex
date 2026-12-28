@file:OptIn(ExperimentalMaterial3Api::class)

package io.github.mynamearnav.lex.ui.account

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.theme.Lex

/** Longer lines would put a switch far from what it switches. */
val PageWidth = 640.dp

/** A bar with a way back, over a page that scrolls. [showTitle] is for pages that also have it in large. */
@Composable
fun SettingsPage(title: String, onBack: () -> Unit, showTitle: () -> Boolean = { true }, scroll: ScrollState = rememberScrollState(), fixed: @Composable () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) =
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
        TopAppBar(
            { AnimatedVisibility(showTitle(), enter = fadeIn(tween(160)), exit = fadeOut(tween(120))) { Text(title, Modifier.semantics { heading() }, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.titleLarge) } },
            Modifier.widthIn(max = PageWidth),
            navigationIcon = { IconAction(R.drawable.ic_arrow_left, "Back", onBack) },
            windowInsets = WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal),
            colors = TopAppBarDefaults.topAppBarColors(MaterialTheme.colorScheme.background, MaterialTheme.colorScheme.background),
        )
        fixed()
        Column(Modifier.fillMaxWidth().weight(1f).imePadding().verticalScroll(scroll), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(Modifier.widthIn(max = PageWidth).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal)).padding(bottom = 24.dp), content = content)
        }
    }

/** A section. Its rows are apart by a fine line, and the section by space. */
@Composable
fun Section(title: String, content: @Composable ColumnScope.() -> Unit) = Column(Modifier.padding(top = 28.dp)) {
    Text(title, Modifier.padding(horizontal = Side).padding(bottom = 4.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
    content()
}

@Composable
fun RowLine() = HorizontalDivider(Modifier.padding(horizontal = Side), color = MaterialTheme.colorScheme.outlineVariant)

@Composable
private fun Labels(label: String, detail: String?, modifier: Modifier, color: Color = MaterialTheme.colorScheme.onSurface) = Column(modifier) {
    Text(label, style = MaterialTheme.typography.titleMedium, color = color)
    if (detail != null) Text(detail, Modifier.padding(top = 1.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

/** Opens or does something. [value] is what is chosen now. */
@Composable
fun ValueRow(label: String, value: String? = null, enabled: Boolean = true, opens: Boolean = false, color: Color = MaterialTheme.colorScheme.onSurface, end: @Composable () -> Unit = {}, onClick: () -> Unit) =
    Row(Modifier.fillMaxWidth().clickable(enabled, role = Role.Button, onClick = onClick).heightIn(min = 60.dp).padding(horizontal = Side, vertical = 10.dp).alpha(if (enabled) 1f else .45f), verticalAlignment = Alignment.CenterVertically) {
        Labels(label, value, Modifier.weight(1f), color)
        end()
        if (opens) Icon(painterResource(R.drawable.ic_chevron_right), null, Modifier.padding(start = 12.dp).size(20.dp), tint = Lex.colors.faint)
    }

/** Something to know, and nothing to do. */
@Composable
fun FactRow(label: String, value: String) = Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.heightIn(min = 60.dp).padding(horizontal = Side, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
    Labels(label, value, Modifier.weight(1f))
}

/** The whole row is the switch, for fingers and for TalkBack. */
@Composable
fun SwitchRow(label: String, on: Boolean, detail: String? = null, onChange: (Boolean) -> Unit) {
    val haptics = LocalHapticFeedback.current
    Row(
        Modifier.fillMaxWidth().toggleable(on, role = Role.Switch) {
            haptics.performHapticFeedback(if (it) HapticFeedbackType.ToggleOn else HapticFeedbackType.ToggleOff)
            onChange(it)
        }.heightIn(min = 60.dp).padding(horizontal = Side, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Labels(label, detail, Modifier.weight(1f).padding(end = 16.dp))
        Box(Modifier.heightIn(min = 32.dp), Alignment.Center) { Switch(on, null) }
    }
}
