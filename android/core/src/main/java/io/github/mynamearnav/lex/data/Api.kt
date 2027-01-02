package io.github.mynamearnav.lex.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** The server answered, and said no. [message] is fit to show. */
class Refusal(val code: Int, message: String) : IOException(message)

val lexJson = Json { ignoreUnknownKeys = true; coerceInputValues = true; explicitNulls = false; encodeDefaults = true }

/** Every call to the server. The address and sign-in come from [account]; all of it may be called from the main thread. */
class LexApi(private val client: Call.Factory, private val account: AccountStore, private val reach: Reach) {
    val base: HttpUrl get() = account.current.value?.url?.toHttpUrlOrNull() ?: throw IOException("Not signed in")

    /** A full address for a path that may have a query of its own, such as a plan's. */
    fun url(path: String): HttpUrl = base.resolve(path) ?: throw IOException("Bad path $path")

    fun url(path: String, vararg query: Pair<String, Any?>): HttpUrl =
        url(path).newBuilder().apply { for ((k, v) in query) if (v != null) addQueryParameter(k, v.toString()) }.build()

    suspend inline fun <reified T> get(path: String, vararg query: Pair<String, Any?>): T = decode(text("GET", url(path, *query)))

    suspend inline fun <reified T> send(method: String, path: String, body: JsonElement? = null): T = decode(text(method, url(path), body))

    /** A big library's answers take long enough to read to drop frames. */
    suspend inline fun <reified T> decode(text: String): T = withContext(Dispatchers.Default) { lexJson.decodeFromString(text) }

    suspend fun text(method: String, url: HttpUrl, body: JsonElement? = null): String {
        val content = body?.toString()?.toRequestBody(JSON) ?: if (method == "GET" || method == "DELETE") null else "{}".toRequestBody(JSON)
        val request = Request.Builder().url(url).method(method, content).build()
        reach.settled()
        val call = client.newCall(request)
        try {
            return call.read()
        } catch (e: Refusal) {
            throw e
        } catch (e: IOException) {
            val errand = call.request().tag(Errand::class.java) ?: throw e
            val elsewhere = reach.lost(errand.by)
            if (account.current.value?.let(reach::isStranger) == true) throw Stranger()
            // What changes something may have arrived, even though its answer didn't.
            if (!elsewhere || errand.left && method != "GET") throw e
            return client.newCall(request).read()
        }
    }

    /** The server takes too long to answer, which it may not do at another address. */
    fun doubt() { account.current.value?.let(reach::failed) }

    // Reading

    suspend fun me(): Me = get("/api/me")
    suspend fun home(): String = text("GET", url("/api/home"))
    suspend fun items(library: Long? = null, sort: String = "title", descending: Boolean = false, genre: String? = null, filter: String? = null, offset: Int = 0, limit: Int = 60, seed: Int? = null): ItemList =
        get("/api/items", "library" to library, "sort" to sort, "desc" to if (descending) 1 else null, "genre" to genre, "filter" to filter, "offset" to offset, "limit" to limit, "seed" to seed)
    suspend fun libraries(): List<Library> = get("/api/libraries")
    /** How many titles start with each letter: #, a to z, and ~ for other scripts. */
    suspend fun letters(library: Long? = null, genre: String? = null, filter: String? = null): Map<String, Int> = get("/api/letters", "library" to library, "genre" to genre, "filter" to filter)
    suspend fun genres(library: Long? = null): List<String> = get("/api/genres", "library" to library)
    suspend fun detail(id: Long): Detail = get("/api/items/$id")
    /** How far someone got in a download. @param ago how long it is since, in seconds */
    suspend fun offlineProgress(id: Long, file: Long, position: Double, watched: Double, ago: Double) {
        text("POST", url("/api/items/$id/offline"), buildJsonObject { put("fileId", file); put("position", position); put("watched", watched); put("ago", ago) })
    }
    suspend fun collection(id: Long): CollectionItems = get("/api/collections/$id")
    suspend fun watchlist(): ItemList = get("/api/watchlist")
    suspend fun favorites(): ItemList = get("/api/favorites")
    suspend fun search(q: String): SearchResult = get("/api/search", "q" to q)
    suspend fun person(name: String): PersonTitles = get("/api/person", "name" to name)
    suspend fun devices(): List<Device> = get("/api/me/devices")

    // Changing. For titles, go through LexRepository, which shows the change everywhere at once.

    /** @param position seconds, to bring back where someone was in a title that isn't watched after all */
    suspend fun setPlayed(id: Long, on: Boolean, position: Double = 0.0) = act("POST", "/api/items/$id/played", buildJsonObject { put("played", on); if (position > 0) put("position", position) })
    suspend fun setWatchlist(id: Long, on: Boolean) = act("POST", "/api/items/$id/watchlist", buildJsonObject { put("watchlist", on) })
    suspend fun setFavorite(id: Long, on: Boolean) = act("POST", "/api/items/$id/favorite", buildJsonObject { put("favorite", on) })
    suspend fun forgetProgress(id: Long) = act("DELETE", "/api/items/$id/progress")
    suspend fun signOutDevice(prefix: String) = act("DELETE", "/api/me/devices/$prefix")
    suspend fun setPreference(user: Long, key: String, value: JsonPrimitive?) = act("PATCH", "/api/me/prefs", buildJsonObject {
        put("userId", user)
        put("changes", buildJsonObject { put(key, value ?: JsonNull) })
    })

    private suspend fun act(method: String, path: String, body: JsonObject? = null) { text(method, url(path), body) }

    companion object { private val JSON = "application/json".toMediaType() }
}

/** Runs a call. Cancelling the coroutine cancels the call. */
suspend fun Call.await(): Response = suspendCancellableCoroutine { waiting ->
    waiting.invokeOnCancellation { cancel() }
    enqueue(object : Callback {
        override fun onFailure(call: Call, e: IOException) { if (waiting.isActive) waiting.resumeWithException(e) }
        override fun onResponse(call: Call, response: Response) { if (waiting.isActive) waiting.resume(response) else response.close() }
    })
}

/** Runs a call and gives back its text. */
suspend fun Call.read(): String {
    val response = await()
    return withContext(Dispatchers.IO) {
        response.use {
            val text = it.body.string()
            if (!it.isSuccessful) throw Refusal(it.code, errorIn(text) ?: "The server answered with error ${it.code}.")
            text
        }
    }
}

internal fun errorIn(text: String) = runCatching { lexJson.parseToJsonElement(text).jsonObject["error"]?.jsonPrimitive?.contentOrNull }.getOrNull()
