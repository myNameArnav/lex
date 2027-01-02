package io.github.mynamearnav.lex.ui.nav

import androidx.annotation.DrawableRes
import io.github.mynamearnav.lex.core.R
import kotlinx.serialization.Serializable

@Serializable object HomeRoute
/** @param id the library to show, or 0 for the last one */
@Serializable data class LibraryRoute(val id: Long = 0, val genre: String? = null)
@Serializable object SearchRoute
@Serializable data class MyListRoute(val favorites: Boolean = false)
/** What is known of the title already, to show at once: its name, picture version and the shared poster's key. */
@Serializable data class TitleRoute(val id: Long, val kind: String = "", val title: String = "", val version: Long = 0, val art: String? = null)
@Serializable data class PersonRoute(val name: String)
@Serializable data class CollectionRoute(val id: Long, val name: String)
@Serializable object AccountRoute
@Serializable object DownloadsRoute

enum class Tab(val label: String, @param:DrawableRes val icon: Int) {
    Home("Home", R.drawable.ic_house),
    Library("Library", R.drawable.ic_library),
    Search("Search", R.drawable.ic_search),
    MyList("My list", R.drawable.ic_bookmark),
}
