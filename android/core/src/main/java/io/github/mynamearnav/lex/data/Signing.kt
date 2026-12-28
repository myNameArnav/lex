package io.github.mynamearnav.lex.data

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.Response

/**
 * Signs requests, but only those that go to the server itself.
 *
 * OkHttp follows redirects and leaves the token out when they lead elsewhere, as it should. A server
 * that has moved from http to https on the same host is still the same one though, so the request is
 * made again there, signed.
 * @param moved is told the new address once it works
 * @param refused is told that the server no longer knows the sign-in. Only the server itself can say so
 */
class Signing(private val account: () -> Account?, private val moved: (Account, String) -> Unit, private val refused: (Account) -> Unit) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val here = account() ?: return chain.proceed(request)
        val base = here.url.toHttpUrlOrNull()
        if (base == null || !base.sameServer(request.url)) return chain.proceed(request)
        fun Request.signed() = newBuilder().header("Authorization", "Bearer ${here.token}").build()

        val answer = chain.proceed(request.signed())
        val from = answer.request.url
        if (base.sameServer(from)) {
            if (answer.code == 401) refused(here)
            return answer
        }
        if (base.isHttps || !from.isHttps || from.host != base.host) return answer
        answer.close()
        val there = request.url.newBuilder().scheme("https").port(from.port).build()
        return chain.proceed(request.newBuilder().url(there).build().signed()).also {
            if (it.isSuccessful && there.sameServer(it.request.url)) moved(here, there.resolve("/").toString().removeSuffix("/"))
        }
    }

    private fun HttpUrl.sameServer(other: HttpUrl) = host == other.host && port == other.port && scheme == other.scheme
}
