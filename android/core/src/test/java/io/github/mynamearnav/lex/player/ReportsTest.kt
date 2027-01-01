package io.github.mynamearnav.lex.player

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Lex would open a stopped session again for whatever comes after its stop. */
class ReportsTest {
    private class Server : Reports.Wire {
        val heard = ArrayList<String>()
        /** Plans wait for it. */
        var gate = CompletableDeferred(Unit)
        private var sessions = 0

        override suspend fun plan(request: PlanRequest): PlanAnswer {
            heard += "plan"
            gate.await()
            return PlanAnswer(Plan(sessionId = "s${++sessions}"))
        }
        override suspend fun progress(body: JsonElement) { heard += "progress" }
        var who: String? = "me"
        override fun stopper(): (suspend (String, Double) -> Unit)? {
            val by = who ?: return null
            return { session, position -> heard += "stop $session at ${position.toInt()}" + if (by == "me") "" else " by $by" }
        }
    }

    private val request = PlanRequest(1, 1, 0.0, "", JsonObject(emptyMap()))
    private val server = Server()

    private fun test(what: suspend CoroutineScope.(Reports, CoroutineScope) -> Unit) = runBlocking {
        withTimeout(5000) {
            val scope = CoroutineScope(coroutineContext + Job())
            what(Reports(scope, server), scope)
            scope.cancel()
        }
    }

    @Test fun `everything arrives in the order it was said`() = test { reports, _ ->
        reports.progress(JsonPrimitive(1)) {}
        reports.stop("a", 12.0)
        reports.plan(request)
        reports.sent()
        assertEquals(listOf("progress", "stop a at 12", "plan"), server.heard)
    }

    @Test fun `a plan nobody waits for any more is closed again`() = test { reports, _ ->
        server.gate = CompletableDeferred()
        val asking = launch { reports.plan(request) }
        while (server.heard.isEmpty()) yield()
        asking.cancel()
        server.gate.complete(Unit)
        while (server.heard.size < 2) yield()
        assertEquals(listOf("plan", "stop s1 at 0"), server.heard)
    }

    @Test fun `signing out while Lex works on a plan still closes its session, and waits for that`() = test { reports, _ ->
        server.gate = CompletableDeferred()
        val asking = launch { reports.plan(request) }
        while (server.heard.isEmpty()) yield()
        asking.cancel()
        val leaving = launch {
            reports.sent()
            server.heard += "signed out"
        }
        yield()
        server.who = null
        server.gate.complete(Unit)
        leaving.join()
        assertEquals(listOf("plan", "stop s1 at 0", "signed out"), server.heard)
    }

    @Test fun `one given up before its turn is never asked, and nothing waits for it`() = test { reports, scope ->
        server.gate = CompletableDeferred()
        val first = launch { reports.plan(request) }
        while (server.heard.isEmpty()) yield()
        val second = launch { reports.plan(request) }
        yield()
        second.cancelAndJoin()
        server.gate.complete(Unit)
        first.join()
        reports.close()
        // All that is left would be a coroutine that waits for ever.
        scope.coroutineContext.job.children.forEach { it.join() }
        assertEquals(listOf("plan"), server.heard)
    }

    @Test fun `asking once the player is gone fails at once`() = test { reports, _ ->
        reports.close()
        assertTrue(runCatching { coroutineScope { reports.plan(request) } }.isFailure)
    }
}
