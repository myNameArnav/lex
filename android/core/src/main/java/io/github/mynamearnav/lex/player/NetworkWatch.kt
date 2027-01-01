package io.github.mynamearnav.lex.player

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.Handler
import android.os.Looper

/**
 * Whether the phone or TV is on a network. A request that was under way when one went can wait for its
 * answer for long, so playback shouldn't find out from that.
 * @param onBack is told when there is one again, or another one
 */
class NetworkWatch(context: Context, private val onBack: () -> Unit) : ConnectivityManager.NetworkCallback() {
    private val manager = context.getSystemService(ConnectivityManager::class.java)
    var there = true
        private set

    init { manager.registerDefaultNetworkCallback(this, Handler(Looper.getMainLooper())) }

    override fun onAvailable(network: Network) {
        there = true
        onBack()
    }

    override fun onLost(network: Network) { there = false }

    fun close() = manager.unregisterNetworkCallback(this)
}
