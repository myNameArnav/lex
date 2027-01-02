package io.github.mynamearnav.lex.data

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable

/**
 * @param userId 0 until the server has said who it is, for a sign-in that an older TV app left behind
 * @param serverId which server it is, whatever its address. Empty until it has said so
 * @param signedInAt tells this sign-in from any other. The token and the address can change during one
 */
@Serializable
data class Account(val url: String, val token: String, val userId: Long, val userName: String, val serverName: String = "", val signedInAt: Long = System.currentTimeMillis(), val serverId: String = "")

/** Who is signed in, and where. Null when nobody is. */
class AccountStore(private val saved: SharedPreferences, old: SharedPreferences) {
    constructor(context: Context) : this(context.getSharedPreferences("account", Context.MODE_PRIVATE), context.getSharedPreferences("lex", Context.MODE_PRIVATE))

    init { bringOver(old) }

    private val _current = MutableStateFlow(saved.getString("account", null)?.let { runCatching { lexJson.decodeFromString<Account>(it) }.getOrNull() })
    val current: StateFlow<Account?> = _current

    /** Where someone was signed in last, so that they only need their password again. */
    val lastUrl: String get() = saved.getString("lastUrl", "").orEmpty()
    val lastName: String get() = saved.getString("lastName", "").orEmpty()

    fun set(account: Account?) {
        saved.edit().apply {
            if (account == null) remove("account")
            else putString("account", lexJson.encodeToString(Account.serializer(), account)).putString("lastUrl", account.url).putString("lastName", account.userName)
        }.apply()
        _current.value = account
    }

    /** The server said who is signed in. Only [asker]'s own sign-in is filled in, as someone else may be by now. */
    fun know(asker: Account, me: Me) {
        val now = current.value?.takeIf { it.signedInAt == asker.signedInAt } ?: return
        val known = now.copy(userId = me.user.id, userName = me.user.name, serverName = me.serverName.ifBlank { now.serverName }, serverId = me.serverId.ifEmpty { now.serverId })
        if (known != now) set(known)
    }

    /** The TV's screens once kept their own sign-in: an address and a token, without a name. */
    private fun bringOver(old: SharedPreferences) {
        val url = old.getString("base", null) ?: return
        val token = old.getString("token", "").orEmpty()
        if (!saved.contains("account") && !saved.contains("lastUrl")) saved.edit(commit = true) {
            putString("lastUrl", url)
            if (token.isNotEmpty()) putString("account", lexJson.encodeToString(Account.serializer(), Account(url, token, 0, "")))
        }
        old.edit { remove("base").remove("token") }
    }
}
