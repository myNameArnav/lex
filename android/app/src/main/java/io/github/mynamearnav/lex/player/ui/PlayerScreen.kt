package io.github.mynamearnav.lex.player.ui

import android.graphics.Rect
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Stage
import io.github.mynamearnav.lex.player.Turn
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/**
 * The film with everything over it.
 * @param playback null for the moment until the service is there
 * @param small in picture-in-picture, where only the film shows
 * @param moved is told where the film is in the window
 */
@Composable
fun PlayerScreen(playback: Playback?, item: Item?, small: Boolean, turned: Turn, onTurn: (Turn) -> Unit, onSmall: (() -> Unit)?, moved: (Rect) -> Unit, onClose: () -> Unit) {
    val pulled = remember { Animatable(0f) }
    BoxWithConstraints(Modifier.fillMaxSize().background(Color.Black)) {
        val height = constraints.maxHeight
        Box(Modifier.fillMaxSize().offset { IntOffset(0, pulled.value.roundToInt()) }.graphicsLayer { alpha = 1 - (pulled.value / height).coerceIn(0f, 1f) * .6f }) {
            if (playback == null) Curtain(item, waiting = true)
            else Film(playback, item, small, turned, onTurn, onSmall, moved, onClose, pulled, height)
        }
    }
}

@Composable
private fun Film(
    playback: Playback, item: Item?, small: Boolean, turned: Turn, onTurn: (Turn) -> Unit, onSmall: (() -> Unit)?, moved: (Rect) -> Unit, onClose: () -> Unit,
    pulled: Animatable<Float, *>, height: Int,
) {
    val prefs by LocalContext.current.graph.preferences.current.collectAsStateWithLifecycle()
    val controls = remember { Controls() }
    val zoom = remember { Animatable(0f) }
    val signs = remember { Signs() }
    val scope = rememberCoroutineScope()
    val levels = rememberLevels()
    val feel = LocalHapticFeedback.current
    val fast = MaterialTheme.motionScheme.fastSpatialSpec<Float>()
    val stage = playback.stage
    var before by remember { mutableFloatStateOf(1f) }
    // Where the fingers are. The animations follow a frame later, too late to decide on when a quick one lets go.
    var wide by remember { mutableFloatStateOf(0f) }
    var down by remember { mutableFloatStateOf(0f) }

    HideByItself(controls, playback)
    // Something new starts with its name on screen.
    LaunchedEffect(playback.item?.id) { controls.shown = true; controls.panel = null }
    // Also when something else paused it, such as a headset or the screen going off.
    LaunchedEffect(playback.playing) { if (!playback.playing && stage == Stage.On && !small && controls.panel == null) controls.shown = true }
    BackHandler(controls.panel != null) { controls.back() }
    BackHandler(controls.locked) { signs.locked++ }

    val gestures = object : PlayerGestures {
        val busy get() = controls.locked || stage != Stage.On || controls.panel != null

        override fun tap() {
            playback.touched()
            if (controls.panel != null) controls.panel = null
            else if (controls.locked) signs.locked++
            else controls.toggle()
        }

        override fun skip(side: Int) {
            if (busy) return if (controls.locked) tap() else Unit
            val by = if (side < 0) -prefs.skipBack else prefs.skipForward
            playback.skip(by)
            signs.skipped(by)
        }

        override fun skipping(side: Int) = !busy && signs.skipping(side)

        override fun hold(): Boolean {
            if (busy || !playback.playing) return false
            before = playback.speed
            playback.rate(2f)
            feel.performHapticFeedback(HapticFeedbackType.LongPress)
            signs.fast = true
            controls.shown = false
            return true
        }

        override fun release() {
            playback.rate(before)
            signs.fast = false
        }

        override fun pinch(by: Float) {
            if (busy) return
            wide = (wide + (by - 1) * 2.2f).coerceIn(0f, 1f)
            scope.launch { zoom.snapTo(wide) }
        }

        override fun pinched() {
            if (busy) return
            val fill = wide > .5f
            wide = if (fill) 1f else 0f
            signs.say(if (fill) "Fill the screen" else "Whole picture")
            feel.performHapticFeedback(HapticFeedbackType.SegmentTick)
            scope.launch { zoom.animateTo(wide, fast) }
        }

        override fun slide(side: Int, by: Float) {
            if (busy) return
            signs.level = if (side < 0) Level.Brightness to levels.brightness(by) else Level.Volume to levels.volume(by)
        }

        override fun slid() {
            levels.done()
            signs.level = null
        }

        override fun pull(by: Float) {
            if (controls.locked || controls.panel != null) return
            down = (down + by).coerceAtLeast(0f)
            scope.launch { pulled.snapTo(down) }
        }

        override fun pulled(speed: Float) {
            val far = down > height * .25f || speed > 2500 && down > 0
            down = 0f
            if (far) onClose()
            else scope.launch { pulled.animateTo(0f, fast) }
        }
    }

    LaunchedEffect(small) {
        if (!small) return@LaunchedEffect
        controls.panel = null
        controls.shown = false
        // What fingers are doing ends here, as nothing sees them let go.
        if (signs.fast) gestures.release()
        gestures.slid()
        down = 0f
        pulled.snapTo(0f)
    }

    VideoLayer(playback, { if (small) 0f else zoom.value }, moved)
    AnimatedVisibility(!playback.visible, enter = fadeIn(tween(120)), exit = fadeOut(tween(400))) {
        // Keeps the picture of what is leaving while it fades.
        val shown = remember { mutableStateOf(item) }.apply { if (item != null) value = item }.value
        Curtain(shown, waiting = stage == Stage.Starting || stage == Stage.On)
    }
    val barred = controls.shown && !small && !controls.locked && stage !is Stage.Failed && stage != Stage.Ended && !playback.stillThere
    AnimatedVisibility(barred, enter = fadeIn(tween(160)), exit = fadeOut(tween(200))) { Shade() }
    if (stage == Stage.On) SubtitleLayer(playback, prefs, { if (small) 0f else zoom.value }, if (controls.shown && !small) controls.height else 0, if (controls.panel != null) controls.beside else 0, controls.panel == Panel.Look)
    if (small) return

    Box(Modifier.fillMaxSize().semantics { onClick("Show or hide the controls") { gestures.tap(); true } }.playerGestures(gestures))
    SignLayer(signs, playback, controls)

    Box(Modifier.fillMaxSize()) {
        AnimatedVisibility(barred, enter = fadeIn(tween(160)), exit = fadeOut(tween(200))) {
            Bars(playback, item, controls, prefs, turned, onSmall, onClose)
        }
        Offers(playback, controls, prefs, Modifier.safe())
        Interruptions(playback, item, prefs, onClose, Modifier.safe())
    }
    LockLayer(controls, signs)
    PanelLayer(playback, controls, prefs, turned, onTurn)
}
