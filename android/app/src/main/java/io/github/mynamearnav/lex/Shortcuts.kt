package io.github.mynamearnav.lex

import android.content.Context
import android.content.Intent
import androidx.annotation.DrawableRes
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import kotlinx.coroutines.flow.MutableStateFlow

/** Ways into the app that don't lead to Home. */
enum class Entry { Search, Continue, Account, Downloads }

/** What a long press on the app's icon offers. Made here and not in the manifest, because it is for those who are signed in. */
object Shortcuts {
    /** Where the app was asked to go. Whoever goes there sets it back to null. */
    val asked = MutableStateFlow<Entry?>(null)

    fun entry(intent: Intent): Entry? = when {
        // Coming back from Recents is not asking again.
        intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0 -> null
        intent.action == Intent.ACTION_APPLICATION_PREFERENCES -> Entry.Account
        else -> Entry.entries.firstOrNull { it.action == intent.action }
    }

    fun update(context: Context, signedIn: Boolean) {
        if (!signedIn) return ShortcutManagerCompat.removeAllDynamicShortcuts(context)
        fun make(to: Entry, label: String, @DrawableRes icon: Int) = ShortcutInfoCompat.Builder(context, to.name).setShortLabel(label).setIcon(IconCompat.createWithResource(context, icon))
            .setIntent(Intent(context, MainActivity::class.java).setAction(to.action)).build()
        ShortcutManagerCompat.setDynamicShortcuts(context, listOf(make(Entry.Continue, "Continue watching", R.drawable.shortcut_continue), make(Entry.Search, "Search", R.drawable.shortcut_search)))
    }

    /** For the notification of a download. */
    val DOWNLOADS get() = Entry.Downloads.action

    private val Entry.action get() = "io.github.mynamearnav.lex.$name"
}
