package io.github.mynamearnav.lex.player

import android.content.Context
import android.content.Intent
import androidx.activity.ComponentActivity
import io.github.mynamearnav.lex.data.Item

class PlayerActivity : ComponentActivity() {
    companion object {
        /** @param from seconds, or null to go on where someone stopped. @param file 0 for the best one */
        fun intent(context: Context, item: Item, from: Double?, file: Long): Intent = Intent(context, PlayerActivity::class.java)
            .putExtra("item", item.id).putExtra("title", item.title).putExtra("file", file).apply { if (from != null) putExtra("from", from) }
    }
}
