package io.github.mynamearnav.lex.data

import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.nio.file.Files
import java.security.KeyStore
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.Signature
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager
import kotlin.concurrent.thread

/** A key like the one a Lex server makes for itself. */
internal class TestKey {
    private val store = KeyStore.getInstance("PKCS12").apply {
        val file = Files.createTempDirectory("lex").resolve("key.p12").toFile()
        val tool = File(System.getProperty("java.home"), "bin/keytool").path
        ProcessBuilder(tool, "-genkeypair", "-alias", "lex", "-keyalg", "EC", "-groupname", "secp256r1", "-dname", "CN=Lex", "-startdate", "2001/01/01 00:00:00", "-validity", "1", "-storetype", "PKCS12", "-keystore", file.path, "-storepass", "password")
            .redirectErrorStream(true).start().apply { inputStream.readBytes(); check(waitFor() == 0) }
        file.inputStream().use { load(it, "password".toCharArray()) }
        file.parentFile.deleteRecursively()
    }
    private val public = store.getCertificate("lex").publicKey.encoded
    val fingerprint: String = Base64.getUrlEncoder().withoutPadding().encodeToString(MessageDigest.getInstance("SHA-256").digest(public))
    val trust: X509TrustManager = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).run {
        init(KeyStore.getInstance(KeyStore.getDefaultType()).apply { load(null); setCertificateEntry("lex", store.getCertificate("lex")) })
        trustManagers.first() as X509TrustManager
    }
    val tls: SSLContext = SSLContext.getInstance("TLS").apply {
        init(KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply { init(store, "password".toCharArray()) }.keyManagers, null, null)
    }

    fun proof(nonce: ByteArray, context: String = "lex server proof v1\n"): Proof {
        val signed = Signature.getInstance("SHA256withECDSA").run { initSign(store.getKey("lex", "password".toCharArray()) as PrivateKey); update(context.toByteArray() + nonce); sign() }
        return Proof(Base64.getEncoder().encodeToString(public), Base64.getEncoder().encodeToString(signed))
    }
}

/**
 * Something at an address that talks like Lex. With a [key] it speaks TLS and plain http on one port, as
 * Lex does, and without one only plain http. A [proxy] in front has a certificate of its own. With [relay] it passes on all it gets to that port instead.
 */
internal class FakeLex(private val key: TestKey? = null, private val relay: Int = 0, private val proxy: TestKey? = null, private val redirect: (path: String) -> String? = { null }, private val answer: (path: String) -> Pair<Int, String>? = { null }) : AutoCloseable {
    private val socket = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
    val port = socket.localPort
    /** The requests it could read: the first line, and the token. */
    val requests = CopyOnWriteArrayList<Pair<String, String?>>()
    /** Every byte that came in over the network, as it came. */
    val wire = ByteArrayOutputStream()
    private val open = ConcurrentHashMap.newKeySet<Socket>()

    init {
        thread(isDaemon = true) { while (!socket.isClosed) runCatching { socket.accept() }.onSuccess { open += it; thread(isDaemon = true) { runCatching { if (relay > 0) pass(it) else serve(it) }; runCatching { it.close() } } } }
    }

    val seen get() = synchronized(wire) { String(wire.toByteArray(), Charsets.ISO_8859_1) }

    private fun noted(from: InputStream) = object : InputStream() {
        override fun read() = from.read().also { if (it >= 0) synchronized(wire) { wire.write(it) } }
        override fun read(b: ByteArray, off: Int, len: Int) = from.read(b, off, len).also { if (it > 0) synchronized(wire) { wire.write(b, off, it) } }
    }

    private fun pass(from: Socket) {
        val to = Socket("127.0.0.1", relay).also { open += it }
        thread(isDaemon = true) { runCatching { to.getInputStream().copyTo(from.getOutputStream()) }; runCatching { from.close() } }
        noted(from.getInputStream()).copyTo(to.getOutputStream())
    }

    /** Android has no such method, but what runs these tests does. */
    private fun secure(raw: Socket, first: Int) = (SSLSocketFactory::class.java.getMethod("createSocket", Socket::class.java, InputStream::class.java, Boolean::class.javaPrimitiveType)
        .invoke((proxy ?: key)!!.tls.socketFactory, raw, byteArrayOf(first.toByte()).inputStream(), true) as SSLSocket).also { it.startHandshake() }

    private fun serve(raw: Socket) {
        val first = raw.getInputStream().read()
        if (first < 0) return
        synchronized(wire) { wire.write(first) }
        val plain = java.io.SequenceInputStream(byteArrayOf(first.toByte()).inputStream(), noted(raw.getInputStream()))
        val s: Socket = if (first == 0x16 && (proxy ?: key) != null) secure(raw, first) else raw
        val input = (if (s === raw) plain else s.inputStream).bufferedReader(Charsets.ISO_8859_1)
        while (true) {
            val line = input.readLine() ?: return
            val headers = generateSequence { input.readLine()?.ifEmpty { null } }.associate { it.substringBefore(":").lowercase() to it.substringAfter(": ") }
            repeat(headers["content-length"]?.toInt() ?: 0) { input.read() }
            requests += line to headers["authorization"]
            if (line.count { it == ' ' } != 2) { s.getOutputStream().write("HTTP/1.1 400 Bad Request\r\nConnection: close\r\nContent-Length: 0\r\n\r\n".toByteArray()); return }
            val path = line.split(' ')[1]
            redirect(path)?.let { to -> s.getOutputStream().write("HTTP/1.1 302 Found\r\nLocation: $to\r\nContent-Length: 0\r\n\r\n".toByteArray()) } ?: run {
            val (code, body) = answer(path) ?: when {
                path == "/api/public/info" -> 200 to """{"serverName":"Attic","version":"1","setupRequired":false}"""
                path.startsWith("/api/public/proof") && key != null -> 200 to lexJson.encodeToString(Proof.serializer(), key.proof(Base64.getUrlDecoder().decode(path.substringAfter("nonce="))))
                path.startsWith("/api/public/proof") -> 404 to "{}"
                else -> 200 to """{"from":$port}"""
            }
            s.getOutputStream().write("HTTP/1.1 $code X\r\nContent-Length: ${body.length}\r\n\r\n$body".toByteArray())
            }
        }
    }

    /** Nobody is there any more, as when a server is turned off. */
    override fun close() {
        socket.close()
        open.forEach { runCatching { it.close() } }
    }
}
