package io.github.mynamearnav.lex.offline

import android.content.Context
import androidx.core.content.edit
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Account
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.LexImage
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.DeviceCaps
import io.github.mynamearnav.lex.player.TrackChoice
import io.github.mynamearnav.lex.player.TrackMemory
import io.github.mynamearnav.lex.player.bytes
import io.github.mynamearnav.lex.player.fonts
import io.github.mynamearnav.lex.player.text.fetchable
import io.github.mynamearnav.lex.player.text.fetchSubtitle
import io.github.mynamearnav.lex.player.text.fileKind
import io.github.mynamearnav.lex.player.text.styled
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.supervisorScope
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.io.File
import java.io.IOException

/**
 * Movies and episodes that are kept on this phone for one person on one server, whatever address that has.
 * [run] does the work, and whoever keeps the app alive meanwhile calls it.
 */
class Downloads(context: Context, private val graph: Graph) {
    private val root = File(context.filesDir, "offline")
    private val fetcher = Fetcher({ graph.http }) { (it.parentFile ?: root).usableSpace - SPARE }
    private val _all = MutableStateFlow<List<Download>?>(null)
    /** The oldest first. Null until they are known, and while nobody is signed in. */
    val all: StateFlow<List<Download>?> = _all
    private val _moving = MutableStateFlow<Moving?>(null)
    /** What is being downloaded now. */
    val moving: StateFlow<Moving?> = _moving
    private val _reached = MutableStateFlow(emptyMap<Long, Moving>())
    /** How far those are that were begun, also while they wait. */
    val reached: StateFlow<Map<Long, Moving>> = _reached
    private val _copies = MutableStateFlow(emptyMap<Long, CopyStatus>())
    /** Those that wait for the server to make a copy, and how far it is. */
    val copies: StateFlow<Map<Long, CopyStatus>> = _copies
    private val device = DeviceCaps(context)
    private val memory = TrackMemory(context, graph.account) { graph.preferences.current.value }
    private val _wifiOnly = MutableStateFlow(graph.settings.saved.getBoolean(WIFI, true))
    val wifiOnly: StateFlow<Boolean> = _wifiOnly
    /** Set by the app: has [run] called, now if that is possible, and later if not. */
    var wake: () -> Unit = {}
    /** Set by the app: has [send] called once there is a network. */
    var sendLater: () -> Unit = {}

    @Volatile private var shelf: Shelf? = null
    /** Changes of the list and its files, one after the other. */
    private val turn = Mutex()
    private val running = Mutex()
    private val sending = Mutex()
    private var refreshed = 0L
    /** [run] is at work. */
    val busy get() = running.isLocked
    @Volatile private var current: Pair<Long, Job>? = null

    init {
        graph.scope.launch { graph.account.current.map { it?.shelf() }.distinctUntilChanged().collect(::open) }
    }

    /** Null before the server has said who it is, which older ones don't. */
    private fun Account.shelf() = if (serverId.isEmpty() || userId == 0L) null else "$serverId-$userId"

    private suspend fun open(name: String?) = turn.withLock {
        stop()
        _all.value = null
        refreshed = 0
        _reached.value = emptyMap()
        _copies.value = emptyMap()
        shelf = name?.let { Shelf(File(root, it)) }
        val here = shelf ?: return@withLock
        _all.value = withContext(Dispatchers.IO) {
            // Someone else is signed in now. Theirs stayed while they might have come back.
            root.listFiles()?.filter { it.name != name }?.forEach { it.deleteRecursively() }
            here.folder.mkdirs()
            here.read().also { all -> _reached.value = all.filter { !it.ready }.associate { it.id to Moving(it.id, here.bytes(it), it.size) }.filterValues { it.bytes > 0 } }
        }
    }

    private suspend fun stop(id: Long? = null) {
        val (at, job) = current ?: return
        if (id != null && id != at) return
        job.cancel()
        job.join()
    }

    private suspend fun change(id: Long, to: (Download) -> Download) = turn.withLock {
        val here = shelf ?: return@withLock
        val now = _all.value?.firstOrNull { it.id == id }?.let(to) ?: return@withLock
        withContext(Dispatchers.IO) { here.write(now) }
        _all.update { all -> all?.map { if (it.id == id) now else it } }
    }

    /** What all of it takes, and what is free, in bytes. */
    suspend fun space(): Pair<Long, Long> = withContext(Dispatchers.IO) { root.walkBottomUp().filter { it.isFile }.sumOf { it.length() } to (root.takeIf { it.exists() } ?: root.parentFile!!).usableSpace }

    /** A picture that also shows without the server. */
    fun poster(d: Download) = LexImage(Images.poster(d.item).path, shelf?.poster(d.id))
    fun wide(d: Download) = LexImage(Images.wide(d.item).path, shelf?.wide(d.id))

    // Watching them

    /** A title that plays without the server, or null. */
    fun ready(id: Long) = _all.value?.firstOrNull { it.id == id && it.ready }
    /** The same, also when the app has only just started. */
    suspend fun find(id: Long): Download? {
        if (root.exists()) withTimeoutOrNull(1000) { _all.first { it != null } }
        return ready(id)
    }
    fun video(id: Long, file: Long): File? = shelf?.video(id, file)?.takeIf { it.exists() }

    /** A saved subtitle with its fonts, if the file is one of those here. */
    fun subtitle(file: Long, track: Stream): Pair<File, List<File>>? {
        val here = shelf ?: return null
        val d = _all.value?.firstOrNull { d -> d.ready && d.pieces.any { it.file == file } } ?: return null
        val saved = here.subtitle(d.id, file, track.index, track.fileKind).takeIf { it.exists() } ?: return null
        return saved to here.fonts(d.id, file).listFiles().orEmpty().sortedBy { it.name }
    }

    /**
     * What to play [d] with. The server knows best how far someone is and what comes next, but nobody waits long for it.
     * @return also whether it answered
     */
    suspend fun detail(d: Download): Pair<Detail, Boolean> {
        val now = withTimeoutOrNull(ASK) { try { graph.api.detail(d.id) } catch (_: IOException) { null } }
        if (now != null) change(d.id) { it.seen(now, waits(d.id)) }
        val known = ready(d.id)?.detail ?: d.detail
        return (if (now != null) known else known.copy(next = known.next?.takeIf { ready(it.id) != null })) to (now != null)
    }

    private fun waits(id: Long) = shelf?.unsent?.get(id) != null

    /**
     * Someone is at [position] of a download, in seconds.
     * @param watched for how long it played since it was opened
     * @param finished as far as this phone can tell
     */
    suspend fun watched(id: Long, file: Long, position: Double, watched: Double, finished: Boolean) {
        val at = System.currentTimeMillis()
        turn.withLock { shelf?.let { here -> withContext(Dispatchers.IO) { here.unsent.add(Progress(id, file, position, watched, at)) } } }
        change(id) { it.at(if (finished) 0.0 else position, finished, at / 1000) }
    }

    /**
     * Tells the server how far someone got while it couldn't be reached. It keeps what it has if that is newer.
     * @return whether something is left to send
     */
    suspend fun send(): Boolean = sending.withLock {
        for (i in 1..50) if (_all.value == null && graph.account.current.value != null) delay(100)
        val here = shelf ?: return@withLock false
        var told = false
        try {
            for (p in turn.withLock { withContext(Dispatchers.IO) { here.unsent.all.toList() } }) {
                // Someone else may have signed in.
                if (shelf !== here) return@withLock false
                try {
                    graph.api.offlineProgress(p.item, p.file, p.position, p.watched, p.ago(System.currentTimeMillis()))
                } catch (e: Refusal) {
                    if (e.code == 401) return@withLock false
                    if (e.code == 408 || e.code == 429 || e.code >= 500) return@withLock true
                    // The title is gone, or not for this account any more.
                }
                turn.withLock { if (shelf === here) withContext(Dispatchers.IO) { here.unsent.sent(p) } }
                told = true
            }
        } catch (_: IOException) {
            return@withLock true
        } finally {
            if (told) graph.repository.changed()
        }
        false
    }

    /** Sends what waits, then asks how far someone got elsewhere and what the server still has. */
    suspend fun refresh() {
        if (send()) return sendLater()
        val clock = System.nanoTime()
        if (refreshed > 0 && clock - refreshed < 60_000_000_000) return
        refreshed = clock
        for (d in _all.value.orEmpty().filter { it.ready }) try {
            val now = graph.api.detail(d.id)
            change(d.id) { it.seen(now, waits(d.id)) }
        } catch (e: Refusal) {
            if (e.code == 404) change(d.id) { it.copy(hitch = Hitch.Gone) } else return
        } catch (_: IOException) {
            return
        }
    }

    // What someone asks for

    /** @param file the version someone chose, or 0 for the best one. @param kbps how large the picture may be, or 0 for the best this phone can play. Throws when the server can't be asked who it is */
    suspend fun add(items: List<Item>, file: Long = 0, kbps: Int = 0) {
        if (graph.account.current.value?.serverId.isNullOrEmpty()) graph.me()
        // It is opened as soon as the account says who the server is.
        for (i in 1..50) if (_all.value == null) delay(100)
        turn.withLock {
            val here = shelf ?: throw IOException("the server didn't say who it is")
            val have = _all.value.orEmpty()
            val at = System.currentTimeMillis()
            val new = items.filter { i -> have.none { it.id == i.id } }.mapIndexed { n, i -> Download(Detail(i), file, added = at + n, kbps = kbps) }
            withContext(Dispatchers.IO) { new.forEach(here::write) }
            _all.value = have + new
        }
        wake()
    }

    suspend fun retry(id: Long) {
        change(id) { it.again() }
        wake()
    }

    suspend fun delete(ids: Collection<Long>) {
        val unwanted = _all.value.orEmpty().filter { it.id in ids }.flatMap { it.copies }
        turn.withLock {
            val here = shelf ?: return@withLock
            // Gone from the list first, so that the work doesn't begin it again.
            _all.update { all -> all?.filter { it.id !in ids } }
            for (id in ids) stop(id)
            _reached.update { it - ids.toSet() }
            _copies.update { it - ids.toSet() }
            withContext(Dispatchers.IO) { ids.forEach(here::delete) }
        }
        // If the server can't be told, it finds out itself after a few days.
        if (unwanted.isNotEmpty()) graph.scope.launch { for (p in unwanted) runCatching { graph.api.dropConverted(p) } }
        // There may be room for the next one now.
        if (_all.value.orEmpty().any { it.hitch == Hitch.Space }) wake()
    }

    /** For someone who signs out. */
    fun deleteAll() {
        graph.scope.launch {
            turn.withLock {
                stop()
                _all.update { it?.let { emptyList() } }
                withContext(Dispatchers.IO) { root.deleteRecursively() }
            }
        }
    }

    fun setWifiOnly(on: Boolean) {
        _wifiOnly.value = on
        graph.settings.saved.edit { putBoolean(WIFI, on) }
        wake()
    }

    // The work

    /** What [run] leaves. */
    enum class Left { Nothing, /** It may work later by itself. */ Tries, /** The server isn't done with the copies. */ Copies }

    /** Downloads all there is to download, one after the other. It doesn't wait long for copies, which can take the server hours. */
    suspend fun run(): Left = running.withLock {
        // The app may have been started just for this.
        for (i in 1..50) if (_all.value == null && graph.account.current.value != null) delay(100)
        val tried = HashSet<Long>()
        var later = false
        var asked = 0
        while (true) {
            val d = _all.value.orEmpty().firstOrNull { it.pending && it.id !in tried }
            if (d == null) {
                if (_copies.value.isEmpty() || ++asked > PATIENCE_COPIES) break
                delay(5000)
                try { tried -= ask() } catch (_: IOException) { return@withLock Left.Tries }
                continue
            }
            tried += d.id
            try {
                supervisorScope {
                    val job = async(start = CoroutineStart.LAZY) { download(d.id) }
                    current = d.id to job
                    job.await()
                }
                asked = 0
            } catch (_: NotYet) {
                // The server makes its copy. The others needn't wait for that.
            } catch (e: CancellationException) {
                // Only this one was called off, by deleting it or signing out.
                if (!currentCoroutineContext().isActive) throw e
            } catch (_: NoRoom) {
                _copies.update { it - d.id }
                change(d.id) { it.copy(hitch = Hitch.Space) }
            } catch (e: Refusal) {
                _copies.update { it - d.id }
                when (e.code) {
                    401 -> return@withLock Left.Nothing
                    403 -> { change(d.id) { it.copy(hitch = Hitch.TooLarge, said = e.message.orEmpty()) }; later = true }
                    404 -> change(d.id) { it.copy(hitch = Hitch.Gone) }
                    408, 429, in 500..599 -> later = true
                    else -> change(d.id) { it.copy(hitch = Hitch.Refused, said = e.message.orEmpty()) }
                }
            } catch (_: IOException) {
                // The server is away, and the others would find the same.
                return@withLock Left.Tries
            } finally {
                current = null
                _moving.value = null
            }
        }
        if (later) Left.Tries else if (_copies.value.isNotEmpty()) Left.Copies else Left.Nothing
    }

    /** Asks how far the server is with the copies. @return those that [run] can go on with */
    suspend fun ask(): Set<Long> {
        val some = HashSet<Long>()
        for (d in _all.value.orEmpty()) for (p in d.copies) {
            val status = try { graph.api.convert(p) } catch (e: Refusal) { if (e.code == 401 || e.code == 429 || e.code >= 500) throw e else null }
            // What another refusal means is for run to say.
            if (status == null || status.state == "ready" || status.state == "failed") some += d.id
            else if (_all.value.orEmpty().any { it.id == d.id }) _copies.update { it + (d.id to status) }
        }
        return some
    }

    /** How the files of a title come to this phone. */
    private suspend fun ways(detail: Detail, files: List<MediaFile>, kbps: Int): Map<Long, Way> {
        val language = memory.wishes(detail.item).audioLang
        val converts = graph.preferences.caps.value.transcode
        return files.associate { f ->
            // It takes a moment to list the decoders.
            val (caps, heard) = withContext(Dispatchers.Default) { device.forLex(f.width, f.height) to device.audio() }
            val verdict = graph.api.verdicts(detail.item.id, caps, language).firstOrNull { it.fileId == f.id } ?: Verdict()
            val tracks = f.audio.filter { !it.external }
            val sound = TrackChoice.playable(tracks, TrackChoice.audio(tracks, language)) { it.codec in heard }
            f.id to f.way(kbps, verdict, sound, sound == null || sound.codec in heard, converts)
        }
    }

    /** What a download of [id] would be, for someone who has to choose. @param file the version they chose, or 0 for the best one */
    suspend fun offer(id: Long, file: Long): List<Pair<MediaFile, Way>> {
        val detail = graph.api.detail(id)
        val files = Download(detail, file).fresh(detail)
        val ways = ways(detail, files, 0)
        return files.map { it to ways.getValue(it.id) }
    }

    /** @return whether the server is done with the copy */
    private suspend fun made(here: Shelf, id: Long, p: Piece): Boolean {
        val status = graph.api.convert(p)
        if (status.state == "failed") {
            // Else it would say the same to the next try.
            graph.api.dropConverted(p)
            throw Refusal(422, "Your server couldn’t convert it.")
        }
        // Better to know before it has worked for hours.
        if (here.folder.usableSpace - SPARE < status.size - here.video(id, p.file).length()) throw NoRoom()
        if (status.state == "ready") return true
        _copies.update { it + (id to status) }
        return false
    }

    private suspend fun download(id: Long) {
        val here = shelf ?: return
        fun now() = _all.value?.firstOrNull { it.id == id } ?: throw CancellationException("deleted")
        // The server may have replaced the file since, and the picture may be newer.
        val detail = graph.api.detail(id)
        val ways = ways(detail, now().fresh(detail), now().kbps)
        change(id) { it.renewed(detail, ways).copy(hitch = Hitch.None, said = "") }
        withContext(Dispatchers.IO) { here.tidy(now()) }
        if (now().pieces.isEmpty()) throw Refusal(422, "Lex has no readable video for this title.")
        pictures(here, now())
        var waits = false
        for (piece in now().pieces) if (!piece.done) {
            if (piece.copied && !made(here, id, piece)) {
                waits = true
                // A copy has none in it, so the server should begin to read them out of the film.
                now().detail.files.firstOrNull { it.id == piece.file }?.let { subtitles(here, id, it, 1) }
                continue
            }
            _copies.update { it - id }
            val before = now().pieces.filter { it.file != piece.file }.sumOf { here.video(id, it.file).length() }
            var told = 0L
            var latest = piece
            try {
                steadily { going ->
                    fetcher.fetch(
                        if (piece.copied) graph.api.converted(piece) else graph.api.url("/api/files/${piece.file}/download/video"), here.video(id, piece.file), latest.etag,
                        begun = { size, etag ->
                            going()
                            latest = latest.copy(size = size, etag = etag)
                            change(id) { it.with(latest) }
                        },
                        moved = { at ->
                            val clock = System.nanoTime()
                            if (clock - told > 400_000_000 || at == latest.size) {
                                told = clock
                                Moving(id, before + at, now().size).let { m -> _moving.value = m; _reached.update { it + (id to m) } }
                            }
                        },
                    )
                }
            } catch (e: Refusal) {
                if (!piece.copied || e.code != 409) throw e
                // The server deleted it in the meantime, and makes it anew.
                _copies.update { it + (id to CopyStatus("waiting")) }
                throw NotYet()
            }
            change(id) { it.with(latest.copy(done = true)) }
            // If the server doesn't hear of it, it deletes its own after a few days.
            if (piece.copied) try { graph.api.dropConverted(piece) } catch (_: IOException) { }
        }
        if (waits) throw NotYet()
        for (piece in now().pieces) now().detail.files.firstOrNull { it.id == piece.file }?.let { subtitles(here, id, it, if (piece.copied) PATIENCE_COPIED else PATIENCE) }
        val copied = withContext(Dispatchers.IO) { now().pieces.filter { it.copied }.associateBy({ it.file }) { look(here.video(id, it.file)) } }
        change(id) { d ->
            d.copy(complete = true, detail = d.detail.copy(files = d.detail.files.map { f ->
                val piece = d.pieces.firstOrNull { it.file == f.id && it.copied } ?: return@map f
                f.copied(piece, copied[f.id], f.subtitles.orEmpty().filter { s -> s.fetchable && here.subtitle(id, f.id, s.index, s.fileKind).exists() })
            }))
        }
        _reached.update { it - id }
    }

    /** A connection that breaks is mostly back soon. [what] says when it gets going, and then may fail as often again. */
    private suspend fun steadily(what: suspend (going: () -> Unit) -> Unit) {
        var failed = 0
        while (true) {
            try {
                return what { failed = 0 }
            } catch (e: IOException) {
                if (e is Refusal || e is NoRoom || ++failed > 3) throw e
                delay(failed * 2000L)
            }
        }
    }

    /** They are nice to have, so a download doesn't fail for the lack of one. */
    private suspend fun pictures(here: Shelf, d: Download) {
        for ((image, to) in listOf(Images.poster(d.item, 480) to here.poster(d.id), Images.wide(d.item, 960) to here.wide(d.id))) optional {
            // It comes by here often while it waits for a copy.
            if (to.exists() && d.copies.isNotEmpty()) return@optional
            val bytes = graph.http.bytes(graph.api.url(image.path))
            withContext(Dispatchers.IO) { to.writeBytes(bytes) }
        }
    }

    private suspend fun subtitles(here: Shelf, id: Long, file: MediaFile, patience: Int) {
        val tracks = file.subtitles.orEmpty().filter(Stream::fetchable)
        for (s in tracks) optional {
            val to = here.subtitle(id, file.id, s.index, s.fileKind)
            if (to.exists()) return@optional
            // The server may still be reading them out of the film. The others don't wait long for that,
            // as the player finds such a track in the film itself.
            for (i in 1..patience) {
                val (bytes, partial) = graph.fetchSubtitle(file, s)
                if (!partial) { withContext(Dispatchers.IO) { to.writeBytes(bytes) }; break }
                if (i < patience) delay(5000)
            }
        }
        if (tracks.any { it.styled }) optional {
            val folder = here.fonts(id, file.id).apply { mkdirs() }
            for (path in graph.api.fonts(file.id)) {
                val to = File(folder, path.substringBefore('?').substringAfterLast('/'))
                if (to.parentFile != folder || to.exists()) continue
                val bytes = graph.http.bytes(graph.api.url(path))
                withContext(Dispatchers.IO) { to.writeBytes(bytes) }
            }
        }
    }

    /** The server may not have it. That it can't be reached is another matter. */
    private suspend fun optional(what: suspend () -> Unit) {
        try { what() } catch (e: Refusal) { if (e.code == 401 || e.code >= 500) throw e }
    }

    private class NotYet : Exception()

    private companion object {
        const val WIFI = "downloadOnWifiOnly"
        /** In milliseconds. */
        const val ASK = 1500L
        /** How often a subtitle is asked for that the server hasn't read yet. */
        const val PATIENCE = 6
        /** The same for a copy, which has none in it. */
        const val PATIENCE_COPIED = 60
        /** How often [run] asks for copies before it leaves. */
        const val PATIENCE_COPIES = 24
        /** Left free, as a full phone is no use to anyone. */
        const val SPARE = 300L * 1024 * 1024
    }
}
