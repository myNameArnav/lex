package io.github.mynamearnav.lex.ui.account

import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.runtime.Composable
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.nav.back
import kotlinx.serialization.Serializable

@Serializable private object MainRoute
@Serializable object SubtitleRoute
@Serializable object PasswordRoute
@Serializable object DevicesRoute
@Serializable object LicensesRoute
@Serializable object ServerRoute

/** Who is signed in and how they like things. The pages it opens are its own, and back leads through them. */
@Composable
fun AccountScreen() {
    val nav = rememberNavController()
    val out = LocalActions.current
    val back: () -> Unit = nav::back
    NavHost(nav, MainRoute, enterTransition = { fadeIn(tween(180, 40)) }, exitTransition = { fadeOut(tween(120)) }, popEnterTransition = { fadeIn(tween(180, 40)) }, popExitTransition = { fadeOut(tween(120)) }) {
        composable<MainRoute> { AccountHome(out::back) { nav.navigate(it) { launchSingleTop = true } } }
        composable<SubtitleRoute> { SubtitlePage(back) }
        composable<PasswordRoute> { PasswordPage(back) }
        composable<DevicesRoute> { DevicesPage(back) }
        composable<ServerRoute> { ServerPage(back) }
        composable<LicensesRoute> { LicensesPage(back) }
    }
}
