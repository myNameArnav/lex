package io.github.mynamearnav.lex

import android.content.Context
import android.os.Build
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.AccountStore
import io.github.mynamearnav.lex.data.Address
import io.github.mynamearnav.lex.data.AppSettings
import io.github.mynamearnav.lex.data.Errand
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.LexRepository
import io.github.mynamearnav.lex.data.Me
import io.github.mynamearnav.lex.data.PreferenceStore
import io.github.mynamearnav.lex.data.Reach
import io.github.mynamearnav.lex.data.Seal
import io.github.mynamearnav.lex.data.ServerCalls
import io.github.mynamearnav.lex.data.SignedIn
import io.github.mynamearnav.lex.data.Signing
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.data.read
import io.github.mynamearnav.lex.offline.Downloads
import io.github.mynamearnav.lex.player.NetworkWatch
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.util.concurrent.TimeUnit

/** The parts that live as long as the app. */
class Graph(app: Context, version: String) {
    /** Who Lex hears from. A header takes plain letters only. */
    val agent = "Lex/$version (Android ${Build.VERSION.RELEASE}; ${Build.MODEL.filter { it.code in 32..126 }})"
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    val account = AccountStore(app)
    val settings = AppSettings(app)
    /** Has no cookies: Lex would take its cookie over the token. */
    val plain: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .addInterceptor { it.proceed(it.request().newBuilder().header("User-Agent", agent).build()) }
        .build()
    /** Held while the server replaces the token. What it says to the old one in the meantime doesn't count. */
    val renewing = Mutex()
    private val seal = Seal(plain)
    /** For the server, at whichever of its addresses works. Signs its requests. */
    val http = ServerCalls(
        plain, { account.current.value },
        Signing(
            { it.tag(Errand::class.java)?.by },
            moved = { from, url -> scope.launch { account.change(from) { if (it.url != from.url) it else it.copy(url = url, addresses = it.addresses.filter { a -> a.url != from.url && a.url != url } + Address(url)) } } },
            // An answer to an old sign-in says nothing about a newer one.
            refused = { by -> scope.launch { renewing.withLock { if (account.current.value?.token == by.token) signOut() } } },
        ),
        isStranger = { reach.isStranger(it) }, prove = { reach.prove(it) }, used = { reach.used(it) }, failed = { reach.failed(it) },
    )
    /** Which of the server's addresses is in use. */
    val reach: Reach = Reach(scope, account, seal) { http.leave(it) }
    val api = LexApi(http, account, reach)
    val repository = LexRepository(app, api, account)
    val preferences: PreferenceStore = PreferenceStore(app, scope, { api }, account)
    private val network = NetworkWatch(app) { reach.networkChanged() }

    val downloads = Downloads(app, this)

    /** Asks the server about whoever is signed in, and takes over their preferences. Null when it didn't say, or they left in the meantime. */
    suspend fun me(): Me? {
        val asker = account.current.value ?: return null
        val asked = preferences.version
        val me = runCatching { api.me() }.getOrNull() ?: return null
        if (account.current.value?.signedInAt != asker.signedInAt) return null
        val before = account.current.value
        account.know(asker, me)
        // It may be new how to know the server, or where else it is.
        account.current.value?.let { now -> if (now.key.isEmpty()) scope.launch { reach.learn(now, me) } else if (now.addresses != before?.addresses) reach.look(again = true) }
        preferences.received(me.prefs, me.caps, asked)
        return me
    }

    /** Asks a server for a sign-in. It only counts once it is given to [signIn]. */
    suspend fun login(url: String, name: String, password: String): SignedIn {
        val body = buildJsonObject { put("name", name.trim()); put("password", password) }.toString().toRequestBody("application/json".toMediaType())
        return lexJson.decodeFromString(plain.newCall(Request.Builder().url("$url/api/auth/login").post(body).build()).read())
    }

    fun signIn(url: String, server: String, answer: SignedIn) {
        preferences.received(answer.prefs, answer.caps)
        reach.forget()
        account.set(Account(url, answer.token, answer.user.id, answer.user.name, server))
        scope.launch { me() }
    }

    /** Set by the player while it is there: ends what plays, and returns once the server knows. */
    var ending: suspend () -> Unit = {}

    /** Tells the server that a sign-in is over. Nobody waits for it: it may be away. */
    fun revoke(old: Account) {
        val request = Request.Builder().url("${old.url}/api/auth/logout").post("{}".toRequestBody()).build()
        val current = account.current.value?.signedInAt == old.signedInAt
        scope.launch {
            // What plays can only be ended with the token that is about to go.
            if (current) withTimeoutOrNull(5000) { ending() }
            runCatching { http.newCall(request, old).read() }
        }
    }

    /** Forgets the account on this device. Telling the server is up to whoever calls it. */
    fun signOut() {
        account.set(null)
        reach.forget()
        repository.clear()
        preferences.clear()
        settings.forgetSearches()
    }
}

/** The application, which has the one [Graph] for all of its screens. */
interface GraphOwner { val graph: Graph }

val Context.graph get() = (applicationContext as GraphOwner).graph
