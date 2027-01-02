package io.github.mynamearnav.lex.offline

import io.github.mynamearnav.lex.data.lexJson
import kotlinx.serialization.Serializable
import java.io.File

/**
 * How far someone got in a download, which the server doesn't know yet.
 * @param position in seconds
 * @param watched for how many seconds it really played, which is how the server tells watching from skipping
 * @param at when, in milliseconds by this phone's clock
 */
@Serializable
data class Progress(val item: Long, val file: Long, val position: Double, val watched: Double, val at: Long) {
    /** In seconds. The server is told this, as the phone's clock can be wrong. */
    fun ago(now: Long) = maxOf(0L, now - at) / 1000.0
}

/** [Progress] that waits for the server in [file], the latest of each title. Not for two threads at once. */
class Unsent(private val file: File) {
    private var waiting: Map<Long, Progress>? = null

    private fun read() = waiting ?: runCatching { lexJson.decodeFromString<List<Progress>>(file.readText()) }.getOrDefault(emptyList()).associateBy { it.item }.also { waiting = it }

    val all: Collection<Progress> get() = read().values
    operator fun get(item: Long) = read()[item]

    fun add(p: Progress) = write(read() + (p.item to p.copy(watched = maxOf(p.watched, read()[p.item]?.watched ?: 0.0))))

    /** The server has [p]. What came after it still waits. */
    fun sent(p: Progress) { if (read()[p.item]?.at == p.at) write(read() - p.item) }

    private fun write(now: Map<Long, Progress>) {
        waiting = now
        val next = File(file.path + ".next")
        next.outputStream().use {
            it.write(lexJson.encodeToString(now.values.toList()).toByteArray())
            it.fd.sync()
        }
        if (!next.renameTo(file)) throw java.io.IOException("can't save progress")
    }
}
