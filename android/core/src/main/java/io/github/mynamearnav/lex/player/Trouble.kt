package io.github.mynamearnav.lex.player

import androidx.annotation.OptIn
import androidx.media3.common.PlaybackException
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.upstream.Loader
import java.io.EOFException

/** What helps when a film breaks off. */
enum class Trouble {
    /** An admin stopped it. */ Stopped,
    /** Every converter is busy. */ Busy,
    /** These three mean that its key ended with the session, as after Lex restarted or a long pause, unless a new one doesn't help. */
    Expired, Forbidden, Missing,
    /** Lex is gone, or the network is. */ Away,
    /** The file, or how it was sent. Another way may work. */ Unplayable;

    companion object {
        fun of(error: PlaybackException): Trouble {
            val causes = generateSequence<Throwable>(error) { it.cause }.toList()
            return of(causes.filterIsInstance<HttpDataSource.InvalidResponseCodeException>().firstOrNull()?.responseCode ?: 0, error.errorCode, damaged(causes))
        }

        /** @param http 0 without an answer. @param code of a [PlaybackException] */
        fun of(http: Int, code: Int, damaged: Boolean): Trouble = when {
            http == 410 -> Stopped
            http == 503 -> Busy
            http == 401 -> Expired
            http == 403 -> Forbidden
            http == 404 -> Missing
            // From a proxy in front of Lex.
            http == 502 || http == 504 -> Away
            http == 0 && !damaged && code in 2000..2999 && code != PlaybackException.ERROR_CODE_IO_CLEARTEXT_NOT_PERMITTED -> Away
            else -> Unplayable
        }

        /** The player reports a file that ends too early, or that trips its reader, like a lost connection. Those come through the network's own exception. */
        @OptIn(UnstableApi::class)
        fun damaged(causes: List<Throwable>) = causes.none { it is HttpDataSource.HttpDataSourceException } && causes.any { it is EOFException || it is Loader.UnexpectedLoaderException }
    }
}

/** Where a seek may go. Just before the end, the film still has a picture and ends by itself. @param duration 0 when unknown */
fun within(seconds: Double, duration: Double): Double = seconds.coerceIn(0.0, if (duration > 0) maxOf(0.0, duration - .5) else Double.MAX_VALUE)

/**
 * The furthest Lex may hear of in a part that others follow: it takes the end of a part for the end
 * of the film, and marks it watched. Mirrors nearEnd in Lex's sessions.go.
 */
fun lastSafe(duration: Double, credits: Double?): Double {
    if (duration <= 0) return Double.MAX_VALUE
    if (credits != null && credits >= duration / 2 && credits < duration) return credits - 3
    val left = minOf(duration * .08, 300.0)
    return maxOf(0.0, duration - (if (duration > 1200) maxOf(left, 120.0) else left) - 1)
}
