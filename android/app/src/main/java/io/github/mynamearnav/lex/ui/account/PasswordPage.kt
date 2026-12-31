package io.github.mynamearnav.lex.ui.account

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
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalAutofillManager
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.SignedIn
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.MainButton
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.onboarding.FieldNote
import io.github.mynamearnav.lex.ui.onboarding.PasswordField
import io.github.mynamearnav.lex.ui.onboarding.keptInView
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** @param at which field the error is about: 1 the current password, 2 the new one */
data class Changing(val busy: Boolean = false, val error: String? = null, val at: Int = 0, val done: Boolean = false)

class PasswordModel(private val graph: Graph) : ViewModel() {
    val current = TextFieldState()
    val new = TextFieldState()
    val state = MutableStateFlow(Changing())

    fun change() {
        if (state.value.busy) return
        val bytes = new.text.toString().toByteArray().size
        state.value = when {
            current.text.isEmpty() -> Changing(error = "Enter your current password.", at = 1)
            new.text.length < 12 -> Changing(error = "The new password needs at least 12 characters.", at = 2)
            bytes > 72 -> Changing(error = "The new password is too long.", at = 2)
            else -> Changing(busy = true)
        }
        if (!state.value.busy) return
        // Not tied to this page: the server ends the old sign-in, so its new one must be kept.
        graph.scope.launch {
            graph.renewing.withLock {
                val account = graph.account.current.value ?: return@launch
                runCatching {
                    graph.api.send<SignedIn>("PUT", "/api/me/password", buildJsonObject { put("current", current.text.toString()); put("new", new.text.toString()) })
                }.onSuccess {
                    val now = graph.account.current.value
                    // Whoever signed out in the meantime stays signed out.
                    if (now?.signedInAt == account.signedInAt) graph.account.set(now.copy(token = it.token)) else graph.revoke(account.copy(token = it.token))
                    current.clearText()
                    new.clearText()
                    state.value = Changing(done = true)
                }.onFailure {
                    state.value = when ((it as? Refusal)?.code) {
                        403 -> Changing(error = "That isn’t your current password.", at = 1)
                        429 -> Changing(error = "Too many tries. Wait a few minutes, then try again.")
                        else -> Changing(error = it.plainly())
                    }
                }
            }
        }
    }
}

@Composable
fun PasswordPage(onBack: () -> Unit) {
    val model = lexViewModel { PasswordModel(it) }
    val state by model.state.collectAsStateWithLifecycle()
    val actions = LocalActions.current
    val autofill = LocalAutofillManager.current
    // The next thing after a password is its eye, which isn't where Next should go.
    val next = remember { FocusRequester() }
    LaunchedEffect(state.done) {
        if (state.done) {
            autofill?.commit()
            actions.say("Password changed")
            onBack()
        }
    }
    SettingsPage("Change password", onBack) {
        Column(Modifier.padding(horizontal = 16.dp).padding(top = 8.dp)) {
            Text("Changing it signs you out on all your other devices.", style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            PasswordField(model.current, "Current password", ContentType.Password, Modifier.padding(top = 20.dp), isError = state.at == 1, action = ImeAction.Next, onAction = { next.requestFocus() })
            Column(Modifier.keptInView()) {
                PasswordField(model.new, "New password", ContentType.NewPassword, Modifier.padding(top = 12.dp).focusRequester(next), isError = state.at == 2, onAction = { model.change() })
                FieldNote(state.error, Modifier.padding(top = 8.dp), "At least 12 characters")
                MainButton("Change password", model::change, Modifier.fillMaxWidth().padding(top = 4.dp), busy = state.busy)
            }
        }
    }
}
