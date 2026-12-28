// What the TV's screens and its player ask of the parts they share with the phone (../core).
package io.github.mynamearnav.lex.tv

import android.content.Context
import android.content.SharedPreferences
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.core.content.edit
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.ServerFinder
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.data.whyNoSignIn
import io.github.mynamearnav.lex.graph
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.Executor
import java.util.concurrent.Executors

const val TAG = "LexTV"

fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).map(::getJSONObject)
fun JSONObject.text(key: String): String = if (isNull(key)) "" else optString(key)

object Lex {
    val ui = Handler(Looper.getMainLooper())
    val net: Executor = Executors.newFixedThreadPool(3)
    /** Reports about playback, which must arrive in order. */
    val reports = Executors.newSingleThreadExecutor()
    lateinit var graph: Graph
        private set
    val finder by lazy { ServerFinder(app, graph.plain) }
    private lateinit var app: Context
    private lateinit var notes: SharedPreferences

    private val account get() = graph.account.current.value
    val base get() = account?.url.orEmpty()
    val signedIn get() = account != null

    fun load(c: Context) {
        app = c.applicationContext
        graph = c.graph
        notes = c.getSharedPreferences("lex", Context.MODE_PRIVATE)
        // Older versions kept them here.
        notes.getString("searches", null)?.let { old ->
            old.split('\n').filter { it.isNotEmpty() }.reversed().forEach(graph.settings::searched)
            notes.edit { remove("searches") }
        }
    }

    /** What was searched for on this TV, newest first. */
    val searches get() = graph.settings.searches.value.take(5)

    /** Whether this is the first time it is asked. */
    fun first(what: String) = !notes.contains(what).also { if (!it) notes.edit { putBoolean(what, true) } }

    /** @param server its name, if it is known */
    fun signIn(url: String, server: String, name: String, password: String, failed: (String) -> Unit, wanted: () -> Boolean = { true }, done: () -> Unit) {
        graph.scope.launch(Dispatchers.Main) {
            runCatching { graph.login(url, name, password) }.onFailure { failed(if (it is IOException && it !is Refusal) say(it) else it.whyNoSignIn()) }.onSuccess {
                // Whoever went elsewhere meanwhile is not signed in behind their back.
                if (!wanted()) return@launch graph.revoke(Account(url, it.token, it.user.id, it.user.name))
                graph.signIn(url, server, it)
                Log.i(TAG, "signed in")
                done()
            }
        }
    }

    fun signOut() {
        account?.let(graph::revoke)
        graph.signOut()
    }

    /** Asks the server, and answers on the main thread. */
    fun <T> ask(work: suspend LexApi.() -> T, failed: (String) -> Unit, done: (T) -> Unit) {
        // Never answers before the caller is through, also when it fails at once.
        graph.scope.launch(Dispatchers.Main) {
            runCatching { graph.api.work() }.onFailure { Log.w(TAG, "request failed: $it") }.fold(done) { failed(say(it)) }
        }
    }

    fun say(t: Throwable): String = if (t is IOException && t !is Refusal) "${t.plainly()} Check that it’s on and that this TV is connected." else t.plainly()

    // For the player, which still has its own way of asking

    fun headers(): Map<String, String> = mapOf("Authorization" to "Bearer ${account?.token.orEmpty()}")

    /** Waits for the answer, so not for the main thread. */
    fun request(method: String, path: String, body: JSONObject? = null, wait: Long = 60_000): JSONObject {
        val text = runBlocking { withTimeout(wait) { graph.api.text(method, graph.api.url(path), body?.let { lexJson.parseToJsonElement(it.toString()) }) } }
        return if (text.trimStart().startsWith("{")) JSONObject(text) else JSONObject()
    }

    /** Works in the background and answers on the main thread. */
    fun <T> run(work: () -> T, failed: (Throwable) -> Unit, on: Executor = net, done: (T) -> Unit) {
        on.execute {
            val r = runCatching(work)
            ui.post { r.onFailure { Log.w(TAG, "request failed: $it") }.fold(done, failed) }
        }
    }
}
