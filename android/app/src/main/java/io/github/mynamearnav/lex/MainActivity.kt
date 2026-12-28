package io.github.mynamearnav.lex

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import io.github.mynamearnav.lex.data.AppSettings
import io.github.mynamearnav.lex.ui.nav.LexApp
import io.github.mynamearnav.lex.ui.theme.LexTheme
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        installSplashScreen()
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // The sign-in may have ended, and preferences may have changed elsewhere.
        if (graph.account.current.value != null) lifecycleScope.launch {
            runCatching { graph.api.me() }.onSuccess { graph.preferences.received(it.prefs, it.caps) }
        }
        setContent {
            val theme by graph.settings.theme.collectAsStateWithLifecycle()
            val dark = when (theme) { AppSettings.Theme.System -> isSystemInDarkTheme(); AppSettings.Theme.Light -> false; AppSettings.Theme.Dark -> true }
            LaunchedEffect(dark) {
                val clear = android.graphics.Color.TRANSPARENT
                val style = if (dark) SystemBarStyle.dark(clear) else SystemBarStyle.light(clear, clear)
                enableEdgeToEdge(style, style)
            }
            LexTheme(dark) { LexApp() }
        }
    }
}
