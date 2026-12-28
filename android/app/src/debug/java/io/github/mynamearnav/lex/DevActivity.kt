package io.github.mynamearnav.lex

import android.content.Intent
import android.os.Bundle
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.lifecycle.lifecycleScope
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.SignedIn
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.data.read
import io.github.mynamearnav.lex.player.PlayerActivity
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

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
                    val name = intent.getStringExtra("name").orEmpty()
                    val body = buildJsonObject { put("name", name); put("password", intent.getStringExtra("password").orEmpty()) }
                    val r = lexJson.decodeFromString<SignedIn>(graph.plain.newCall(Request.Builder().url("$url/api/auth/login").post(body.toString().toRequestBody()).build()).read())
                    graph.signOut()
                    graph.account.set(Account(url, r.token, r.user.id, r.user.name))
                    graph.preferences.received(r.prefs, r.caps)
                }
                startActivity(Intent(this@DevActivity, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK))
                val play = intent.getLongExtra("play", 0)
                if (play > 0) startActivity(PlayerActivity.intent(this@DevActivity, graph.api.detail(play).item, if (intent.hasExtra("from")) intent.getFloatExtra("from", 0f).toDouble() else null, intent.getLongExtra("file", 0)))
            }.onFailure { Log.e("LexDev", "failed", it) }
            finish()
        }
    }
}
