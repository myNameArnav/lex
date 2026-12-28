@file:OptIn(ExperimentalSharedTransitionApi::class)

package io.github.mynamearnav.lex.ui.common

import io.github.mynamearnav.lex.ui.theme.LexCorner
import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.EnterExitState
import androidx.compose.animation.ExperimentalSharedTransitionApi
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.animation.core.animateFloat
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

val LocalSharedScope = staticCompositionLocalOf<SharedTransitionScope?> { null }
/** The page something is on, as the navigation animates it. */
val LocalPageScope = compositionLocalOf<AnimatedVisibilityScope?> { null }

/**
 * Lets artwork fly between two pages that use the same key. A title can be on several shelves, so
 * a card's key names its shelf too: "home/continue/412".
 */
@Composable
fun Modifier.sharedArt(key: String?, corner: Dp = LexCorner): Modifier {
    val shared = LocalSharedScope.current
    val page = LocalPageScope.current
    if (key == null || shared == null || page == null) return this
    val spec = MaterialTheme.motionScheme.defaultSpatialSpec<androidx.compose.ui.geometry.Rect>()
    return with(shared) {
        this@sharedArt.sharedElement(
            rememberSharedContentState(key), page,
            boundsTransform = { _, _ -> spec },
            clipInOverlayDuringTransition = OverlayClip(RoundedCornerShape(corner)),
        )
    }
}

/** 0 while the page is only arriving or already leaving, 1 when it is there. */
@Composable
fun pageHere(): State<Float> {
    val spec = MaterialTheme.motionScheme.defaultEffectsSpec<Float>()
    return LocalPageScope.current?.transition?.animateFloat({ spec }, "page") { if (it == EnterExitState.Visible) 1f else 0f } ?: remember { mutableFloatStateOf(1f) }
}

/** What lies on a card's artwork, such as its progress. It comes and goes smoothly while the artwork flies to another page. */
@Composable
fun OnCard(content: @Composable BoxScope.() -> Unit) {
    val here = pageHere()
    Box(Modifier.fillMaxSize().graphicsLayer { alpha = here.value }, content = content)
}
