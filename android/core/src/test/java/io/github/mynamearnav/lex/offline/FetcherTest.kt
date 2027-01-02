package io.github.mynamearnav.lex.offline

import com.sun.net.httpserver.HttpServer
import io.github.mynamearnav.lex.data.Refusal
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.io.IOException
import java.net.InetSocketAddress
import java.util.concurrent.Executors

class FetcherTest {
    @get:Rule val folder = TemporaryFolder()
    private var film = ByteArray(300_000) { (it * 7).toByte() }
    private var etag = "\"one\""
    private var code = 200
    /** Hangs up after this many bytes of an answer, or waits there. */
    private var until = Int.MAX_VALUE
    private var stalls = false
    private var free = Long.MAX_VALUE
    /** Ends right after the version was noted. */
    private var dies = false
    /** What all of it may take, in place of [free]. */
    private var disk: Long? = null
    private val asked = mutableListOf<String?>()
    private val told = mutableListOf<Pair<Long, String>>()
    private lateinit var server: HttpServer
    private lateinit var to: File
    private val threads = Executors.newCachedThreadPool()

    /** As Go's ServeContent answers. */
    @Before fun start() {
        to = File(folder.root, "1.video")
        server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.executor = threads
        server.createContext("/") { x ->
            runCatching {
                val range = x.requestHeaders.getFirst("Range")
                asked += range
                if (code >= 400) {
                    val body = """{"error":"no such luck"}""".toByteArray()
                    x.sendResponseHeaders(code, body.size.toLong())
                    x.responseBody.write(body)
                } else {
                    val from = range?.takeIf { x.requestHeaders.getFirst("If-Range") == etag }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt() ?: 0
                    x.responseHeaders.add("ETag", etag)
                    if (from >= film.size) {
                        x.responseHeaders.add("Content-Range", "bytes */${film.size}")
                        x.sendResponseHeaders(416, -1)
                    } else {
                        if (from > 0) x.responseHeaders.add("Content-Range", "bytes $from-${film.size - 1}/${film.size}")
                        x.sendResponseHeaders(if (from > 0) 206 else 200, (film.size - from).toLong())
                        val end = minOf(film.size.toLong(), from + until.toLong()).toInt()
                        x.responseBody.write(film, from, end - from)
                        x.responseBody.flush()
                        if (stalls) Thread.sleep(20_000)
                    }
                }
            }
            x.close()
        }
        server.start()
    }

    @After fun end() { server.stop(0); threads.shutdownNow() }

    private suspend fun fetch(etag: String = told.lastOrNull()?.second.orEmpty()) =
        Fetcher({ OkHttpClient() }, { disk?.minus(to.length()) ?: free }).fetch("http://127.0.0.1:${server.address.port}/f".toHttpUrl(), to, etag, { size, e -> told += size to e; check(!dies) }, {})

    private fun whole() = assertArrayEquals(film, to.readBytes())

    @Test fun `gets a file`() = runBlocking {
        fetch()
        whole()
        assertEquals(listOf(300_000L to "\"one\""), told)
    }

    @Test fun `goes on where the connection broke`() = runBlocking {
        until = 100_000
        assertTrue(runCatching { fetch() }.exceptionOrNull() is IOException)
        val had = to.length()
        assertTrue("$had", had in 1..100_000)
        until = Int.MAX_VALUE
        fetch()
        whole()
        assertEquals(listOf(null, "bytes=$had-"), asked)
    }

    @Test fun `starts over when the server has another version`() = runBlocking {
        until = 100_000
        runCatching { fetch() }
        until = Int.MAX_VALUE
        film = ByteArray(50_000) { 3 }
        etag = "\"two\""
        fetch()
        whole()
        assertEquals("\"two\"", told.last().second)
    }

    /** The new version's name must never stand for bytes of the old one. */
    private fun half() = runBlocking {
        until = 100_000
        runCatching { fetch() }
        assertTrue(to.length() > 0)
        until = Int.MAX_VALUE
        film = ByteArray(250_000) { (it * 5).toByte() }
        etag = "\"two\""
    }

    @Test fun `replaced while the phone is full, and there is room again`() = runBlocking {
        half()
        free = 100
        assertTrue(runCatching { fetch() }.exceptionOrNull() is NoRoom)
        free = Long.MAX_VALUE
        fetch()
        whole()
    }

    @Test fun `replaced, and the app ends as the new version is noted`() = runBlocking {
        half()
        dies = true
        assertTrue(runCatching { fetch() }.exceptionOrNull() is IllegalStateException)
        assertEquals("\"two\"", told.last().second)
        dies = false
        fetch()
        whole()
    }

    @Test fun `the old version makes room for the new one`() = runBlocking {
        half()
        disk = to.length() + 200_000
        fetch()
        whole()
    }

    @Test fun `all of it was here already`() = runBlocking {
        fetch()
        fetch()
        whole()
    }

    /** Something of that length, but nobody noted what it is. */
    @Test fun `what it doesn't know it gets again`() = runBlocking {
        to.writeBytes(ByteArray(300_000))
        fetch("")
        whole()
    }

    @Test fun `says what the server says`() {
        code = 403
        val e = assertThrows(Refusal::class.java) { runBlocking { fetch() } }
        assertEquals(403, e.code)
        assertEquals("no such luck", e.message)
    }

    @Test fun `a full phone is known before it is full`() {
        free = 299_999
        assertThrows(NoRoom::class.java) { runBlocking { fetch() } }
        assertEquals(0, to.length())
        // What is here already needs no more room.
        free = Long.MAX_VALUE
        until = 100_000
        runBlocking { runCatching { fetch() } }
        until = Int.MAX_VALUE
        free = 300_000 - to.length()
        runBlocking { fetch() }
        whole()
    }

    @Test fun `leaving ends a call that waits`() = runBlocking {
        until = 1000
        stalls = true
        val job = launch(Dispatchers.Default) { fetch() }
        while (to.length() == 0L) delay(10)
        withTimeout(5000) { job.cancelAndJoin() }
    }
}
