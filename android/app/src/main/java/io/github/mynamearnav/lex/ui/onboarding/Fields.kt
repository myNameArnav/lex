package io.github.mynamearnav.lex.ui.onboarding

import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.KeyboardActionHandler
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedSecureTextField
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PlatformImeOptions
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.ui.common.IconAction
import kotlinx.coroutines.flow.collectLatest

private val FieldShape = RoundedCornerShape(12.dp)
/** Nobody dictates an address or a password. Keyboards that know this leave their microphone out. */
private val NoMicrophone = PlatformImeOptions("nm,com.google.android.inputmethod.latin.noMicrophoneKey")

/** A line of text that is a name or an address, so nothing corrects it. */
@Composable
fun NameField(
    state: TextFieldState, label: String, modifier: Modifier = Modifier, isError: Boolean = false,
    type: KeyboardType = KeyboardType.Text, action: ImeAction = ImeAction.Next, content: ContentType? = null, onAction: KeyboardActionHandler? = null,
) = OutlinedTextField(
    state, modifier.keptInView().fillMaxWidth().semantics { if (content != null) contentType = content }, label = { Text(label) }, isError = isError, shape = FieldShape,
    keyboardOptions = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = type, imeAction = action, platformImeOptions = NoMicrophone),
    onKeyboardAction = onAction, lineLimits = TextFieldLineLimits.SingleLine,
)

@Composable
fun PasswordField(state: TextFieldState, label: String, content: ContentType, modifier: Modifier = Modifier, isError: Boolean = false, action: ImeAction = ImeAction.Done, onAction: KeyboardActionHandler? = null) {
    var shown by rememberSaveable { mutableStateOf(false) }
    OutlinedSecureTextField(
        state, modifier.fillMaxWidth().semantics { contentType = content }, label = { Text(label) }, isError = isError, shape = FieldShape,
        textObfuscationMode = if (shown) TextObfuscationMode.Visible else TextObfuscationMode.RevealLastTyped,
        trailingIcon = { IconAction(if (shown) R.drawable.ic_eye_off else R.drawable.ic_eye, if (shown) "Hide password" else "Show password", { shown = !shown }, tint = MaterialTheme.colorScheme.onSurfaceVariant) },
        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Password, imeAction = action, platformImeOptions = NoMicrophone),
        onKeyboardAction = onAction,
    )
}

/** What went wrong, or else a hint. It has room for two lines from the start, so nothing below it moves. */
@Composable
fun FieldNote(error: String?, modifier: Modifier = Modifier, hint: String = "") = Text(
    error ?: hint, modifier.fillMaxWidth().semantics { if (error != null) liveRegion = LiveRegionMode.Polite },
    minLines = 2, style = MaterialTheme.typography.bodyMedium, color = if (error != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
)

/**
 * Scrolls to all of this while something in it has the keyboard. By itself Compose only scrolls to
 * the line being typed, and the keyboard would hide the rest of the field, or the button below it.
 */
@Composable
fun Modifier.keptInView(): Modifier {
    val place = remember { BringIntoViewRequester() }
    var focused by remember { mutableStateOf(false) }
    val ime = WindowInsets.ime
    val density = LocalDensity.current
    LaunchedEffect(place) { snapshotFlow { if (focused) ime.getBottom(density) else 0 }.collectLatest { if (it > 0) place.bringIntoView() } }
    return onFocusChanged { focused = it.hasFocus }.bringIntoViewRequester(place)
}
