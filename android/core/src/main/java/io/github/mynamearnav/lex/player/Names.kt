package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.data.plainly
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt

/** What tracks, formats and Lex's reasons are called on screen. */
object Names {
    private val codecs = mapOf(
        "h264" to "H.264", "hevc" to "HEVC", "av1" to "AV1", "vp9" to "VP9", "vp8" to "VP8", "mpeg4" to "MPEG-4", "mpeg2video" to "MPEG-2", "vc1" to "VC-1",
        "aac" to "AAC", "ac3" to "AC-3", "eac3" to "E-AC-3", "dts" to "DTS", "truehd" to "TrueHD", "flac" to "FLAC", "opus" to "Opus", "vorbis" to "Vorbis", "mp3" to "MP3",
        "subrip" to "SRT", "webvtt" to "WebVTT", "mov_text" to "Text", "hdmv_pgs_subtitle" to "PGS", "dvd_subtitle" to "VobSub", "ass" to "ASS", "ssa" to "SSA",
    )

    fun codec(c: String) = codecs[c] ?: if (c.startsWith("pcm_")) "PCM" else c.uppercase()

    fun channels(n: Int) = when (n) { 0 -> null; 1 -> "Mono"; 2 -> "Stereo"; 6 -> "5.1"; 7 -> "6.1"; 8 -> "7.1"; else -> "$n channels" }

    /** Its language, or whatever else is known. */
    fun track(s: Stream) = Languages.name(s.language).ifEmpty { s.title.ifEmpty { "Unknown language" } }

    fun audioDetail(s: Stream) = facts(listOfNotNull(channels(s.channels), codec(s.codec)).joinToString(" "), more(s))

    fun subtitleDetail(s: Stream) = facts(
        if (s.forced) "Forced" else null, more(s),
        when { !s.textSub -> "Pictures"; s.codec == "ass" || s.codec == "ssa" -> "Styled"; else -> null }, if (s.downloaded) "Downloaded" else null,
    )

    /** A track's title, when it says more than the rest of the line does. */
    private fun more(s: Stream): String? {
        val own = Locale.forLanguageTag(Languages.toTag(s.language))
        val known = listOfNotNull(Languages.name(s.language), own.getDisplayLanguage(own), channels(s.channels), codec(s.codec), "styled").map { it.lowercase() }
        val rest = s.title.lowercase().split(' ', '(', ')', ',').filter { w -> w.isNotEmpty() && w !in known }
        return s.title.takeIf { rest.isNotEmpty() && it != track(s) }
    }

    fun resolution(w: Int, h: Int) = when { w >= 3200 || h >= 1800 -> "4K"; w >= 1800 || h >= 1000 -> "1080p"; w >= 1200 || h >= 700 -> "720p"; w >= 900 || h >= 540 -> "576p"; h > 0 -> "${h}p"; else -> null }

    fun version(f: MediaFile) = f.edition.ifEmpty { listOfNotNull(resolution(f.width, f.height), codec(f.vcodec)).joinToString(" ") }
    fun versionDetail(f: MediaFile) = facts(if (f.edition.isEmpty()) null else listOfNotNull(resolution(f.width, f.height), codec(f.vcodec)).joinToString(" "), f.hdr, size(f.size))

    fun speed(s: Float) = if (s == 1f) "Normal" else times(s)
    /** 1.25× */
    fun times(s: Float) = "%.2f".format(s).trimEnd('0').trimEnd('.', ',') + "×"

    val qualities = listOf(0 to "Original", 8000 to "High", 4000 to "Good", 3000 to "Medium", 1500 to "Low")
    fun quality(kbps: Int) = qualities.firstOrNull { it.first == kbps }?.second ?: megabits(kbps)
    fun size(bytes: Long) = if (bytes < 1e9) "${(bytes / 1e6).roundToInt()} MB" else "%.1f GB".format(bytes / 1e9)
    fun megabits(kbps: Int) = "%.1f".format(kbps / 1000.0).removeSuffix(".0").removeSuffix(",0") + " Mbit/s"

    fun timing(ms: Long) = if (ms == 0L) "On time" else "%.1f s ".format(abs(ms) / 1000.0) + if (ms > 0) "later" else "earlier"

    /** "12 minutes of 1 hour 2 minutes", for a screen reader. */
    fun spoken(seconds: Double): String {
        val s = seconds.roundToInt()
        fun n(n: Int, word: String) = if (n == 0) null else "$n $word${if (n == 1) "" else "s"}"
        return listOfNotNull(n(s / 3600, "hour"), n(s / 60 % 60, "minute"), if (s < 600) n(s % 60, "second") else null).joinToString(" ").ifEmpty { "0 seconds" }
    }

    fun method(p: Plan) = when {
        p.local -> "The download on this phone"
        p.method == "direct" -> "The original file"
        p.method == "remux" && p.audioCopy -> "Repackaged by Lex, same quality"
        p.method == "remux" -> "Repackaged by Lex, sound converted"
        else -> "Converted by Lex"
    }

    /** Lex gives its reasons in its own words (internal/stream/decide.go). @param device phone or TV */
    fun reason(r: String, device: String): String {
        val words = r.split(' ')
        return when {
            r.startsWith("audio codec") -> "This $device can’t play ${codec(words[2])} sound"
            r.startsWith("video codec") -> "This $device can’t play ${codec(words[2])} video"
            r.startsWith("container") -> "This $device can’t read ${words[1].uppercase()} files"
            r == "non-default audio track" -> "You chose a different audio track than the file’s default"
            r.startsWith("bitrate") -> "The file needs ${megabits(words[1].toIntOrNull() ?: 0)}, more than the quality you chose allows"
            r.startsWith("burning in") -> "The subtitles are drawn into the picture"
            r == "forced remux" || r == "forced transcode" -> "The file itself didn’t play"
            r.startsWith("HLS can only remux") -> "Lex can’t repackage this kind of file"
            else -> r.replaceFirstChar { it.uppercase() }
        }
    }

    /** Why Lex can't send a film, for people who don't know what a codec is. */
    fun refusal(e: Throwable, device: String): String {
        val said = e.plainly()
        if ("must be transcoded" !in said) return said
        val format = Regex("video codec ([a-z0-9]+)").find(said)?.groupValues?.get(1)?.let { " (${codec(it.removeSuffix("10").removeSuffix("_"))})" }.orEmpty()
        return "This $device can’t show the video format of this title$format, and your Lex server isn’t set up to convert it."
    }
}
