package io.github.mynamearnav.lex.ui.account

import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.runtime.Composable
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.nav.back
import kotlinx.serialization.Serializable

@Serializable private object MainRoute
@Serializable private object SubtitleRoute
@Serializable private object PasswordRoute
@Serializable private object DevicesRoute
@Serializable private object LicensesRoute

enum class AccountPage { Subtitles, Password, Devices, Licenses }

/** Who is signed in and how they like things. The pages it opens are its own, and back leads through them. */
@Composable
fun AccountScreen() {
    val nav = rememberNavController()
    val out = LocalActions.current
    val back: () -> Unit = nav::back
    NavHost(nav, MainRoute, enterTransition = { fadeIn(tween(180, 40)) }, exitTransition = { fadeOut(tween(120)) }, popEnterTransition = { fadeIn(tween(180, 40)) }, popExitTransition = { fadeOut(tween(120)) }) {
        composable<MainRoute> { AccountHome(out::back) { nav.open(it) } }
        composable<SubtitleRoute> { SubtitlePage(back) }
        composable<PasswordRoute> { PasswordPage(back) }
        composable<DevicesRoute> { DevicesPage(back) }
        composable<LicensesRoute> { LicensesPage(back) }
    }
}

private fun NavHostController.open(page: AccountPage) = navigate(
    when (page) {
        AccountPage.Subtitles -> SubtitleRoute
        AccountPage.Password -> PasswordRoute
        AccountPage.Devices -> DevicesRoute
        AccountPage.Licenses -> LicensesRoute
    },
) { launchSingleTop = true }
