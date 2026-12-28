package io.github.mynamearnav.lex.ui.nav

import androidx.lifecycle.Lifecycle
import androidx.navigation.NavController

/** For Back buttons. A second tap while the page is leaving would take the one below it too, and in the end leave nothing at all. */
fun NavController.back() {
    if (currentBackStackEntry?.lifecycle?.currentState == Lifecycle.State.RESUMED && previousBackStackEntry != null) popBackStack()
}
