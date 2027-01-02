package io.github.mynamearnav.lex.data

import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SigningTest {
    private var moved: String? = null
    private var refused = 0
    private val sent = mutableListOf<Request>()

    /** @param server where a request ends up after redirects, and what is answered there */
    private fun ask(url: String, base: String = "http://lex.example.com", server: (Request) -> Pair<String, Int>): Int {
        val account = Account(base, "secret", 1, "sam")
        val client = OkHttpClient.Builder().addInterceptor(Signing({ _ -> account }, { _, to -> moved = to }, { refused++ })).addInterceptor { chain ->
            sent += chain.request()
            val (end, code) = server(chain.request())
            Response.Builder().request(chain.request().newBuilder().url(end).build()).protocol(Protocol.HTTP_1_1).code(code).message("").body("".toResponseBody()).build()
        }.build()
        return client.newCall(Request.Builder().url(url).build()).execute().use { it.code }
    }

    @Test fun `only the server gets the token, and only its refusal counts`() {
        ask("http://lex.example.com/api/me") { it.url.toString() to 401 }
        assertEquals(1, refused)
        ask("http://elsewhere.com/a.jpg") { it.url.toString() to 401 }
        assertEquals(1, refused)
        assertEquals(listOf("Bearer secret", null), sent.map { it.header("Authorization") })
    }

    @Test fun `a redirect to another host changes nothing`() {
        assertEquals(401, ask("http://lex.example.com/api/me") { "https://login.example.com/" to 401 })
        assertEquals(1, sent.size)
        assertEquals(0, refused)
        assertNull(moved)
    }

    @Test fun `a move to https is followed with the token`() {
        val code = ask("http://lex.example.com/api/me?a=1") { r -> if (r.url.isHttps) r.url.toString() to 200 else "https://lex.example.com/api/me?a=1" to 401 }
        assertEquals(200, code)
        assertEquals("https://lex.example.com/api/me?a=1", sent.last().url.toString())
        assertEquals("Bearer secret", sent.last().header("Authorization"))
        assertEquals("https://lex.example.com", moved)
        assertEquals(0, refused)
    }

    @Test fun `nothing is followed from https back to http`() {
        ask("https://lex.example.com/api/me", "https://lex.example.com") { "http://lex.example.com/api/me" to 401 }
        assertEquals(1, sent.size)
        assertNull(moved)
        assertEquals(0, refused)
    }
}
