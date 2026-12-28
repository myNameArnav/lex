package io.github.mynamearnav.lex.tv

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Log
import android.util.LruCache
import android.widget.ImageView
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.LinkedBlockingDeque
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit

/** Pictures, sized by the server. The memory for them is limited, as the TV has little. */
object Art {
    private val kept = object : LruCache<String, Bitmap>(20 shl 20) {
        override fun sizeOf(key: String, b: Bitmap) = b.allocationByteCount
    }
    // The newest first: those are the ones on screen.
    private val queue = object : LinkedBlockingDeque<Runnable>() {
        override fun offer(r: Runnable) = offerFirst(r)
    }
    private val pool = ThreadPoolExecutor(3, 3, 10, TimeUnit.SECONDS, queue)

    fun trim() = kept.trimToSize(6 shl 20)

    fun url(id: Long, kind: String, width: Int, version: Long) = "${Lex.base}/api/items/$id/image/$kind?w=$width&v=$version"

    fun show(v: ImageView, url: String?, done: (Boolean) -> Unit = {}) {
        if (v.tag == url && url != null && v.drawable != null) return
        v.tag = url
        v.animate().cancel()
        val ready = url?.let(kept::get)
        v.setImageBitmap(ready)
        v.alpha = 1f
        if (url == null) return
        if (ready != null) return done(true)
        pool.execute {
            if (v.tag != url) return@execute
            val b = runCatching { read(url) }.onFailure { Log.i(TAG, "no picture: $it") }.getOrNull()
            if (b != null) kept.put(url, b)
            Lex.ui.post {
                if (v.tag != url) return@post
                if (b == null) return@post done(false)
                v.setImageBitmap(b)
                v.alpha = 0f
                v.animate().alpha(1f).setDuration(180)
                done(true)
            }
        }
    }

    private fun read(url: String): Bitmap? {
        val c = URL(url).openConnection() as HttpURLConnection
        c.connectTimeout = 8000
        c.readTimeout = 20000
        c.setRequestProperty("Authorization", "Bearer ${Lex.token}")
        c.setRequestProperty("Accept", "image/webp,image/*")
        if (c.responseCode != 200) throw IOException("HTTP ${c.responseCode}")
        val bytes = c.inputStream.use { it.readBytes() }
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
        // The server sends the original when it has nothing smaller.
        o.inSampleSize = Integer.highestOneBit(maxOf(1, o.outWidth / 960))
        o.inJustDecodeBounds = false
        o.inPreferredConfig = Bitmap.Config.RGB_565
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
    }
}
