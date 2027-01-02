package io.github.mynamearnav.lex.ui.downloads

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.offline.CopyStatus
import io.github.mynamearnav.lex.offline.Download
import io.github.mynamearnav.lex.offline.Hitch
import io.github.mynamearnav.lex.offline.Moving
import io.github.mynamearnav.lex.player.Names

/** What is on this phone or on the way, by the title's id. */
val LocalDownloads = compositionLocalOf { emptyMap<Long, Download>() }

/** What the phone is connected to. @property Paid mobile data, or a hotspot */
enum class Net { None, Paid, Free }

@Composable
fun rememberNet(): State<Net> {
    val manager = LocalContext.current.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    val net = remember { mutableStateOf(manager.getNetworkCapabilities(manager.activeNetwork).net()) }
    DisposableEffect(manager) {
        val watch = object : ConnectivityManager.NetworkCallback() {
            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) { net.value = caps.net() }
            override fun onLost(network: Network) { net.value = Net.None }
        }
        manager.registerDefaultNetworkCallback(watch)
        onDispose { manager.unregisterNetworkCallback(watch) }
    }
    return net
}

private fun NetworkCapabilities?.net() = when {
    this == null -> Net.None
    hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) -> Net.Free
    else -> Net.Paid
}

/** How a download is doing. @param moving whether it is the one that is on its way. @param reached how far it got. @param copy how far the server is with the copy it makes */
fun Download.words(moving: Boolean, reached: Moving?, net: Net, wifiOnly: Boolean, copy: CopyStatus? = null): String = when {
    ready -> Names.size(size)
    hitch == Hitch.Space -> "Not enough space on this phone" + if (size > 0) " for ${Names.size(size)}" else ""
    hitch == Hitch.TooLarge -> "Over your server’s limit away from home. Lex tries again when you’re back."
    hitch == Hitch.Gone -> "No longer available on your server"
    hitch == Hitch.Refused -> said.replaceFirstChar { it.uppercase() }.ifEmpty { "Your server refused it" }
    moving && reached != null && reached.size in 1..reached.bytes -> "Getting the subtitles"
    copy != null && net != Net.None -> copy.words()
    else -> facts(
        when {
            moving -> null
            net == Net.None -> "No connection"
            net == Net.Paid && wifiOnly -> "Waiting for Wi-Fi"
            else -> "Waiting"
        },
        reached?.takeIf { it.size > 0 }?.let { "${Names.size(it.bytes)} of ${Names.size(it.size)}" },
    ).ifEmpty { "Starting" }
}

private fun CopyStatus.words() = when {
    state == "converting" -> "Your server is converting it · ${percent.toInt()}%"
    reason == "quiet" -> "Your server converts it in its quiet hours"
    reason == "playing" -> "Your server converts it once nobody is watching"
    reason == "load" -> "Your server is busy, and converts it later"
    reason == "space" -> "Your server has too little space to convert it"
    else -> "Waiting for your server to convert it"
}
