package io.github.mynamearnav.lex.data

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.Dispatcher
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.IOException
import java.io.InterruptedIOException
import java.net.Inet4Address
import java.net.UnknownHostException
import java.security.cert.CertificateException
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLPeerUnverifiedException

/** A Lex server that answered. @param isNew nobody has set it up yet, which takes a browser */
data class Server(val url: String, val name: String, val isNew: Boolean)

/** Why there is no Lex at an address. Of several reasons the last in this list says the most. */
enum class Miss {
    NoSuchAddress, Offline, UnknownName, Refused, Silent, NotLex, Certificate;

    /** Whether the address may be right, and only work on another network. */
    val mayBeElsewhere get() = this == Offline || this == UnknownName || this == Refused || this == Silent
}

class NoServer(val why: Miss) : IOException(why.name)

/** Finds Lex on the home network, and at an address someone typed. */
class ServerFinder(context: Context, private val client: OkHttpClient) {
    private val connectivity = context.getSystemService(ConnectivityManager::class.java)

    /** The first three numbers of the addresses this phone has on Wi-Fi and Ethernet. Empty when it is on neither. */
    fun networks(): Flow<Set<String>> = callbackFlow {
        val known = mutableMapOf<Network, Set<String>>()
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onLinkPropertiesChanged(network: Network, link: LinkProperties) = synchronized(known) {
                known[network] = link.linkAddresses.map { it.address }.filter { it is Inet4Address && it.isSiteLocalAddress }.map { it.hostAddress.orEmpty().substringBeforeLast('.') }.toSet()
                tell()
            }

            override fun onLost(network: Network) = synchronized(known) {
                known.remove(network)
                tell()
            }

            fun tell() { trySend(known.values.flatten().toSet()) }
        }
        val request = NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET).build()
        connectivity.registerNetworkCallback(request, callback)
        // Android says nothing at all when there is no such network.
        launch {
            delay(500)
            synchronized(known) { if (known.isEmpty()) callback.tell() }
        }
        awaitClose { connectivity.unregisterNetworkCallback(callback) }
    }.distinctUntilChanged()

    /** Asks every address on these networks, and gives servers as they answer. [last] is asked too, wherever it is. */
    fun scan(networks: Set<String>, last: String): Flow<Server> = channelFlow {
        val quick = client.newBuilder().dispatcher(Dispatcher().apply { maxRequests = 48 }).retryOnConnectionFailure(false)
            .connectTimeout(900, TimeUnit.MILLISECONDS).callTimeout(4, TimeUnit.SECONDS).build()
        last.toHttpUrlOrNull()?.let { launch { runCatching { ask(client(), it) }.onSuccess { send(it) } } }
        for (network in networks) for (n in 1..254) launch {
            val url = "http://$network.$n:${ServerAddress.PORT}".toHttpUrlOrNull() ?: return@launch
            runCatching { ask(quick, url) }.onSuccess { send(it) }
        }
    }

    /** The server at an address someone typed. Throws [NoServer]. */
    suspend fun at(typed: String): Server = coroutineScope {
        val guesses = ServerAddress.guesses(typed).ifEmpty { throw NoServer(Miss.NoSuchAddress) }
        val answers = Channel<Result<Server>>(guesses.size)
        val asked = guesses.map { url -> async { runCatching { ask(client(), url) }.also { answers.send(it) } } }
        val misses = mutableListOf<Miss>()
        var first: Server? = null
        while (first == null && misses.size < guesses.size) answers.receive().onSuccess { first = it }.onFailure { misses += reason(it) }
        val found = first ?: throw NoServer(misses.max())
        // https is worth a short wait when http was faster.
        val best = withTimeoutOrNull(1500) { asked.firstNotNullOfOrNull { it.await().getOrNull() } } ?: found
        coroutineContext.cancelChildren()
        best
    }

    private fun client() = client.newBuilder().connectTimeout(5, TimeUnit.SECONDS).callTimeout(8, TimeUnit.SECONDS).build()

    /** Any server may be at the address, so only Lex's own answer counts, and only a short one is read. */
    private suspend fun ask(client: OkHttpClient, url: HttpUrl): Server {
        val request = Request.Builder().url(url.resolve("/api/public/info")!!).header("Accept", "application/json").build()
        val response = client.newCall(request).await()
        return withContext(Dispatchers.IO) {
            response.use {
                val info = if (it.isSuccessful) runCatching { lexJson.decodeFromString<PublicInfo>(it.peekBody(16 * 1024).string()) }.getOrNull() else null
                val isNew = info?.setupRequired ?: throw NoServer(Miss.NotLex)
                // After a redirect, as from http to https, the place it led to is the server's.
                Server(it.request.url.resolve("/")!!.toString().removeSuffix("/"), info.serverName.ifBlank { "Lex" }, isNew)
            }
        }
    }

    private fun reason(e: Throwable): Miss = when {
        e is NoServer -> e.why
        e is SSLPeerUnverifiedException || generateSequence(e) { it.cause }.any { it is CertificateException } -> Miss.Certificate
        connectivity.activeNetwork == null -> Miss.Offline
        e is UnknownHostException -> Miss.UnknownName
        e is InterruptedIOException -> Miss.Silent
        e is javax.net.ssl.SSLException -> Miss.NotLex
        else -> Miss.Refused
    }
}
