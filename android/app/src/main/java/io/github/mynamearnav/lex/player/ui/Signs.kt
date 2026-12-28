package io.github.mynamearnav.lex.player.ui

import android.app.Activity
import android.media.AudioManager
import android.os.SystemClock
import android.provider.Settings
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.SkipCounter
import io.github.mynamearnav.lex.player.Stage
import kotlinx.coroutines.delay
import kotlin.math.pow
import kotlin.math.roundToInt

enum class Level(@DrawableRes val icon: Int) { Brightness(R.drawable.ic_sun_medium), Volume(R.drawable.ic_volume_2) }

/** Small answers to gestures. */
@Stable
class Signs {
    private val counter = SkipCounter()
    /** Seconds, negative for back. */
    var skip by mutableStateOf<Int?>(null)
    /** Goes up with every skip, as the seconds can stay the same. */
    var skips by mutableIntStateOf(0)
        private set
    var fast by mutableStateOf(false)
    var level by mutableStateOf<Pair<Level, Float>?>(null)
    var word by mutableStateOf<String?>(null)
        private set
    var words by mutableIntStateOf(0)
        private set
    /** Goes up when someone touches the locked screen. */
    var locked by mutableIntStateOf(0)

    fun skipped(by: Int) {
        val total = counter.add(by, SystemClock.elapsedRealtime())
        skip = if (by < 0) -total else total
        skips++
    }

    fun skipping(side: Int) = counter.goesOn(SystemClock.elapsedRealtime()) && (skip ?: 0) * side > 0

    fun say(what: String) {
        word = what
        words++
    }
}

@Composable
fun SignLayer(signs: Signs, playback: Playback, controls: Controls) = Box(Modifier.fillMaxSize().safe()) {
    var skipping by remember { mutableStateOf(false) }
    LaunchedEffect(signs.skips) {
        if (signs.skips == 0) return@LaunchedEffect
        skipping = true
        delay(900)
        skipping = false
    }
    val skip = signs.skip ?: 0
    Appears(skipping, Modifier.align(if (skip < 0) Alignment.CenterStart else Alignment.CenterEnd).fillMaxWidth(.36f)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(painterResource(if (skip < 0) R.drawable.ic_rotate_ccw else R.drawable.ic_rotate_cw), null, Modifier.size(32.dp), tint = Color.White)
            Label("${kotlin.math.abs(skip)} seconds")
        }
    }

    var word by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(signs.words) { if (signs.words > 0) { word = signs.word; delay(1000); word = null } }
    LaunchedEffect(playback.notice) {
        val said = playback.notice ?: return@LaunchedEffect
        word = said
        delay(3000)
        word = null
        playback.notice = null
    }
    val text = if (signs.fast) "2× speed" else word
    var last by remember { mutableStateOf("") }
    if (text != null) last = text
    Appears(text != null && !(controls.shown && playback.stage == Stage.On && signs.fast), Modifier.align(Alignment.TopCenter).padding(top = if (controls.shown) 68.dp else 20.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (signs.fast) Icon(painterResource(R.drawable.ic_fast_forward), null, Modifier.size(20.dp), tint = Color.White)
            Label(last)
        }
    }

    var level by remember { mutableStateOf(Level.Volume to 0f) }
    signs.level?.let { level = it }
    // Opposite the finger, which would cover it.
    Appears(signs.level != null, Modifier.align(if (level.first == Level.Volume) Alignment.CenterStart else Alignment.CenterEnd).padding(horizontal = 40.dp)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(Modifier.width(4.dp).height(132.dp).clip(CircleShape).background(Color.White.copy(alpha = .3f)), Alignment.BottomCenter) {
                Box(Modifier.fillMaxWidth().fillMaxHeight(level.second).background(Color.White))
            }
            Icon(painterResource(if (level.first == Level.Volume && level.second == 0f) R.drawable.ic_volume_x else level.first.icon), null, Modifier.size(24.dp), tint = Color.White)
        }
    }

    // Loading while the controls are away. With them, it is where Play is.
    if (playback.stage == Stage.On && playback.visible && playback.buffering && playback.playing && !controls.shown && !playback.offline) Waiting(Modifier.align(Alignment.Center))
}

/** Quiet enough not to need a box: dark around the letters, for bright films. */
@Composable
private fun Label(text: String) = Text(
    text, Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    style = MaterialTheme.typography.titleMedium.copy(shadow = androidx.compose.ui.graphics.Shadow(Color.Black.copy(alpha = .8f), blurRadius = 8f)), color = Color.White,
)

@Composable
private fun Appears(shown: Boolean, modifier: Modifier, content: @Composable () -> Unit) =
    AnimatedVisibility(shown, modifier, enter = fadeIn(tween(100)), exit = fadeOut(tween(220))) { Box(Modifier.padding(8.dp), Alignment.Center) { content() } }

/** The screen's brightness, here only, and the phone's volume. */
class Levels(private val activity: Activity?, private val audio: AudioManager) {
    private var bright: Float? = null
    private var loud: Float? = null

    /** Eyes see steps in the dark better, so the scale is curved. @return where it is now, 0 to 1 */
    fun brightness(by: Float): Float {
        val window = activity?.window ?: return 0f
        val now = bright ?: (window.attributes.screenBrightness.takeIf { it >= 0 } ?: (Settings.System.getInt(activity.contentResolver, Settings.System.SCREEN_BRIGHTNESS, 128) / 255f)).pow(1 / CURVE)
        val next = (now + by).coerceIn(0f, 1f)
        bright = next
        window.attributes = window.attributes.apply { screenBrightness = next.pow(CURVE).coerceIn(.004f, 1f) }
        return next
    }

    fun volume(by: Float): Float {
        val most = audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
        val next = ((loud ?: (audio.getStreamVolume(AudioManager.STREAM_MUSIC) / most.toFloat())) + by).coerceIn(0f, 1f)
        loud = next
        val step = (next * most).roundToInt()
        // Phones on "do not disturb" refuse.
        if (step != audio.getStreamVolume(AudioManager.STREAM_MUSIC)) runCatching { audio.setStreamVolume(AudioManager.STREAM_MUSIC, step, 0) }
        return next
    }

    fun done() {
        bright = null
        loud = null
    }

    private companion object { const val CURVE = 2.2f }
}

@Composable
fun rememberLevels(): Levels {
    val context = LocalContext.current
    return remember { Levels(context as? Activity, context.getSystemService(AudioManager::class.java)) }
}
