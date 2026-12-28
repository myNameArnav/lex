package io.github.mynamearnav.lex.data

import android.app.UiModeManager
import android.content.Context
import android.os.Build
import androidx.core.content.edit
import kotlinx.coroutines.flow.MutableStateFlow

/** What belongs to this phone and not to the account. */
class AppSettings(private val context: Context) {
    enum class Theme { System, Light, Dark }

    val saved = context.getSharedPreferences("settings", Context.MODE_PRIVATE)
    val theme = MutableStateFlow(Theme.entries.getOrElse(saved.getInt("theme", 0)) { Theme.System })

    fun setTheme(to: Theme) {
        theme.value = to
        saved.edit { putInt("theme", to.ordinal) }
        // Android then also draws the opening screen that way.
        if (Build.VERSION.SDK_INT >= 31) context.getSystemService(UiModeManager::class.java).setApplicationNightMode(
            when (to) { Theme.System -> UiModeManager.MODE_NIGHT_AUTO; Theme.Light -> UiModeManager.MODE_NIGHT_NO; Theme.Dark -> UiModeManager.MODE_NIGHT_YES },
        )
    }

    /** Searches that led somewhere, newest first. */
    val searches = MutableStateFlow(saved.getString("searches", "").orEmpty().split('\n').filter { it.isNotEmpty() })

    fun searched(q: String) = setSearches((listOf(q.trim()) + searches.value.filter { !it.equals(q.trim(), true) }).take(8))
    fun forgetSearch(q: String) = setSearches(searches.value - q)
    fun forgetSearches() = setSearches(emptyList())
    private fun setSearches(to: List<String>) {
        searches.value = to
        saved.edit { putString("searches", to.joinToString("\n")) }
    }
}
