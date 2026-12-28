package io.github.mynamearnav.lex.ui.onboarding

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalAutofillManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.SignedIn
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.data.read
import io.github.mynamearnav.lex.ui.common.MainButton
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

data class SigningIn(val busy: Boolean = false, val error: String? = null)

/** Keeps the password here, and not in saved state, which Android may write to disk. */
class SignInModel(private val graph: Graph, private val to: SignInRoute) : ViewModel() {
    val name = TextFieldState(graph.account.lastName)
    val password = TextFieldState()
    val state = MutableStateFlow(SigningIn())

    fun signIn(done: () -> Unit) {
        if (state.value.busy) return
        val who = name.text.toString().trim()
        if (who.isEmpty() || password.text.isEmpty()) {
            state.value = SigningIn(error = "Enter your name and password.")
            return
        }
        state.value = SigningIn(busy = true)
        viewModelScope.launch {
            try {
                val body = buildJsonObject { put("name", who); put("password", password.text.toString()) }.toString().toRequestBody("application/json".toMediaType())
                val answer = lexJson.decodeFromString<SignedIn>(graph.plain.newCall(Request.Builder().url("${to.url}/api/auth/login").post(body).build()).read())
                done()
                graph.preferences.received(answer.prefs, answer.caps)
                graph.account.set(Account(to.url, answer.token, answer.user.id, answer.user.name, to.server))
                password.clearText()
                password.undoState.clearHistory()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                state.value = SigningIn(error = when ((e as? Refusal)?.code) {
                    401 -> "That name and password don’t match."
                    429 -> "Too many tries. Wait a few minutes, then try again."
                    else -> e.plainly()
                })
            }
        }
    }
}

@Composable
fun SignInStep(to: SignInRoute, onBack: () -> Unit) {
    val model = lexViewModel { SignInModel(it, to) }
    val state by model.state.collectAsStateWithLifecycle()
    val autofill = LocalAutofillManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    val submit = { model.signIn { autofill?.commit(); keyboard?.hide() } }

    val nameFocus = remember { FocusRequester() }
    val passwordFocus = remember { FocusRequester() }
    var opened by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (!opened) (if (model.name.text.isEmpty()) nameFocus else passwordFocus).requestFocus()
        opened = true
    }

    Step(onBack) {
        val url = remember(to) { to.url.toHttpUrl() }
        Text(to.server, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
        Text(ServerAddress.short(url), Modifier.padding(top = 2.dp), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (!url.isHttps && !ServerAddress.isLocal(url.host) && !ServerAddress.isTailnet(url.host)) Text(
            "This connection isn’t encrypted. Others on the way could read your password.", Modifier.padding(top = 12.dp),
            style = MaterialTheme.typography.bodyMedium, color = Lex.colors.warning,
        )
        NameField(model.name, "Name", Modifier.padding(top = 24.dp).focusRequester(nameFocus), content = ContentType.Username)
        // The button too, and not only the field.
        Column(Modifier.keptInView()) {
            PasswordField(model.password, "Password", ContentType.Password, Modifier.padding(top = 12.dp).focusRequester(passwordFocus), isError = state.error != null, action = ImeAction.Go, onAction = { submit() })
            FieldNote(state.error, Modifier.padding(top = 8.dp))
            MainButton("Sign in", submit, Modifier.fillMaxWidth().padding(top = 4.dp), busy = state.busy)
        }
    }
}
