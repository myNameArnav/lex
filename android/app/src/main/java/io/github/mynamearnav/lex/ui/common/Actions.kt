package io.github.mynamearnav.lex.ui.common

import androidx.compose.runtime.staticCompositionLocalOf
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Marks
import io.github.mynamearnav.lex.data.Preferences

/** What any screen can ask of the app around it. */
interface AppActions {
    /**
     * Opens a title's page.
     * @param art the [sharedArt] key of the poster that was tapped, which then flies there
     * @param instead takes the place of the page that is open, so that Back doesn't return to it
     */
    fun open(item: Item, art: String? = null, instead: Boolean = false)
    fun openPerson(name: String)
    fun openCollection(id: Long, name: String)
    /** The Library tab, at this library, or at [ALL_LIBRARIES]. */
    fun openLibrary(id: Long, genre: String? = null)
    fun openMyList(favorites: Boolean)
    fun openSearch()
    fun openAccount()
    fun openDownloads()
    fun back()

    /** Starts the player. @param from seconds, or null to go on where someone stopped */
    fun play(item: Item, from: Double? = null, file: Long = 0)
    /** The sheet with everything that can be done with a title. Long press on a card. */
    fun options(item: Item)

    /** These show at once, offer Undo, and say so if the server didn't accept them. */
    fun setPlayed(item: Item, on: Boolean)
    fun setWatchlist(item: Item, on: Boolean)
    fun setFavorite(item: Item, on: Boolean)
    fun forgetProgress(item: Item)

    /** Keeps movies and episodes on this phone. @param file the version, or 0 for the best one */
    fun download(items: List<Item>, file: Long = 0)
    /** From this phone, by the titles' ids. */
    fun deleteDownloads(ids: List<Long>)

    /** A short message at the bottom. */
    fun say(message: String, action: String? = null, onAction: () -> Unit = {})
}

/** Stands for every library together, where a library's id is asked for. */
const val ALL_LIBRARIES = -1L

val LocalActions = staticCompositionLocalOf<AppActions> { error("No actions here") }
val LocalPreferences = staticCompositionLocalOf { Preferences() }
/** Lay these over items before showing them: marks.on(item, loaded.asked). */
val LocalMarks = staticCompositionLocalOf { Marks() }
