package io.github.mynamearnav.lex.data

import android.annotation.SuppressLint
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import okhttp3.Call
import okhttp3.ConnectionSpec
import okhttp3.Dispatcher
import okhttp3.EventListener
import okhttp3.HttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.DataInputStream
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.Socket
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.PublicKey
import java.security.SecureRandom
import java.security.Signature
import java.security.cert.Certificate
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager
import kotlin.coroutines.resume

/** What is at an address. */
enum class Found {
    /** The server that someone signed in to. It has proved that. */ Yours,
    /** Something answers, but not with that server's key. */ Stranger,
    /** Something answers, but it can't say who it is: an older Lex, or a proxy for plain http in front of one. */ Unproven,
    /** Nothing answers, or not now. */ Silent,
}

/** What answers isn't the server that someone signed in to. Nothing was sent to it. */
class Stranger : IOException("another server answers")

/**
 * Makes sure that an address leads to the server someone signed in to, before anything that matters is
 * sent there. Anyone can answer at 192.168.1.10 in a café, and even pass everything on to the real server.
 *
 * The server has a key, and the app knows its fingerprint since the sign-in. At an http address the app
 * speaks TLS on the same port, and goes on only with someone who has that key. At an https address the
 * certificate is checked as always, and the server signs a number the app has just made up.
 * internal/identity is the other side of this.
 */
class Seal(private val client: OkHttpClient) {
    private var last: Pair<String, OkHttpClient>? = null
    /** Of its own: the requests that wait for an answer take up all the places there are for one server. */
    private val asking = Dispatcher()

    /** Connects to nobody but the server with this [key], and never in the clear. Who the address or the date says it is doesn't count. */
    @Synchronized
    fun client(key: String): OkHttpClient {
        last?.let { if (it.first == key) return it.second }
        val trust = KeyTrust(key)
        val context = SSLContext.getInstance("TLS").apply { init(null, arrayOf(trust), null) }
        return client.newBuilder()
            .sslSocketFactory(context.socketFactory, trust)
            .hostnameVerifier { _, session -> runCatching { trust.knows(session.peerCertificates.first()) }.getOrDefault(false) }
            .connectionSpecs(listOf(ConnectionSpec.MODERN_TLS))
            .followRedirects(false).followSslRedirects(false)
            .build().also { last = key to it }
    }

    /** Asks whether the server with this [key] is at [url], without saying who is asking. */
    suspend fun look(key: String, url: String): Found = withContext(Dispatchers.IO) {
        val base = secure(url)
        try {
            if (base == null) Found.Silent else if (key.isEmpty()) Found.Unproven
            else if (url.startsWith("https:", true)) proven(key, base) else sealed(key, base)
        } catch (e: CancellationException) {
            throw e
        } catch (e: IOException) {
            Found.Silent
        }
    }

    private suspend fun sealed(key: String, base: HttpUrl): Found {
        var tried: InetSocketAddress? = null
        var connected: InetSocketAddress? = null
        val client = client(key).newBuilder().readTimeout(3, TimeUnit.SECONDS).eventListener(object : EventListener() {
            override fun connectStart(call: Call, inetSocketAddress: InetSocketAddress, proxy: Proxy) { tried = inetSocketAddress }
            override fun secureConnectStart(call: Call) { connected = tried }
        }).build()
        try {
            ask(client, base, "/api/public/info").use { return if (it.code < 500) Found.Yours else Found.Silent }
        } catch (e: IOException) {
            if (generateSequence<Throwable>(e) { it.cause }.any { it is WrongKey }) return Found.Stranger
            return if (speaksHttp(connected ?: throw e)) Found.Unproven else Found.Silent
        }
    }

    /**
     * Whether plain http is spoken there. An older Lex only waits for more when it is greeted in TLS, just
     * like a server that is stuck. This asks for nothing and names nothing, as anyone can read it.
     */
    private suspend fun speaksHttp(at: InetSocketAddress): Boolean = suspendCancellableCoroutine { waiting ->
        val socket = Socket()
        waiting.invokeOnCancellation { runCatching { socket.close() } }
        client.dispatcher.executorService.execute {
            val heard = runCatching {
                socket.use {
                    it.soTimeout = 3000
                    it.connect(at, 3000)
                    it.getOutputStream().write("OPTIONS * HTTP/1.1\r\nHost: lex\r\nConnection: close\r\n\r\n".toByteArray())
                    val start = ByteArray(5)
                    DataInputStream(it.getInputStream()).readFully(start)
                    String(start, Charsets.ISO_8859_1) == "HTTP/"
                }
            }.getOrDefault(false)
            if (waiting.isActive) waiting.resume(heard)
        }
    }

    private suspend fun proven(key: String, base: HttpUrl): Found {
        val nonce = ByteArray(32).also(SecureRandom()::nextBytes)
        ask(client, base, "/api/public/proof?nonce=" + Base64.getUrlEncoder().withoutPadding().encodeToString(nonce)).use {
            if (it.isSuccessful) {
                val proof = runCatching { lexJson.decodeFromString<Proof>(it.peekBody(16 * 1024).string()) }.getOrNull()
                return if (proof?.holds(key, nonce) == true) Found.Yours else Found.Stranger
            }
            // Too many have asked, or the proxy is there and Lex isn't.
            if (it.code == 429 || it.code >= 500) return Found.Silent
        }
        return ask(client, base, "/api/public/info").use {
            val info = if (it.isSuccessful) runCatching { lexJson.decodeFromString<PublicInfo>(it.peekBody(16 * 1024).string()) }.getOrNull() else null
            if (info?.setupRequired != null) Found.Unproven else if (it.code < 500) Found.Stranger else Found.Silent
        }
    }

    private suspend fun ask(client: OkHttpClient, base: HttpUrl, path: String) =
        client.newBuilder().dispatcher(asking).followRedirects(false).connectTimeout(4, TimeUnit.SECONDS).callTimeout(8, TimeUnit.SECONDS).build()
            .newCall(Request.Builder().url(base.resolve(path)!!).header("Accept", "application/json").build()).await()
}

/** The server's answer to a number. Both are base64. */
@Serializable
data class Proof(val key: String = "", val signature: String = "") {
    fun holds(fingerprint: String, nonce: ByteArray): Boolean = runCatching {
        val public = Base64.getDecoder().decode(key)
        public.fingerprint() == fingerprint && Signature.getInstance("SHA256withECDSA").run {
            initVerify(KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(public)))
            update("lex server proof v1\n".toByteArray())
            update(nonce)
            verify(Base64.getDecoder().decode(signature))
        }
    }.getOrDefault(false)
}

private fun ByteArray.fingerprint(): String = Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(this))

private class WrongKey : CertificateException("not the server's key")

/** Trusts one key. That the other side has it, and not just its certificate, is for TLS itself to check. */
@SuppressLint("CustomX509TrustManager") // It is stricter than the usual one: nobody but the one server passes.
private class KeyTrust(private val fingerprint: String) : X509TrustManager {
    private val PublicKey.ours get() = encoded?.fingerprint() == fingerprint
    fun knows(certificate: Certificate) = certificate.publicKey.ours

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        if (chain.isNullOrEmpty() || !knows(chain[0])) throw WrongKey()
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = throw CertificateException("there are no clients here")
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}
