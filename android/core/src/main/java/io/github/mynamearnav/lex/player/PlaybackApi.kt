package io.github.mynamearnav.lex.player

import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Extra
import io.github.mynamearnav.lex.data.LexApi
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.ServerCalls
import io.github.mynamearnav.lex.data.Stranger
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.read
import io.github.mynamearnav.lex.player.text.fetchable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.Call
import okhttp3.HttpUrl
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException

/** How Lex sends a file: as it is, repackaged, or converted. */
@Serializable
data class Plan(
    val sessionId: String = "",
    /** direct, remux or transcode */
    val method: String = "",
    val url: String = "",
    val hls: Boolean = false,
    val reasons: List<String> = emptyList(),
    val videoCopy: Boolean = false, val audioCopy: Boolean = false,
    val videoOut: String = "", val audioOut: String = "",
    val width: Int = 0, val height: Int = 0,
    /** kbit/s */
    val bitrate: Int = 0, val limitKbps: Int = 0,
    /** The stream that is heard, or -1. */
    val audio: Int = -1,
    val burnSubs: Boolean = false,
    val remote: Boolean = false,
    /** It is a file on this phone, and no session at Lex. */
    val local: Boolean = false,
) {
    /** Whether [s] can be seen when the film is sent like this. The player draws all that is in an original itself. */
    fun shows(s: Stream) = s.fetchable || burnSubs || !hls && !s.external
}

@Serializable data class Slots(val free: Boolean = false, val used: Int = 0, val limit: Int = 0)

/** With [wait], every converter is busy and nothing was started. */
@Serializable data class PlanAnswer(val plan: Plan = Plan(), val wait: Slots? = null)

data class PlanRequest(
    val item: Long, val file: Long, val start: Double, val session: String, val caps: JsonObject,
    val audio: Int = -1, val burn: Int = -1, val mode: String = "auto", val software: Boolean = false, val maxBitrate: Int = 0,
)

suspend fun LexApi.plan(r: PlanRequest): PlanAnswer = send("POST", "/api/playback/plan", buildJsonObject {
    put("itemId", r.item); put("fileId", r.file); put("start", r.start); put("sessionId", r.session)
    put("audio", r.audio); put("audioLang", ""); put("subtitle", r.burn)
    put("mode", r.mode); put("swEncode", r.software); put("maxBitrate", r.maxBitrate); put("caps", r.caps)
})

suspend fun LexApi.progress(body: JsonElement) { text("POST", url("/api/playback/progress"), body) }

/** @param position in seconds. 0 says nothing, and saves nothing. */
suspend fun LexApi.stop(session: String, position: Double) { text("POST", url("/api/playback/stop"), stopped(session, position)) }

/** For someone who has just signed out. */
suspend fun ServerCalls.stop(by: Account, session: String, position: Double) {
    newCall(Request.Builder().url("${by.url}/api/playback/stop").post(stopped(session, position).toString().toRequestBody()).build(), by).read()
}

private fun stopped(session: String, position: Double) = buildJsonObject { put("sessionId", session); put("position", position) }

suspend fun LexApi.slots(session: String): Slots = get("/api/playback/slots", "session" to session)

/** @param extra a trailer or the like, which has a page of its own */
suspend fun LexApi.playable(id: Long, extra: Long): Detail = patiently { get("/api/items/$id", "extra" to extra.takeIf { it > 0 }) }

suspend fun LexApi.trickplay(file: Long): TrickplayInfo = get("/api/files/$file/trickplay")

suspend fun LexApi.fonts(file: Long): List<String> = get("/api/files/$file/fonts")

/** A proxy in front of Lex answers 502 to 504 while Lex restarts. */
suspend fun <T> patiently(ask: suspend () -> T): T {
    for (seconds in listOf(1, 2, 4, 8)) {
        try { return ask() } catch (e: Refusal) { if (e.code !in 502..504) throw e }
        delay(seconds * 1000L)
    }
    return ask()
}

/** Whether Lex is there at all. Throws [Stranger] when something else is in its place. */
suspend fun LexApi.answers(): Boolean = withTimeoutOrNull(4000) {
    try { text("GET", url("/api/public/info")); true } catch (e: Stranger) { throw e } catch (e: IOException) { false }
} ?: false.also { doubt() }

/** Returns once Lex answers again. Throws [Stranger], as waiting wouldn't help then. */
suspend fun LexApi.awaitServer(failed: () -> Unit) {
    var wait = 500L
    while (true) {
        delay(wait)
        if (answers()) return
        failed()
        wait = minOf(wait * 2, 4000)
    }
}

suspend fun Call.Factory.bytes(url: HttpUrl): ByteArray = withContext(Dispatchers.IO) {
    newCall(Request.Builder().url(url).build()).execute().use {
        if (!it.isSuccessful) throw Refusal(it.code, "The server answered with error ${it.code}.")
        it.body.bytes()
    }
}

/** Two versions of a film are alternatives. Parts follow each other. */
fun Detail.isInParts() = files.size > 1 && files.all { it.part > 0 }

/** @param id 0 for the best one */
fun Detail.pick(id: Long): MediaFile? = files.firstOrNull { it.id == id }
    ?: files.filter { !it.unreadable }.let { all -> if (isInParts()) all.minByOrNull { it.part } else all.firstOrNull() }

fun Detail.partAfter(file: MediaFile): MediaFile? = if (isInParts()) files.sortedBy { it.part }.firstOrNull { it.part > file.part } else null

fun Extra.shownTitle() = title.ifEmpty { type.replaceFirstChar { it.uppercase() } }
