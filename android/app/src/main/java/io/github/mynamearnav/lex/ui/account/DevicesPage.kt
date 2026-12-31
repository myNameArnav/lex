package io.github.mynamearnav.lex.ui.account

import io.github.mynamearnav.lex.ui.common.Confirm
import android.text.format.DateUtils
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Device
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.ui.common.Loader
import io.github.mynamearnav.lex.ui.common.LocalActions
import io.github.mynamearnav.lex.ui.common.Placeholder
import io.github.mynamearnav.lex.ui.common.Problem
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.ui.common.lexViewModel
import io.github.mynamearnav.lex.ui.common.rememberSlow
import kotlinx.coroutines.launch
import java.text.DateFormat
import java.util.Date

class DevicesModel(private val graph: Graph) : ViewModel() {
    /** This phone first, then those used last. */
    val devices = Loader(viewModelScope, graph.repository) { graph.api.devices().sortedWith(compareByDescending<Device> { it.current }.thenByDescending { it.lastSeen }) }

    fun signOut(device: Device, say: (String) -> Unit) {
        viewModelScope.launch {
            runCatching { graph.api.signOutDevice(device.prefix) }.onSuccess { say("Signed out") }.onFailure { say(it.plainly()) }
            devices.load()
        }
    }
}

@Composable
fun DevicesPage(onBack: () -> Unit) {
    val model = lexViewModel { DevicesModel(it) }
    val state by model.devices.state.collectAsStateWithLifecycle()
    val actions = LocalActions.current
    var ask by rememberSaveable { mutableStateOf<String?>(null) }
    val devices = state.data
    SettingsPage("Signed-in devices", onBack) {
        when {
            devices != null -> devices.forEachIndexed { i, device ->
                key(device.prefix) {
                    if (i > 0) RowLine()
                    DeviceRow(device) { ask = device.prefix }
                }
            }
            state.error != null -> Problem(state.error!!, model.devices::retry)
            rememberSlow() -> repeat(3) {
                Column(Modifier.heightIn(min = 72.dp).padding(horizontal = Side, vertical = 12.dp)) {
                    Placeholder(Modifier.width(170.dp).heightIn(min = 20.dp))
                    Placeholder(Modifier.padding(top = 8.dp).width(220.dp).heightIn(min = 16.dp))
                }
            }
        }
    }
    devices?.firstOrNull { it.prefix == ask }?.let { device ->
        Confirm("Sign out ${device.client.ifEmpty { "this device" }}?", "Anyone using it will need the password to sign in again.", "Sign out", { ask = null }) { model.signOut(device) { actions.say(it) } }
    }
}

@Composable
private fun DeviceRow(device: Device, onSignOut: () -> Unit) {
    val name = if (device.current) "This phone" else device.client.ifEmpty { "Unknown device" }
    Row(Modifier.fillMaxWidth().heightIn(min = 72.dp).padding(start = Side, end = 4.dp, top = 12.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).semantics(mergeDescendants = true) {}) {
            Text(name, style = MaterialTheme.typography.titleMedium)
            val used = if (device.current) null else lastUsed(device.lastSeen * 1000)
            Text(facts(used, device.ip), Modifier.padding(top = 1.dp), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (!device.current) TextButton(onSignOut, Modifier.semantics { contentDescription = "Sign out $name" }) { Text("Sign out", color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
}

private fun lastUsed(at: Long): String {
    val now = System.currentTimeMillis()
    if (now - at < DateUtils.MINUTE_IN_MILLIS) return "Used just now"
    if (now - at >= DateUtils.WEEK_IN_MILLIS) return "Used on " + DateFormat.getDateInstance(DateFormat.MEDIUM).format(Date(at))
    return "Used " + DateUtils.getRelativeTimeSpanString(at, now, DateUtils.MINUTE_IN_MILLIS).toString().replaceFirstChar { it.lowercase() }
}
