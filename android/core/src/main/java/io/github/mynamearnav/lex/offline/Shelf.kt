package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.lexJson
import java.io.File

/**
 * One person's downloads on disk: a folder for each, by the title's id, with what it is in [ABOUT].
 * Not in the app's cache, which Android empties when it likes.
 */
class Shelf(val folder: File) {
    fun of(id: Long) = File(folder, "$id")
    fun video(id: Long, file: Long) = File(of(id), "$file.video")
    fun subtitle(id: Long, file: Long, stream: Int, kind: String) = File(of(id), "$file-$stream.$kind")
    fun fonts(id: Long, file: Long) = File(of(id), "$file-fonts")
    fun poster(id: Long) = File(of(id), "poster")
    fun wide(id: Long) = File(of(id), "wide")
    val unsent = Unsent(File(folder, "unsent.json"))

    fun read(): List<Download> = folder.listFiles { it -> it.isDirectory }.orEmpty().mapNotNull { dir ->
        runCatching { lexJson.decodeFromString<Download>(File(dir, ABOUT).readText()) }.getOrNull()?.takeIf { "${it.id}" == dir.name }
            // Nobody knows what it is, so nobody could delete it.
            ?: null.also { dir.deleteRecursively() }
    }.sortedBy { it.added }

    /** All or nothing: the app can end at any moment. */
    fun write(d: Download) {
        val dir = of(d.id).apply { mkdirs() }
        val next = File(dir, "$ABOUT.next")
        next.outputStream().use {
            it.write(lexJson.encodeToString(Download.serializer(), d).toByteArray())
            it.fd.sync()
        }
        if (!next.renameTo(File(dir, ABOUT))) throw java.io.IOException("can't save ${d.id}")
    }

    /** Deletes what belongs to files that [d] no longer has: the server may have others in their place. */
    fun tidy(d: Download) {
        val kept = d.pieces.map { "${it.file}" }
        of(d.id).listFiles { f -> f.name.first().isDigit() && f.name.takeWhile(Char::isDigit) !in kept }?.forEach { it.deleteRecursively() }
    }

    fun delete(id: Long) { of(id).deleteRecursively() }

    /** What is here of its videos, in bytes. */
    fun bytes(d: Download) = d.pieces.sumOf { video(d.id, it.file).length() }

    private companion object { const val ABOUT = "about.json" }
}
