@file:OptIn(ExperimentalSharedTransitionApi::class)

package io.github.mynamearnav.lex.ui.common

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.ExperimentalSharedTransitionApi
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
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
fun Modifier.sharedArt(key: String?, corner: Dp = 10.dp): Modifier {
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
