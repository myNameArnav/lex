package io.github.mynamearnav.lex.data

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable

/** @param signedInAt tells this sign-in from any other. The token and the address can change during one */
@Serializable
data class Account(val url: String, val token: String, val userId: Long, val userName: String, val serverName: String = "", val signedInAt: Long = System.currentTimeMillis())

/** Who is signed in, and where. Null when nobody is. */
class AccountStore(context: Context) {
    private val saved = context.getSharedPreferences("account", Context.MODE_PRIVATE)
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
}
