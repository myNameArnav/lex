package io.github.mynamearnav.lex.ui.onboarding

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.dp
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Server
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.nav.back
import kotlinx.serialization.Serializable

@Serializable private object WelcomeRoute
@Serializable private object AddressRoute
@Serializable data class SignInRoute(val url: String, val server: String)

/** From nothing to signed in: which server, then who. LexApp goes on by itself once someone is. */
@Composable
fun OnboardingScreen() {
    val nav = rememberNavController()
    fun signIn(to: Server) = nav.navigate(SignInRoute(to.url, to.name)) { launchSingleTop = true }
    val spatial = MaterialTheme.motionScheme.defaultSpatialSpec<androidx.compose.ui.unit.IntOffset>()
    val enter = slideInHorizontally(spatial) { it / 10 } + fadeIn(tween(180, 40))
    val exit = slideOutHorizontally(spatial) { -it / 10 } + fadeOut(tween(120))
    val backEnter: EnterTransition = slideInHorizontally(spatial) { -it / 10 } + fadeIn(tween(180, 40))
    val backExit: ExitTransition = slideOutHorizontally(spatial) { it / 10 } + fadeOut(tween(120))
    NavHost(
        nav, WelcomeRoute, enterTransition = { enter }, exitTransition = { exit }, popEnterTransition = { backEnter }, popExitTransition = { backExit },
        predictivePopEnterTransition = { backEnter }, predictivePopExitTransition = { backExit },
    ) {
        composable<WelcomeRoute> { WelcomeStep(::signIn) { nav.navigate(AddressRoute) { launchSingleTop = true } } }
        composable<AddressRoute> { AddressStep(nav::back, ::signIn) }
        composable<SignInRoute> { SignInStep(it.toRoute(), nav::back) }
    }
}

/** A step with a way back. It scrolls, so that nothing is out of reach above the keyboard. */
@Composable
fun Step(onBack: () -> Unit, content: @Composable ColumnScope.() -> Unit) = Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing), Alignment.TopCenter) {
    val low = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() } < 480.dp
    val arrow = @Composable { IconAction(R.drawable.ic_arrow_left, "Back", onBack, Modifier.padding(start = 8.dp, top = 8.dp)) }
    Column(Modifier.widthIn(max = 520.dp).fillMaxSize()) {
        // In landscape the keyboard leaves room for little more than a field and its button.
        if (!low) arrow()
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
            if (low) arrow()
            Column(Modifier.padding(start = StepSide, end = StepSide, top = if (low) 0.dp else 16.dp, bottom = if (low) 8.dp else 24.dp), content = content)
        }
    }
}

val StepSide = 24.dp
