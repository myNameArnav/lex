package io.github.mynamearnav.lex.player.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import coil3.compose.AsyncImage
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.ui.common.isSpoiler
import io.github.mynamearnav.lex.ui.common.rememberSlow

/** The title's artwork, until the film itself is there. */
@Composable
fun Curtain(item: Item?, waiting: Boolean, modifier: Modifier = Modifier) = Box(modifier.fillMaxSize().background(Color.Black), Alignment.Center) {
    val prefs by LocalContext.current.graph.preferences.current.collectAsStateWithLifecycle()
    if (item != null) AsyncImage(if (item.isSpoiler(prefs)) Images.safeWide(item, 1280) else if (item.isEpisode) Images.wide(item, 1280) else Images.backdrop(item), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
    // Bright artwork would drown the name and the controls.
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = .5f)))
    if (waiting) Waiting()
}

/** Only after a while, so that quick starts and skips don't flash it. */
@Composable
fun Waiting(modifier: Modifier = Modifier) {
    if (rememberSlow(500)) CircularProgressIndicator(modifier.size(44.dp).semantics { contentDescription = "Loading" }, color = Color.White, strokeWidth = 3.dp, trackColor = Color.Transparent)
}
