package io.github.mynamearnav.lex.ui.account

import android.content.Context
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.activity.compose.BackHandler
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.ui.common.Side
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** @param by who holds the copyright */
data class Part(val name: String, val license: String, val by: String)

/** What is in res/raw/licenses.txt: the parts, a line each, and then the licenses they name. */
class Licenses(text: String) {
    private val blocks = text.split("\n=== ")
    val parts = blocks.first().lines().filter { it.isNotBlank() }.map { line -> line.split(" | ").let { Part(it[0], it[1], it[2]) } }
    val texts = blocks.drop(1).associate { it.substringBefore('\n').trim() to it.substringAfter('\n').trim() }
}

@Composable
fun LicensesPage(onBack: () -> Unit) {
    val context = LocalContext.current
    val all by produceState<Licenses?>(null) { value = read(context) }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    BackHandler(open != null) { open = null }
    val part = all?.parts?.firstOrNull { it.name == open }
    if (part == null) SettingsPage("Open-source licenses", onBack) {
        all?.parts?.forEachIndexed { i, it ->
            if (i > 0) RowLine()
            ValueRow(it.name, it.license, opens = true) { open = it.name }
        }
    } else SettingsPage(part.name, { open = null }) {
        SelectionContainer { Text("${part.license}\n${part.by}\n\n${all?.texts?.get(part.license).orEmpty()}", Modifier.padding(horizontal = Side, vertical = 8.dp), style = MaterialTheme.typography.bodyMedium) }
    }
}

private suspend fun read(context: Context) = withContext(Dispatchers.IO) { Licenses(context.resources.openRawResource(R.raw.licenses).use { it.readBytes().decodeToString() }) }
