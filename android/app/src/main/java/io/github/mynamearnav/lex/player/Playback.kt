package io.github.mynamearnav.lex.player

import android.content.Context
import android.os.SystemClock
import android.util.Log
import androidx.annotation.OptIn
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.edit
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.MediaSource
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Extra
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Segment
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.player.text.ShiftedText
import io.github.mynamearnav.lex.player.text.SubtitleLoader
import io.github.mynamearnav.lex.player.text.fetchable
import io.github.mynamearnav.lex.ui.common.isSpoiler
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.io.IOException

/**
 * Plays a title from Lex: asks how it will be sent, plays that, and tells Lex how far someone got.
 * Lives in [PlaybackService] and only on the main thread. The screen reads its fields and calls it.
 */
@OptIn(UnstableApi::class)
class Playback(private val context: Context, private val graph: Graph, val exo: ExoPlayer, shift: ShiftedText, private val reports: Reports, private val scope: CoroutineScope, private val sources: () -> MediaSource.Factory) : Player.Listener {
    var stage by mutableStateOf<Stage>(Stage.Idle)
        private set
    /** What was asked for. Known before anything else, to show its picture and name. */
    var item by mutableStateOf<Item?>(null)
        private set
    var now by mutableStateOf<Now?>(null)
        private set
    /** Whether it plays or would, if it weren't loading. */
    var playing by mutableStateOf(false)
        private set
    var buffering by mutableStateOf(false)
        private set
    /** The film is on screen, so its artwork can go. */
    var visible by mutableStateOf(false)
        private set
    var size by mutableStateOf(VideoSize.UNKNOWN)
        private set
    var speed by mutableFloatStateOf(1f)
        private set
    /** In seconds. Lex knows it before the player does. */
    var duration by mutableDoubleStateOf(0.0)
        private set
    /** Lex can't be reached. It goes on by itself once it can. */
    var offline by mutableStateOf(false)
        private set
    /** Lex is asked for the same film in another form, while the old one plays on. */
    var changing by mutableStateOf(false)
        private set
    var upNext by mutableStateOf<UpNext?>(null)
        private set
    /** Asks whether someone is still there, instead of playing on. */
    var stillThere by mutableStateOf(false)
        private set
    /** The credits can only be skipped when they don't lead to the next episode. */
    private var nextDeclined by mutableStateOf(false)
    var trickplay by mutableStateOf<Trickplay?>(null)
        private set
    /** kbit/s, or 0 for the original. */
    var quality by mutableStateOf(graph.settings.saved.getInt("quality", 0))
        private set
    /** A short word about something that happened by itself. */
    var notice by mutableStateOf<String?>(null)

    val sleep = SleepTimer()
    val tracks = TrackControl(exo, shift, SubtitleLoader(context, graph), scope, ::position)
    val ready by derivedStateOf { stage == Stage.On || stage == Stage.Ended }
    /** Nothing is on any more, so the screen can go. */
    var onClosed: () -> Unit = {}
    /** For the media session. */
    var onItem: () -> Unit = {}

    private val planner = Planner(context, graph, reports) { busy ->
        if (busy != null && stage != Stage.On) stage = Stage.Queued(busy) else if (busy == null && stage is Stage.Queued) stage = Stage.Starting
    }
    private val memory = TrackMemory(context, graph.account)
    private var wishes = Wishes()
    private var opening: Job? = null
    private var ticking: Job? = null
    private var reconnecting: Job? = null
    /** How often in a row playback went on without anybody touching anything. */
    private var untouched = 0
    /** When it last asked for a new session. One that ends again at once has another reason. */
    private var renewed = 0L
    private var askedFile = 0L
    private var introSkipped = false
    private var reported = 0L
    private val prefs get() = graph.preferences.current.value

    init {
        exo.addListener(this)
        scope.launch { graph.account.current.collect { if (it == null && item != null) close() } }
    }

    // Starting

    /** @param from seconds, or null to go on where someone stopped. @param file 0 for the best one, or an extra's */
    fun open(item: Item, from: Double?, file: Long, play: Boolean = true) {
        leave()
        this.item = item
        askedFile = file
        stage = Stage.Starting
        exo.playWhenReady = play
        lost = from ?: item.position
        opening = scope.launch { trying(from ?: item.position) { start(item, from, file) } }
    }

    private suspend fun start(asked: Item, from: Double?, fileId: Long) {
        var detail = graph.api.playable(asked.id, 0)
        var extra: Extra? = null
        if (fileId > 0 && detail.files.none { it.id == fileId }) {
            extra = detail.extras.firstOrNull { it.id == fileId } ?: Extra(fileId)
            detail = graph.api.playable(asked.id, fileId)
        }
        val file = detail.pick(fileId) ?: return fail("Nothing to play", "Lex has no video for this title that it can read.", false)
        val length = file.duration.takeIf { it > 0 } ?: detail.item.duration
        val start = (from ?: if (extra == null) detail.item.position else 0.0).let { if (it > length - 3) 0.0 else it }
        wishes = memory.wishes(detail.item, prefs)
        val sound = TrackChoice.audio(file.audio, wishes.audioLang)
        val chapters = file.info?.chapters.orEmpty().filter { it.start < length }.sortedBy { it.start }
        val moments = Moments(if (extra == null) detail.segments else emptyList(), chapters, length, extra == null && detail.next != null, prefs.countdown)
        val spoiler = detail.item.isSpoiler(prefs)
        val fresh = Now(detail.item, detail, file, extra, Plan(), moments, chapters.mapIndexed { i, c -> if (spoiler || c.title.isBlank()) c.copy(title = "Chapter ${i + 1}") else c })
        val plan = try { planner.plan(fresh, start, sound, quality) } catch (e: CancellationException) {
            finish(fresh, 0.0)
            throw e
        }
        item = detail.item
        now = fresh
        duration = length
        fresh.plan = plan
        tracks.shift(wishes.subOffset)
        load(start, sound, TrackChoice.subtitle(file.subtitles.orEmpty(), sound, wishes))
        graph.api.runCatching { trickplay(file.id) }.onSuccess { if (it.usable) trickplay = Trickplay(graph, scope, file.id, it) }
    }

    private fun load(start: Double, sound: Stream?, sub: Stream?) {
        val n = now ?: return
        val old = exo.currentMediaItem?.takeIf { it.mediaId == n.item.id.toString() }?.mediaMetadata
        exo.setMediaSource(sources().createMediaSource(
            MediaItem.Builder().setMediaId(n.item.id.toString()).setUri(graph.api.url(n.plan.url).toString())
                .setMimeType(if (n.plan.hls) MimeTypes.APPLICATION_M3U8 else null).setMediaMetadata(old ?: n.metadata(prefs)).build()),
            (start * 1000).toLong(),
        )
        tracks.prepare(n.file, n.plan, sound, sub)
        exo.prepare()
        stage = Stage.On
        reported = SystemClock.elapsedRealtime()
        if (ticking?.isActive != true) ticking = scope.launch { while (isActive) { delay(TICK); tick() } }
        onItem()
        if (old == null) scope.launch { artwork(n) }
    }

    /** Android can't sign in to Lex, so it gets the picture itself. */
    private suspend fun artwork(n: Now) {
        val image = if (n.item.isSpoiler(prefs)) Images.safeWide(n.item) else Images.wide(n.item)
        val bytes = runCatching { graph.http.bytes(graph.api.url(image.path)) }.getOrNull() ?: return
        val at = exo.currentMediaItem ?: return
        if (now !== n) return
        exo.replaceMediaItem(0, at.buildUpon().setMediaMetadata(at.mediaMetadata.buildUpon().setArtworkData(bytes, MediaMetadata.PICTURE_TYPE_FRONT_COVER).build()).build())
    }

    // Playing

    /** Someone is there. */
    fun touched() { untouched = 0 }

    fun play() {
        touched()
        if (stage == Stage.Ended) return again()
        if (exo.playbackState == Player.STATE_IDLE && stage == Stage.On) exo.prepare()
        exo.play()
    }

    fun pause() = exo.pause()
    fun toggle() { touched(); if (playing && stage != Stage.Ended) pause() else play() }

    /** In milliseconds. The player's own runs past the end while a longer track finishes. */
    fun position(): Long = exo.currentPosition.let { p -> if (exo.duration == C.TIME_UNSET) p else minOf(p, exo.duration) }

    fun buffered(): Long = exo.bufferedPosition

    fun seek(seconds: Double) {
        touched()
        val end = duration - .5
        // Just before the end, where the film still has a picture, and ends by itself.
        exo.seekTo((seconds.coerceIn(0.0, maxOf(0.0, end)) * 1000).toLong())
        if (stage == Stage.Ended) stage = Stage.On
    }

    /** While a finger is on the seek bar. The film follows it only when it is an original: Lex converts too slowly for that. */
    fun scrub(on: Boolean) {
        touched()
        if (now?.plan?.hls == false && trickplay == null || !on) exo.setScrubbingModeEnabled(on)
    }

    fun scrubTo(seconds: Double) { if (exo.isScrubbingModeEnabled) exo.seekTo((seconds * 1000).toLong()) }

    fun skip(seconds: Int) = seek(position() / 1000.0 + seconds)

    fun rate(to: Float) { exo.setPlaybackSpeed(to) }

    /** What the skip button would skip now, or null. */
    fun skippable(): Segment? = now?.moments?.takeIf { stage == Stage.On }?.skippable(position() / 1000.0, now?.next == null || nextDeclined)

    fun skip(s: Segment) {
        if (s.kind == "intro") introSkipped = true
        seek(now?.moments?.after(s) ?: s.end)
    }

    private fun tick() {
        val n = now ?: return
        if (stage != Stage.On) return
        val clock = SystemClock.elapsedRealtime()
        if (clock - reported >= BEAT) report()
        val t = position() / 1000.0
        val asleep = sleep.left()
        if (asleep != null && playing) {
            exo.volume = (asleep / FADE).toFloat().coerceIn(0f, 1f)
            if (asleep == 0L) {
                sleep.off()
                pause()
                exo.volume = 1f
                notice = "Paused by the sleep timer"
            }
        }
        if (!playing || buffering) return
        val at = n.moments.nextAt
        val intro = n.moments.intro
        if (prefs.autoSkipIntro && !introSkipped && intro != null && n.moments.skippable(t, false) === intro) {
            introSkipped = true
            exo.seekTo((intro.end * 1000).toLong())
            notice = "Skipped the intro"
        } else if (at != null && n.next != null && !nextDeclined && !sleep.atEnd) {
            val offered = upNext
            if (t < at - 1) upNext = null
            else if (offered == null && t >= at) {
                val auto = prefs.autoplayNext
                if (auto && prefs.autoSkipCredits && n.moments.credits != null) advance()
                else upNext = UpNext(n.next, if (auto) Countdown(prefs.countdown) else null)
            } else if (offered != null && offered.pass(TICK / 1000.0)) advance()
        } else if (at == null && prefs.autoSkipCredits) {
            val credits = n.moments.skippable(t, true)
            if (credits?.kind == "credits" && !nextDeclined) {
                nextDeclined = true
                exo.seekTo((n.moments.after(credits) * 1000).toLong())
                notice = "Skipped the credits"
            }
        }
    }

    // The end, and what follows

    fun declineNext() {
        touched()
        upNext = null
        nextDeclined = true
    }

    fun next() {
        touched()
        now?.next?.let { open(it, null, 0) }
    }

    /** Goes on by itself, unless nobody seems to be watching any more. */
    private fun advance() {
        val next = now?.next ?: return
        upNext = null
        if (untouched >= PATIENCE) {
            pause()
            stillThere = true
            return
        }
        val before = untouched
        if (stage != Stage.Ended) report(ended = true)
        open(next, null, 0)
        untouched = before + 1
    }

    fun here() {
        stillThere = false
        next()
    }

    private fun ended() {
        val n = now ?: return
        val part = if (n.extra == null) n.detail.partAfter(n.file) else null
        // Lex would take the end of a part for the end of the film.
        if (part != null) return open(n.item, 0.0, part.id)
        report(ended = true)
        finish(n)
        stage = Stage.Ended
        upNext = null
        when {
            sleep.atEnd -> sleep.off()
            n.extra != null -> close()
            n.next != null && prefs.autoplayNext && !nextDeclined -> advance()
        }
    }

    /** From the start, or after an error from where it was. */
    fun again() {
        touched()
        stillThere = false
        val n = now
        if (stage is Stage.Failed) retry() else if (n != null) open(n.item, 0.0, n.file.id)
    }

    fun close() {
        leave()
        item = null
        sleep.off()
        onClosed()
    }

    /** Ends what is on, so that something else can start. */
    private fun leave() {
        opening?.cancel()
        reconnecting?.cancel()
        ticking?.cancel()
        now?.takeIf { stage != Stage.Ended }?.let(::finish)
        now = null
        stage = Stage.Idle
        tracks.clear()
        exo.stop()
        exo.clearMediaItems()
        exo.volume = 1f
        exo.setPlaybackSpeed(1f)
        visible = false
        offline = false
        changing = false
        upNext = null
        stillThere = false
        nextDeclined = false
        introSkipped = false
        trickplay = null
        duration = 0.0
        size = VideoSize.UNKNOWN
        planner.startOver()
        renewed = 0
        lost = null
        untouched = 0
    }

    private fun finish(n: Now, at: Double = here) {
        if (n.plan.sessionId.isNotEmpty()) reports.stop(n.plan.sessionId, at) { graph.repository.changed() }
    }

    // The same film, sent another way

    /** Plans again and goes on from the same place. The old one plays until the answer is there. */
    private fun replan(sound: Stream? = tracks.audio, sub: Stream? = tracks.subtitle, fresh: Boolean = false, position: Double? = null) {
        val n = now ?: return
        opening?.cancel()
        changing = true
        val at = position ?: here
        opening = scope.launch {
            trying(at) {
                if (fresh) n.plan = n.plan.copy(sessionId = "")
                val burn = sub?.takeIf { !it.fetchable && n.plan.hls || !it.fetchable && it.external }?.index ?: -1
                n.plan = planner.plan(n, at, sound, quality, burn)
                load(if (exo.playbackState == Player.STATE_IDLE || position != null) at else position() / 1000.0, sound, sub)
                lost = null
            }
            changing = false
        }
    }

    fun hear(s: Stream) {
        touched()
        val n = now ?: return
        want(wishes.copy(audioLang = s.language))
        if (n.plan.hls || !planner.hears(s)) replan(sound = s) else tracks.hear(s)
    }

    fun read(s: Stream?) {
        touched()
        val n = now ?: return
        want(TrackChoice.remember(wishes, s))
        val drawn = s != null && !s.fetchable && (n.plan.hls || s.external)
        if (drawn || n.plan.burnSubs) replan(sub = s) else tracks.show(s)
    }

    /** Subtitles that can be shown the way the film is sent now, or by converting it. */
    fun readable(): List<Stream> = now?.file?.subtitles.orEmpty().filter { it.fetchable || graph.preferences.caps.value.transcode || now?.plan?.hls == false && !it.external }

    fun shiftSubtitles(ms: Long) {
        tracks.shift(ms)
        want(wishes.copy(subOffset = ms))
    }

    private fun want(w: Wishes) {
        now?.let { memory.remember(it.item, wishes, w) }
        wishes = w
    }

    fun limit(kbps: Int) {
        touched()
        quality = kbps
        graph.settings.saved.edit { putInt("quality", kbps) }
        planner.startOver()
        replan()
    }

    fun version(f: MediaFile) {
        val at = position() / 1000.0
        now?.let { open(it.item, at, f.id) }
    }

    // When something goes wrong

    /** Where playback was when it broke, in seconds. */
    private var lost: Double? = null
    /** Where it is, was, or is about to be. */
    val here get() = lost ?: (position() / 1000.0)

    private suspend fun trying(at: Double, what: suspend () -> Unit) {
        try {
            what()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w(TAG, "can't plan: $e")
            changing = false
            // The film may still be playing in its old form.
            if (now != null && exo.playbackState == Player.STATE_READY) { notice = "That didn’t work. ${e.plainly()}"; return }
            lost = at
            when {
                e is Refusal && e.code == 410 -> stopped()
                e is Refusal -> fail("Can’t play this", e.plainly())
                e is IOException -> reconnect()
                else -> fail("Can’t play this", e.plainly())
            }
        }
    }

    /** By an admin. Asking again would only be refused. */
    private fun stopped() {
        ticking?.cancel()
        exo.stop()
        exo.clearMediaItems()
        fail("Playback was stopped", "Someone stopped it from the Lex dashboard.", false)
    }

    private fun fail(title: String, text: String, again: Boolean = true) {
        reconnecting?.cancel()
        offline = false
        stage = Stage.Failed(title, text, again)
    }

    private fun retry() {
        val n = now
        val it = item ?: return
        planner.startOver()
        if (n == null) {
            stage = Stage.Starting
            opening = scope.launch { trying(lost ?: 0.0) { start(it, lost, askedFile) } }
        } else {
            stage = Stage.Starting
            replan(fresh = true, position = here)
        }
    }

    private fun renewable(): Boolean {
        val clock = SystemClock.elapsedRealtime()
        if (renewed > 0 && clock - renewed < 30_000) return false
        renewed = clock
        return true
    }

    /** Lex is gone, or the network is. Tries until it is back, as nobody should have to. */
    private fun reconnect() {
        if (reconnecting?.isActive == true) return
        val since = SystemClock.elapsedRealtime()
        reconnecting = scope.launch {
            var wait = 500L
            while (true) {
                delay(wait)
                wait = minOf(wait * 2, 4000)
                if (runCatching { graph.api.text("GET", graph.api.url("/api/public/info")) }.isSuccess) break
                if (SystemClock.elapsedRealtime() - since > 1000) offline = true
            }
            offline = false
            Log.i(TAG, "connected again")
            if (now == null || exo.currentMediaItem == null) retry() else exo.prepare()
        }
    }

    override fun onPlayerError(error: PlaybackException) {
        val n = now ?: return
        val http = generateSequence<Throwable>(error) { it.cause }.filterIsInstance<HttpDataSource.InvalidResponseCodeException>().firstOrNull()?.responseCode ?: 0
        Log.w(TAG, "${error.errorCodeName}, http $http", error)
        lost = position() / 1000.0
        when {
            http == 410 -> stopped()
            http == 503 -> { stage = Stage.Starting; replan() }
            // Its key ended with the session: Lex restarted, or this was paused for long.
            http in setOf(401, 403, 404) && renewable() -> replan(fresh = true)
            http == 403 -> fail("Lex won’t send this", "It allows only so much to be sent outside its own network. Try a lower quality.")
            http == 404 -> fail("Can’t find the film", "Its file is gone, or the drive it is on isn’t connected.")
            http == 0 && error.errorCode in 2000..2999 && error.errorCode != PlaybackException.ERROR_CODE_IO_CLEARTEXT_NOT_PERMITTED -> reconnect()
            else -> another(error.errorCode in 3000..4999)
        }
    }

    private fun another(format: Boolean) {
        val n = now ?: return
        if (planner.another(n.plan)) replan()
        else fail("Can’t play this", if (format) "This phone can’t play the file, and Lex couldn’t convert it." else "Something went wrong on the way.")
    }

    // From the player

    override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) { playing = playWhenReady }

    override fun onPlaybackStateChanged(state: Int) {
        buffering = state == Player.STATE_BUFFERING
        if (state == Player.STATE_READY) lost = null
        if (state == Player.STATE_ENDED && stage == Stage.On) ended()
    }

    override fun onEvents(player: Player, events: Player.Events) {
        if (stage != Stage.On || exo.isScrubbingModeEnabled) return
        if (events.containsAny(Player.EVENT_IS_PLAYING_CHANGED, Player.EVENT_POSITION_DISCONTINUITY, Player.EVENT_PLAYBACK_PARAMETERS_CHANGED)) {
            // Several of these come at once. One report says it all.
            reported = minOf(reported, SystemClock.elapsedRealtime() - BEAT + 2 * TICK)
        }
    }

    override fun onRenderedFirstFrame() { visible = true }
    override fun onVideoSizeChanged(videoSize: VideoSize) { if (videoSize.width > 0) size = videoSize }
    override fun onPlaybackParametersChanged(p: PlaybackParameters) { speed = p.speed }
    override fun onCues(group: CueGroup) = tracks.onCues(group.cues)

    override fun onTracksChanged(found: Tracks) {
        if (found.isEmpty || stage != Stage.On) return
        tracks.apply(found)
        // Without this the player would go on with only the sound, or only the picture.
        val unplayable = listOf(C.TRACK_TYPE_VIDEO, C.TRACK_TYPE_AUDIO).any { type -> found.containsType(type) && !found.isTypeSupported(type, true) }
        if (unplayable) scope.launch {
            if (exo.currentTracks != found) return@launch
            lost = position() / 1000.0
            exo.stop()
            another(true)
        }
    }

    // Telling Lex

    /** Also for when the screen goes away: Android may end the app at any time after that. */
    fun report(ended: Boolean = false) {
        val n = now ?: return
        if (stage != Stage.On) return
        reported = SystemClock.elapsedRealtime()
        val c = exo.videoDecoderCounters
        val body = buildJsonObject {
            put("sessionId", n.plan.sessionId); put("fileId", n.file.id); put("method", n.plan.method)
            put("position", position() / 1000.0)
            // Lex counts only time between two reports that say it was playing.
            put("paused", !ended && !exo.playWhenReady)
            put("stats", buildJsonObject {
                put("bufferAhead", exo.totalBufferedDuration / 1000.0); put("buffering", buffering)
                put("droppedFrames", c?.droppedBufferCount ?: 0); put("totalFrames", (c?.renderedOutputBufferCount ?: 0) + (c?.droppedBufferCount ?: 0))
                put("resolution", if (size.width > 0) "${size.width}x${size.height}" else ""); put("rate", speed); put("volume", 1)
            })
        }
        reports.progress(body) {
            if (now !== n) return@progress
            if (it is Refusal && it.code == 410) stopped()
            else if (it is Refusal && it.code == 404 && renewable()) replan(fresh = true)
        }
    }

    fun release() {
        leave()
        exo.release()
    }

    companion object {
        const val TAG = "LexPlayer"
        private const val TICK = 250L
        private const val BEAT = 10_000L
        private const val FADE = 8000.0
        /** Titles that play on by themselves before it asks. */
        private const val PATIENCE = 4
    }
}
