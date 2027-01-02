package io.github.mynamearnav.lex

import android.app.Application
import androidx.work.Configuration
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
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.downloads.DownloadWorker
import io.github.mynamearnav.lex.downloads.ProgressWorker
import okhttp3.Call
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import java.io.File

class App : Application(), GraphOwner, SingletonImageLoader.Factory, Configuration.Provider {
    override val graph by lazy { Graph(this, BuildConfig.VERSION_NAME).apply { 
        downloads.wake = { DownloadWorker.start(this@App, this) }
        downloads.sendLater = { ProgressWorker.start(this@App) }
    } }

    /** WorkManager starts with the first download, and not with the app. */
    override val workManagerConfiguration get() = Configuration.Builder().build()

    override fun newImageLoader(context: PlatformContext) = ImageLoader.Builder(context)
        .components {
            // WebP is a quarter smaller, but Lex only sends it when asked.
            add(OkHttpNetworkFetcherFactory(callFactory = {
                Call.Factory { graph.http.newCall(it.newBuilder().header("Accept", "image/webp,image/*").build()) }
            }))
            add(Mapper<LexImage, File> { image, _ -> image.saved?.takeIf { it.exists() } })
            // Pictures are kept by this address, whichever one is in use.
            add(Mapper<LexImage, String> { image, _ -> graph.account.current.value?.first?.toHttpUrlOrNull()?.resolve(image.path)?.toString() })
            add(Keyer<LexImage> { image, _ -> image.path })
        }
        .memoryCache { MemoryCache.Builder().maxSizePercent(context, 0.2).build() }
        .diskCache { DiskCache.Builder().directory(context.cacheDir.resolve("images")).maxSizeBytes(200L * 1024 * 1024).build() }
        .crossfade(180)
        .build()
}
