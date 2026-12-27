// PROTOTYPE, throwaway: talking to the Lex server. See ../../../../../../../README.md.
package lex.prototype.tv

import android.content.Context
import android.content.SharedPreferences
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.Inet4Address
import java.net.NetworkInterface
import java.net.URL
import java.net.URLEncoder
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executor
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

const val TAG = "LexProto"

/** The server said no. */
class Refusal(val code: Int, message: String) : Exception(message)

fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).map(::getJSONObject)
fun JSONObject.text(key: String): String = if (isNull(key)) "" else optString(key)

object Lex {
    val ui = Handler(Looper.getMainLooper())
    val net: Executor = Executors.newFixedThreadPool(3)
    /** Reports about playback, which must arrive in order. */
    val reports = Executors.newSingleThreadExecutor()
    private lateinit var saved: SharedPreferences
    /** The sign-in isn't valid any more. Runs on the main thread. */
    var signedOut: () -> Unit = {}
    @Volatile var base = ""; private set
    @Volatile var token = ""; private set
    val signedIn get() = token.isNotEmpty()

    fun load(c: Context) {
        saved = c.getSharedPreferences("lex", Context.MODE_PRIVATE)
        base = saved.getString("base", "").orEmpty()
        token = saved.getString("token", "").orEmpty()
    }

    fun signIn(url: String, name: String, password: String, failed: (String) -> Unit, wanted: () -> Boolean = { true }, done: () -> Unit) {
        val to = address(url)
        run({ request("POST", "/api/auth/login", JSONObject().put("name", name.trim()).put("password", password), to, "").getString("token") }, { failed(say(it)) }) {
            // Whoever went elsewhere meanwhile is not signed in behind their back.
            if (!wanted()) return@run net.execute { runCatching { request("POST", "/api/auth/logout", null, to, it) } }
            base = to
            token = it
            saved.edit().putString("base", base).putString("token", token).apply()
            Log.i(TAG, "signed in")
            done()
        }
    }

    /** What was searched for on this TV, newest first. */
    val searches get() = saved.getString("searches", "").orEmpty().split('\n').filter { it.isNotEmpty() }

    fun forgetSearches() = saved.edit().remove("searches").apply()

    /** Whether this is the first time it is asked. */
    fun first(what: String) = !saved.contains(what).also { if (!it) saved.edit().putBoolean(what, true).apply() }

    fun searched(q: String) = saved.edit().putString("searches", (listOf(q) + searches.filter { !it.equals(q, true) }).take(5).joinToString("\n")).apply()

    fun signOut(tell: Boolean) {
        val (b, t) = base to token
        token = ""
        saved.edit().remove("token").remove("searches").apply()
        if (tell && t.isNotEmpty()) net.execute { runCatching { request("POST", "/api/auth/logout", null, b, t) } }
    }

    fun address(s: String): String {
        val u = s.trim().trimEnd('/')
        return if (u.contains("://")) u else "http://" + if (u.contains(':')) u else "$u:8420"
    }

    fun headers(): Map<String, String> = mapOf("Authorization" to "Bearer $token")

    fun request(method: String, path: String, body: JSONObject? = null, to: String = base, with: String = token, wait: Int = 60000): JSONObject {
        val c = URL(to + path).openConnection() as HttpURLConnection
        c.requestMethod = method
        c.connectTimeout = 8000
        c.readTimeout = wait
        c.setRequestProperty("User-Agent", "Lex Android TV prototype")
        if (with.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $with")
        if (body != null) {
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.outputStream.use { it.write(body.toString().toByteArray()) }
        }
        val code = c.responseCode
        val text = (if (code in 200..299) c.inputStream else c.errorStream)?.use { it.readBytes().decodeToString() }.orEmpty()
        if (code !in 200..299) throw Refusal(code, runCatching { JSONObject(text).getString("error") }.getOrNull() ?: "The server answered with error $code.")
        return when (text.trimStart().firstOrNull()) {
            '{' -> JSONObject(text)
            '[' -> JSONObject().put("list", JSONArray(text))
            else -> JSONObject()
        }
    }

    /** Works in the background and answers on the main thread. */
    fun <T> run(work: () -> T, failed: (Throwable) -> Unit, on: Executor = net, done: (T) -> Unit) {
        on.execute {
            val used = token
            val r = runCatching(work)
            ui.post {
                r.onFailure { Log.w(TAG, "request failed: $it") }
                // An answer to an old sign-in says nothing about this one.
                if ((r.exceptionOrNull() as? Refusal)?.code == 401 && used.isNotEmpty() && used == token) signedOut()
                r.fold(done, failed)
            }
        }
    }

    fun get(path: String, failed: (String) -> Unit, done: (JSONObject) -> Unit) = run({ request("GET", path) }, { failed(say(it)) }, done = done)
    fun post(path: String, body: JSONObject, failed: (String) -> Unit, done: (JSONObject) -> Unit) = run({ request("POST", path, body) }, { failed(say(it)) }, done = done)
    fun delete(path: String, failed: (String) -> Unit, done: (JSONObject) -> Unit) = run({ request("DELETE", path) }, { failed(say(it)) }, done = done)

    fun say(t: Throwable): String = when (t) {
        is Refusal -> t.message.orEmpty().replaceFirstChar { it.uppercase() }
        is IOException -> "Can’t reach the Lex server. Check that it’s on and that this TV is connected."
        is IllegalArgumentException -> "That address doesn’t look right."
        else -> "Something went wrong (${t.javaClass.simpleName})."
    }

    fun encode(s: String): String = URLEncoder.encode(s, "UTF-8")

    /** The first three numbers of the TV's own addresses. */
    private fun networks() = runCatching {
        NetworkInterface.getNetworkInterfaces().toList().filter { it.isUp && !it.isLoopback }
            .flatMap { it.inetAddresses.toList() }.filterIsInstance<Inet4Address>().filter { it.isSiteLocalAddress }.map { it.hostAddress.orEmpty().substringBeforeLast('.') }.distinct()
    }.getOrDefault(emptyList())

    /** How an address at home starts, or nothing when that is anyone's guess. */
    fun nearby() = networks().singleOrNull()?.let { "$it." }.orEmpty()

    /** Asks every address on the home network whether Lex answers there. Gives (name, address) pairs. */
    fun find(done: (List<Pair<String, String>>) -> Unit) {
        net.execute {
            val found = CopyOnWriteArrayList<Pair<String, String>>()
            val pool = Executors.newFixedThreadPool(48)
            for (prefix in networks()) for (n in 1..254) pool.execute {
                runCatching {
                    val at = "http://$prefix.$n:8420"
                    val c = URL("$at/api/public/info").openConnection() as HttpURLConnection
                    c.connectTimeout = 900
                    c.readTimeout = 4000
                    val r = JSONObject(c.inputStream.use { it.readBytes().decodeToString() })
                    if (r.has("setupRequired")) found.add(r.text("serverName").ifEmpty { "Lex" } to at)
                }
            }
            pool.shutdown()
            pool.awaitTermination(15, TimeUnit.SECONDS)
            pool.shutdownNow()
            ui.post { done(found.sortedBy { it.second }) }
        }
    }
}
