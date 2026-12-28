package io.github.mynamearnav.lex.data

import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.InetAddress

/**
 * Android 17 keeps apps built for it off the home network until someone allows it. An app built for
 * an older version must not ask, so all of this sleeps until targetSdk is 37. The manifest then
 * also has to declare [PERMISSION].
 */
object LocalNetwork {
    const val PERMISSION = "android.permission.ACCESS_LOCAL_NETWORK"

    fun isBlocked(context: Context) = Build.VERSION.SDK_INT >= 37 && context.applicationInfo.targetSdkVersion >= 37 &&
        context.checkSelfPermission(PERMISSION) != PackageManager.PERMISSION_GRANTED

    /**
     * Whether what someone typed leads to the home network, which a public name can do too.
     * Tailscale doesn't count: what goes through a VPN is always allowed.
     */
    suspend fun isMeantBy(typed: String): Boolean {
        val host = ServerAddress.guesses(typed).firstOrNull()?.host ?: return false
        if (ServerAddress.isTailnet(host)) return false
        if (ServerAddress.isLocal(host)) return true
        return withContext(Dispatchers.IO) {
            runCatching { InetAddress.getAllByName(host).any { ServerAddress.isLocal(it.hostAddress.orEmpty()) } }.getOrDefault(false)
        }
    }
}
