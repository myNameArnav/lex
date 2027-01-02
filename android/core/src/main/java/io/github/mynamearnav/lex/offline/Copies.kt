package io.github.mynamearnav.lex.offline

import android.media.MediaExtractor
import android.media.MediaFormat
import androidx.compose.runtime.Immutable
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Stream
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.io.File

/** How far the server is with a copy (internal/stream/convert.go). @param state waiting, converting, ready or failed. @param reason why it waits. @param size in bytes, a guess until it is ready */
@Immutable @Serializable
data class CopyStatus(val state: String = "", val reason: String = "", val percent: Double = 0.0, val size: Long = 0)

/**
 * How a file comes to this phone: as it is, or as a copy that the server makes.
 * @param kbps the copy's picture, 0 to keep that as it is, or [ORIGINAL]
 * @param audio the one track a copy has, or -1 for none
 */
@Immutable
data class Way(val kbps: Int = ORIGINAL, val audio: Int = -1) {
    val copied get() = kbps != ORIGINAL

    companion object { const val ORIGINAL = -1 }
}

/** What the server says about a file on a device (internal/stream/compat.go). */
@Serializable data class Verdict(val fileId: Long = 0, val causes: List<Cause> = emptyList()) {
    @Serializable data class Cause(val kind: String = "")
    fun blames(kind: String) = causes.any { it.kind == kind }
}

/** For a picture that the phone can't show at all, in kbit/s. */
private const val BEST = 8000
/** What a copy's sound takes at most, in kbit/s. */
private const val SOUND = 192

/** How large a copy gets, in bytes. */
fun copySize(kbps: Int, seconds: Double) = ((kbps + SOUND) * 125 * seconds).toLong()

/** Whether a copy of [kbps] saves anything. */
fun MediaFile.isLargerThan(kbps: Int): Boolean {
    val own = if (bitrate > 0) bitrate else if (duration > 0) (size * 8 / duration).toLong() else return true
    return own / 1000 > kbps + SOUND
}

/**
 * @param wanted kbit/s, or 0 for the best this phone can play
 * @param sound what someone would hear
 * @param hears whether the phone can play it
 * @param converts whether the server converts pictures
 */
fun MediaFile.way(wanted: Int, verdict: Verdict, sound: Stream?, hears: Boolean, converts: Boolean): Way {
    val audio = sound?.index ?: -1
    return when {
        converts && verdict.blames("video") -> Way(if (wanted > 0) wanted else BEST, audio)
        converts && wanted > 0 && isLargerThan(wanted) -> Way(wanted, audio)
        verdict.blames("container") || !hears -> Way(0, audio)
        else -> Way()
    }
}

/** What is in a copy. */
class Found(val width: Int, val height: Int, val channels: Int, val sound: String)

fun look(copy: File): Found? = runCatching {
    val reader = MediaExtractor()
    try {
        reader.setDataSource(copy.path)
        val all = (0..<reader.trackCount).map(reader::getTrackFormat)
        fun of(type: String) = all.firstOrNull { it.getString(MediaFormat.KEY_MIME).orEmpty().startsWith(type) }
        val picture = of("video/")
        val sound = of("audio/")
        Found(
            picture?.getInteger(MediaFormat.KEY_WIDTH) ?: 0, picture?.getInteger(MediaFormat.KEY_HEIGHT) ?: 0,
            sound?.getInteger(MediaFormat.KEY_CHANNEL_COUNT) ?: 0, if (sound?.getString(MediaFormat.KEY_MIME) == MediaFormat.MIMETYPE_AUDIO_AAC) "aac" else "",
        )
    } finally {
        reader.release()
    }
}.getOrNull()

/**
 * The file as its copy is: with one sound, and its subtitles beside it.
 * @param saved the subtitles that are on this phone
 */
fun MediaFile.copied(by: Piece, found: Found?, saved: List<Stream>): MediaFile {
    val smaller = by.kbps > 0
    val streams = info?.streams.orEmpty().mapNotNull { s ->
        when {
            s.type == "video" -> if (smaller) s.copy(codec = "h264", profile = "", bitDepth = 8, hdr = "", width = found?.width ?: s.width, height = found?.height ?: s.height, bitrate = 0) else s
            s.type == "audio" && s.index == by.audio -> if (found == null) s else s.copy(codec = found.sound.ifEmpty { s.codec }, channels = found.channels, profile = "", bitrate = 0)
            else -> null
        }
    }
    val picture = streams.firstOrNull { it.type == "video" }
    return copy(
        size = by.size, container = "mp4", bitrate = if (duration > 0) (by.size * 8 / duration).toLong() else 0,
        width = if (smaller && picture != null) picture.width else width, height = if (smaller && picture != null) picture.height else height,
        vcodec = if (smaller) "h264" else vcodec, hdr = if (smaller) "" else hdr, acodec = streams.firstOrNull { it.type == "audio" }?.codec.orEmpty(),
        subtitles = saved.map { it.copy(external = true) }, info = info?.copy(streams = streams),
    )
}

suspend fun LexApi.verdicts(item: Long, caps: JsonObject, language: String): List<Verdict> = send<Verdicts>("POST", "/api/items/$item/compat", buildJsonObject {
    put("caps", caps); put("mode", "auto"); put("audioLang", language); put("forceHls", false)
}).files
@Serializable private data class Verdicts(val files: List<Verdict> = emptyList())

/** Asks for a copy, and how far it is. */
suspend fun LexApi.convert(p: Piece): CopyStatus = send("POST", "/api/files/${p.file}/convert", buildJsonObject { put("kbps", p.kbps); put("audio", p.audio) })
fun LexApi.converted(p: Piece) = url("/api/files/${p.file}/converted", "kbps" to p.kbps, "audio" to p.audio)
/** The phone has it, or doesn't want it any more. */
suspend fun LexApi.dropConverted(p: Piece) { text("DELETE", converted(p)) }
