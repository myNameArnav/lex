package io.github.mynamearnav.lex.ui.onboarding

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.core.R as Icons
import io.github.mynamearnav.lex.data.LocalNetwork
import io.github.mynamearnav.lex.data.Server
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.ServerFinder
import io.github.mynamearnav.lex.ui.common.SecondButton
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.open
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.update

/** Servers in the order they answered, which never changes: someone may be about to tap one. */
data class Nearby(val servers: List<Server> = emptyList(), val looking: Boolean = true, val offline: Boolean = false)

class WelcomeModel(graph: Graph, private val finder: ServerFinder) : ViewModel() {
    val nearby = MutableStateFlow(Nearby())
    private val last = graph.account.lastUrl
    private var networks: Set<String>? = null

    /** Looks for as long as it is collected, and again when the phone changes networks. */
    suspend fun look() = finder.networks().collectLatest { now ->
        if (now != networks) nearby.value = Nearby()
        networks = now
        nearby.update { it.copy(looking = true, offline = now.isEmpty()) }
        finder.scan(now, last).collect { found ->
            nearby.update { n -> n.copy(servers = if (n.servers.any { it.url == found.url }) n.servers.map { if (it.url == found.url) found else it } else n.servers + found) }
        }
        nearby.update { it.copy(looking = false) }
    }
}

@Composable
fun WelcomeStep(onServer: (Server) -> Unit, onAddress: () -> Unit) {
    val context = LocalContext.current
    val browser = LocalUriHandler.current
    val model = lexViewModel { WelcomeModel(it, ServerFinder(context.applicationContext, it.plain)) }
    val nearby by model.nearby.collectAsStateWithLifecycle()
    var blocked by remember { mutableStateOf(LocalNetwork.isBlocked(context)) }
    var turn by remember { mutableIntStateOf(0) }
    var noBrowser by rememberSaveable { mutableStateOf(false) }
    val allow = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { blocked = !it }
    val life = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(blocked, turn) {
        life.repeatOnLifecycle(Lifecycle.State.STARTED) {
            blocked = LocalNetwork.isBlocked(context)
            if (!blocked) model.look()
        }
    }

    BoxWithConstraints(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing), Alignment.TopCenter) {
        val low = maxHeight < 480.dp
        val space = if (low) 24.dp else maxHeight * .14f
        Column(Modifier.widthIn(max = 520.dp).fillMaxSize()) {
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(top = space)) {
                // The drawing has some room around the letters, which would put them out of line with the text.
                Image(painterResource(R.drawable.wordmark), "Lex", Modifier.padding(start = StepSide).offset(x = (-6).dp).size(108.dp, 66.dp))
                Text("Choose your server", Modifier.padding(start = StepSide, end = StepSide, top = if (low) 12.dp else 40.dp).semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
                if (blocked) Allow { allow.launch(LocalNetwork.PERMISSION) }
                else {
                    LookingLine(nearby) { turn++ }
                    for (server in nearby.servers) key(server.url) { ServerRow(server, noBrowser) { if (!server.isNew) onServer(server) else if (!browser.open(server.url)) noBrowser = true } }
                }
            }
            SecondButton("Enter an address", onAddress, Modifier.fillMaxWidth().padding(horizontal = StepSide, vertical = 16.dp))
        }
    }
}

@Composable
private fun Allow(onAllow: () -> Unit) = Column(Modifier.padding(horizontal = StepSide)) {
    Text("To find your server, Lex needs access to your home network.", Modifier.padding(top = 8.dp, bottom = 16.dp), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
    SecondButton("Look for servers", onAllow)
}

/** As high while looking as after it, so that the rows below stay where they are. */
@Composable
private fun LookingLine(nearby: Nearby, onAgain: () -> Unit) = Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = StepSide, end = 12.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
    Text(
        when {
            nearby.looking && !nearby.offline -> "Looking on your network"
            nearby.offline && nearby.servers.isNotEmpty() -> "Where you signed in last"
            nearby.offline -> "You’re not on Wi-Fi. If you’re away from home, enter your server’s address."
            nearby.servers.isEmpty() -> "No servers found on your network"
            else -> "On your network"
        },
        Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite }, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    Box(Modifier.heightIn(min = 48.dp), Alignment.CenterEnd) {
        if (nearby.looking && !nearby.offline) CircularProgressIndicator(Modifier.padding(end = 12.dp).size(20.dp), color = Lex.colors.faint, strokeWidth = 2.dp)
        else if (!nearby.offline) TextButton(onAgain) { Text("Look again") }
    }
}

@Composable
private fun ServerRow(server: Server, noBrowser: Boolean, onClick: () -> Unit) = AnimatedVisibility(remember { MutableTransitionState(false).apply { targetState = true } }, enter = fadeIn(tween(200))) {
    Column(Modifier.clickable(onClickLabel = if (server.isNew) "Set up in a browser" else "Sign in", onClick = onClick)) {
        HorizontalDivider(Modifier.padding(horizontal = StepSide))
        Row(Modifier.fillMaxWidth().heightIn(min = 76.dp).padding(horizontal = StepSide, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).padding(end = 16.dp)) {
                Text(server.name, style = MaterialTheme.typography.titleLarge)
                Text(ServerAddress.short(server.url) + if (!server.isNew) "" else if (noBrowser) "\nNew. Set it up in a browser on another device." else "\nNew. Set it up in a browser first.", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Icon(painterResource(if (server.isNew) Icons.drawable.ic_external_link else Icons.drawable.ic_chevron_right), null, Modifier.size(20.dp), tint = Lex.colors.faint)
        }
    }
}
