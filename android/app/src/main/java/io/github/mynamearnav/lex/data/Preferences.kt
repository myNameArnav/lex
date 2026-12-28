package io.github.mynamearnav.lex.data

import android.content.Context
import androidx.compose.runtime.Immutable
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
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
    val subPos get() = number("subPos", 10.0)
    val subFont get() = text("subFont", "sans")
    val subBold get() = text("subWeight", "bold") == "bold"
    val subColor get() = text("subColor", "white")
    val subOpacity get() = number("subOpacity", 1.0)
    val subBg get() = flag("subBg", false)
    val subBgColor get() = text("subBgColor", "black")
    val subBgOpacity get() = number("subBgOpacity", 0.6)
    val subEdge get() = text("subEdge", "auto")
    val subEdgeColor get() = text("subEdgeColor", "black")

    fun value(key: String) = raw[key] as? JsonPrimitive
    fun with(key: String, value: JsonPrimitive?) = Preferences(JsonObject(if (value == null) raw - key else raw + (key to value)))
    fun json() = raw.toString()
}

/** The account's preferences (kept for when the server is away) and what the server can do. */
class PreferenceStore(context: Context, private val scope: CoroutineScope, private val api: () -> LexApi, private val account: AccountStore) {
    private val saved = context.getSharedPreferences("preferences", Context.MODE_PRIVATE)
    private val _current = MutableStateFlow(Preferences(saved.getString("prefs", null)?.let { runCatching { lexJson.parseToJsonElement(it) as JsonObject }.getOrNull() } ?: JsonObject(emptyMap())))
    val current: StateFlow<Preferences> = _current
    /** What the server has, for taking a change back. */
    private var accepted = _current.value
    /** Changes go out one by one, so that the last one is also the last to arrive. */
    private val turn = Mutex()
    val caps = MutableStateFlow(saved.getString("caps", null)?.let { runCatching { lexJson.decodeFromString<ServerCaps>(it) }.getOrNull() } ?: ServerCaps())

    fun received(prefs: JsonObject?, caps: ServerCaps) {
        _current.value = Preferences(JsonObject(prefs.orEmpty().filterValues { it !is JsonNull }))
        accepted = _current.value
        this.caps.value = caps
        saved.edit().putString("prefs", _current.value.json()).putString("caps", lexJson.encodeToString(ServerCaps.serializer(), caps)).apply()
    }

    /** Counts at once, and is taken back if the server doesn't accept it. The types must be those in Preferences. */
    fun set(key: String, value: JsonPrimitive?, failed: (Throwable) -> Unit = {}) {
        val user = account.current.value?.userId ?: return
        _current.update { it.with(key, value) }
        save()
        scope.launch {
            turn.withLock {
                val result = runCatching { api().setPreference(user, key, value) }
                if (account.current.value?.userId != user) return@launch
                result.onSuccess { accepted = accepted.with(key, value) }.onFailure {
                    _current.update { now -> now.with(key, accepted.value(key)) }
                    save()
                    failed(it)
                }
            }
        }
    }

    private fun save() = saved.edit().putString("prefs", _current.value.json()).apply()

    fun clear() {
        saved.edit().clear().apply()
        _current.value = Preferences()
        accepted = _current.value
        caps.value = ServerCaps()
    }
}
