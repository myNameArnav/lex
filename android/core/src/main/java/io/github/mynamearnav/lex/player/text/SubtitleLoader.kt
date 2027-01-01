package io.github.mynamearnav.lex.player.text

import android.content.Context
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.bytes
import io.github.mynamearnav.lex.player.fonts
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import okhttp3.Request
import java.io.File

/** Whether Lex can hand out a track by itself. The rest are pictures it has to draw into the film. */
val Stream.fetchable get() = textSub || (codec == "hdmv_pgs_subtitle" && !external)

/** Fetches subtitles from Lex. */
class SubtitleLoader(context: Context, private val graph: Graph) {
    private val folder = File(context.cacheDir, "subtitles")

    /**
     * Lex may still be reading them out of the film. Then it sends what it has so far, and this asks
     * again until it has all of them.
     */
    fun load(file: MediaFile, track: Stream): Flow<SubtitleFile> = flow {
        val styled = track.codec in setOf("ass", "ssa") && !track.downloaded
        val kind = if (!track.textSub) "sup" else if (styled) "ass" else "vtt"
        val fonts = if (styled) fonts(file) else emptyList()
        fun read(b: ByteArray) = if (kind == "sup") PictureFile(b) else TextFile(b, styled, fonts)
        // Those beside the film can be changed without the film changing.
        val saved = File(folder, "${file.id}-${track.index}-${file.mtime}.$kind").takeIf { !track.external }
        if (saved?.exists() == true) return@flow emit(read(saved.readBytes()))
        var wait = 3000L
        while (true) {
            val (bytes, partial) = graph.http.newCall(Request.Builder().url(graph.api.url("/api/files/${file.id}/subs/${track.index}.$kind", "v" to file.mtime)).build()).execute().use {
                if (!it.isSuccessful) throw Refusal(it.code, "The server answered with error ${it.code}.")
                it.body.bytes() to (it.header("X-Lex-Partial") == "1")
            }
            emit(read(bytes))
            if (!partial) {
                if (saved != null) keep(saved, bytes)
                return@flow
            }
            delay(wait)
            wait = minOf(wait * 3 / 2, 15_000)
        }
    }.flowOn(Dispatchers.IO)

    /** As many as fit in the memory a TV can spare. Without the rest, their lines show in another font. */
    private suspend fun fonts(file: MediaFile): List<StyledText.Font> {
        val found = ArrayList<StyledText.Font>()
        runCatching {
            for (path in graph.api.fonts(file.id)) {
                val font = StyledText.Font(path.substringBefore('?').substringAfterLast('/'), graph.http.bytes(graph.api.url(path)))
                if (found.sumOf { it.data.size } + font.data.size > StyledText.MAX_FONTS) break
                found += font
            }
        }.onFailure { if (it is CancellationException) throw it }
        return found
    }

    private fun keep(to: File, bytes: ByteArray) {
        runCatching {
            folder.mkdirs()
            folder.listFiles()?.filter { System.currentTimeMillis() - it.lastModified() > DAY }?.forEach { it.delete() }
            to.writeBytes(bytes)
        }
    }

    private companion object { const val DAY = 86_400_000L }
}
