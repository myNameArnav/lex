package io.github.mynamearnav.lex.ui.library

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.PersonImage
import io.github.mynamearnav.lex.ui.common.Artwork
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.Message
import io.github.mynamearnav.lex.ui.common.PosterCard
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.wide

class PersonViewModel(graph: Graph, name: String) : ViewModel() {
    val loader = Loader(viewModelScope, graph.repository) { graph.api.person(name) }
}

/** Someone, and everything of theirs in the library. */
@Composable
fun PersonScreen(name: String) {
    val vm = lexViewModel { PersonViewModel(it, name) }
    val state by vm.loader.state.collectAsStateWithLifecycle()
    val marks = LocalMarks.current
    val person = state.data
    val grid = rememberLazyGridState()
    NamedPage(person?.name?.ifEmpty { null } ?: name, grid, vm.loader, state, titles = person?.items?.size, header = { shown ->
        Column(Modifier.fillMaxWidth().padding(bottom = 12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            PersonPicture(if (person == null) null else person.image, if (person == null) "" else shown, Modifier.size(128.dp), MaterialTheme.typography.displaySmall)
            Text(shown, Modifier.padding(top = 16.dp).semantics { heading() }, style = MaterialTheme.typography.headlineMedium, textAlign = TextAlign.Center)
            Count(person?.items?.size)
        }
    }) {
        val error = state.error
        if (person == null) {
            if (error != null) wide("problem") { Problem(error, vm.loader::retry) } else gaps()
        } else if (person.items.isEmpty()) wide("empty") { Message(R.drawable.ic_user, "No titles here", "Nothing in your library has this name on it.") }
        else items(person.items, { it.id }, contentType = { "title" }) { PosterCard(marks.on(it, state.asked), "person", Modifier.animateItem(), detail = person.roles["${it.id}"]?.ifEmpty { null }) }
    }
}

/** Someone's face, or their initials. */
@Composable
fun PersonPicture(image: PersonImage?, name: String, modifier: Modifier = Modifier, style: TextStyle = MaterialTheme.typography.titleLarge) =
    Artwork(image?.let { Images.person(it, 320) }, initials(name), modifier, CircleShape, style = style)

/** Ada Moreno Vale → AV */
fun initials(name: String): String {
    val words = name.split(' ').filter { it.firstOrNull()?.isLetter() == true }
    return listOfNotNull(words.firstOrNull(), words.drop(1).lastOrNull()).joinToString("") { it.take(1).uppercase() }
}
