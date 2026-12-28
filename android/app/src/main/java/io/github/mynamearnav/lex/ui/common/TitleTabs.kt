package io.github.mynamearnav.lex.ui.common

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.ui.theme.Lex

/** The title of a page that has a few sides to it: their names next to each other, the open one in full colour. */
@Composable
fun TitleTabs(names: List<String>, selected: Int, onSelect: (Int) -> Unit, modifier: Modifier = Modifier) {
    if (names.size == 1) return Text(names[0], modifier.semantics { heading() }, maxLines = 1)
    Row(modifier.horizontalScroll(rememberScrollState()).selectableGroup()) {
        names.forEachIndexed { i, name ->
            val here = i == selected
            val color by animateColorAsState(if (here) MaterialTheme.colorScheme.onSurface else Lex.colors.faint, MaterialTheme.motionScheme.fastEffectsSpec(), label = "tab")
            val view = remember { BringIntoViewRequester() }
            LaunchedEffect(here) { if (here) view.bringIntoView() }
            Text(
                name, Modifier.bringIntoViewRequester(view).selectable(here, role = Role.Tab, interactionSource = null, indication = null) { onSelect(i) }
                    .padding(end = 20.dp).heightIn(min = 48.dp).wrapContentHeight(),
                color = color, style = MaterialTheme.typography.titleLarge, maxLines = 1,
            )
        }
    }
}
