package io.github.mynamearnav.lex.player

import android.content.Context
import android.util.Log
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Stream
import kotlinx.coroutines.delay

/**
 * Agrees with Lex on how a file is sent.
 * @param onWait is told how many films Lex converts at once when it is busy with others, and null when it is this one's turn
 */
class Planner(context: Context, private val graph: Graph, private val reports: Reports, private val onWait: (Int?) -> Unit) {
    private val caps = DeviceCaps(context)
    /** Which way of sending is tried: see [WAYS]. */
    private var way = 0
    private val converts get() = graph.preferences.caps.value.transcode

    fun startOver() { way = 0 }

    fun hears(s: Stream) = s.codec in caps.audio()

    /**
     * Lex can repackage what the phone can't play, or else convert it. Each way gets one try.
     * @return whether there is one left
     */
    fun another(failed: Plan): Boolean {
        val after = if (!failed.hls || way > 0) 0 else if (failed.method == "remux") 2 else 3
        way = maxOf(way + 1, after)
        if (way > WAYS.lastIndex || way > 1 && !converts) return false
        Log.i(Playback.TAG, "trying ${WAYS[way]}")
        return true
    }

    /**
     * Asks how the file will be sent. The player can choose among the tracks of an original, so [sound]
     * only matters to Lex when it has to repackage the film, or when this phone can't decode it.
     * @param quality kbit/s, or 0 for the original
     */
    suspend fun plan(n: Now, start: Double, sound: Stream?, quality: Int, burn: Int = -1): Plan {
        val plan = ask(n, start, -1, burn, quality)
        val wrong = sound != null && if (plan.hls) plan.audio != sound.index else !hears(sound)
        if (!wrong) return plan
        n.plan = plan
        // The first answer still plays when this doesn't work out.
        return try { ask(n, start, sound!!.index, burn, quality) } catch (_: Refusal) { plan }
    }

    private suspend fun ask(n: Now, start: Double, audio: Int, burn: Int, quality: Int): Plan {
        val f = n.file
        var request = PlanRequest(n.item.id, f.id, start, n.plan.sessionId, caps.forLex(f.width, f.height), audio, burn, WAYS[way], way == WAYS.lastIndex, if (converts) quality else 0)
        while (true) {
            val answer = try { patiently { reports.plan(request) } } catch (e: Refusal) {
                // Better a picture that may stutter than none: Lex can't convert, so the size no longer counts.
                val lenient = caps.forLex()
                if (e.code != 422 || request.caps == lenient) throw e
                request = request.copy(caps = lenient)
                continue
            }
            if (answer.wait == null) return answer.plan.also { Log.i(Playback.TAG, "item ${n.item.id}: ${it.method}, hls ${it.hls}, audio ${it.audio}, ${it.reasons}") }
            request = request.copy(session = answer.plan.sessionId)
            onWait(answer.wait.limit)
            do delay(5000) while (!graph.api.slots(request.session).free)
            onWait(null)
        }
    }

    private companion object {
        /** What Lex is asked for, in turn, when the one before didn't play. The last also changes its encoder. */
        val WAYS = listOf("auto", "remux", "transcode", "transcode")
    }
}
