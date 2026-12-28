package io.github.mynamearnav.lex.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import io.github.mynamearnav.lex.data.LexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Plans, progress and stops, one after the other: a late progress report would open a stopped
 * session again. Runs in the app's own scope, so that the last stop gets there after the player is gone.
 */
class Reports(scope: CoroutineScope, private val api: LexApi) {
    private val queue = Channel<suspend () -> Unit>(Channel.UNLIMITED)
    private var beats = 0

    init { scope.launch { for (job in queue) job() } }

    /** If the caller doesn't wait for the answer, its session is closed again. */
    suspend fun plan(request: PlanRequest): PlanAnswer {
        val answer = CompletableDeferred<PlanAnswer>()
        var gone = false
        queue.trySend {
            runCatching { api.plan(request) }.onSuccess {
                if (gone && request.session.isEmpty()) runCatching { api.stop(it.plan.sessionId, 0.0) } else answer.complete(it)
            }.onFailure(answer::completeExceptionally)
        }
        try {
            return answer.await()
        } catch (e: CancellationException) {
            gone = true
            throw e
        }
    }

    fun progress(body: JsonElement, failed: (Throwable) -> Unit) {
        // While the server is away they would pile up. The next one says all that this one would.
        if (beats > 1) return
        beats++
        queue.trySend {
            runCatching { withTimeout(8000) { api.progress(body) } }.onFailure(failed)
            beats--
        }
    }

    fun stop(session: String, position: Double, then: () -> Unit) {
        queue.trySend {
            runCatching { withTimeout(8000) { api.stop(session, position) } }
            then()
        }
    }

    /** Ends once everything has been sent. */
    fun close() { queue.close() }
}

/** How far [n] is and how well it plays, for Lex and its dashboard. */
@OptIn(UnstableApi::class)
fun ExoPlayer.progress(n: Now, paused: Boolean) = buildJsonObject {
    val c = videoDecoderCounters
    put("sessionId", n.plan.sessionId); put("fileId", n.file.id); put("method", n.plan.method)
    put("position", shownPosition / 1000.0)
    put("paused", paused)
    put("stats", buildJsonObject {
        put("bufferAhead", totalBufferedDuration / 1000.0); put("buffering", playbackState == Player.STATE_BUFFERING)
        put("droppedFrames", c?.droppedBufferCount ?: 0); put("totalFrames", (c?.renderedOutputBufferCount ?: 0) + (c?.droppedBufferCount ?: 0))
        put("resolution", if (videoSize.width > 0) "${videoSize.width}x${videoSize.height}" else ""); put("rate", playbackParameters.speed); put("volume", 1)
    })
}

/** In milliseconds. The player's own runs past the end while a longer track finishes. */
val Player.shownPosition get() = if (duration == C.TIME_UNSET) currentPosition else minOf(currentPosition, duration)
