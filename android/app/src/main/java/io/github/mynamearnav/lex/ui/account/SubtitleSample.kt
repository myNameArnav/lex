package io.github.mynamearnav.lex.ui.account

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.data.Preferences

/** A line in someone's subtitle style, with the proportions Lex on the web has. */
@Composable
fun SubtitleSample(text: String, prefs: Preferences, size: TextUnit, modifier: Modifier = Modifier) {
    val em = with(LocalDensity.current) { size.toPx() }
    val edgeColor = subtitleColor(prefs.subEdgeColor)
    val edge = if (prefs.subEdge == "auto") if (prefs.subBg) "none" else "outline" else prefs.subEdge
    val style = TextStyle(
        color = subtitleColor(prefs.subColor).copy(alpha = prefs.subOpacity.toFloat().coerceIn(0f, 1f)), fontSize = size, lineHeight = size * 1.3, textAlign = TextAlign.Center,
        fontWeight = if (prefs.subBold) FontWeight.SemiBold else FontWeight.Normal,
        fontFamily = when (prefs.subFont) { "serif" -> FontFamily.Serif; "mono" -> FontFamily.Monospace; "casual" -> FontFamily.Cursive; else -> FontFamily.SansSerif },
        fontFeatureSettings = if (prefs.subFont == "smallcaps") "smcp" else null,
        shadow = when (edge) {
            "shadow" -> Shadow(edgeColor, Offset(em * .06f, em * .06f), em * .1f)
            "raised" -> Shadow(edgeColor, Offset(em * .05f, em * .05f), .1f)
            "depressed" -> Shadow(edgeColor, Offset(-em * .05f, -em * .05f), .1f)
            else -> null
        },
    )
    val box = if (prefs.subBg) Modifier.background(subtitleColor(prefs.subBgColor).copy(alpha = prefs.subBgOpacity.toFloat().coerceIn(0f, 1f)), RoundedCornerShape(4.dp)) else Modifier // design: as the player draws it
    Box(modifier.then(box).padding(horizontal = 8.dp, vertical = 2.dp)) {
        if (edge == "outline") BasicText(text, style = style.copy(color = edgeColor, drawStyle = Stroke(em * .13f, join = StrokeJoin.Round)))
        BasicText(text, style = style)
    }
}
