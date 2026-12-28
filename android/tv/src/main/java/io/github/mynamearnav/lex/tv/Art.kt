package io.github.mynamearnav.lex.tv

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.Log
import android.util.LruCache
import android.widget.ImageView
import io.github.mynamearnav.lex.data.LexImage
import okhttp3.Request
import java.io.IOException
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

    fun show(v: ImageView, image: LexImage?) {
        val url = image?.path
        if (v.tag == url && url != null && v.drawable != null) return
        v.tag = url
        v.animate().cancel()
        val ready = url?.let(kept::get)
        v.setImageBitmap(ready)
        v.alpha = 1f
        if (url == null) return
        if (ready != null) return
        pool.execute {
            if (v.tag != url) return@execute
            val b = runCatching { read(url) }.onFailure { Log.i(TAG, "no picture: $it") }.getOrNull()
            if (b != null) kept.put(url, b)
            Lex.ui.post {
                if (v.tag != url) return@post
                if (b == null) return@post
                v.setImageBitmap(b)
                v.alpha = 0f
                v.animate().alpha(1f).setDuration(180)
            }
        }
    }

    /** Waits for it, so not for the main thread. */
    @Throws(IOException::class)
    fun read(path: String): Bitmap? {
        val request = Request.Builder().url(Lex.graph.api.url(path)).header("Accept", "image/webp,image/*").build()
        val bytes = Lex.graph.http.newCall(request).execute().use { if (it.isSuccessful) it.body.bytes() else throw IOException("HTTP ${it.code}") }
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
        // The server sends the original when it has nothing smaller.
        o.inSampleSize = Integer.highestOneBit(maxOf(1, o.outWidth / 960))
        o.inJustDecodeBounds = false
        o.inPreferredConfig = Bitmap.Config.RGB_565
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
    }
}
