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
import io.github.mynamearnav.lex.data.AccountStore
import io.github.mynamearnav.lex.data.AppSettings
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.data.LexRepository
import io.github.mynamearnav.lex.data.PreferenceStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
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
    /** Signs its requests, but only those that go to the server itself. */
    val http: OkHttpClient = plain.newBuilder().addInterceptor { chain ->
        val to = chain.request()
        val here = account.current.value
        val base = here?.url?.toHttpUrlOrNull()
        if (here == null || base == null || base.host != to.url.host || base.port != to.url.port || base.scheme != to.url.scheme) return@addInterceptor chain.proceed(to)
        val answer = chain.proceed(to.newBuilder().header("Authorization", "Bearer ${here.token}").build())
        // An answer to an old sign-in says nothing about a newer one.
        if (answer.code == 401) scope.launch { if (account.current.value?.token == here.token) signOut() }
        answer
    }.build()
    val api = LexApi(http, account)
    val repository = LexRepository(app, api)
    val preferences: PreferenceStore = PreferenceStore(app, scope, { api }, account)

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
