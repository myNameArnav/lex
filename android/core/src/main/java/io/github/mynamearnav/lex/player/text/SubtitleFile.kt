package io.github.mynamearnav.lex.player.text

import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.extractor.text.CuesWithTiming
import androidx.media3.extractor.text.SubtitleParser
import androidx.media3.extractor.text.pgs.PgsParser

/** Subtitles that don't come with the film, so that changing them doesn't load it again. */
interface SubtitleFile {
    /** What to show at a time in milliseconds. The same list as before when nothing changed. */
    fun at(ms: Long): List<Cue>
}

/** WebVTT, or a styled script when [styled]. */
@OptIn(UnstableApi::class)
class TextFile(bytes: ByteArray, styled: Boolean, fonts: List<StyledText.Font> = emptyList()) : SubtitleFile {
    private val reader = StyledText(fonts)
    private val lines = ArrayList<CuesWithTiming>()
    private var shown: List<CuesWithTiming> = emptyList()
    private var cues: List<Cue> = emptyList()

    init {
        val format = Format.Builder().setSampleMimeType(if (styled) MimeTypes.TEXT_SSA else MimeTypes.TEXT_VTT).build()
        reader.create(format).parse(bytes, 0, bytes.size, SubtitleParser.OutputOptions.allCues()) { lines += it }
    }

    // Its lines only point to their styles, which live as long as the reader does. Locking it keeps it
    // from being taken for unused, also on Android 8, which has no reachabilityFence.
    override fun at(ms: Long): List<Cue> = synchronized(reader) {
        val us = ms * 1000
        val now = lines.filter { us >= it.startTimeUs && us < it.endTimeUs }
        if (now != shown) {
            shown = now
            cues = now.flatMap { it.cues }
        }
        cues
    }
}

/** Blu-ray subtitles, which are pictures. Each is only unpacked when its time comes. */
@OptIn(UnstableApi::class)
class PictureFile(private val bytes: ByteArray) : SubtitleFile {
    /** One change of what is on screen: when, and where its parts are in the file. */
    class Change(val at: Long, val parts: List<IntRange>)

    val changes: List<Change> = read(bytes)
    private var shown = -1
    private var cues: List<Cue> = emptyList()

    override fun at(ms: Long): List<Cue> {
        val i = changes.binarySearchBy(ms) { it.at }.let { if (it < 0) -it - 2 else it }
        if (i != shown) {
            shown = i
            cues = if (i < 0) emptyList() else unpack(changes[i])
        }
        return cues
    }

    private fun unpack(change: Change): List<Cue> {
        val data = ByteArray(change.parts.sumOf { it.last - it.first + 1 })
        var to = 0
        for (p in change.parts) {
            bytes.copyInto(data, to, p.first, p.last + 1)
            to += p.last - p.first + 1
        }
        val found = ArrayList<Cue>()
        runCatching { PgsParser().parse(data, 0, data.size, SubtitleParser.OutputOptions.allCues()) { found += it.cues } }
        return found
    }

    companion object {
        /** Each part has "PG", two times of 90 kHz, its kind and its length before it. Kind 0x80 ends a change. */
        fun read(b: ByteArray): List<Change> {
            fun byte(i: Int) = b[i].toInt() and 0xff
            val changes = ArrayList<Change>()
            var parts = ArrayList<IntRange>()
            var i = 0
            while (i + 13 <= b.size && byte(i) == 'P'.code && byte(i + 1) == 'G'.code) {
                val at = (byte(i + 2).toLong() shl 24 or (byte(i + 3).toLong() shl 16) or (byte(i + 4).toLong() shl 8) or byte(i + 5).toLong()) / 90
                val end = i + 13 + (byte(i + 11) shl 8 or byte(i + 12))
                if (end > b.size) break
                parts += i + 10..<end
                if (byte(i + 10) == 0x80) {
                    changes += Change(at, parts)
                    parts = ArrayList()
                }
                i = end
            }
            return changes
        }
    }
}
