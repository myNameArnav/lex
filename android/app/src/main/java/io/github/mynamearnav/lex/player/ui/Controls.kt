package io.github.mynamearnav.lex.player.ui

import android.content.Context
import android.os.Build
import android.view.accessibility.AccessibilityManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Stage
import kotlinx.coroutines.delay

/** The lists that open at the side, or from below when the phone is upright. */
enum class Panel(val title: String) {
    Tracks("Audio and subtitles"), More("More"), Speed("Playback speed"), Quality("Quality"), Sleep("Sleep timer"), Chapters("Chapters"),
    Look("Subtitle look"), Version("Version"), Turning("Screen rotation"), Info("Playback info"),
}

/** What of the controls is on screen. */
@Stable
class Controls {
    var shown by mutableStateOf(true)
    var locked by mutableStateOf(false)
    var panel by mutableStateOf<Panel?>(null)
    /** Whether [panel] was opened from More, and leads back there. */
    var nested by mutableStateOf(false)
    /** Where a finger holds the seek bar, in seconds. */
    var scrub by mutableStateOf<Double?>(null)
    /** Counts what someone does, to start the wait for hiding again. */
    var touches by mutableIntStateOf(0)
        private set
    /** How much of the bottom the controls take, in pixels. */
    var height by mutableIntStateOf(0)

    /** How much of the right an open panel takes, in pixels. */
    var beside by mutableIntStateOf(0)

    fun touch() { touches++ }

    fun toggle() {
        shown = !shown
        touch()
    }

    fun open(p: Panel) {
        nested = panel == Panel.More
        panel = p
        shown = false
    }

    fun back() {
        panel = if (nested) Panel.More else null
        nested = false
    }
}

/** How long something stays that goes by itself. Android lets people ask for more. Null for those who use a screen reader, who would lose their place. */
fun Context.patience(): Long? {
    val access = getSystemService(AccessibilityManager::class.java)
    if (access.isTouchExplorationEnabled) return null
    return if (Build.VERSION.SDK_INT >= 29) access.getRecommendedTimeoutMillis(3000, AccessibilityManager.FLAG_CONTENT_CONTROLS).toLong() else 3000L
}

/** Hides them after a while of watching. */
@Composable
fun HideByItself(c: Controls, playback: Playback) {
    val context = LocalContext.current
    val waiting = c.shown && c.panel == null && c.scrub == null && playback.playing && playback.stage == Stage.On && playback.visible
    LaunchedEffect(waiting, c.touches) {
        if (!waiting) return@LaunchedEffect
        delay(context.patience() ?: return@LaunchedEffect)
        c.shown = false
    }
}

/** The film's position in seconds, kept up to date only while something shows it. */
@Composable
fun rememberTime(playback: Playback, wanted: Boolean): State<Double> {
    val time = remember(playback) { mutableDoubleStateOf(playback.here) }
    LaunchedEffect(playback, wanted) {
        while (wanted) {
            time.doubleValue = playback.here
            delay(100)
        }
    }
    return time
}

/** Digits of one width, so that a running time doesn't shake. */
val TextStyle.tabular get() = copy(fontFeatureSettings = "tnum")
