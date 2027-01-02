@file:OptIn(ExperimentalSharedTransitionApi::class)

package io.github.mynamearnav.lex.ui.nav

import android.Manifest
import android.content.Context
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.ExperimentalSharedTransitionApi
import androidx.compose.animation.SharedTransitionLayout
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.rememberViewModelStoreOwner
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavDestination.Companion.hierarchy
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import io.github.mynamearnav.lex.Entry
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.Shortcuts
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.PlayerActivity
import io.github.mynamearnav.lex.ui.account.AccountScreen
import io.github.mynamearnav.lex.ui.common.AppActions
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.LocalMarks
import io.github.mynamearnav.lex.ui.common.LocalPageScope
import io.github.mynamearnav.lex.ui.common.LocalPreferences
import io.github.mynamearnav.lex.ui.common.LocalSharedScope
import io.github.mynamearnav.lex.ui.detail.OptionsSheet
import io.github.mynamearnav.lex.ui.detail.TitleScreen
import io.github.mynamearnav.lex.ui.downloads.DownloadSheet
import io.github.mynamearnav.lex.ui.downloads.DownloadsScreen
import io.github.mynamearnav.lex.ui.downloads.LocalDownloads
import io.github.mynamearnav.lex.ui.home.HomeScreen
import io.github.mynamearnav.lex.ui.library.CollectionScreen
import io.github.mynamearnav.lex.ui.library.LibraryScreen
import io.github.mynamearnav.lex.ui.library.PersonScreen
import io.github.mynamearnav.lex.ui.mylist.MyListScreen
import io.github.mynamearnav.lex.ui.onboarding.OnboardingScreen
import io.github.mynamearnav.lex.ui.search.SearchScreen
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

/** Tells a tab that its button was tapped while it was open: go to the top. Search also opens the keyboard. */
val LocalTabTaps = staticCompositionLocalOf<SharedFlow<Tab>> { MutableSharedFlow() }

@Composable
fun LexApp() {
    val graph = LocalContext.current.graph
    val account by graph.account.current.collectAsStateWithLifecycle()
    val prefs by graph.preferences.current.collectAsStateWithLifecycle()
    val marks by graph.repository.marks.collectAsStateWithLifecycle()
    Surface(color = MaterialTheme.colorScheme.background) {
        CompositionLocalProvider(LocalPreferences provides prefs, LocalMarks provides marks) {
            // Someone else signing in starts over with nothing of the last one left.
            AnimatedContent(account?.signedInAt, transitionSpec = { fadeIn(tweenIn) togetherWith fadeOut(tweenOut) }, label = "account") {
                // Not the window's, which would keep every view model, and go on loading for whoever left.
                CompositionLocalProvider(LocalViewModelStoreOwner provides rememberViewModelStoreOwner()) {
                    if (it == null) OnboardingScreen() else SignedInApp(graph)
                }
            }
        }
    }
}

private class Actions(private val context: Context, private val graph: Graph, private val scope: CoroutineScope, private val nav: NavHostController, private val snack: SnackbarHostState, private val toTab: (Tab) -> Unit, private val show: (Item) -> Unit, private val ask: (List<Item>, Long) -> Unit, private val askToNotify: () -> Unit) : AppActions {
    override fun open(item: Item, art: String?, instead: Boolean) {
        val here = nav.currentBackStackEntry
        // A second tap while the page is opening, or a link to the page this one was opened from.
        if (here.shows(item)) return
        if (!instead && nav.previousBackStackEntry.shows(item)) { nav.back(); return }
        graph.repository.saw(item)
        nav.navigate(TitleRoute(item.id, item.kind, item.title, item.updatedAt, art)) {
            if (instead && here != null) popUpTo(here.destination.id) { inclusive = true }
        }
    }
    private fun NavBackStackEntry?.shows(item: Item) = this != null && destination.hasRoute<TitleRoute>() && toRoute<TitleRoute>().id == item.id
    // For these two launchSingleTop is about double taps too: neither page leads to another of its kind.
    override fun openPerson(name: String) = nav.navigate(PersonRoute(name)) { launchSingleTop = true }
    override fun openCollection(id: Long, name: String) = nav.navigate(CollectionRoute(id, name)) { launchSingleTop = true }
    override fun openLibrary(id: Long, genre: String?) = nav.navigate(LibraryRoute(id, genre)) { popUpTo(nav.graph.findStartDestination().id) { saveState = true } }
    override fun openMyList(favorites: Boolean) = nav.navigate(MyListRoute(favorites)) { popUpTo(nav.graph.findStartDestination().id) { saveState = true } }
    override fun openSearch() = toTab(Tab.Search)
    override fun openAccount() = nav.navigate(AccountRoute) { launchSingleTop = true }
    override fun openDownloads() = nav.navigate(DownloadsRoute) { launchSingleTop = true }
    override fun back() = nav.back()
    override fun play(item: Item, from: Double?, file: Long) = context.startActivity(PlayerActivity.intent(context, item, from, file))
    override fun options(item: Item) = show(item)

    // Lex forgets the place in it, and Undo brings that back for a title that wasn't watched. It can't for a watched one
    // that someone was seeing again, nor which episodes of a show or season were watched before.
    override fun setPlayed(item: Item, on: Boolean) = change(if (on) "Marked as watched" else "Marked as not watched", { setPlayed(item, on) }, if (item.isPlayable && (on || item.position == 0.0)) ({ setPlayed(item, !on, item.position) }) else null)
    override fun setWatchlist(item: Item, on: Boolean) = change(if (on) "Added to your watchlist" else "Removed from your watchlist", { setWatchlist(item, on) }, { setWatchlist(item, !on) })
    override fun setFavorite(item: Item, on: Boolean) = change(if (on) "Added to your favorites" else "Removed from your favorites", { setFavorite(item, on) }, { setFavorite(item, !on) })
    // The place in it is gone for good, so there is no Undo.
    override fun forgetProgress(item: Item) = change("Removed from Continue watching", { forgetProgress(item) }, null)

    /** A server that can make smaller copies leaves a choice. */
    override fun download(items: List<Item>, file: Long) = if (graph.preferences.caps.value.transcode) ask(items, file) else download(items, file, 0)
    fun download(items: List<Item>, file: Long, kbps: Int) {
        askToNotify()
        graph.scope.launch {
            runCatching { graph.downloads.add(items, file, kbps) }.onFailure { say("Not downloaded. ${it.plainly()}") }
                .onSuccess { say(if (items.size == 1) "Added to your downloads" else "${items.size} episodes added to your downloads", "Show") { openDownloads() } }
        }
    }
    override fun deleteDownloads(ids: List<Long>) {
        graph.scope.launch {
            graph.downloads.delete(ids)
            say(if (ids.size == 1) "Download deleted" else "Downloads deleted")
        }
    }

    private fun change(done: String, act: suspend io.github.mynamearnav.lex.data.LexRepository.() -> Unit, undo: (suspend io.github.mynamearnav.lex.data.LexRepository.() -> Unit)?) {
        // Outlives the page, and even the app's window.
        graph.scope.launch {
            runCatching { graph.repository.act() }.onFailure { say(it.plainly()) }.onSuccess {
                if (undo == null) say(done)
                else say(done, "Undo") { graph.scope.launch { runCatching { graph.repository.undo() }.onFailure { say(it.plainly()) } } }
            }
        }
    }

    override fun say(message: String, action: String?, onAction: () -> Unit) {
        scope.launch {
            snack.currentSnackbarData?.dismiss()
            if (snack.showSnackbar(message, action, duration = if (action == null) SnackbarDuration.Short else SnackbarDuration.Long) == SnackbarResult.ActionPerformed) onAction()
        }
    }
}

private fun route(tab: Tab): Any = when (tab) { Tab.Home -> HomeRoute; Tab.Library -> LibraryRoute(); Tab.Search -> SearchRoute; Tab.MyList -> MyListRoute() }

/** Every tab keeps the pages opened in it. */
private fun NavHostController.toTab(tab: Tab) = navigate(route(tab)) {
    popUpTo(graph.findStartDestination().id) { saveState = true }
    launchSingleTop = true
    restoreState = true
}

@Composable
private fun SignedInApp(graph: Graph) {
    val nav = rememberNavController()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val snack = remember { SnackbarHostState() }
    var options by remember { mutableStateOf<Item?>(null) }
    var download by remember { mutableStateOf<Pair<List<Item>, Long>?>(null) }
    // The tab is that of the page at the bottom of the stack above Home. A tab can come back with a page
    // open on top of that, which doesn't say where it belongs, so it is noted on the way there too.
    var tab by androidx.compose.runtime.saveable.rememberSaveable { mutableStateOf(Tab.Home) }
    // Android asks once or twice, and then remembers the answer. Downloads work without it.
    val notify = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    val downloads by graph.downloads.all.collectAsStateWithLifecycle()
    val toTab = { t: Tab -> tab = t; nav.toTab(t) }
    val actions = remember(nav) { Actions(context, graph, scope, nav, snack, toTab, { options = it }, { items, file -> download = items to file }) { if (Build.VERSION.SDK_INT >= 33) notify.launch(Manifest.permission.POST_NOTIFICATIONS) } }
    val taps = remember { MutableSharedFlow<Tab>(extraBufferCapacity = 1) }
    val at by nav.currentBackStackEntryAsState()
    val here = at?.destination
    val root = Tab.entries.firstOrNull { t -> here?.hierarchy?.any { it.hasRoute(route(t)::class) } == true }
    LaunchedEffect(at) { if (root != null) tab = root }

    LaunchedEffect(actions) {
        nav.currentBackStackEntryFlow.first() // The pages are only there once the screen has a size.
        Shortcuts.asked.collect {
            when (it) { Entry.Search -> actions.openSearch(); Entry.Account -> actions.openAccount(); Entry.Downloads -> actions.openDownloads(); else -> return@collect }
            Shortcuts.asked.value = null
        }
    }

    fun tap(t: Tab) {
        if (t != tab) toTab(t)
        else if (root == null) nav.popBackStack(route(t)::class, false) || nav.popBackStack(nav.graph.findStartDestination().id, false)
        else taps.tryEmit(t)
    }

    CompositionLocalProvider(LocalActions provides actions, LocalTabTaps provides taps, LocalDownloads provides remember(downloads) { downloads.orEmpty().associateBy { it.id } }) {
        BoxWithConstraints {
            val rail = maxWidth >= 600.dp || maxHeight < 480.dp
            // The pages keep their place in this whether there is a rail or a bar. If it changed, turning the phone would lose what they saved.
            Row {
                if (rail) NavigationRail(containerColor = MaterialTheme.colorScheme.surface) {
                    for (t in Tab.entries) NavigationRailItem(
                        t == tab, { tap(t) }, { Icon(painterResource(t.icon), null, Modifier.size(24.dp)) }, label = { Text(t.label) },
                        colors = NavigationRailItemDefaults.colors(selectedIconColor = MaterialTheme.colorScheme.primary, selectedTextColor = MaterialTheme.colorScheme.onSurface, indicatorColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                    )
                }
                Column(Modifier.weight(1f)) {
                    Box(Modifier.weight(1f).consumeWindowInsets(if (rail) WindowInsets(0) else WindowInsets.navigationBars)) {
                        Pages(nav)
                        SnackbarHost(snack, Modifier.align(Alignment.BottomCenter))
                    }
                    if (!rail) NavigationBar(containerColor = MaterialTheme.colorScheme.surface, tonalElevation = 0.dp) {
                        for (t in Tab.entries) NavigationBarItem(
                            t == tab, { tap(t) }, { Icon(painterResource(t.icon), null, Modifier.size(24.dp)) }, label = { Text(t.label) },
                            colors = NavigationBarItemDefaults.colors(selectedIconColor = MaterialTheme.colorScheme.primary, selectedTextColor = MaterialTheme.colorScheme.onSurface, indicatorColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                        )
                    }
                }
            }
        }
        options?.let { OptionsSheet(it) { options = null } }
        download?.let { (items, file) -> DownloadSheet(items, file, { download = null }) { actions.download(items, file, it) } }
    }
}

private val tweenIn = androidx.compose.animation.core.tween<Float>(180, 40)
private val tweenOut = androidx.compose.animation.core.tween<Float>(120)

@Composable
private fun Pages(nav: NavHostController) = SharedTransitionLayout {
    CompositionLocalProvider(LocalSharedScope provides this) {
        // Pages fade and artwork moves between them, as on the web.
        NavHost(nav, HomeRoute, enterTransition = { fadeIn(tweenIn) }, exitTransition = { fadeOut(tweenOut) }, popEnterTransition = { fadeIn(tweenIn) }, popExitTransition = { fadeOut(tweenOut) },
            // The same under a finger. By default the page shrinks, which looks wrong around artwork that moves on its own.
            predictivePopEnterTransition = { fadeIn(tweenIn) }, predictivePopExitTransition = { fadeOut(tweenOut) }) {
            composable<HomeRoute> { page(this) { HomeScreen() } }
            composable<LibraryRoute> { page(this) { it.toRoute<LibraryRoute>().let { to -> LibraryScreen(to.id, to.genre) } } }
            composable<SearchRoute> { page(this) { SearchScreen() } }
            composable<MyListRoute> { page(this) { MyListScreen(it.toRoute<MyListRoute>().favorites) } }
            composable<TitleRoute> { page(this) { TitleScreen(it.toRoute()) } }
            composable<PersonRoute> { page(this) { PersonScreen(it.toRoute<PersonRoute>().name) } }
            composable<CollectionRoute> { page(this) { CollectionScreen(it.toRoute()) } }
            composable<AccountRoute> { page(this) { AccountScreen() } }
            composable<DownloadsRoute> { page(this) { DownloadsScreen() } }
        }
    }
}

@Composable
private fun page(scope: androidx.compose.animation.AnimatedVisibilityScope, content: @Composable () -> Unit) = CompositionLocalProvider(LocalPageScope provides scope, content = content)
