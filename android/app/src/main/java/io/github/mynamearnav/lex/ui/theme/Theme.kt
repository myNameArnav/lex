package io.github.mynamearnav.lex.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MotionScheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.mynamearnav.lex.core.R

// The colours of Lex on the web (web/static/css/app.css).

private val Dark = darkColorScheme(
    primary = Color(0xFFF2B33D), onPrimary = Color(0xFF1A1305),
    primaryContainer = Color(0xFF3A2E14), onPrimaryContainer = Color(0xFFFFCF6E),
    secondary = Color(0xFFE9EBF0), onSecondary = Color(0xFF0C0D10),
    secondaryContainer = Color(0xFF262A33), onSecondaryContainer = Color(0xFFE9EBF0),
    tertiary = Color(0xFF5AA9FF), onTertiary = Color(0xFF0C0D10),
    background = Color(0xFF0C0D10), onBackground = Color(0xFFE9EBF0),
    surface = Color(0xFF0C0D10), onSurface = Color(0xFFE9EBF0),
    surfaceVariant = Color(0xFF1C1F26), onSurfaceVariant = Color(0xFFA3A9B7),
    surfaceTint = Color(0xFF0C0D10),
    surfaceDim = Color(0xFF0C0D10), surfaceBright = Color(0xFF262A33),
    surfaceContainerLowest = Color(0xFF08090B), surfaceContainerLow = Color(0xFF14161B),
    surfaceContainer = Color(0xFF14161B), surfaceContainerHigh = Color(0xFF1C1F26), surfaceContainerHighest = Color(0xFF262A33),
    outline = Color(0xFF6F7686), outlineVariant = Color(0xFF2B2F39),
    error = Color(0xFFFF8A8A), onError = Color(0xFF1A0505), errorContainer = Color(0xFFD63A3A), onErrorContainer = Color.White,
    inverseSurface = Color(0xFFE9EBF0), inverseOnSurface = Color(0xFF14161B), inversePrimary = Color(0xFF935700),
)

private val Light = lightColorScheme(
    primary = Color(0xFF935700), onPrimary = Color.White,
    primaryContainer = Color(0xFFFBE7C2), onPrimaryContainer = Color(0xFF4A2C00),
    secondary = Color(0xFF15171C), onSecondary = Color.White,
    secondaryContainer = Color(0xFFE2E5EA), onSecondaryContainer = Color(0xFF15171C),
    tertiary = Color(0xFF1A66C2), onTertiary = Color.White,
    background = Color(0xFFF5F6F8), onBackground = Color(0xFF15171C),
    surface = Color(0xFFF5F6F8), onSurface = Color(0xFF15171C),
    surfaceVariant = Color(0xFFECEEF2), onSurfaceVariant = Color(0xFF464C5A),
    surfaceTint = Color(0xFFF5F6F8),
    surfaceDim = Color(0xFFE2E5EA), surfaceBright = Color.White,
    surfaceContainerLowest = Color.White, surfaceContainerLow = Color.White,
    surfaceContainer = Color.White, surfaceContainerHigh = Color(0xFFECEEF2), surfaceContainerHighest = Color(0xFFE2E5EA),
    outline = Color(0xFF7D8494), outlineVariant = Color(0xFFD6DAE1),
    error = Color(0xFFC42B2B), onError = Color.White, errorContainer = Color(0xFFC42B2B), onErrorContainer = Color.White,
    inverseSurface = Color(0xFF1C1F26), inverseOnSurface = Color(0xFFE9EBF0), inversePrimary = Color(0xFFF2B33D),
)

/** What Material has no name for. */
@Immutable
data class LexColors(
    /** The amber as a surface: Play, progress bars. Text on it is [onBrand]. Same in both themes, unlike primary. */
    val brand: Color, val onBrand: Color,
    /** Behind artwork that hasn't loaded, or doesn't exist. */
    val placeholder: Color,
    /** Third step of text, for small print. AA on every surface. */
    val faint: Color,
    val good: Color,
    /** Not amber, which is the accent, and not the red of errors. */
    val warning: Color,
)

private val DarkMore = LexColors(Color(0xFFF2B33D), Color(0xFF1A1305), Color(0xFF1A1D24), Color(0xFF8B91A1), Color(0xFF7BE09E), Color(0xFFF472B6))
private val LightMore = LexColors(Color(0xFFEBA43A), Color(0xFF1A1305), Color(0xFFE2E5EA), Color(0xFF596070), Color(0xFF137A4B), Color(0xFFBE185D))
private val LocalLexColors = staticCompositionLocalOf { DarkMore }

/** Lex's own face, for names and actions. Running text and small print are the phone's font. */
val Fredoka = FontFamily(Font(R.font.fredoka_medium, FontWeight.Medium), Font(R.font.fredoka_semibold, FontWeight.SemiBold))

private fun name(size: Int, line: Int, weight: FontWeight = FontWeight.SemiBold) = TextStyle(fontFamily = Fredoka, fontWeight = weight, fontSize = size.sp, lineHeight = line.sp)
private fun plain(size: Float, line: Int, weight: FontWeight = FontWeight.Normal) = TextStyle(fontFamily = FontFamily.Default, fontWeight = weight, fontSize = size.sp, lineHeight = line.sp)

private val Type = Typography(
    displaySmall = name(34, 40),
    headlineLarge = name(30, 36),      // a title page's name
    headlineMedium = name(26, 32),     // large app bars
    headlineSmall = name(22, 28),
    titleLarge = name(20, 26),         // shelves, app bars, sheets
    titleMedium = name(16, 22, FontWeight.Medium), // rows in a list
    titleSmall = name(14, 19, FontWeight.Medium),  // under a card
    bodyLarge = plain(16f, 24),        // overviews
    bodyMedium = plain(14f, 20),
    bodySmall = plain(12.5f, 17),      // the second line under a card
    labelLarge = name(15, 20, FontWeight.Medium),  // buttons
    labelMedium = name(12, 16, FontWeight.Medium), // navigation bar
    labelSmall = plain(11f, 14, FontWeight.Medium),
)

/** The corner of anything to look at or press: artwork, buttons, fields. */
val LexCorner = 12.dp
val LexCornerShape = RoundedCornerShape(LexCorner)
/** Of what holds those: sheets, panels and cards. With 12 of padding, the corners inside run along with it. */
val LexSheetCorner = 24.dp

private val Corners = Shapes(
    extraSmall = RoundedCornerShape(4.dp), // lines of text to come
    small = RoundedCornerShape(8.dp),      // small pictures, and what lights up under a finger
    medium = LexCornerShape,
    large = LexCornerShape,
    extraLarge = RoundedCornerShape(LexSheetCorner),
)

/** On top of artwork and films, which are dark or bright whatever the theme is. */
object OnArt {
    val ink = Color(0xFFE9EBF0)
    val ground = Color(0xFF0C0D10)
    /** Behind an icon or a number on a picture. */
    val shade = ground.copy(alpha = .8f)
}

@Composable
fun LexTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalLexColors provides if (dark) DarkMore else LightMore) {
        MaterialTheme(if (dark) Dark else Light, MotionScheme.standard(), Corners, Type, content)
    }
}

object Lex { val colors: LexColors @Composable get() = LocalLexColors.current }
