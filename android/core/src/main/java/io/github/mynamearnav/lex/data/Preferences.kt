package io.github.mynamearnav.lex.data

import android.content.Context
import androidx.compose.runtime.Immutable
import androidx.core.content.edit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull

/** What someone likes, shared with Lex on the web and everywhere else they sign in. */
@Immutable
data class Preferences(private val raw: JsonObject = JsonObject(emptyMap())) {
    private fun text(key: String, default: String) = (raw[key] as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull ?: default
    private fun flag(key: String, default: Boolean) = (raw[key] as? JsonPrimitive)?.takeIf { !it.isString }?.booleanOrNull ?: default
    private fun number(key: String, default: Double) = (raw[key] as? JsonPrimitive)?.takeIf { !it.isString }?.doubleOrNull ?: default

    /** Empty for each file's own. */
    val audioLang get() = text("audioLang", "")
    /** Null until someone picks one; then the phone's language counts. */
    val subLang get() = text("subLang", "").ifEmpty { null }
    /** off, auto or always */
    val subMode get() = text("subMode", "auto")
    val autoplayNext get() = flag("autoplayNext", true)
    val countdown get() = number("countdown", 10.0).toInt()
    val autoSkipIntro get() = flag("autoSkipIntro", false)
    val autoSkipCredits get() = flag("autoSkipCredits", false)
    val hideSpoilers get() = flag("hideSpoilers", false)
    val skipBack get() = number("skipBack", 10.0).toInt()
    val skipForward get() = number("skipFwd", 30.0).toInt()
    /** xsmall, small, medium, large, xlarge or huge */
    val subSize get() = text("subSize", "medium")
    /** Percent above the bottom edge. */
    val subPos get() = when (text("subPos", "")) { "low" -> 5.0; "normal" -> 10.0; "high" -> 18.0; else -> number("subPos", 10.0) } // Old versions of Lex saved words.
    val subFont get() = text("subFont", "sans")
    val subBold get() = text("subWeight", "bold") == "bold"
    val subColor get() = text("subColor", "white")
    val subOpacity get() = number("subOpacity", 1.0)
    val subBg get() = flag("subBg", false)
    val subBgColor get() = text("subBgColor", "black")
    val subBgOpacity get() = number("subBgOpacity", 0.6)
    val subEdge get() = text("subEdge", "auto")
    val subEdgeColor get() = text("subEdgeColor", "black")

    fun with(key: String, value: JsonPrimitive?) = Preferences(JsonObject(if (value == null) raw - key else raw + (key to value)))
    fun json() = raw.toString()
}

/** @param since the version from which on the server's answers have it, or null while it is on its way */
data class Choosing(val id: Int, val key: String, val value: JsonPrimitive?, val since: Int? = null)

/**
 * What the server said last, and what was chosen since. An answer may be older than a choice, and a
 * choice may be refused after the next one was made, so they are only put together to be shown.
 */
data class Chosen(private val server: Preferences = Preferences(), private val changes: List<Choosing> = emptyList(), val version: Int = 0) {
    val shown: Preferences by lazy { changes.fold(server) { all, it -> all.with(it.key, it.value) } }

    fun set(id: Int, key: String, value: JsonPrimitive?) = copy(changes = changes + Choosing(id, key, value))
    fun accepted(id: Int) = copy(changes = changes.map { if (it.id == id) it.copy(since = version + 1) else it }, version = version + 1)
    fun refused(id: Int) = copy(changes = changes.filter { it.id != id })
    /** @param asked the version when the server was asked */
    fun received(prefs: Preferences, asked: Int) = copy(server = prefs, changes = changes.filter { it.since == null || it.since > asked })
}

/** The account's preferences (kept for when the server is away) and what the server can do. */
class PreferenceStore(context: Context, private val scope: CoroutineScope, private val api: () -> LexApi, private val account: AccountStore) {
    private val saved = context.getSharedPreferences("preferences", Context.MODE_PRIVATE)
    private var chosen = Chosen(Preferences(saved.getString("prefs", null)?.let { runCatching { lexJson.parseToJsonElement(it) as JsonObject }.getOrNull() } ?: JsonObject(emptyMap())))
    private val _current = MutableStateFlow(chosen.shown)
    val current: StateFlow<Preferences> = _current
    val caps = MutableStateFlow(saved.getString("caps", null)?.let { runCatching { lexJson.decodeFromString<ServerCaps>(it) }.getOrNull() } ?: ServerCaps())
    /** Note it before asking the server for preferences. */
    val version: Int get() = chosen.version
    /** Changes go out one by one, so that the last one is also the last to arrive. */
    private val turn = Mutex()
    private var ids = 0

    /** @param asked the [version] when the server was asked, as its answer may be older than what was chosen since */
    fun received(prefs: JsonObject?, caps: ServerCaps, asked: Int = version) {
        this.caps.value = caps
        saved.edit { putString("caps", lexJson.encodeToString(ServerCaps.serializer(), caps)) }
        show(chosen.received(Preferences(JsonObject(prefs.orEmpty().filterValues { it !is JsonNull })), asked))
    }

    /** Counts at once, and is taken back if the server doesn't accept it. The types must be those in Preferences. */
    fun set(key: String, value: JsonPrimitive?, failed: (Throwable) -> Unit = {}) {
        val by = account.current.value ?: return
        val id = ++ids
        show(chosen.set(id, key, value))
        scope.launch {
            turn.withLock {
                if (account.current.value?.signedInAt != by.signedInAt) return@launch
                val result = runCatching { api().setPreference(by.userId, key, value) }
                if (account.current.value?.signedInAt != by.signedInAt) return@launch
                result.onSuccess { show(chosen.accepted(id)) }.onFailure {
                    show(chosen.refused(id))
                    failed(it)
                }
            }
        }
    }

    private fun show(to: Chosen) {
        chosen = to
        _current.value = to.shown
        saved.edit { putString("prefs", to.shown.json()) }
    }

    fun clear() {
        saved.edit { clear() }
        chosen = Chosen()
        _current.value = chosen.shown
        caps.value = ServerCaps()
    }
}
