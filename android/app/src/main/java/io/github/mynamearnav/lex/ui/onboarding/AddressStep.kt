package io.github.mynamearnav.lex.ui.onboarding

import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.data.LocalNetwork
import io.github.mynamearnav.lex.data.Miss
import io.github.mynamearnav.lex.data.NoServer
import io.github.mynamearnav.lex.data.Server
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.ServerFinder
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.MainButton
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.open
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch

/**
 * @param found where to go on. In here because the page that asked may have been replaced meanwhile, as the phone was turned
 * @param new a server that answered, but has to be set up first
 */
data class Asked(val busy: Boolean = false, val error: String? = null, val found: Server? = null, val new: Server? = null)

class AddressModel(private val finder: ServerFinder) : ViewModel() {
    val state = MutableStateFlow(Asked())
    private var job: Job? = null

    fun connect(typed: String) {
        job?.cancel()
        state.value = Asked(busy = true)
        job = viewModelScope.launch {
            try {
                val server = finder.at(typed)
                state.value = if (server.isNew) Asked(new = server) else Asked(found = server)
            } catch (e: NoServer) {
                state.value = Asked(error = words(e.why, typed))
            }
        }
    }

    /** Typing starts over. */
    fun reset() {
        job?.cancel()
        state.value = Asked()
    }

    private fun words(why: Miss, typed: String): String {
        val url = ServerAddress.guesses(typed).firstOrNull() ?: return if (typed.isBlank()) "Type the address of your server." else "That doesn’t look like an address."
        val host = url.host
        return when (why) {
            Miss.NoSuchAddress -> "That doesn’t look like an address."
            Miss.Offline -> "This phone is offline."
            Miss.UnknownName -> if (ServerAddress.isTailnet(host)) "Can’t find $host. Is Tailscale on?" else "Can’t find $host. Check the spelling."
            Miss.Refused -> "Nothing answers at $host. Is Lex running there?"
            Miss.Silent -> if (ServerAddress.isTailnet(host)) "$host doesn’t answer. Is Tailscale on?" else if (ServerAddress.isLocal(host)) "$host doesn’t answer. Is this phone on the same network?" else "$host doesn’t answer."
            Miss.NotLex -> "Something answers at $host, but it isn’t Lex. Check the address and its port."
            Miss.Certificate -> "This phone doesn’t trust the certificate of $host. It may have expired or be for another address."
        }
    }
}

@Composable
fun AddressStep(onBack: () -> Unit, onServer: (Server) -> Unit) {
    val context = LocalContext.current
    val browser = LocalUriHandler.current
    var noBrowser by rememberSaveable { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val model = lexViewModel { AddressModel(ServerFinder(context.applicationContext, it.plain)) }
    val state by model.state.collectAsStateWithLifecycle()
    val last = remember { context.graph.account.lastUrl.let { if (it.isEmpty()) "" else if (it.startsWith("https")) it else ServerAddress.short(it) } }
    // Selected, so that typing another one replaces it: the address at home is no use elsewhere.
    val address: TextFieldState = rememberTextFieldState(last, TextRange(0, last.length))
    var refused by remember { mutableStateOf(false) }
    val connect = { model.connect(address.text.toString()) }
    val allow = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { if (it) connect() else refused = true }
    val submit: () -> Unit = {
        scope.launch {
            if (LocalNetwork.isBlocked(context) && LocalNetwork.isMeantBy(address.text.toString())) allow.launch(LocalNetwork.PERMISSION) else connect()
        }
    }
    LaunchedEffect(state.found) { state.found?.let { model.reset(); onServer(it) } }
    LaunchedEffect(address) { snapshotFlow { address.text.toString() }.drop(1).collect { refused = false; model.reset() } }

    val focus = remember { FocusRequester() }
    var opened by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) { if (!opened) focus.requestFocus(); opened = true }

    Step(onBack) {
        Text("Enter an address", Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
        val error = if (refused) "Lex needs access to your home network to reach this server." else state.error
        NameField(address, "Address", Modifier.padding(top = 24.dp).focusRequester(focus), isError = error != null, type = KeyboardType.Uri, action = ImeAction.Go, onAction = { submit() })
        FieldNote(error, Modifier.padding(top = 8.dp), if (state.new == null) "For example 192.168.1.10 or lex.example.com" else if (noBrowser) "There’s no browser on this phone. Open this address on another device to set it up." else "This server is new. Set it up in a browser first, then connect again.")
        MainButton("Connect", submit, Modifier.fillMaxWidth().padding(top = 12.dp), busy = state.busy)
        state.new?.let { new -> TextButton({ noBrowser = !browser.open(new.url) }, Modifier.fillMaxWidth().padding(top = 4.dp)) { Text("Open in browser") } }
        if (refused) TextButton({ context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null))) }, Modifier.fillMaxWidth().padding(top = 4.dp)) { Text("Open settings") }
    }
}
