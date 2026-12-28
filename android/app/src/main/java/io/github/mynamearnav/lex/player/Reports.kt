package io.github.mynamearnav.lex.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import io.github.mynamearnav.lex.Graph
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Plans, progress and stops, one after the other: a late progress report would open a stopped
 * session again. Runs in the app's own scope, so that the last stop gets there after the player is gone.
 */
class Reports(private val graph: Graph) {
    private val queue = Channel<suspend () -> Unit>(Channel.UNLIMITED)
    private var beats = 0

    init { graph.scope.launch { for (job in queue) job() } }

    /** If the caller doesn't wait for the answer, its session is closed again. */
    suspend fun plan(request: PlanRequest): PlanAnswer {
        val answer = CompletableDeferred<PlanAnswer>()
        val gone = Job()
        queue.trySend {
            if (gone.isCompleted) return@trySend
            runCatching {
                coroutineScope {
                    // The answer names the session to close, so it is worth a moment, but the next title waits behind this.
                    val late = launch { gone.join(); delay(GRACE); this@coroutineScope.cancel() }
                    graph.api.plan(request).also { late.cancel() }
                }
            }.onSuccess(answer::complete).onFailure(answer::completeExceptionally)
        }
        try {
            return answer.await()
        } catch (e: CancellationException) {
            gone.complete()
            if (request.session.isEmpty()) graph.scope.launch { runCatching { answer.await() }.onSuccess { stop(it.plan.sessionId, 0.0) } }
            throw e
        }
    }

    fun progress(body: JsonElement, failed: (Throwable) -> Unit) {
        // While the server is away they would pile up. The next one says all that this one would.
        if (beats > 1) return
        beats++
        queue.trySend {
            runCatching { withTimeout(8000) { graph.api.progress(body) } }.onFailure(failed)
            beats--
        }
    }

    fun stop(session: String, position: Double, then: () -> Unit = {}) {
        // They may have signed out by the time it is sent.
        val by = graph.account.current.value ?: return
        queue.trySend {
            runCatching { withTimeout(8000) { if (graph.account.current.value?.signedInAt == by.signedInAt) graph.api.stop(session, position) else graph.plain.stop(by, session, position) } }
            then()
        }
    }

    /** Returns once everything so far has been sent. */
    suspend fun sent() {
        val done = Job()
        if (queue.trySend { done.complete() }.isSuccess) done.join()
    }

    /** Ends once everything has been sent. */
    fun close() { queue.close() }

    private companion object { const val GRACE = 2000L }
}

/** How far [n] is and how well it plays, for Lex and its dashboard. @param position in seconds */
@OptIn(UnstableApi::class)
fun ExoPlayer.progress(n: Now, position: Double, paused: Boolean) = buildJsonObject {
    val c = videoDecoderCounters
    put("sessionId", n.plan.sessionId); put("fileId", n.file.id); put("method", n.plan.method)
    put("position", position)
    put("paused", paused)
    put("stats", buildJsonObject {
        put("bufferAhead", totalBufferedDuration / 1000.0); put("buffering", playbackState == Player.STATE_BUFFERING)
        put("droppedFrames", c?.droppedBufferCount ?: 0); put("totalFrames", (c?.renderedOutputBufferCount ?: 0) + (c?.droppedBufferCount ?: 0))
        put("resolution", if (videoSize.width > 0) "${videoSize.width}x${videoSize.height}" else ""); put("rate", playbackParameters.speed); put("volume", 1)
    })
}

/** In milliseconds. The player's own runs past the end while a longer track finishes. */
val Player.shownPosition get() = if (duration == C.TIME_UNSET) currentPosition else minOf(currentPosition, duration)
