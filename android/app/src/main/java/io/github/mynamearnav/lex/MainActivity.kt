package io.github.mynamearnav.lex

import android.content.Intent
import android.content.pm.PackageManager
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
import io.github.mynamearnav.lex.player.PlayerActivity
import io.github.mynamearnav.lex.ui.nav.LexApp
import io.github.mynamearnav.lex.ui.theme.LexTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        installSplashScreen()
        super.onCreate(savedInstanceState)
        // A TV's own home screen opens the TV's screens by itself. Other ways to open an app may not.
        if (packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK)) {
            startActivity(Intent(this, io.github.mynamearnav.lex.tv.MainActivity::class.java))
            finish()
            return
        }
        enableEdgeToEdge()
        // The sign-in may have ended, and preferences may have changed elsewhere. After signing in, this also says which server it is, for its downloads.
        lifecycleScope.launch { graph.account.current.map { it?.signedInAt }.distinctUntilChanged().collectLatest { if (it != null) graph.me() } }
        // What was left to download goes on, should Android have forgotten about it, and after signing in again.
        lifecycleScope.launch {
            graph.downloads.all.map { it != null }.distinctUntilChanged().filter { it }.collect {
                if (graph.downloads.all.value.orEmpty().any { it.pending } && !graph.downloads.busy) graph.downloads.wake()
                launch { graph.downloads.refresh() }
            }
        }
        if (savedInstanceState == null) enter(intent)
        lifecycleScope.launch { graph.account.current.map { it != null }.distinctUntilChanged().collect { withContext(Dispatchers.Default) { Shortcuts.update(applicationContext, it) } } }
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

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        enter(intent)
    }

    private fun enter(intent: Intent) {
        val to = Shortcuts.entry(intent) ?: return
        if (graph.account.current.value == null) return
        if (to != Entry.Continue) Shortcuts.asked.value = to
        // Without anything to continue, or a server to ask, the app just opens.
        else lifecycleScope.launch {
            val item = runCatching { graph.repository.home() }.getOrNull()?.rows?.firstOrNull { it.id == "continue" }?.items?.firstOrNull() ?: return@launch
            startActivity(PlayerActivity.intent(this@MainActivity, item, null, 0))
        }
    }
}
