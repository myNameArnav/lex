package io.github.mynamearnav.lex.data

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonObject
import okhttp3.Dns
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException
import java.net.InetAddress
import java.util.concurrent.TimeUnit

/** The app's own way of asking, against servers and impostors that really listen on a port. */
class ReachTest {
    private val things = mutableListOf<AutoCloseable>()
    @After fun close() = things.forEach { it.close() }
    private fun lex(key: TestKey? = ours, relay: Int = 0, proxy: TestKey? = null, redirect: (String) -> String? = { null }, answer: (String) -> Pair<Int, String>? = { null }) = FakeLex(key, relay, proxy, redirect, answer).also { things += it }

    /** As Graph puts them together. */
    private inner class App(scope: CoroutineScope, account: Account, site: TestKey? = null) {
        val store = AccountStore(Notes(), Notes()).apply { set(account) }
        val now get() = store.current.value!!
        var signedOut = 0
        var clock = 0L
        private val client = OkHttpClient.Builder().connectTimeout(2, TimeUnit.SECONDS).dns(object : Dns {
            override fun lookup(hostname: String) = listOf(InetAddress.getByName("127.0.0.1"))
        }).apply { if (site != null) trusting(site) }.build()
        val calls: ServerCalls = ServerCalls(client, { store.current.value }, Signing({ it.tag(Errand::class.java)?.by }, { _, _ -> }, { signedOut++ }), { reach.isStranger(it) }, { reach.prove(it) }, { reach.used(it) }, { reach.failed(it) })
        val reach: Reach = Reach(scope, store, Seal(client), { clock }) { calls.leave(it) }
        val api = LexApi(calls, store, reach)
        /** @return the port of whoever answered */
        suspend fun ask(path: String = "/api/home", method: String = "GET") = api.send<JsonObject>(method, path)["from"].toString().toInt()
        suspend fun run(url: String) = calls.newCall(Request.Builder().url(url).build()).await()
        suspend fun look() { reach.look(again = true); reach.lost(now) }
    }

    private fun test(account: Account, site: TestKey? = null, what: suspend App.() -> Unit) = runBlocking {
        val job = Job(coroutineContext[Job])
        withTimeout(20_000) { App(CoroutineScope(coroutineContext + job), account, site).what() }
        job.cancelAndJoin()
    }

    private fun me(at: FakeLex) = Me(User(1, "sam"), key = ours.fingerprint, addresses = listOf(home(at.port), "https://lex.example.com"))
    /** As if [site]'s certificate came from someone the phone trusts. */
    private fun OkHttpClient.Builder.trusting(site: TestKey) = hostnameVerifier { _, _ -> true }
        .sslSocketFactory(javax.net.ssl.SSLContext.getInstance("TLS").apply { init(null, arrayOf(site.trust), null) }.socketFactory, site.trust)
    private fun site(port: Int) = "https://lex.example.com:$port"
    private fun home(port: Int) = "http://lex.local:$port"
    private fun away(port: Int) = "http://lex.example.com:$port"
    private fun account(vararg urls: String, key: String = ours.fingerprint) = Account(urls[0], "secret", 1, "sam", key = key, addresses = urls.map { Address(it) })

    @Test fun `once it knows the key, a sign-in goes over TLS and never back`() {
        val server = lex()
        test(account(home(server.port), key = "")) {
            assertEquals(server.port, ask())
            assertTrue("before that, as ever", "secret" in server.seen)
            reach.learn(now, me(server))
            assertEquals(ours.fingerprint, now.key)
            synchronized(server.wire) { server.wire.reset() }
            assertEquals(server.port, ask())
            assertEquals("Bearer secret", server.requests.last().second)
            assertFalse("secret" in server.seen || "api/home" in server.seen)
        }
        // Someone else is there now, who only speaks http, or has another key. It makes no difference whether the app has looked yet.
        for (impostor in listOf(lex(key = null), lex(key = TestKey()))) for (first in listOf(true, false)) test(account(home(impostor.port))) {
            if (first) look()
            assertTrue(runCatching { ask() }.exceptionOrNull() is Stranger)
            assertTrue(runCatching { ask("/api/playback/progress", "POST") }.exceptionOrNull() is Stranger)
            assertTrue(impostor.requests.all { it.second == null && "home" !in it.first && "progress" !in it.first })
            assertFalse("secret" in impostor.seen || "/api/" in impostor.seen)
            assertEquals(0, signedOut)
        }
    }

    @Test fun `an impostor at home never gets the token, whatever it does`() {
        val real = lex()
        val impostors = listOf(lex(key = null), lex(key = TestKey()), lex(relay = real.port))
        for (impostor in impostors) test(account(away(real.port), home(impostor.port))) {
            look()
            repeat(3) { ask() }
            assertFalse("secret" in impostor.seen || "api/home" in impostor.seen)
            assertTrue(impostor.requests.all { it.second == null })
        }
        // The one that passes everything on only carries what it can't read.
        assertTrue(impostors[2].seen.isNotEmpty())
    }

    @Test fun `it prefers home, and goes elsewhere when that is gone`() {
        val home = lex(); val away = lex()
        test(account(away(away.port), home(home.port))) {
            look()
            assertEquals(home(home.port), now.url)
            assertEquals(home.port, ask())
            home.close()
            clock += 5000
            assertEquals(away.port, ask())
            assertEquals(away(away.port), now.url)
            assertTrue(listOf(home, away).none { "secret" in it.seen || "/api/" in it.seen })
        }
    }

    @Test fun `what may have arrived isn't sent twice`() {
        val home = lex(answer = { if (it == "/api/items/1/played") throw IOException("gone") else null }); val away = lex()
        test(account(home(home.port), away(away.port))) {
            look()
            assertTrue(runCatching { ask("/api/items/1/played", "POST") }.exceptionOrNull() is IOException)
            home.close()
            clock += 5000
            // This one never got through.
            assertEquals(away.port, ask("/api/items/2/played", "POST"))
            assertEquals(0, away.requests.count { "items/1" in it.first })
        }
    }

    @Test fun `an address of any kind leads to the one in use, and other servers get no token`() {
        val home = lex(); val away = lex(); val other = lex(key = null)
        test(account(away(away.port), home(home.port))) {
            look()
            suspend fun get(url: String) = run(url).use { it.request.url.toString() }
            val there = "https://lex.local:${home.port}/a"
            assertEquals(listOf(there, there, there), listOf(get(away(away.port) + "/a"), get(home(home.port) + "/a"), get(there)))
            get("http://elsewhere.com:${other.port}/b")
            assertNull(other.requests.single().second)
        }
    }

    @Test fun `a film under way at the old address is cut off, so that it goes on at the new one`() {
        val home = lex(); val away = lex()
        test(account(away(away.port), home(home.port))) {
            val call = calls.newCall(Request.Builder().url(away(away.port) + "/film").build())
            // It has to end when that address is left.
            val old = now
            call.execute().use {
                calls.leave(old)
                assertTrue(call.isCanceled())
            }
        }
    }

    @Test fun `a server without a key goes on as before, and nothing moves to one`() {
        val old = lex(key = null)
        // An older server tells no key. One behind a proxy for plain http tells it, but can't prove it.
        for (key in listOf("", ours.fingerprint)) test(account(home(old.port), key = "")) {
            reach.learn(now, me(old).copy(key = key))
            look()
            assertEquals("" to 1, now.key to now.addresses.size)
            assertEquals(old.port, ask())
        }
        val gone = lex().also { it.close() }
        synchronized(old.wire) { old.wire.reset() }
        test(account(away(gone.port), home(old.port))) {
            look()
            assertEquals(away(gone.port), now.url)
            assertTrue(runCatching { ask() }.exceptionOrNull() is IOException)
            assertFalse("secret" in old.seen || "/api/" in old.seen)
        }
    }

    @Test fun `a server that went back to an older Lex gets nothing, and the app says why`() {
        val old = lex(key = null)
        test(account(home(old.port))) {
            val why = runCatching { ask() }.exceptionOrNull()
            assertEquals(Found.Unproven, reach.found.value[now.url])
            assertTrue("older Lex" in why!!.plainly() && "sign in" in why.plainly())
            assertTrue(runCatching { run(now.url + "/film") }.exceptionOrNull() is Stranger)
            assertFalse("secret" in old.seen || "/api/" in old.seen || "film" in old.seen)
            assertEquals(0, signedOut)
        }
    }

    @Test fun `at an https address both the certificate and the server have to be right`() = runBlocking {
        val site = TestKey()
        fun trusting(key: TestKey) = Seal(OkHttpClient.Builder().trusting(key).build())
        suspend fun Seal.at(server: FakeLex) = look(ours.fingerprint, "https://localhost:${server.port}")
        assertEquals(Found.Yours, trusting(site).at(lex(proxy = site)))
        assertEquals("another Lex", Found.Stranger, trusting(site).at(lex(key = TestKey(), proxy = site)))
        assertEquals("an older Lex", Found.Unproven, trusting(site).at(lex(key = null, proxy = site)))
        val untrusted = lex(proxy = TestKey())
        assertEquals("the right server behind a wrong certificate", Found.Silent, trusting(site).at(untrusted))
        assertTrue(untrusted.requests.isEmpty())
    }

    @Test fun `behind an https proxy it learns the key and goes on with the proxy's certificate`() {
        val site = TestKey()
        val server = lex(proxy = site)
        test(account(site(server.port), key = ""), site) {
            assertEquals(server.port, ask())
            reach.learn(now, me(server))
            assertEquals(ours.fingerprint, now.key)
            assertEquals(server.port, ask())
            assertEquals(server.port, ask("/api/items/1/played", "POST"))
            run(now.url + "/film").use { assertEquals(200, it.code) }
            assertEquals(listOf("Bearer secret"), server.requests.filter { "/api/public/" !in it.first }.map { it.second }.distinct())
        }
        // Updated and started again: the key is there before any look.
        test(account(site(server.port)), site) { assertEquals(server.port, ask()) }
    }

    @Test fun `from http at home to https elsewhere and back`() {
        val site = TestKey()
        val home = lex(); val away = lex(proxy = site); val direct = lex()
        val homePort = home.port
        test(account(home(home.port), site(away.port), home(direct.port)).without(home(direct.port)), site) {
            look()
            assertEquals(home.port, ask())
            home.close()
            clock += 5000
            assertEquals(away.port, ask())
            assertEquals(site(away.port), now.url)
            run(home(homePort) + "/film").use { assertEquals(site(away.port) + "/film", it.request.url.toString()) }
            store.change(now) { it.with(Address(home(direct.port))) }
            reach.networkChanged()
            reach.lost(now)
            assertEquals(home(direct.port), now.url)
            assertEquals(direct.port, ask())
            assertFalse("secret" in home.seen || "secret" in direct.seen)
        }
    }

    @Test fun `at https the token goes to nobody else either`() {
        val site = TestKey()
        // The certificate is wrong: even the right server gets nothing.
        for (key in listOf("", ours.fingerprint)) {
            val wrong = lex(proxy = TestKey())
            test(account(site(wrong.port), key = key), site) { assertTrue(runCatching { ask() }.exceptionOrNull() is IOException) }
            assertTrue(wrong.requests.isEmpty())
        }
        // The certificate is right, but behind it is another Lex, or one that can't prove anything.
        for (other in listOf(lex(key = TestKey(), proxy = site), lex(key = null, proxy = site))) for (first in listOf(true, false)) test(account(site(other.port)), site) {
            if (first) look()
            assertTrue(runCatching { ask() }.exceptionOrNull() is Stranger)
            assertTrue(runCatching { run(now.url + "/film") }.exceptionOrNull() is Stranger)
            assertTrue(runCatching { calls.newCall(Request.Builder().url(now.url + "/bye").build(), now.copy(signedInAt = 1)).await() }.exceptionOrNull() is Stranger)
            assertTrue(other.requests.all { it.second == null && "/api/public/" in it.first })
            assertEquals(0, signedOut)
        }
        // It points to plain http, on the same host and on another one.
        for (to in listOf("lex.example.com", "elsewhere.com")) {
            val open = lex(key = null)
            val server = lex(proxy = site, redirect = { if ("/public/" in it) null else "http://$to:${open.port}$it" })
            test(account(site(server.port)), site) {
                look()
                assertTrue(runCatching { ask() }.isFailure)
                assertEquals("", open.seen)
                assertEquals(site(server.port), now.url)
            }
        }
    }

    @Test fun `many requests at once after a start at https don't keep the proof waiting`() {
        val site = TestKey()
        val server = lex(proxy = site)
        test(account(site(server.port)), site) {
            val all = coroutineScope { List(20) { i -> async { run(now.url + "/$i").use { it.code } } }.awaitAll() }
            assertEquals(List(20) { 200 }, all)
            assertEquals(1, server.requests.count { "/api/public/proof" in it.first })
        }
    }

    @Test fun `a server that is stuck is only out of reach`() {
        val stuck = java.net.ServerSocket(0, 50, InetAddress.getByName("127.0.0.1")).also { things += it }
        test(account(home(stuck.localPort))) {
            val why = runCatching { ask() }.exceptionOrNull()
            assertTrue(why is IOException && why !is Stranger)
        }
    }

    @Test fun `a broken address rests before it is preferred again, and longer each time`() {
        var time = 0L
        val p = Preference { time }
        val home = "http://192.168.1.10:8420"; val vpn = "http://100.64.0.1:8420"; val away = "https://lex.example.com"
        assertEquals(home, p.best(listOf(away, vpn, home), away))
        assertEquals(vpn, p.best(listOf(away, vpn), away))
        p.broke(home)
        assertEquals(away, p.best(listOf(away, home), away))
        assertEquals("still better than nothing", home, p.best(listOf(home), away))
        time += 61_000
        assertEquals(home, p.best(listOf(away, home), away))
        p.broke(home)
        time += 61_000
        assertEquals(away, p.best(listOf(away, home), away))
        p.elsewhere()
        assertEquals(home, p.best(listOf(away, home), away))
        assertEquals("the one in use stays", "http://192.168.1.11:8420", p.best(listOf(home, "http://192.168.1.11:8420"), "http://192.168.1.11:8420"))
        assertNull(p.best(emptyList(), home))
    }

    @Test fun `a proof holds for its key, its number and its purpose only`() {
        val nonce = ByteArray(32) { it.toByte() }
        assertTrue(ours.proof(nonce).holds(ours.fingerprint, nonce))
        assertFalse(ours.proof(nonce).holds(ours.fingerprint, ByteArray(32)))
        assertFalse(ours.proof(nonce, "something else\n").holds(ours.fingerprint, nonce))
        assertFalse(TestKey().proof(nonce).holds(ours.fingerprint, nonce))
        assertFalse(Proof().holds(ours.fingerprint, nonce))
        assertFalse(Proof("AAAA", "AAAA").holds(ours.fingerprint, nonce))
    }

    @Test fun `what the server offers comes and goes, and what someone typed stays`() {
        val typed = account("http://192.168.1.10:8420", "http://10.0.0.9:8420")
        val all = typed.offered(listOf("http://192.168.1.10:8420", "https://lex.example.com", "nonsense"))
        assertEquals(listOf("http://192.168.1.10:8420", "http://10.0.0.9:8420", "https://lex.example.com"), all.addresses.map { it.url })
        assertEquals(listOf(false, false, true), all.addresses.map { it.offered })
        assertEquals(typed.addresses, all.offered(emptyList()).addresses)
        val less = all.without("https://lex.example.com")
        assertEquals(typed.addresses, less.offered(listOf("https://lex.example.com")).addresses)
        assertEquals("the one in use can't go", less, less.without(less.url))
        assertEquals(3, less.with(Address("https://lex.example.com")).offered(listOf("https://lex.example.com")).addresses.size)
    }

    @Test fun `a sign-in from before this knows itself`() {
        val old = lexJson.decodeFromString<Account>("""{"url":"http://192.168.1.10:8420","token":"abc","userId":1,"userName":"sam","serverName":"Attic","signedInAt":5}""")
        assertEquals(listOf(Address("http://192.168.1.10:8420")), old.addresses)
        assertEquals("http://192.168.1.10:8420" to "", old.first to old.key)
        val store = AccountStore(Notes(), Notes()).apply { set(old) }
        val me = Me(User(1, "sam"), key = "k", addresses = listOf("https://lex.example.com"))
        store.know(old, me)
        assertEquals("nothing proves that one yet", 1, store.current.value!!.addresses.size)
        store.trust(old, me)
        store.trust(old, me.copy(key = "another"))
        assertEquals("the first key counts", "k", store.current.value!!.key)
        assertEquals(2, store.current.value!!.addresses.size)
    }

    private companion object { val ours = TestKey() }
}
