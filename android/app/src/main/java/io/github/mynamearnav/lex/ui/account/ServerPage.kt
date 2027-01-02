package io.github.mynamearnav.lex.ui.account

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.Address
import io.github.mynamearnav.lex.data.Found
import io.github.mynamearnav.lex.data.NoServer
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.ServerFinder
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.data.words
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.Confirm
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.MainButton
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.onboarding.FieldNote
import io.github.mynamearnav.lex.ui.onboarding.NameField
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch

/** @param away what can be added although nothing answers there now, as at home while someone is away */
data class Adding(val busy: Boolean = false, val error: String? = null, val away: String? = null, val done: Boolean = false)

class ServerModel(private val graph: Graph, private val finder: ServerFinder) : ViewModel() {
    val typed = TextFieldState()
    val state = MutableStateFlow(Adding())
    private var job: Job? = null

    init {
        graph.reach.look(doubt = false)
        viewModelScope.launch { snapshotFlow { typed.text.toString() }.drop(1).collect { if (!state.value.done) reset() } }
    }

    fun reset() {
        job?.cancel()
        state.value = Adding()
    }

    fun add() {
        val text = typed.text.toString()
        if (state.value.busy) return
        state.value = Adding(busy = true)
        job = viewModelScope.launch {
            val by = graph.account.current.value ?: return@launch
            state.value = if (by.key.isEmpty()) Adding(error = "Your server can’t prove yet that another address is its own. Update Lex on it first. If a proxy is in front of it, sign in at its https address.") else try {
                val server = finder.at(text)
                val host = ServerAddress.short(server.url)
                if (by.addresses.any { it.url == server.url }) Adding(error = "$host is on the list already.")
                else when (graph.reach.at(server.url)) {
                    Found.Yours -> { keep(server.url); Adding(done = true) }
                    Found.Stranger -> Adding(error = "The Lex at $host isn’t the server you signed in to.")
                    Found.Unproven -> Adding(error = "Lex can’t check that $host is your server. If a proxy is in front of it, use its https address.")
                    Found.Silent -> Adding(error = "$host stopped answering. Try again.")
                }
            } catch (e: NoServer) {
                Adding(error = e.why.words(text, "phone"), away = ServerAddress.likely(text)?.takeIf { e.why.mayBeElsewhere && by.addresses.none { a -> a.url == it } })
            }
        }
    }

    /** Lex checks it each time before using it, so nothing is lost by not knowing yet. */
    fun addAnyway() {
        keep(state.value.away ?: return)
        state.value = Adding(done = true)
    }

    private fun keep(url: String) = change { it.with(Address(url)) }
    fun remove(url: String) = change { it.without(url) }

    private fun change(how: (Account) -> Account) {
        graph.account.current.value?.let { graph.account.change(it, how) }
        graph.reach.look(again = true, doubt = false)
    }
}

/** All the ways to the server. Lex picks one by itself. */
@Composable
fun ServerPage(onBack: () -> Unit) {
    val context = LocalContext.current
    val graph = context.graph
    val model = lexViewModel { ServerModel(it, ServerFinder(context.applicationContext, it.plain)) }
    val state by model.state.collectAsStateWithLifecycle()
    val account by graph.account.current.collectAsStateWithLifecycle()
    val found by graph.reach.found.collectAsStateWithLifecycle()
    val actions = LocalActions.current
    val focus = LocalFocusManager.current
    // The keyboard would cover what went wrong.
    fun add() { focus.clearFocus(); model.add() }
    var ask by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(state.done) {
        if (state.done) {
            actions.say("Address added")
            model.typed.clearText()
            model.reset()
        }
    }
    SettingsPage("Server addresses", onBack) {
        Text(
            "Lex uses whichever works, the one at home first. It sends nothing to an address until your server has proved that it’s there.",
            Modifier.padding(horizontal = Side).padding(top = 8.dp, bottom = 12.dp), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        val here = account ?: return@SettingsPage
        here.addresses.forEachIndexed { i, address ->
            key(address.url) {
                if (i > 0) RowLine()
                AddressRow(address, here.url == address.url, here.addresses.size > 1, found[address.url]) { ask = address.url }
            }
        }
        Section("Add an address") {
            Column(Modifier.padding(horizontal = Side)) {
                NameField(model.typed, "Address", Modifier.padding(top = 4.dp), isError = state.error != null, type = KeyboardType.Uri, action = ImeAction.Done, onAction = { add() })
                FieldNote(state.error, Modifier.padding(top = 8.dp), "For example 192.168.1.10 or lex.example.com")
                MainButton("Add", ::add, Modifier.fillMaxWidth().padding(top = 12.dp), busy = state.busy)
                if (state.away != null) TextButton(model::addAnyway, Modifier.fillMaxWidth().padding(top = 4.dp)) { Text("Add anyway") }
            }
        }
    }
    ask?.let { url -> Confirm("Remove ${ServerAddress.short(url)}?", "Lex won’t look for your server there any more.", "Remove", { ask = null }) { model.remove(url) } }
}

@Composable
private fun AddressRow(address: Address, inUse: Boolean, several: Boolean, found: Found?, onRemove: () -> Unit) {
    val name = ServerAddress.short(address.url)
    Row(Modifier.fillMaxWidth().heightIn(min = 72.dp).padding(start = Side, end = 4.dp, top = 12.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) {}) {
            Text(name, style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            val state = when (found) {
                Found.Stranger -> "Another server answers here"
                Found.Unproven -> "Can’t prove that it’s your server"
                Found.Silent -> if (inUse) "Not answering" else "Not reachable now"
                Found.Yours -> if (inUse) "In use" else "Works"
                null -> if (inUse) "In use" else "Checking"
            }
            Text(facts(state, if (address.offered) "From your server" else null), Modifier.padding(top = 1.dp), style = MaterialTheme.typography.bodyMedium, color = if (found == Found.Stranger || found == Found.Unproven) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (!inUse && several) TextButton(onRemove, Modifier.semantics { contentDescription = "Remove $name" }) { Text("Remove", color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
}
