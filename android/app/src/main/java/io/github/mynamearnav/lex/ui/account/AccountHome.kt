package io.github.mynamearnav.lex.ui.account

import android.content.Context
import android.text.format.Formatter
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import coil3.SingletonImageLoader
import io.github.mynamearnav.lex.BuildConfig
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.Choice
import io.github.mynamearnav.lex.ui.common.ChoiceSheet
import io.github.mynamearnav.lex.ui.common.Confirm
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.open
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.downloads.canDownload
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonPrimitive

private const val PROJECT = "https://github.com/myNameArnav/lex"

class AccountModel(private val graph: Graph, private val context: Context) : ViewModel() {
    /** Empty until the server told. */
    val version = MutableStateFlow("")
    /** What the pictures on this phone take, in bytes. */
    val pictures = MutableStateFlow<Long?>(null)

    init {
        viewModelScope.launch {
            val me = graph.me() ?: return@launch
            version.value = me.version.substringBefore(' ')
            graph.account.current.value?.let { if (me.serverName.isNotEmpty() && it.serverName != me.serverName) graph.account.set(it.copy(serverName = me.serverName)) }
        }
        viewModelScope.launch { measure() }
    }

    private suspend fun measure() { pictures.value = withContext(Dispatchers.IO) { SingletonImageLoader.get(context).diskCache?.size ?: 0 } }

    fun clearPictures(done: () -> Unit) {
        viewModelScope.launch {
            val loader = SingletonImageLoader.get(context)
            withContext(Dispatchers.IO) { loader.diskCache?.clear() }
            loader.memoryCache?.clear()
            measure()
            done()
        }
    }

    fun signOut() {
        graph.scope.launch {
            // The last chance for what was watched without a connection.
            withTimeoutOrNull(3000) {
                graph.ending()
                graph.downloads.send()
            }
            graph.account.current.value?.let(graph::revoke)
            graph.downloads.deleteAll()
            graph.signOut()
        }
    }
}

private enum class Ask { Countdown, SkipBack, SkipForward, Audio, Subtitles, SubtitleLanguage, Theme, Pictures, SignOut }

@Composable
fun AccountHome(onBack: () -> Unit, open: (Any) -> Unit) {
    val context = LocalContext.current
    val graph = context.graph
    val browser = LocalUriHandler.current
    val actions = LocalActions.current
    val prefs = LocalPreferences.current
    val model = lexViewModel { AccountModel(it, context.applicationContext) }
    val account by graph.account.current.collectAsStateWithLifecycle()
    val theme by graph.settings.theme.collectAsStateWithLifecycle()
    val version by model.version.collectAsStateWithLifecycle()
    val pictures by model.pictures.collectAsStateWithLifecycle()
    var ask by rememberSaveable { mutableStateOf<Ask?>(null) }
    val scroll = rememberScrollState()
    var header by remember { mutableIntStateOf(Int.MAX_VALUE) }
    val set = rememberSetter()
    val downloads = LocalDownloads.current
    // Stays while the page fades out after signing out.
    val who = remember { account } ?: return
    val server = account?.serverName ?: who.serverName
    val at = ServerAddress.short(account?.url ?: who.url)

    SettingsPage(who.userName, onBack, { scroll.value > header }, scroll) {
        Column(Modifier.fillMaxWidth().padding(horizontal = Side).padding(top = 4.dp).onSizeChanged { header = it.height }) {
            Text(who.userName, Modifier.semantics { heading() }, style = MaterialTheme.typography.displaySmall)
            if (server.isNotEmpty()) Text(server, Modifier.padding(top = 4.dp), style = MaterialTheme.typography.titleMedium)
            Text(facts(at, version.ifEmpty { null }?.let { "Lex $it" }), Modifier.padding(top = 2.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }

        Section("Playback") {
            SwitchRow("Autoplay next episode", prefs.autoplayNext) { set("autoplayNext", JsonPrimitive(it)) }
            RowLine()
            ValueRow("Up next countdown", "${prefs.countdown} seconds", enabled = prefs.autoplayNext) { ask = Ask.Countdown }
            RowLine()
            SwitchRow("Skip intros automatically", prefs.autoSkipIntro) { set("autoSkipIntro", JsonPrimitive(it)) }
            RowLine()
            SwitchRow("Skip credits automatically", prefs.autoSkipCredits) { set("autoSkipCredits", JsonPrimitive(it)) }
            RowLine()
            ValueRow("Skip back", "${prefs.skipBack} seconds") { ask = Ask.SkipBack }
            RowLine()
            ValueRow("Skip forward", "${prefs.skipForward} seconds") { ask = Ask.SkipForward }
        }
        Section("Audio and subtitles") {
            ValueRow("Audio language", if (prefs.audioLang.isEmpty()) "Original" else languageName(prefs.audioLang)) { ask = Ask.Audio }
            RowLine()
            ValueRow("Subtitles", SubtitleModes.firstOrNull { it.value == prefs.subMode }?.label ?: prefs.subMode) { ask = Ask.Subtitles }
            RowLine()
            ValueRow("Subtitle language", prefs.subLang?.let(::languageName) ?: samePhone()) { ask = Ask.SubtitleLanguage }
            RowLine()
            ValueRow("Subtitle appearance", opens = true) { open(SubtitleRoute) }
        }
        Section("Browsing") {
            SwitchRow("Hide spoilers", prefs.hideSpoilers, "Hides names, pictures and descriptions of episodes you haven’t watched") { set("hideSpoilers", JsonPrimitive(it)) }
        }
        Section("This phone") {
            if (canDownload() || downloads.isNotEmpty()) {
                ValueRow("Downloads", if (downloads.isEmpty()) "None yet" else if (downloads.size == 1) "1 title" else "${downloads.size} titles", opens = true) { actions.openDownloads() }
                RowLine()
            }
            ValueRow("Theme", Themes.first { it.value == theme }.label) { ask = Ask.Theme }
            RowLine()
            ValueRow("Clear saved pictures", pictures?.let { if (it > 0) Formatter.formatShortFileSize(context, it) else "None saved" } ?: " ", enabled = (pictures ?: 0) > 0) { ask = Ask.Pictures }
        }
        Section("Server") {
            val addresses = account?.addresses.orEmpty().size
            ValueRow("Addresses", if (addresses > 1) "$at and ${addresses - 1} more" else at, opens = true) { open(ServerRoute) }
        }
        Section("Account") {
            ValueRow("Change password", opens = true) { open(PasswordRoute) }
            RowLine()
            ValueRow("Signed-in devices", opens = true) { open(DevicesRoute) }
            RowLine()
            ValueRow("Sign out", color = MaterialTheme.colorScheme.error) { ask = Ask.SignOut }
        }
        Section("About") {
            FactRow("App version", BuildConfig.VERSION_NAME)
            RowLine()
            FactRow("Server version", version.ifEmpty { "Unknown" })
            RowLine()
            ValueRow("Open-source licenses", opens = true) { open(LicensesRoute) }
            RowLine()
            ValueRow("Lex on GitHub", end = { Icon(painterResource(R.drawable.ic_external_link), null, Modifier.size(20.dp), tint = Lex.colors.faint) }) { if (!browser.open(PROJECT)) actions.say("There’s no browser on this phone.") }
        }
    }

    val close = { ask = null }
    when (ask) {
        null -> Unit
        Ask.Countdown -> ChoiceSheet("Up next countdown", FewSeconds, prefs.countdown, close) { set("countdown", JsonPrimitive(it)) }
        Ask.SkipBack -> ChoiceSheet("Skip back", FewSeconds, prefs.skipBack, close) { set("skipBack", JsonPrimitive(it)) }
        Ask.SkipForward -> ChoiceSheet("Skip forward", SkipsForward, prefs.skipForward, close) { set("skipFwd", JsonPrimitive(it)) }
        Ask.Audio -> ChoiceSheet("Audio language", remember { listOf(Choice<String?>("", "Original")) + languageChoices(prefs.audioLang) }, prefs.audioLang, close) { set("audioLang", JsonPrimitive(it.orEmpty())) }
        Ask.Subtitles -> ChoiceSheet("Subtitles", SubtitleModes, prefs.subMode, close) { set("subMode", JsonPrimitive(it)) }
        Ask.SubtitleLanguage -> ChoiceSheet("Subtitle language", remember { listOf(Choice<String?>(null, samePhone())) + languageChoices(prefs.subLang) }, prefs.subLang, close) { set("subLang", it?.let(::JsonPrimitive)) }
        Ask.Theme -> ChoiceSheet("Theme", Themes, theme, close) { graph.settings.setTheme(it) }
        Ask.Pictures -> Confirm("Clear saved pictures?", "Lex downloads them again as you browse.", "Clear", close) { model.clearPictures { actions.say("Pictures cleared") } }
        Ask.SignOut -> Confirm("Sign out?", (if (downloads.isEmpty()) "" else "${if (downloads.size == 1) "Your download is" else "Your ${downloads.size} downloads are"} deleted from this phone. ") + "You’ll need the password for ${who.userName} to sign in again.", "Sign out", close) { model.signOut() }
    }
}

private fun samePhone() = "Same as the phone (${languageName(phoneLanguage())})"

/** Saves a preference with the account. When that fails it goes back by itself, and this says so. */
@Composable
fun rememberSetter(): (String, JsonPrimitive?) -> Unit {
    val graph = LocalContext.current.graph
    val actions = LocalActions.current
    return remember(graph, actions) { { key, value -> graph.preferences.set(key, value) { actions.say("Not saved. ${it.plainly()}") } } }
}
