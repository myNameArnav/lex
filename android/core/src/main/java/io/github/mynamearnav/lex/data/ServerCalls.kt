package io.github.mynamearnav.lex.data

import kotlinx.coroutines.runBlocking
import okhttp3.Call
import okhttp3.Connection
import okhttp3.EventListener
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.ConcurrentHashMap

/** Goes along with a request: who makes it, and whether any of it has left. */
class Errand(val by: Account) { @Volatile var left = false }

/**
 * Calls to the server. They may be for any of its addresses, and go to the one in use, so that a film or a
 * download keeps its address while the phone goes from one to another. Others pass through as they are.
 * It never waits for a whole answer, nor limits how long one takes.
 */
class ServerCalls(private val client: OkHttpClient, private val account: () -> Account?, signing: Interceptor, private val isStranger: (Account) -> Boolean, private val prove: suspend (Account) -> Unit, private val used: (Account) -> Unit, private val failed: (Account) -> Unit) : Call.Factory {
    private val running: MutableSet<Call> = ConcurrentHashMap.newKeySet()

    private val guard = Interceptor { chain ->
        val errand = chain.request().tag(Errand::class.java) ?: return@Interceptor chain.proceed(chain.request())
        try {
            if (isStranger(errand.by)) throw Stranger()
            // This never runs on the main thread, where the answer is worked out.
            runBlocking { prove(errand.by) }
            used(errand.by)
            chain.proceed(chain.request())
        } catch (e: IOException) {
            if (!chain.call().isCanceled()) failed(errand.by)
            throw e
        }
    }

    private val watch = object : EventListener() {
        override fun callStart(call: Call) { running += call }
        override fun callEnd(call: Call) { running -= call }
        override fun callFailed(call: Call, ioe: IOException) { running -= call }
        override fun connectionAcquired(call: Call, connection: Connection) { call.request().tag(Errand::class.java)?.left = true }
    }

    private fun OkHttpClient.ours(signing: Interceptor) = newBuilder().eventListener(watch).addInterceptor(guard).addInterceptor(signing).build()
    private val open = client.ours(signing)
    /** At https the certificate is the proxy's own, and is checked as anywhere. It never leads on to plain http. */
    private val secure = open.newBuilder().followSslRedirects(false).build()
    private val sealed = Seal(open)

    private fun clientFor(by: Account) = if (by.key.isEmpty()) open else if (by.url.startsWith("https:", true)) secure else sealed.client(by.key)

    override fun newCall(request: Request): Call = account()?.takeIf { it.covers(request.url) }?.let { newCall(request, it) } ?: client.newCall(request)

    /** For someone who may have signed out by now. */
    fun newCall(request: Request, by: Account): Call {
        val base = by.base ?: return client.newCall(request)
        val there = request.url.newBuilder().scheme(base.scheme).host(base.host).port(base.port).build()
        return clientFor(by).newCall(request.newBuilder().url(there).tag(Errand::class.java, Errand(by)).build())
    }

    /** Ends what is still under way to where [old] was, as it may wait there for a minute. Whoever made the call asks again, and gets the new address. */
    fun leave(old: Account) {
        for (call in running) if (call.request().tag(Errand::class.java)?.by?.let { it.signedInAt == old.signedInAt && it.base == old.base } == true) call.cancel()
    }
}
