package io.github.mynamearnav.lex

import android.app.Application
import android.content.Context
import android.os.Build
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.disk.DiskCache
import coil3.disk.directory
import coil3.key.Keyer
import coil3.map.Mapper
import coil3.memory.MemoryCache
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.crossfade
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.AccountStore
import io.github.mynamearnav.lex.data.AppSettings
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.data.LexRepository
import io.github.mynamearnav.lex.data.Me
import io.github.mynamearnav.lex.data.PreferenceStore
import io.github.mynamearnav.lex.data.Signing
import io.github.mynamearnav.lex.data.read
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.util.concurrent.TimeUnit

/** The parts that live as long as the app. */
class Graph(app: Context) {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    val account = AccountStore(app)
    val settings = AppSettings(app)
    /** Has no cookies: Lex would take its cookie over the token. */
    val plain: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .addInterceptor { it.proceed(it.request().newBuilder().header("User-Agent", USER_AGENT).build()) }
        .build()
    /** Held while the server replaces the token. What it says to the old one in the meantime doesn't count. */
    val renewing = Mutex()
    /** For the server. Signs its requests. */
    val http: OkHttpClient = plain.newBuilder().addInterceptor(Signing(
        { account.current.value },
        moved = { from, url -> scope.launch { account.current.value?.let { if (it.token == from.token) account.set(it.copy(url = url)) } } },
        // An answer to an old sign-in says nothing about a newer one.
        refused = { by -> scope.launch { renewing.withLock { if (account.current.value?.token == by.token) signOut() } } },
    )).build()
    val api = LexApi(http, account)
    val repository = LexRepository(app, api, account)
    val preferences: PreferenceStore = PreferenceStore(app, scope, { api }, account)

    /** Asks the server about whoever is signed in, and takes over their preferences. Null when it didn't say, or they left in the meantime. */
    suspend fun me(): Me? {
        val asker = account.current.value ?: return null
        val asked = preferences.version
        val me = runCatching { api.me() }.getOrNull() ?: return null
        if (account.current.value?.signedInAt != asker.signedInAt) return null
        preferences.received(me.prefs, me.caps, asked)
        return me
    }

    /** Set by the player while it is there: ends what plays, and returns once the server knows. */
    var ending: suspend () -> Unit = {}

    /** Tells the server that a sign-in is over. Nobody waits for it: it may be away. */
    fun revoke(old: Account) {
        val request = Request.Builder().url("${old.url}/api/auth/logout").header("Authorization", "Bearer ${old.token}").post("{}".toRequestBody()).build()
        val current = account.current.value?.signedInAt == old.signedInAt
        scope.launch {
            // What plays can only be ended with the token that is about to go.
            if (current) withTimeoutOrNull(5000) { ending() }
            runCatching { plain.newCall(request).read() }
        }
    }

    /** Forgets the account on this phone. Telling the server is up to whoever calls it. */
    fun signOut() {
        account.set(null)
        repository.clear()
        preferences.clear()
        settings.forgetSearches()
    }

    companion object {
        val USER_AGENT = "Lex/${BuildConfig.VERSION_NAME} (Android ${Build.VERSION.RELEASE}; ${Build.MODEL.filter { it.code in 32..126 }})"
    }
}

class App : Application(), SingletonImageLoader.Factory {
    val graph by lazy { Graph(this) }

    override fun newImageLoader(context: PlatformContext) = ImageLoader.Builder(context)
        .components {
            // WebP is a quarter smaller, but Lex only sends it when asked.
            add(OkHttpNetworkFetcherFactory(callFactory = {
                graph.http.newBuilder().addInterceptor { it.proceed(it.request().newBuilder().header("Accept", "image/webp,image/*").build()) }.build()
            }))
            add(Mapper<LexImage, String> { image, _ -> graph.account.current.value?.url?.toHttpUrlOrNull()?.resolve(image.path)?.toString() })
            add(Keyer<LexImage> { image, _ -> image.path })
        }
        .memoryCache { MemoryCache.Builder().maxSizePercent(context, 0.2).build() }
        .diskCache { DiskCache.Builder().directory(context.cacheDir.resolve("images")).maxSizeBytes(200L * 1024 * 1024).build() }
        .crossfade(180)
        .build()
}

val Context.graph get() = (applicationContext as App).graph
