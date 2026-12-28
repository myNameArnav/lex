package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.LexApi
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonElement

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
