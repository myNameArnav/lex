package io.github.mynamearnav.lex.player

import android.content.Context
import android.net.Uri
import android.os.SystemClock
import android.util.Log
import androidx.annotation.OptIn
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.edit
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Chapter
import io.github.mynamearnav.lex.data.Extra
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Refusal
import io.github.mynamearnav.lex.data.Segment
import io.github.mynamearnav.lex.data.Stranger
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.data.isSpoiler
import io.github.mynamearnav.lex.data.plainly
import io.github.mynamearnav.lex.player.text.SubtitleLoader
import io.github.mynamearnav.lex.player.text.fetchable
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.io.IOException
import kotlin.math.abs

/**
 * Plays a title from Lex: asks how it will be sent, plays that, and tells Lex how far someone got.
 * The phone and the TV both play with it. It keeps to the main thread; a screen reads its fields and calls it.
 */
@OptIn(UnstableApi::class)
class Playback(context: Context, private val graph: Graph, private val host: Host, private val reports: Reports, private val scope: CoroutineScope) : Player.Listener {
    val exo = host.exo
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
    val upNext get() = host.pilot.upNext
    /** Asks whether someone is still there, instead of playing on. */
    val stillThere get() = host.pilot.asks
    var trickplay by mutableStateOf<Trickplay?>(null)
        private set
    /** kbit/s, or 0 for the original. */
    var quality by mutableIntStateOf(graph.settings.saved.getInt("quality", 0))
        private set
    /** A short word about something that happened by itself. */
    var notice by mutableStateOf<String?>(null)

    val sleep = SleepTimer()
    val tracks = TrackControl(exo, host.shift, SubtitleLoader(context, graph), scope, ::position)
    val ready by derivedStateOf { stage == Stage.On || stage == Stage.Ended }
    /** Nothing is on any more, so the screen can go. */
    var onClosed: () -> Unit = {}

    private val planner = Planner(context, graph, reports) { busy ->
        if (busy != null && stage != Stage.On) stage = Stage.Queued(busy) else if (busy == null && stage is Stage.Queued) stage = Stage.Starting
    }
    private var wishes = Wishes()
    /** What was chosen last. [tracks] only follows once the film is there in a form that has it. */
    private var wantedAudio: Stream? = null
    private var wantedSub: Stream? = null
    private var opening: Job? = null
    private var ticking: Job? = null
    private var reconnecting: Job? = null
    private val network = NetworkWatch(context) { if (stage == Stage.On && !local && (buffering || offline)) reconnect(away = true, again = true) }
    /** When it last asked for a new session. One that ends again at once has another reason. */
    private var renewed = 0L
    private var askedFile = 0L
    /** A finger is on the seek bar. */
    private var scrubbing = false
    /** Where it broke although Lex was there. If it does so again, the connection isn't the reason. */
    private var stumbled: Double? = null
    private var reported = 0L
    /** For how many seconds a download really played since it was opened, and when Lex was last told of it. */
    private var played = 0.0
    private var told = 0L
    private val local get() = now?.plan?.local == true
    /** Since when it is buffering, or when it last asked whether Lex is still there. */
    private var waiting = 0L
    private val prefs get() = graph.preferences.current.value

    init {
        exo.addListener(this)
        scope.launch { graph.account.current.map { it?.signedInAt }.distinctUntilChanged().drop(1).collect { if (item != null) close() } }
    }

    // Starting

    /** @param from seconds, or null to go on where someone stopped. @param file 0 for the best one, or an extra's */
    fun open(item: Item, from: Double?, file: Long, play: Boolean = true, onItsOwn: Boolean = false) {
        leave(onItsOwn)
        if (!onItsOwn) sleep.forgetPassed()
        this.item = item
        askedFile = file
        stage = Stage.Starting
        exo.playWhenReady = play
        lost = from ?: item.position
        opening = scope.launch { trying { start(item, from, file) } }
    }

    private suspend fun start(asked: Item, from: Double?, fileId: Long) {
        // What is on this phone needs neither Lex nor a network.
        val kept = graph.downloads.find(asked.id)?.takeIf { fileId == 0L || it.pieces.any { p -> p.file == fileId } }
        val (known, answers) = kept?.let { graph.downloads.detail(it) } ?: (null to true)
        var detail = known ?: graph.api.playable(asked.id, 0)
        var extra: Extra? = null
        if (fileId > 0 && detail.files.none { it.id == fileId }) {
            extra = detail.extras.firstOrNull { it.id == fileId } ?: Extra(fileId)
            detail = graph.api.playable(asked.id, fileId)
        }
        // Its name can be on screen while Lex works out how to send it, which can take a while.
        item = detail.item
        val file = detail.pick(fileId.takeIf { it > 0 } ?: kept?.pieces?.first()?.file ?: 0) ?: return fail("Nothing to play", "Lex has no readable video for this title.", false)
        val length = file.duration.takeIf { it > 0 } ?: detail.item.duration
        val start = (from ?: if (extra == null) detail.item.position else 0.0).let { if (length > 0 && it > length - 3) 0.0 else it }
        wishes = host.choices.wishes(detail.item)
        var sound = TrackChoice.audio(file.audio, wishes.audioLang)
        if (kept != null) sound = TrackChoice.playable(file.audio, sound, planner::hears)
        // Lex can convert what this phone can't decode. Without it, another track may do.
        val here = kept?.let { graph.downloads.video(it.id, file.id) }?.takeIf { !answers || sound == null || planner.hears(sound!!) }
        if (here != null && sound != null && !planner.hears(sound)) sound = file.audio.firstOrNull(planner::hears) ?: sound
        val chapters = file.info?.chapters.orEmpty().filter { length <= 0 || it.start < length }.sortedBy { it.start }
        val moments = Moments(if (extra == null) detail.segments else emptyList(), chapters, length, extra == null && detail.next != null && detail.partAfter(file) == null, prefs.countdown)
        val spoiler = detail.item.isSpoiler(prefs)
        val fresh = Now(detail.item, detail, file, extra, Plan(), moments, chapters.mapIndexed { i, c -> if (spoiler || c.title.isBlank()) c.copy(title = "Chapter ${i + 1}") else c })
        val sub = TrackChoice.subtitle(file.subtitles.orEmpty(), sound, wishes)
        val plan = if (here != null) Plan(method = "direct", url = Uri.fromFile(here).toString(), local = true) else try { planner.plan(fresh, start, sound, sub, quality) } catch (e: Exception) {
            finish(fresh, 0.0)
            throw e
        }
        now = fresh
        duration = length
        fresh.plan = plan
        tracks.shift(wishes.subOffset)
        wantedAudio = sound
        wantedSub = sub
        load(start)
        // Not part of opening, which another choice of sound or quality cancels.
        if (host.previews) scope.launch { graph.api.runCatching { trickplay(file.id) }.onSuccess { if (it.usable && now === fresh) trickplay = Trickplay(graph, scope, file.id, it) } }
    }

    private fun load(start: Double) {
        val n = now ?: return
        val old = exo.currentMediaItem?.takeIf { it.mediaId == n.item.id.toString() }?.mediaMetadata
        // A decoder that is kept can fail to notice that the picture now has another size.
        if (old != null) exo.stop()
        exo.setMediaSource(graph.source(n.plan.local).createMediaSource(
            MediaItem.Builder().setMediaId(n.item.id.toString()).setUri(if (n.plan.local) n.plan.url else graph.api.url(n.plan.url).toString())
                .setMimeType(if (n.plan.hls) MimeTypes.APPLICATION_M3U8 else null).setMediaMetadata(old ?: host.metadata(n)).build()),
            (start * 1000).toLong(),
        )
        // A converted film has one sound, which isn't the wanted one when Lex refused that.
        if (n.plan.hls) n.file.audio.firstOrNull { it.index == n.plan.audio }?.let { wantedAudio = it }
        tracks.prepare(n.file, n.plan, wantedAudio, wantedSub?.takeIf(n.plan::shows))
        exo.prepare()
        stage = Stage.On
        reported = SystemClock.elapsedRealtime()
        if (ticking?.isActive != true) ticking = scope.launch { while (isActive) { delay(TICK); tick() } }
        host.loaded(n, again = old != null)
    }

    // Playing

    /** Someone is there. */
    fun touched() = host.pilot.touched()

    fun play() {
        touched()
        sleep.forgetPassed()
        if (stillThere) return next()
        if (stage == Stage.Ended) return again()
        if (exo.playbackState == Player.STATE_IDLE && stage == Stage.On) exo.prepare()
        exo.play()
    }

    fun pause() = exo.pause()
    fun toggle() { touched(); if (playing && stage != Stage.Ended) pause() else play() }

    /** In milliseconds. */
    fun position(): Long = exo.shownPosition

    fun buffered(): Long = exo.bufferedPosition

    fun seek(seconds: Double) {
        touched()
        val to = within(seconds, duration)
        val n = now
        if (stage == Stage.Ended && n != null) {
            // Lex was told that it is over, so it has to be asked again. There is nothing further on.
            if (to < duration - 3) open(n.item, to, n.file.id)
            return
        }
        if (lost != null) lost = to
        exo.seekTo((to * 1000).toLong())
    }

    /** While a finger is on the seek bar. The film follows it only when it is an original: Lex converts too slowly for that. */
    fun scrub(on: Boolean) {
        touched()
        scrubbing = on
        if (now?.plan?.hls == false && trickplay == null || !on) exo.setScrubbingModeEnabled(on)
        // It ran out under the finger, which then went back to where it was.
        if (!on && exo.playbackState == Player.STATE_ENDED && stage == Stage.On) ended()
    }

    fun scrubTo(seconds: Double) { if (exo.isScrubbingModeEnabled) exo.seekTo((within(seconds, duration) * 1000).toLong()) }

    fun skip(seconds: Int) = seek(position() / 1000.0 + seconds)

    fun rate(to: Float) { exo.setPlaybackSpeed(to) }

    /** What the skip button would skip now, or null. */
    fun skippable(): Segment? = now?.moments?.takeIf { stage == Stage.On }?.skippable(position() / 1000.0, now?.next == null || host.pilot.declined)

    fun skip(s: Segment) {
        if (s.kind == "intro") host.pilot.introSkipped()
        seek(now?.moments?.after(s) ?: s.end)
    }

    private fun tick() {
        val n = now ?: return
        if (stage != Stage.On) return
        val clock = SystemClock.elapsedRealtime()
        if (clock - reported >= BEAT) report()
        exo.volume = sleep.volume()
        if (playing && sleep.left() == 0L) fallAsleep()
        if (playing && !buffering) played += TICK / 1000.0
        if (buffering && !local && !network.there) offline = true
        if (buffering && !local && clock - waiting > PATIENCE) doubt(clock)
        if (!playing || buffering || scrubbing) return
        when (val move = host.pilot.pass(position() / 1000.0, TICK / 1000.0, n.moments, n.next, sleep.atEnd)) {
            is Pilot.Move.Jump -> {
                exo.seekTo((move.to * 1000).toLong())
                notice = move.words
            }
            Pilot.Move.Next -> advance()
            null -> Unit
        }
    }

    private fun fallAsleep() {
        sleep.off()
        pause()
        exo.volume = 1f
        notice = "Paused by the sleep timer"
    }

    // The end, and what follows

    fun declineNext() {
        touched()
        host.pilot.decline()
    }

    fun next() {
        touched()
        now?.next?.let { open(it, null, 0) }
    }

    /** Goes on by itself, unless nobody seems to be watching any more. */
    private fun advance() {
        val next = now?.next ?: return
        if (!host.pilot.mayGoOn()) return pause()
        if (stage != Stage.Ended) report(ended = true)
        open(next, null, 0, onItsOwn = true)
    }


    private fun ended() {
        val n = now ?: return
        val part = if (n.extra == null) n.detail.partAfter(n.file) else null
        if (part != null) {
            // Lex would take the end of a part for the end of the film.
            finish(n, 0.0)
            stage = Stage.Ended
            return open(n.item, 0.0, part.id)
        }
        report(ended = true)
        finish(n)
        stage = Stage.Ended
        when {
            sleep.atEnd -> sleep.off()
            n.extra != null -> close()
            n.next != null && host.pilot.goesOn && !host.pilot.declined -> advance()
        }
    }

    /** From the start, or after an error from where it was. */
    fun again() {
        touched()
        val n = now
        if (stage is Stage.Failed) {
            stumbled = null
            retry()
        } else if (n != null) open(n.item, 0.0, if (n.extra == null && n.detail.isInParts()) 0 else n.file.id)
    }

    /** Whether this is what someone means who asks to play it. @param file 0 for the title itself, not one of its extras */
    fun has(id: Long, file: Long): Boolean {
        val n = now
        return item?.id == id && if (n == null) askedFile == file else if (file == 0L) n.extra == null else n.file.id == file
    }

    fun close() {
        leave()
        item = null
        sleep.off()
        onClosed()
    }

    /** Ends what is on, so that something else can start. */
    private fun leave(onItsOwn: Boolean = false) {
        opening?.cancel()
        reconnecting?.cancel()
        ticking?.cancel()
        now?.takeIf { stage != Stage.Ended }?.let(::finish)
        now = null
        stage = Stage.Idle
        tracks.clear()
        scrubbing = false
        exo.setScrubbingModeEnabled(false)
        exo.stop()
        exo.clearMediaItems()
        exo.volume = 1f
        exo.setPlaybackSpeed(1f)
        visible = false
        offline = false
        changing = false
        host.pilot.startOver(onItsOwn)
        trickplay = null
        duration = 0.0
        played = 0.0
        told = 0
        size = VideoSize.UNKNOWN
        planner.startOver()
        renewed = 0
        lost = null
        stumbled = null
    }

    private fun finish(n: Now, at: Double = here) {
        if (n.plan.local) keep(n, n.reported(at), over = true)
        else if (n.plan.sessionId.isNotEmpty()) reports.stop(n.plan.sessionId, n.reported(at)) { graph.repository.changed() }
    }

    /** Saves on this phone how far someone is in a download, and tells Lex if it is there. */
    private fun keep(n: Now, at: Double, over: Boolean) {
        val long = played
        val end = lastSafe(duration, n.moments.credits?.start)
        // Lex counts every report from the end as another time of watching it, so it gets one, when it is over.
        val to = if (over) at else minOf(at, end)
        val finished = over && long >= ENOUGH && to > end && n.detail.partAfter(n.file) == null
        // Lex forgets less than this too.
        if (!finished && to < ENOUGH) return
        val clock = SystemClock.elapsedRealtime()
        val tell = over || !exo.playWhenReady || clock - told > MINUTE
        if (tell) told = clock
        graph.scope.launch {
            graph.downloads.watched(n.item.id, n.file.id, to, long, finished)
            if (tell && graph.downloads.send()) graph.downloads.sendLater()
        }
    }

    // The same film, sent another way

    /** Plans again and goes on from the same place. The old one plays until the answer is there. */
    private fun replan(fresh: Boolean = false) {
        val n = now ?: return
        opening?.cancel()
        changing = true
        if (fresh) {
            // With one converter the new one would wait for the old.
            finish(n)
            n.plan = n.plan.copy(sessionId = "")
        }
        opening = scope.launch {
            trying {
                val wanted = wantedAudio
                n.plan = planner.plan(n, here, wanted, wantedSub, quality)
                load(here)
                if (wantedAudio != wanted) notice = "Lex can’t play that audio track here."
                lost = null
            }
            changing = false
        }
    }

    fun hear(s: Stream) {
        touched()
        val n = now ?: return
        wishes = host.choices.heard(n.item, wishes, s, n.file.audio)
        wantedAudio = s
        if (changing || n.plan.hls || !planner.hears(s)) replan() else tracks.hear(s)
    }

    fun read(s: Stream?) {
        touched()
        val n = now ?: return
        wishes = host.choices.read(n.item, wishes, s, wantedSub)
        wantedSub = s
        if (changing || n.plan.burnSubs || s != null && !n.plan.shows(s)) replan() else tracks.show(s)
    }

    /** Subtitles that can be shown the way the film is sent now, or by converting it. */
    fun readable(): List<Stream> = now?.file?.subtitles.orEmpty().filter { it.fetchable || graph.preferences.caps.value.transcode || now?.plan?.hls == false && !it.external }

    fun shiftSubtitles(ms: Long) {
        tracks.shift(ms)
        now?.let { wishes = host.choices.shifted(it.item, wishes, ms) }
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

    private suspend fun trying(what: suspend () -> Unit) {
        try {
            what()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w(TAG, "can't plan: $e")
            changing = false
            // The film may still be playing in its old form.
            if ((local || now?.plan?.sessionId?.isNotEmpty() == true) && exo.playbackState == Player.STATE_READY) {
                wantedAudio = tracks.audio
                wantedSub = tracks.subtitle
                notice = "That didn’t work. ${e.plainly()}"
                return
            }
            lost = here
            when {
                e is Refusal && e.code == 410 -> stopped()
                // Those come from a proxy in front of Lex. When Lex converts for others, it says so in its answer.
                e is Refusal && e.code !in 502..504 -> fail("Can’t play this", Names.refusal(e, host.device))
                e is IOException && stuck() -> fail("Can’t play this", Names.refusal(e, host.device))
                e is IOException -> reconnect(plan = true)
                else -> fail("Can’t play this", Names.refusal(e, host.device))
            }
        }
    }

    /** By an admin. Asking again would only be refused. */
    private fun stopped() {
        ticking?.cancel()
        exo.stop()
        exo.clearMediaItems()
        fail("Playback was stopped", "An admin stopped it from the Lex dashboard.", false)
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
            opening = scope.launch { trying { start(it, lost, askedFile) } }
        } else {
            stage = Stage.Starting
            lost = here
            replan(fresh = true)
        }
    }

    private fun renewable(): Boolean {
        val clock = SystemClock.elapsedRealtime()
        if (renewed > 0 && clock - renewed < 30_000) return false
        renewed = clock
        return true
    }

    private fun stuck() = stumbled?.let { abs(it - here) < 2 } == true

    /**
     * Lex is gone, or the network is. Tries until it is back, as nobody should have to.
     * @param away whether that is certain
     * @param plan whether Lex still has to say how it sends the film
     */
    private fun reconnect(away: Boolean = false, again: Boolean = false, plan: Boolean = false) {
        if (reconnecting?.isActive == true && !again) return
        reconnecting?.cancel()
        val since = SystemClock.elapsedRealtime()
        reconnecting = scope.launch {
            var gone = away
            try {
                graph.api.awaitServer {
                    gone = true
                    if (SystemClock.elapsedRealtime() - since > 1000) offline = true
                }
            } catch (e: Stranger) {
                lost = here
                exo.stop()
                return@launch fail("Can’t reach your server", e.plainly())
            }
            offline = false
            stumbled = if (gone) null else here
            Log.i(TAG, "connected again")
            if (plan || now == null || exo.currentMediaItem == null) retry()
            else {
                // It may still wait for an answer that got lost with the network.
                exo.stop()
                exo.prepare()
            }
        }
    }

    /** Whether Lex can be asked. Not when something else is in its place. */
    private suspend fun reachable() = try { graph.api.answers() } catch (_: Stranger) { false }

    /** The film is late. The player tries a few times before it says so, and this finds out sooner whether Lex is there. */
    private fun doubt(clock: Long) {
        waiting = clock
        scope.launch { if (!reachable() && buffering) reconnect(away = true) }
    }

    override fun onPlayerError(error: PlaybackException) {
        val n = now ?: return
        val trouble = Trouble.of(error)
        Log.w(TAG, "${error.errorCodeName}: $trouble", error)
        lost = position() / 1000.0
        if (local) return another(true)
        when (trouble) {
            Trouble.Stopped -> stopped()
            Trouble.Busy -> { stage = Stage.Starting; replan() }
            Trouble.Expired, Trouble.Forbidden, Trouble.Missing ->
                if (renewable()) replan(fresh = true)
                else if (trouble == Trouble.Forbidden) fail("Too large to stream away from home", "This file is over the server’s limit. Try a lower quality.")
                else if (trouble == Trouble.Missing) fail("Can’t find the video", "Its file is gone, or the drive it’s on isn’t connected.")
                else another(false)
            Trouble.Away -> if (stuck()) another(false) else reconnect()
            Trouble.Unplayable -> another(error.errorCode in 3000..4999)
        }
    }

    private fun another(format: Boolean) {
        val n = now ?: return
        if (local) {
            // Lex may have another way to send it.
            stage = Stage.Starting
            opening = scope.launch {
                if (reachable()) replan(fresh = true)
                else fail("Can’t play this download", "This ${host.device} can’t play the file by itself, and your Lex server can’t be reached to convert it.")
            }
            return
        }
        if (planner.another(n.plan)) replan()
        else fail("Can’t play this", if (format) "This ${host.device} can’t play the file, and Lex couldn’t convert it." else "Something went wrong while loading the video.")
    }

    // From the player

    override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) { playing = playWhenReady }

    override fun onPlaybackStateChanged(state: Int) {
        buffering = state == Player.STATE_BUFFERING
        waiting = SystemClock.elapsedRealtime()
        if (state == Player.STATE_READY) {
            lost = null
            if (duration <= 0 && exo.duration != C.TIME_UNSET) duration = exo.duration / 1000.0
            reconnecting?.cancel()
            offline = false
        }
        if (state == Player.STATE_ENDED && stage == Stage.On && !scrubbing) ended()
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
        // Lex counts only time between two reports that say it was playing.
        val at = position() / 1000.0
        val told = n.reported(at)
        if (n.plan.local) return keep(n, told, over = ended)
        val session = n.plan.sessionId
        // Held back near the end of a part, it would look stuck to Lex.
        reports.progress(exo.progress(n, told, paused = !ended && !exo.playWhenReady || told < at)) {
            // An answer to an earlier session, or to a film that is over, says nothing about this one.
            if (now !== n || stage != Stage.On || n.plan.sessionId != session) return@progress
            if (it is Refusal && it.code == 410) stopped()
            else if (it is Refusal && it.code == 404 && renewable()) replan(fresh = true)
        }
    }

    fun release() {
        leave()
        network.close()
        exo.release()
    }

    companion object {
        const val TAG = "LexPlayer"
        private const val TICK = 250L
        private const val BEAT = 10_000L
        private const val PATIENCE = 3000L
        private const val MINUTE = 60_000L
        /** In seconds. As minWatchedToMark and MinResume in Lex's sessions.go. */
        private const val ENOUGH = 30.0
    }
}
