package io.github.mynamearnav.lex.ui.common

import io.github.mynamearnav.lex.ui.theme.LexCornerShape
import io.github.mynamearnav.lex.core.R
import androidx.annotation.DrawableRes
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.delay
import java.io.IOException

/** The distance to the sides of the screen. */
val Side = 16.dp

@Composable
fun IconAction(@DrawableRes icon: Int, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, tint: Color = MaterialTheme.colorScheme.onSurface, enabled: Boolean = true) =
    IconButton(onClick, modifier, enabled) { Icon(painterResource(icon), label, Modifier.size(24.dp), tint = if (enabled) tint else tint.copy(alpha = .38f)) }

private val ButtonShape = LexCornerShape

/** The one thing to do on a page. */
@Composable
fun MainButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, @DrawableRes icon: Int? = null, enabled: Boolean = true, busy: Boolean = false) = Button(
    onClick = { if (!busy) onClick() }, modifier = modifier.heightIn(min = 48.dp), enabled = enabled, shape = ButtonShape,
    colors = ButtonDefaults.buttonColors(Lex.colors.brand, Lex.colors.onBrand), contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
) {
    if (busy) CircularProgressIndicator(Modifier.size(20.dp), color = Lex.colors.onBrand, strokeWidth = 2.dp)
    else if (icon != null) Icon(painterResource(icon), null, Modifier.size(20.dp))
    if (busy || icon != null) Spacer(Modifier.width(8.dp))
    Text(text)
}

@Composable
fun SecondButton(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, @DrawableRes icon: Int? = null, enabled: Boolean = true) = Button(
    onClick, modifier.heightIn(min = 48.dp), enabled, ButtonShape,
    ButtonDefaults.buttonColors(MaterialTheme.colorScheme.surfaceContainerHighest, MaterialTheme.colorScheme.onSurface), contentPadding = PaddingValues(horizontal = 20.dp, vertical = 12.dp),
) {
    if (icon != null) {
        Icon(painterResource(icon), null, Modifier.size(20.dp))
        Spacer(Modifier.width(8.dp))
    }
    Text(text)
}

/** The name of a shelf or section. [more] goes at the end, such as See all. */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier, more: @Composable RowScope.() -> Unit = {}) =
    Row(modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = Side), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Text(text, Modifier.weight(1f).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
        more()
    }

/** A whole page with nothing on it but a reason, and maybe something to do about it. */
@Composable
fun Message(@DrawableRes icon: Int, title: String, text: String?, modifier: Modifier = Modifier, action: String? = null, onAction: () -> Unit = {}, more: @Composable () -> Unit = {}) =
    Column(modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 48.dp), Arrangement.Center, Alignment.CenterHorizontally) {
        Icon(painterResource(icon), null, Modifier.size(32.dp), tint = Lex.colors.faint)
        Text(title, Modifier.padding(top = 16.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        if (text != null) Text(text, Modifier.padding(top = 4.dp).widthIn(max = 360.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
        if (action != null) SecondButton(action, onAction, Modifier.padding(top = 20.dp))
        more()
    }

/** A page that couldn't load. What is on this phone plays all the same. */
@Composable
fun Problem(error: Throwable, onRetry: () -> Unit, modifier: Modifier = Modifier) =
    Message(R.drawable.ic_wifi_off, "Couldn’t load this", error.plainly(), modifier, "Try again", onRetry) {
        val actions = LocalActions.current
        if (error is IOException && error !is Refusal && LocalDownloads.current.values.any { it.ready }) TextButton(actions::openDownloads, Modifier.padding(top = 4.dp)) { Text("Go to downloads") }
    }

/** Keeps quick answers from flashing a placeholder: true once [millis] have passed. */
@Composable
fun rememberSlow(millis: Long = 200): Boolean {
    var slow by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { delay(millis); slow = true }
    return slow
}

/** Stands in for something of the same size that is still loading. */
@Composable
fun Placeholder(modifier: Modifier, shape: Shape = MaterialTheme.shapes.medium) {
    val fade by rememberInfiniteTransition("placeholder").animateFloat(1f, .55f, infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Reverse), "fade")
    Box(modifier.graphicsLayer { alpha = fade }.clip(shape).background(Lex.colors.placeholder))
}

/** False when nothing on this phone opens web pages, which would end the app otherwise. */
fun UriHandler.open(url: String): Boolean = runCatching { openUri(url) }.isSuccess
