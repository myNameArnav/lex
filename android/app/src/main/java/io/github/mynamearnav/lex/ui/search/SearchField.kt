package io.github.mynamearnav.lex.ui.search

import android.app.Activity
import android.content.Intent
import android.speech.RecognizerIntent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.clearText
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.ui.common.IconAction

private val listen = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_WEB_SEARCH)

/** @param onHeard is given what someone said */
@Composable
fun SearchField(state: TextFieldState, focus: FocusRequester, onSearch: () -> Unit, onHeard: (String) -> Unit, modifier: Modifier = Modifier) {
    val keyboard = LocalSoftwareKeyboardController.current
    val packages = LocalContext.current.packageManager
    val listens = remember { listen.resolveActivity(packages) != null }
    val ear = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { answer ->
        if (answer.resultCode == Activity.RESULT_OK) answer.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()?.let(onHeard)
    }
    BasicTextField(
        state, modifier.focusRequester(focus).semantics { contentDescription = "Search" }, lineLimits = TextFieldLineLimits.SingleLine,
        textStyle = MaterialTheme.typography.bodyLarge.copy(color = MaterialTheme.colorScheme.onSurface), cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Search), onKeyboardAction = { onSearch() },
        decorator = { field ->
            Row(Modifier.background(MaterialTheme.colorScheme.surfaceContainerHigh, MaterialTheme.shapes.medium).heightIn(min = 56.dp).padding(start = 16.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(painterResource(R.drawable.ic_search), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Box(Modifier.weight(1f).padding(start = 12.dp), Alignment.CenterStart) {
                    if (state.text.isEmpty()) Text("Movies, shows and people", style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    field()
                }
                Box(Modifier.size(48.dp)) {
                    if (state.text.isNotEmpty()) IconAction(R.drawable.ic_x, "Clear", { state.clearText(); focus.requestFocus(); keyboard?.show() }, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    else if (listens) IconAction(R.drawable.ic_mic, "Search by voice", { runCatching { ear.launch(listen) } }, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        },
    )
}
