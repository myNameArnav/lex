package io.github.mynamearnav.lex.data

import kotlinx.serialization.SerializationException
import java.io.IOException

/** Why something failed, for people. */
fun Throwable.plainly(): String = when (this) {
    is Refusal -> message.orEmpty().replaceFirstChar { it.uppercase() }
    is Stranger -> "Lex can’t verify your server, so it sent nothing. If the server went back to an older Lex, update it. If you set it up again, sign out and sign in."
    is SerializationException -> "The app couldn’t read the server’s answer. The app or the server may need an update."
    is IOException -> "Can’t reach your Lex server."
    else -> "Something went wrong."
}

fun Throwable.whyNoSignIn(): String = when ((this as? Refusal)?.code) {
    401 -> "That name and password don’t match."
    429 -> "Too many tries. Wait a few minutes, then try again."
    else -> plainly()
}

/** Why there is no Lex at the address someone [typed]. @param device what they hold or look at: phone or TV */
fun Miss.words(typed: String, device: String): String {
    val url = ServerAddress.guesses(typed).firstOrNull() ?: return if (typed.isBlank()) "Type the address of your server." else "That doesn’t look like an address."
    val host = url.host
    return when (this) {
        Miss.NoSuchAddress -> "That doesn’t look like an address."
        Miss.Offline -> "This $device is offline."
        Miss.UnknownName -> if (ServerAddress.isTailnet(host)) "Can’t find $host. Is Tailscale on?" else "Can’t find $host. Check the spelling."
        Miss.Refused -> "Nothing is answering at $host. Is Lex running there?"
        Miss.Silent -> if (ServerAddress.isTailnet(host)) "$host doesn’t answer. Is Tailscale on?" else if (ServerAddress.isLocal(host)) "$host doesn’t answer. Is this $device on the same network?" else "$host doesn’t answer."
        Miss.NotLex -> "Something is answering at $host, but it isn’t Lex. Check the address and its port."
        Miss.Certificate -> "This $device doesn’t trust the certificate of $host. It may have expired or be for another address."
    }
}
