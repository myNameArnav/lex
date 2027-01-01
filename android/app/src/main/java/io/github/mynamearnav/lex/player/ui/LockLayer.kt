package io.github.mynamearnav.lex.player.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.ui.common.SecondButton
import kotlinx.coroutines.delay

/** While the screen is locked, a touch only shows how to unlock it. */
@Composable
fun LockLayer(controls: Controls, signs: Signs) {
    val context = LocalContext.current
    var shown by remember { mutableStateOf(false) }
    LaunchedEffect(controls.locked, signs.locked) {
        shown = controls.locked
        if (!shown) return@LaunchedEffect
        delay(context.patience() ?: return@LaunchedEffect)
        shown = false
    }
    Box(Modifier.fillMaxSize().safe()) {
        AnimatedVisibility(shown && controls.locked, Modifier.align(Alignment.TopCenter).padding(top = 16.dp), enter = fadeIn(tween(160)), exit = fadeOut(tween(200))) {
            SecondButton("Unlock the screen", { controls.locked = false; controls.shown = true; controls.touch() }, icon = R.drawable.ic_lock)
        }
    }
}
