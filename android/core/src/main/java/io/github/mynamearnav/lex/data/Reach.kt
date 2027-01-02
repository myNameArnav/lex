package io.github.mynamearnav.lex.data

import android.os.SystemClock
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import java.io.IOException

/**
 * Which of the server's addresses is best, best first: at home, over Tailscale, then over the internet. Where
 * an address is counts more than what was first, as the one at home is the fastest.
 */
class Preference(private val clock: () -> Long) {
    private class Rest(val since: Long, val millis: Long)
    private val resting = mutableMapOf<String, Rest>()

    private fun rank(url: String): Int {
        val host = url.substringAfter("://").let { if (it.startsWith("[")) it.substringAfter("[").substringBefore("]") else it.substringBefore(":") }
        return if (ServerAddress.isTailnet(host)) 1 else if (ServerAddress.isLocal(host)) 0 else 2
    }

    private fun rests(url: String) = resting[url]?.let { clock() - it.since < it.millis } == true

    /** It broke off while it was used. It isn't preferred for a while, and for longer each time, so that playback doesn't go back and forth. */
    fun broke(url: String) { resting[url] = Rest(clock(), minOf((resting[url]?.millis ?: 30_000) * 2, 15 * 60_000)) }

    /** What was wrong elsewhere says nothing about this network. */
    fun elsewhere() = resting.clear()

    fun better(a: String, b: String) = compareValuesBy(a, b, ::rests, ::rank) < 0

    /** Of addresses that are as good, the one in use stays. */
    fun best(working: Collection<String>, current: String): String? = working.minWithOrNull(compareBy<String>({ rests(it) }, { rank(it) }, { it != current }))
}

/**
 * Keeps the sign-in at an address that works. It looks at all of them when the phone changes networks and
 * when a request fails, and moves only to one that has proved to be the same server.
 * [left] ends what still waits at the address of before.
 * Everything in here runs on the main thread, except for the questions themselves.
 */
class Reach(private val scope: CoroutineScope, private val account: AccountStore, private val seal: Seal, private val clock: () -> Long = SystemClock::elapsedRealtime, private val left: (from: Account) -> Unit) {
    private val preference = Preference(clock)
    private val _found = MutableStateFlow<Map<String, Found>>(emptyMap())
    /** What was at each address when it looked last. */
    val found: StateFlow<Map<String, Found>> = _found
    private var looking: Deferred<Unit>? = null
    private var looked = 0L
    /** False while the address in use may not work. */
    private val sure = MutableStateFlow(true)

    /** Whether what answers at the address in use isn't known to be the server any more. Then nothing may be sent there. */
    fun isStranger(by: Account) = when (found.value[by.url]) {
        // One that can't prove itself could before, or there would be no key.
        Found.Stranger, Found.Unproven -> by.key.isNotEmpty()
        else -> false
    }

    /** Someone else signs in, or nobody is. */
    fun forget() {
        looking?.cancel()
        looking = null
        preference.elsewhere()
        _found.value = emptyMap()
        sure.value = true
    }

    /** The phone is on another network, or back on one. */
    fun networkChanged() {
        preference.elsewhere()
        look(again = true)
    }

    /** A request by [by] got no answer. Several fail at once, and one look is enough for all. */
    fun failed(by: Account) { scope.launch { if (by.url == account.current.value?.url && clock() - looked > 2000) look() } }

    /** Now and then, as the better address may be back without the phone noticing. */
    fun used(by: Account) {
        if (by.addresses.size > 1 && clock() - looked > RECHECK) scope.launch { if (clock() - looked > RECHECK) look(doubt = false) }
    }

    /** Returns once it is known that the address in use works, or after a while anyway. */
    suspend fun settled() {
        if (!sure.value) withTimeoutOrNull(5000) { sure.first { it } }
    }

    /** Starting over, as the phone may change networks meanwhile, doesn't end the wait. */
    private suspend fun done() { while (true) { val now = looking ?: break; now.join(); if (now === looking) break } }

    /**
     * Returns once the server has proved that it is at [by]'s address, and throws when it hasn't. At an http
     * address TLS does that for each connection. At an https one the certificate only says whose the name is.
     */
    suspend fun prove(by: Account) {
        if (by.key.isEmpty() || by.base?.isHttps == true && !by.url.startsWith("https:", true) || found.value[by.url] == Found.Yours) return
        val what = scope.async {
            if (account.current.value?.let { it.signedInAt == by.signedInAt && it.url == by.url } == true) {
                look()
                done()
                found.value[by.url]
            } else seal.look(by.key, by.url)
        }.await()
        if (what == Found.Stranger || what == Found.Unproven) throw Stranger()
        if (what != Found.Yours) throw IOException("The server didn't prove itself")
    }

    /** Looks for the server after a request by [by] failed. @return whether it is worth asking again, somewhere else */
    suspend fun lost(by: Account): Boolean = scope.async {
        if (account.current.value?.url == by.url) {
            look()
            done()
        }
        val now = account.current.value
        now != null && now.signedInAt == by.signedInAt && now.base != by.base
    }.await()

    /**
     * @param again starts over when it is looking already, as what it has heard so far may be out of date
     * @param doubt whether the address in use may not work, so that requests should wait
     */
    fun look(again: Boolean = false, doubt: Boolean = true) {
        looking?.takeIf { it.isActive }?.let { if (again) it.cancel() else return }
        looked = clock()
        val by = account.current.value ?: return
        if (by.key.isEmpty()) return
        sure.value = !doubt
        looking = scope.async(start = CoroutineStart.LAZY) {
            val me = coroutineContext.job
            try { choose(by) } finally {
                if (looking === me) {
                    looked = clock()
                    sure.value = true
                }
            }
        }.also { it.start() }
    }

    /** What is at an address that isn't on the list yet. */
    suspend fun at(url: String): Found = seal.look(account.current.value?.key.orEmpty(), url)

    /**
     * The server told [by] its key. It counts once the server has shown that it can prove it, as from then on
     * nothing else will do. One behind a proxy for plain http can't, and goes on as before.
     */
    suspend fun learn(by: Account, me: Me) {
        if (by.key.isNotEmpty() || me.key.isEmpty() || seal.look(me.key, by.url) != Found.Yours) return
        account.trust(by, me)
        _found.value += by.url to Found.Yours
        look(again = true, doubt = false)
    }

    private suspend fun choose(by: Account) = coroutineScope {
        val answers = Channel<Pair<Address, Found>>(Channel.UNLIMITED)
        by.addresses.forEach { launch { answers.send(it to seal.look(by.key, it.url)) } }
        val heard = mutableMapOf<String, Found>()
        suspend fun hear() {
            val (address, what) = answers.receive()
            heard[address.url] = what
            _found.value = _found.value.filterKeys { url -> by.addresses.any { it.url == url } } + (address.url to what)
            if (what == Found.Yours && address.url == by.url) sure.value = true
        }
        fun working() = heard.filterValues { it == Found.Yours }.keys
        fun waiting() = by.addresses.map { it.url } - heard.keys
        while (working().isEmpty() && waiting().isNotEmpty()) hear()
        // A better one may only be a little slower.
        val best = { preference.best(working(), by.url) }
        if (best() != null) withTimeoutOrNull(GRACE) { while (waiting().any { preference.better(it, best()!!) || it == by.url && !preference.better(best()!!, it) }) hear() }
        val to = best()
        if (to != null && to != by.url) {
            if (heard[by.url] != Found.Yours) preference.broke(by.url)
            account.change(by) { now -> if (now.url == by.url) now.via(now.at(to)) else now }
            left(by)
        }
        // Nothing that waits there will get an answer.
        if (to == null && isStranger(by)) left(by)
        // The rest is only for the list of addresses, and nobody waits for it.
        val rest = waiting()
        if (rest.isNotEmpty() && to != null) scope.launch {
            by.addresses.filter { it.url in rest }.forEach { address -> launch { val what = seal.look(by.key, address.url); _found.value += address.url to what } }
        }
        coroutineContext.cancelChildren()
    }

    private companion object {
        const val GRACE = 1000L
        const val RECHECK = 5 * 60_000L
    }
}
