package io.github.mynamearnav.lex.offline

import androidx.compose.runtime.Immutable
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.UserData
import io.github.mynamearnav.lex.player.isInParts
import io.github.mynamearnav.lex.player.pick
import kotlinx.serialization.Serializable

/** What keeps a download from going on. */
enum class Hitch {
    None,
    /** The phone is full. */
    Space,
    /** Over the server's limit for those who aren't at home. */
    TooLarge,
    /** The server no longer has it, or not for this account. */
    Gone,
    /** The server said no. Its words are in [Download.said]. */
    Refused,
}

/** A file of a title. @param size in bytes, 0 until the server said. @param etag names the version that was begun. @param kbps see [Way], as for [audio] */
@Immutable @Serializable
data class Piece(val file: Long, val size: Long = 0, val etag: String = "", val done: Boolean = false, val kbps: Int = Way.ORIGINAL, val audio: Int = -1) {
    /** The server makes it for this phone. */
    val copied get() = kbps != Way.ORIGINAL
}

/**
 * A movie or an episode for this phone.
 * @param detail only has the item until the download begins
 * @param wanted the version someone chose, or 0 for the best one
 * @param kbps how large its picture may be, or 0 for the best this phone can play
 * @param pieces one, or the parts of a movie that comes in several
 * @param complete whether the subtitles are there too
 * @param added when, in milliseconds. Downloads go in that order
 */
@Immutable @Serializable
data class Download(
    val detail: Detail, val wanted: Long = 0, val pieces: List<Piece> = emptyList(), val complete: Boolean = false,
    val added: Long = 0, val kbps: Int = 0, val hitch: Hitch = Hitch.None, val said: String = "",
) {
    val item: Item get() = detail.item
    val id get() = item.id
    /** It plays without the server. */
    val ready get() = complete && pieces.isNotEmpty() && pieces.all { it.done }
    /** There is something left that the server may still give. */
    val pending get() = !ready && hitch != Hitch.Gone && hitch != Hitch.Refused
    /** The copies that the server has yet to make or to send. */
    val copies get() = if (pending) pieces.filter { it.copied && !it.done } else emptyList()
    /** The whole of it, in bytes. 0 while that isn't known. */
    val size get() = if (pieces.isNotEmpty() && pieces.all { it.size > 0 }) pieces.sumOf { it.size } else 0

    /** The files it takes now that nobody thought of yet. */
    fun fresh(now: Detail) = now.wantedFiles(wanted).filter { f -> pieces.none { it.file == f.id } }

    /** What the server says now. Files that are here or begun are kept, unless it has others in their place. @param ways how the [fresh] ones come */
    fun renewed(now: Detail, ways: Map<Long, Way> = emptyMap()) = copy(detail = now, pieces = now.wantedFiles(wanted).map { f ->
        pieces.firstOrNull { it.file == f.id } ?: (ways[f.id] ?: Way()).let { Piece(f.id, if (it.copied) 0 else f.size, kbps = it.kbps, audio = it.audio) }
    })

    /** For another try. How a copy is made is thought over again. */
    fun again() = copy(pieces = pieces.filter { it.done || !it.copied }, hitch = Hitch.None, said = "")

    /** What the server says of a finished one. The files stay those that are here. @param waits whether it has yet to hear how far someone got */
    fun seen(now: Detail, waits: Boolean) = copy(
        detail = now.copy(files = detail.files, item = if (waits) now.item.copy(userData = item.userData) else now.item), hitch = Hitch.None, said = "",
    )

    /** Someone got to [position], in seconds. @param at when, in seconds */
    fun at(position: Double, finished: Boolean, at: Long): Download {
        val was = item.userData ?: UserData()
        return copy(detail = detail.copy(item = item.copy(userData = was.copy(position = position, played = was.played || finished, lastPlayed = at))))
    }

    fun with(piece: Piece) = copy(pieces = pieces.map { if (it.file == piece.file) piece else it })
}

/** All parts of a movie that comes in several, else the chosen version or the best one. */
private fun Detail.wantedFiles(wanted: Long): List<MediaFile> = if (isInParts()) files.sortedBy { it.part } else listOfNotNull(pick(wanted))

/** How much of a download is here. */
@Immutable
data class Moving(val id: Long, val bytes: Long, val size: Long) {
    /** 0 to 1, or null while the size isn't known. */
    val share: Float? get() = if (size > 0) (bytes.toDouble() / size).toFloat().coerceIn(0f, 1f) else null
}
