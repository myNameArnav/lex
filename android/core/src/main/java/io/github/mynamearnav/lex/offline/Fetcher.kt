package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.await
import io.github.mynamearnav.lex.data.errorIn
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Call
import okhttp3.HttpUrl
import okhttp3.Request
import okhttp3.Response
import java.io.File
import java.io.IOException
import java.io.RandomAccessFile

/** The phone is full. */
class NoRoom : IOException("no space left")

/**
 * Gets a large file, in as many goes as it takes.
 * @param free how many bytes may still be written to a file's disk
 */
class Fetcher(private val client: () -> Call.Factory, private val free: (File) -> Long) {
    /**
     * Goes on where [to] ends, if the server still has the version that [etag] names. Else it starts over.
     * @param begun told the size and the version before anything is written. Keep them for the next go
     * @param moved told how much is there, now and then
     */
    suspend fun fetch(url: HttpUrl, to: File, etag: String, begun: suspend (size: Long, etag: String) -> Unit, moved: (Long) -> Unit) = withContext(Dispatchers.IO) {
        val have = if (etag.isEmpty()) 0 else to.length()
        val request = Request.Builder().url(url).header("Accept-Encoding", "identity")
        if (have > 0) request.header("Range", "bytes=$have-").header("If-Range", etag)
        val call = client().newCall(request.build())
        // Reading waits without looking up, so leaving has to end the call itself.
        val leaving = launch(Dispatchers.Default) { try { awaitCancellation() } finally { call.cancel() } }
        try {
            call.await().use { answer ->
                val now = answer.header("ETag").orEmpty()
                // All of it was here already.
                if (answer.code == 416 && answer.total() == have && (now.isEmpty() || now == etag)) return@use
                if (!answer.isSuccessful) throw Refusal(answer.code, errorIn(answer.body.string()) ?: "The server answered with error ${answer.code}.")
                val from = if (answer.code == 206) answer.start() ?: throw IOException("no range in a partial answer") else 0
                if (from > have) throw IOException("a gap between $have and $from")
                val size = if (answer.code == 206) answer.total() else answer.body.contentLength()
                if (size == null || size <= 0) throw IOException("the server doesn't say how large it is")
                // Before anyone notes the new version, or its name would stand for bytes of the old one.
                if (to.length() > from) cut(to, from)
                begun(size, now)
                if (free(to) < size - from) throw NoRoom()
                save(answer, to, from, size, moved)
            }
        } catch (e: IOException) {
            coroutineContext.ensureActive()
            throw if (e.saysFull()) NoRoom() else e
        } finally {
            leaving.cancel()
        }
    }

    /** Also on the disk itself, should the phone lose power right after. */
    private fun cut(file: File, to: Long) = RandomAccessFile(file, "rw").use {
        it.setLength(to)
        it.fd.sync()
    }

    private suspend fun save(answer: Response, to: File, from: Long, size: Long, moved: (Long) -> Unit) = RandomAccessFile(to, "rw").use { out ->
        out.seek(from)
        var at = from
        var checked = from
        val piece = ByteArray(64 * 1024)
        val input = answer.body.byteStream()
        moved(at)
        while (true) {
            currentCoroutineContext().ensureActive()
            val n = input.read(piece)
            if (n < 0) break
            out.write(piece, 0, n)
            at += n
            moved(at)
            // Other apps fill the phone too.
            if (at - checked > CHECK) {
                checked = at
                if (free(to) < minOf(CHECK, size - at)) throw NoRoom()
            }
        }
        if (at != size) throw IOException("ended at $at of $size")
        out.fd.sync()
    }

    /** From "bytes 200-999/1000". */
    private fun Response.total() = header("Content-Range")?.substringAfter('/')?.toLongOrNull()
    private fun Response.start() = header("Content-Range")?.substringAfter("bytes ")?.substringBefore('-')?.toLongOrNull()

    private fun Throwable.saysFull() = generateSequence(this) { it.cause }.any { "ENOSPC" in it.message.orEmpty() }

    private companion object { const val CHECK = 16L * 1024 * 1024 }
}
