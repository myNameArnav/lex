package io.github.mynamearnav.lex

import android.content.Intent
import android.os.Bundle
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.lifecycle.lifecycleScope
import io.github.mynamearnav.lex.player.PlayerActivity
import kotlinx.coroutines.launch

/**
 * For tests over adb, in debug builds only. Signs in without typing, and can start the player:
 * am start -n <app id>/io.github.mynamearnav.lex.DevActivity --es url … --es name … --es password … [--el play <item id>] [--ef from <seconds>] [--el file <id>]
 */
class DevActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        lifecycleScope.launch {
            runCatching {
                val url = intent.getStringExtra("url")
                if (url != null) {
                    val answer = graph.login(url, intent.getStringExtra("name").orEmpty(), intent.getStringExtra("password").orEmpty())
                    graph.signOut()
                    graph.signIn(url, "", answer)
                }
                // Asked for first: the next line ends this activity, and with it what it still waits for.
                val play = intent.getLongExtra("play", 0)
                val item = if (play > 0) graph.api.detail(play).item else null
                startActivity(Intent(this@DevActivity, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK))
                if (item != null) startActivity(PlayerActivity.intent(this@DevActivity, item, if (intent.hasExtra("from")) intent.getFloatExtra("from", 0f).toDouble() else null, intent.getLongExtra("file", 0)))
            }.onFailure { Log.e("LexDev", "failed", it) }
            finish()
        }
    }
}
