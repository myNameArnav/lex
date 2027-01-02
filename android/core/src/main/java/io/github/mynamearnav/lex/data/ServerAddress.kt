package io.github.mynamearnav.lex.data

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** What people type to say where their server is. */
object ServerAddress {
    const val PORT = 8420

    /**
     * What an address may stand for, best first. Empty when it can't be one. Without http or
     * https in front both are possible, and without a port Lex's own and the usual ones are.
     */
    fun guesses(typed: String): List<HttpUrl> {
        val text = typed.filterNot { it.isWhitespace() || it.category == CharCategory.FORMAT }
        val scheme = SCHEME.find(text)
        if (scheme == null && "://" in text) return emptyList()
        var place = text.removePrefix(scheme?.value.orEmpty()).takeWhile { it !in "/\\?#" }.substringAfterLast('@')
        if (place.count { it == ':' } > 1 && !place.startsWith("[")) place = "[$place]"
        place = place.removeSuffix(":")
        val hasPort = PORT_AT_END.containsMatchIn(place)
        if (place.isEmpty() || !place.all { it.isLetterOrDigit() || it in ".-_:[]%" }) return emptyList()

        fun at(scheme: String, port: Int? = null) = "$scheme://$place${if (port == null) "" else ":$port"}".toHttpUrlOrNull()
        return when (scheme?.groupValues?.get(1)?.lowercase()) {
            "https" -> listOf(at("https"))
            "http" -> if (hasPort) listOf(at("http")) else listOf(at("http"), at("http", PORT))
            else -> if (hasPort) listOf(at("https"), at("http")) else listOf(at("https"), at("http", PORT), at("http"))
        }.filterNotNull()
    }

    /** The one address someone most likely means, when nothing answers that could tell. */
    fun likely(typed: String): String? = guesses(typed).let { all ->
        all.firstOrNull { !it.isHttps && (it.port == PORT || all.size == 1) && (isLocal(it.host) || isTailnet(it.host)) } ?: all.firstOrNull()
    }?.toString()?.removeSuffix("/")

    /** Without what nobody needs to read: 192.168.1.10:8420, lex.example.com */
    fun short(url: String): String = url.toHttpUrlOrNull()?.let(::short) ?: url
    fun short(url: HttpUrl): String {
        val host = if (':' in url.host) "[${url.host}]" else url.host
        return if (url.port == HttpUrl.defaultPort(url.scheme)) host else "$host:${url.port}"
    }

    /** Whether a host is on the home network, as far as its name tells. */
    fun isLocal(host: String): Boolean {
        val v4 = V4.matchEntire(host)?.groupValues?.drop(1)?.map { it.toInt() }
        return when {
            v4 != null -> v4[0] == 10 || v4[0] == 127 || v4[0] == 192 && v4[1] == 168 || v4[0] == 172 && v4[1] in 16..31 || v4[0] == 169 && v4[1] == 254
            ':' in host -> host == "::1" || LOCAL_V6.containsMatchIn(host)
            else -> '.' !in host || LOCAL_NAMES.any { host.endsWith(it, true) }
        }
    }

    /** Tailscale encrypts what goes to these by itself. */
    fun isTailnet(host: String): Boolean {
        val v4 = V4.matchEntire(host)?.groupValues?.drop(1)?.map { it.toInt() }
        return if (v4 != null) v4[0] == 100 && v4[1] in 64..127 else host.endsWith(".ts.net", true) || host.startsWith("fd7a:115c:a1e0:", true)
    }

    private val SCHEME = Regex("^(https?)(?::/*|//+)(?!\\d+(?:/|$))", RegexOption.IGNORE_CASE)
    private val PORT_AT_END = Regex("(?:^[^:]+|]):\\d+$")
    private val V4 = Regex("(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})")
    private val LOCAL_V6 = Regex("^(fe[89ab]|f[cd])", RegexOption.IGNORE_CASE)
    private val LOCAL_NAMES = listOf(".local", ".lan", ".home", ".internal", ".home.arpa")
}
