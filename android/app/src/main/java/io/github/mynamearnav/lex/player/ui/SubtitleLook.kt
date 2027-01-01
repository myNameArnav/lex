package io.github.mynamearnav.lex.player.ui

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.text.SpannableString
import android.text.SpannableStringBuilder
import android.text.style.BackgroundColorSpan
import android.text.style.ForegroundColorSpan
import androidx.annotation.OptIn
import androidx.core.content.res.ResourcesCompat
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.CaptionStyleCompat
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Preferences

/** How subtitles look: the choices of Lex on the web (web/static/js/substyle.js), drawn by Media3. */
@OptIn(UnstableApi::class)
object SubtitleLook {
    val sizes = listOf(Triple("xsmall", "Extra small", .5f), Triple("small", "Small", .65f), Triple("medium", "Medium", .8f), Triple("large", "Large", 1f), Triple("xlarge", "Extra large", 1.2f), Triple("huge", "Huge", 1.45f))
    /** To judge the look by. */
    val sample: Cue = Cue.Builder().setText("This is how subtitles look.").build()
    val heights = listOf(5 to "Low", 10 to "Normal", 18 to "High")
    val colours = mapOf("white" to 0xffffff, "yellow" to 0xffeb3b, "green" to 0x4cff4c, "cyan" to 0x40e0ff, "blue" to 0x4a7dff, "magenta" to 0xff4dff, "red" to 0xff4d4d, "grey" to 0x9e9e9e, "black" to 0x000000)

    fun scale(p: Preferences) = (sizes.firstOrNull { it.first == p.subSize } ?: sizes[2]).third

    /** Part of the height below them. */
    fun bottom(p: Preferences) = (p.subPos.coerceIn(2.0, 40.0) / 100).toFloat()

    fun colour(name: String, opacity: Double = 1.0) = ((opacity.coerceIn(0.0, 1.0) * 255).toInt() shl 24) or (colours[name] ?: 0xffffff)

    fun style(context: Context, p: Preferences) = CaptionStyleCompat(
        colour(p.subColor, p.subOpacity),
        if (p.subBg) colour(p.subBgColor, p.subBgOpacity) else Color.TRANSPARENT,
        Color.TRANSPARENT,
        when (p.subEdge) {
            "none" -> CaptionStyleCompat.EDGE_TYPE_NONE
            "outline" -> CaptionStyleCompat.EDGE_TYPE_OUTLINE
            "shadow" -> CaptionStyleCompat.EDGE_TYPE_DROP_SHADOW
            "raised" -> CaptionStyleCompat.EDGE_TYPE_RAISED
            "depressed" -> CaptionStyleCompat.EDGE_TYPE_DEPRESSED
            else -> if (p.subBg) CaptionStyleCompat.EDGE_TYPE_NONE else CaptionStyleCompat.EDGE_TYPE_OUTLINE
        },
        colour(p.subEdgeColor, 1.0),
        font(context, p),
    )

    private fun font(context: Context, p: Preferences): Typeface {
        val family = when (p.subFont) {
            "serif" -> Typeface.SERIF
            "mono" -> Typeface.MONOSPACE
            "rounded" -> return ResourcesCompat.getFont(context, if (p.subBold) R.font.fredoka_semibold else R.font.fredoka_medium) ?: Typeface.SANS_SERIF
            "casual" -> Typeface.create("casual", Typeface.NORMAL)
            "condensed" -> Typeface.create("sans-serif-condensed", Typeface.NORMAL)
            "smallcaps" -> Typeface.create("sans-serif-smallcaps", Typeface.NORMAL)
            else -> Typeface.SANS_SERIF
        }
        return Typeface.create(family, if (p.subBold) Typeface.BOLD else Typeface.NORMAL)
    }

    /** Text the file wants somewhere else stays there. Everything at the bottom goes where someone likes it, in one piece. */
    fun arrange(cues: List<Cue>, p: Preferences, raised: Float): List<Cue> {
        val (low, placed) = cues.partition { it.text != null && it.verticalType == Cue.TYPE_UNSET && atBottom(it) }
        val text = SpannableStringBuilder()
        // Counted lines go up from the edge, so the lowest number comes first.
        for (c in low.sortedBy { if (it.lineType == Cue.LINE_TYPE_NUMBER) it.line else 0f }) {
            if (text.isNotEmpty()) text.append('\n')
            text.append(plain(c.text!!, p))
        }
        return placed.map { if (it.bitmap != null) raise(it, raised) else it } + if (text.isEmpty()) emptyList() else listOf(Cue.Builder().setText(text).build())
    }

    private fun atBottom(c: Cue) = when (c.lineType) {
        Cue.LINE_TYPE_NUMBER -> c.line < 0
        Cue.LINE_TYPE_FRACTION -> c.line == Cue.DIMEN_UNSET || c.line >= .8f
        else -> true
    }

    /** A chosen colour counts before the file's. */
    private fun plain(text: CharSequence, p: Preferences): CharSequence {
        if (p.subColor == "white" && !p.subBg) return text
        val s = SpannableString(text)
        if (p.subColor != "white") s.getSpans(0, s.length, ForegroundColorSpan::class.java).forEach(s::removeSpan)
        if (p.subBg) s.getSpans(0, s.length, BackgroundColorSpan::class.java).forEach(s::removeSpan)
        return s
    }

    /** Pictures have their place. Those low down make way for the controls. */
    private fun raise(c: Cue, by: Float): Cue {
        val end = c.line + if (c.bitmapHeight > 0) c.bitmapHeight else 0f
        val up = end - (1 - by)
        return if (by <= 0 || up <= 0 || c.line < .5f || c.lineType != Cue.LINE_TYPE_FRACTION) c else c.buildUpon().setLine(maxOf(0f, c.line - up), Cue.LINE_TYPE_FRACTION).build()
    }
}
