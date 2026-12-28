package io.github.mynamearnav.lex.player

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import io.github.mynamearnav.lex.Graph
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable

/** Small pictures of the whole film, laid out on sheets. */
@Serializable
data class TrickplayInfo(val interval: Double = 0.0, val width: Int = 0, val height: Int = 0, val cols: Int = 0, val rows: Int = 0, val count: Int = 0, val version: Long = 0) {
    /** A picture's sheet, counted from 1, and its corner there. */
    data class Tile(val sheet: Int, val x: Int, val y: Int)

    val usable get() = interval > 0 && width > 0 && height > 0 && cols > 0 && rows > 0 && count > 0

    fun at(seconds: Double): Tile {
        val i = (seconds / interval).toInt().coerceIn(0, count - 1)
        val k = i % (cols * rows)
        return Tile(i / (cols * rows) + 1, k % cols * width, k / cols * height)
    }
}

/** Loads the sheets as someone gets near them. */
class Trickplay(private val graph: Graph, private val scope: CoroutineScope, private val file: Long, val info: TrickplayInfo) {
    // A sheet takes about 5 MB.
    private val sheets = LruCache<Int, ImageBitmap>(3)
    private val loading = HashSet<Int>()
    /** Read by whoever draws, to draw again once a sheet is there. */
    private val arrived = mutableIntStateOf(0)

    fun sheet(n: Int): ImageBitmap? {
        arrived.intValue
        return sheets[n]
    }

    fun load(n: Int) {
        if (n < 1 || (n - 1) * info.cols * info.rows >= info.count || sheets[n] != null || !loading.add(n)) return
        scope.launch {
            try {
                val bytes = graph.http.bytes(graph.api.url("/api/files/$file/trickplay/$n.jpg", "v" to info.version))
                val sheet = withContext(Dispatchers.Default) {
                    BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inPreferredConfig = Bitmap.Config.RGB_565 })?.asImageBitmap()
                }
                if (sheet != null) {
                    sheets.put(n, sheet)
                    arrived.intValue++
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // The time is still there to go by. The next touch tries again.
            } finally {
                loading -= n
            }
        }
    }
}
