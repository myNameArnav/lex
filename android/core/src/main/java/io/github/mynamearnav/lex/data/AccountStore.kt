package io.github.mynamearnav.lex.data

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * One way to reach the server.
 * @param offered whether the server itself listed it
 */
@Serializable
data class Address(val url: String, val offered: Boolean = false)

/**
 * @param url the address in use. It can change at any time: see [Reach]
 * @param key the fingerprint of the server's key, by which it is known again. Empty until the server has proved that it has one, which older ones can't. From then on nothing is sent in the clear any more, whatever answers. See [Seal]
 * @param first the address of the sign-in, which never changes. What is kept on this device goes by it
 * @param addresses all the ways to the server, [url] among them
 * @param dropped what the server offers, but someone took off the list
 * @param userId 0 until the server has said who it is, for a sign-in that an older TV app left behind
 * @param serverId which server it is, whatever its address. Empty until it has said so
 * @param signedInAt tells this sign-in from any other. The token and the address can change during one
 */
@Serializable
data class Account(val url: String, val token: String, val userId: Long, val userName: String, val serverName: String = "", val signedInAt: Long = System.currentTimeMillis(),
    val serverId: String = "", val key: String = "", val first: String = url, val addresses: List<Address> = listOf(Address(url)), val dropped: List<String> = emptyList(),
) {
    val address: Address get() = at(url)
    fun at(url: String): Address = addresses.firstOrNull { it.url == url } ?: Address(url)

    /** Where requests go: [url], or with a [key] the same place over TLS. */
    val base: HttpUrl? get() = if (key.isEmpty()) url.toHttpUrlOrNull() else secure(url)

    /** The same server at another address. */
    fun via(address: Address) = copy(url = address.url, addresses = if (addresses.any { it.url == address.url }) addresses.map { if (it.url == address.url) address else it } else addresses + address)

    private val places by lazy { (addresses.map { it.url } + first + url + dropped).mapNotNull { it.toHttpUrlOrNull() }.map { it.host to it.port }.toSet() }
    /** Whether [to] is this server, at whichever address. Schemes don't count: the same address is asked for as http and as https. */
    fun covers(to: HttpUrl) = to.host to to.port in places

    /** The server said where else it is. What someone typed stays, and what they took off the list stays away. */
    fun offered(urls: List<String>): Account {
        val kept = addresses.filter { !it.offered || it.url in urls || it.url == url }
        return copy(addresses = kept + urls.filter { new -> new.toHttpUrlOrNull() != null && new !in dropped && kept.none { it.url == new } }.map { Address(it, offered = true) })
    }

    fun with(new: Address) = copy(addresses = addresses.filter { it.url != new.url } + new, dropped = dropped - new.url)

    /** Not the one in use. */
    fun without(gone: String) = if (gone == url) this else copy(addresses = addresses.filter { it.url != gone }, dropped = (dropped + gone).distinct())
}

/** The same place over TLS. Lex answers both on one port. */
internal fun secure(url: String): HttpUrl? = url.toHttpUrlOrNull()?.let { if (it.isHttps) it else it.newBuilder().scheme("https").port(it.port).build() }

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
        change(asker) { now ->
            val then = now.copy(userId = me.user.id, userName = me.user.name, serverName = me.serverName.ifBlank { now.serverName }, serverId = me.serverId.ifEmpty { now.serverId })
            // Without a key there is no telling whether the others are the same server.
            if (now.key.isEmpty()) then else then.offered(me.addresses)
        }
    }

    /** The server at the address in use has proved that it has the key it told. The first one counts for the whole sign-in: another key is another server. */
    fun trust(asker: Account, me: Me) = change(asker) { if (it.key.isEmpty() && it.url == asker.url) it.copy(key = me.key).offered(me.addresses) else it }

    /** Changes [asker]'s own sign-in, if it still is the one. */
    fun change(asker: Account, how: (Account) -> Account) {
        val now = current.value?.takeIf { it.signedInAt == asker.signedInAt } ?: return
        val then = how(now)
        if (then != now) set(then)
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
