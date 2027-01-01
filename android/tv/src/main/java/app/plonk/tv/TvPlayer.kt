package app.plonk.tv

import android.app.ActivityManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.SurfaceView
import androidx.annotation.OptIn
import androidx.compose.runtime.snapshots.ObserverHandle
import androidx.compose.runtime.snapshots.Snapshot
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.ui.AspectRatioFrameLayout
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.Countdown
import io.github.mynamearnav.lex.player.DeviceCaps
import io.github.mynamearnav.lex.player.Host
import io.github.mynamearnav.lex.player.Moments
import io.github.mynamearnav.lex.player.Now
import io.github.mynamearnav.lex.player.Pilot
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Reports
import io.github.mynamearnav.lex.player.Stage
import io.github.mynamearnav.lex.player.partAfter
import io.github.mynamearnav.lex.player.partial
import io.github.mynamearnav.lex.player.text.ShiftedText
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlin.concurrent.thread
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.abs

/**
 * The TV's side of the player that it shares with the phone ([Playback] in core): the remote, the
 * screensaver, night mode, and asking whether someone is still there. There is a player only while
 * there is something to play, so an idle TV keeps its memory.
 */
@OptIn(UnstableApi::class)
object TvPlayer {
    const val TAG = "LexTV"

    /** What shows it. */
    interface Screen {
        /** Something changed. */
        fun refresh()
        fun close()
    }

    /** In one word, for the controls. */
    enum class State { WAITING, PLAYING, PAUSED, FAILED }

    /** Asked over the paused film. Without an answer, playback ends. */
    enum class Question { STILL_WATCHING, SLEEP }

    /** What was paused when the screensaver came on, and where in seconds. */
    class Dozed(val item: Item, val file: Long, val at: Double)

    /** How long the player's screen may be hidden before playback ends. */
    private const val HIDDEN_MS = 3000L
    /** How long the screen waits for Lex's answer. Drawing it holds up everything else for as long on a TV. */
    private const val ENTER_MS = 250L
    private const val ANSWER_MS = 5 * 60_000L
    private const val SLEEP_ANSWER_MS = 60_000L
    /** How long the next film has been on before the question comes. */
    private const val ASK_MS = 8000L

    private val main = Handler(Looper.getMainLooper())
    private lateinit var app: Context
    private lateinit var graph: Graph
    lateinit var settings: Settings
        private set
    private val reports by lazy { Reports(graph) }
    private val attention = Attention()
    private var on: On? = null
    private var screen: Screen? = null
    /** Whether the TV's screensaver is on. */
    private var dreaming = false
    var dozed: Dozed? = null
        private set
    var question: Question? = null
        private set
    /** When the sleep timer ends, on the clock of [SystemClock.elapsedRealtime], or 0. It stays set when something else is played. */
    private var sleepAt = 0L
    /** How the picture fills the screen: an AspectRatioFrameLayout.ResizeMode. */
    var picture = AspectRatioFrameLayout.RESIZE_MODE_FIT
    /** The film's position when subtitles that were turned on for a moment go off again, or -1. */
    private var peekUntil = -1L
    private var pausedAt = 0L
    private var pausedPosition = 0L

    /** Whether the player's screen is still to come. */
    private var entering = false
    private val enter = Runnable {
        entering = false
        app.startActivity(Intent(app, PlayerActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION))
    }
    private val hidden = Runnable { if (screen == null) stop() }
    private val unanswered = Runnable { stop() }
    private val sleep = object : Runnable {
        override fun run() {
            val p = playback
            // The next film is still on its way. It would play all night.
            if (p != null && p.stage != Stage.On && p.stage !is Stage.Failed) {
                main.postDelayed(this, 1000)
                return
            }
            sleepAt = 0
            if (p?.exo?.playWhenReady == true) ask(Question.SLEEP)
        }
    }
    private val stillThere = object : Runnable {
        override fun run() {
            val p = playback ?: return
            if (p.stage == Stage.On && !p.buffering) ask(Question.STILL_WATCHING) else main.postDelayed(this, ASK_MS)
        }
    }

    /** Null while nothing is on. */
    val playback: Playback? get() = on?.playback
    val exo: ExoPlayer? get() = on?.exo
    val stats: Stats? get() = on?.stats
    /** What someone chose for Lex. */
    val prefs: Preferences get() = graph.preferences.current.value

    /** Every screen calls this first: Android may open any of them in a new process. */
    fun load(c: Context) {
        if (::app.isInitialized) return
        app = c.applicationContext
        graph = c.graph
        settings = Settings(app) { prefs }
        graph.ending = {
            stop()
            reports.sent()
        }
        // Asking the decoders takes a TV long enough to notice. The first film needn't wait for it.
        thread(name = "decoders") { DeviceCaps(app).forLex() }
        app.registerReceiver(object : BroadcastReceiver() {
            override fun onReceive(c: Context, i: Intent) { dreaming = i.action == Intent.ACTION_DREAMING_STARTED }
        }, IntentFilter(Intent.ACTION_DREAMING_STARTED).apply { addAction(Intent.ACTION_DREAMING_STOPPED) })
    }

    /** The player for as long as something is on, also from one title to the next. */
    private class On : Host, Player.Listener {
        val sound = Sound().apply { set(settings.night, settings.voices) }
        val stats = Stats()
        override val shift = object : ShiftedText(app) {
            override fun buildAudioSink(context: Context, floats: Boolean, speeds: Boolean): AudioSink = sound.sink(context, floats, speeds)
        }.apply { setEnableDecoderFallback(true) }
        override val exo: ExoPlayer = ExoPlayer.Builder(app)
            .setRenderersFactory(shift)
            // Media3 would buffer up to 130 MB, more than a TV's heap may hold.
            .setLoadControl(DefaultLoadControl.Builder().setTargetBufferBytes(minOf(app.getSystemService(ActivityManager::class.java).memoryClass / 3 * 1024 * 1024, DefaultLoadControl.DEFAULT_VIDEO_BUFFER_SIZE)).build())
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .build()
        override val device = "TV"
        override val choices = settings
        /** Runs while the screen says what comes next. */
        var countdown: Countdown? = null
        // The remote's screen offers to skip parts, and shows what comes next.
        override val pilot = object : Pilot {
            override val goesOn get() = prefs.autoplayNext
            override fun pass(t: Double, passed: Double, moments: Moments, next: Item?, stay: Boolean): Pilot.Move? =
                if (next != null && !stay && countdown?.pass(passed) == true) Pilot.Move.Next else null
            override fun touched() = this@TvPlayer.attention.touched(SystemClock.elapsedRealtime())
            override fun startOver(onItsOwn: Boolean) {
                countdown = null
                main.removeCallbacks(stillThere)
                if (onItsOwn && attention.movedOn(SystemClock.elapsedRealtime())) main.postDelayed(stillThere, ASK_MS)
            }
        }
        private val scope = MainScope()
        private var began = 0L
        /** Compose may say so on any thread. */
        private val told = AtomicBoolean()
        /** Compose's state tells its own screens about changes. This tells the TV's, once for all that change together. */
        private val changes: ObserverHandle = Snapshot.registerGlobalWriteObserver {
            if (told.compareAndSet(false, true)) main.post(::changed)
        }
        val playback = Playback(app, graph, this, reports, scope)

        init {
            exo.addListener(this)
            exo.addAnalyticsListener(stats)
            playback.onClosed = ::gone
        }

        private fun changed() {
            told.set(false)
            Snapshot.sendApplyNotifications()
            if (on !== this) return
            // At the end, with nothing that follows, there is nothing left to show.
            if (playback.stage == Stage.Ended) return stop()
            screen?.refresh()
        }

        override fun loaded(now: Now, again: Boolean) {
            began = SystemClock.elapsedRealtime()
            stats.reset()
            peekUntil = -1
            if (!again) pausedAt = 0
            if (entering) {
                main.removeCallbacks(enter)
                enter.run()
            }
        }

        override fun onRenderedFirstFrame() {
            Log.i(TAG, "result: item ${playback.now?.item?.id}, first frame: ${SystemClock.elapsedRealtime() - began} ms, ${stats.decoder}")
        }

        override fun onPlayWhenReadyChanged(play: Boolean, reason: Int) {
            if (play) {
                answered()
                pausedAt = 0
            } else {
                pausedAt = SystemClock.elapsedRealtime()
                pausedPosition = exo.currentPosition
            }
        }

        override fun onEvents(player: Player, events: Player.Events) { screen?.refresh() }

        fun release() {
            changes.dispose()
            playback.release()
            scope.cancel()
        }
    }

    // Starting and stopping

    /** @param from seconds, or null to go on where someone stopped */
    fun open(item: Item, from: Double?, file: Long = 0, paused: Boolean = false) {
        dozed = null
        touched()
        answered()
        // They may have changed since on a phone, and the TV's app can stay open for weeks.
        graph.scope.launch { graph.me() }
        val o = on ?: On().also { on = it }
        o.playback.open(item, from, file, play = !paused)
        if (screen != null || entering) return
        entering = true
        main.postDelayed(enter, ENTER_MS)
    }

    /** Someone left the app before the player's screen came. */
    fun left() { if (entering) stop() }

    fun stop() {
        val p = playback ?: return
        val n = p.now
        if (n != null) {
            Log.i(TAG, "stopped: item ${n.item.id} at ${p.here.toInt()} s, dropped ${Stats.dropped(p.exo)}")
            if (dreaming && p.stage == Stage.On) dozed = Dozed(n.item, n.file.id, p.here)
        }
        p.close()
    }

    /** Playback ended: by [stop], or because someone signed out. */
    private fun gone() {
        val o = on ?: return
        on = null
        entering = false
        for (r in listOf(enter, hidden, stillThere)) main.removeCallbacks(r)
        answered()
        picture = AspectRatioFrameLayout.RESIZE_MODE_FIT
        peekUntil = -1
        o.release()
        screen?.close()
    }

    fun show(s: Screen, surface: SurfaceView) {
        main.removeCallbacks(hidden)
        screen = s
        exo?.setVideoSurfaceView(surface)
    }

    /** The screen went away: someone left, or another screen came over it for a moment. */
    fun hide(s: Screen, surface: SurfaceView) {
        if (screen !== s) return
        screen = null
        val p = playback ?: return
        p.pause()
        p.exo.clearVideoSurfaceView(surface)
        p.report()
        // Whoever leaves while something is being prepared doesn't want it to come up later.
        if (p.stage != Stage.On || p.changing) stop() else main.postDelayed(hidden, HIDDEN_MS)
    }

    // Playing

    fun state(): State {
        val p = playback ?: return State.WAITING
        return when (p.stage) {
            is Stage.Failed -> State.FAILED
            Stage.On -> if (!p.playing) State.PAUSED else if (p.exo.isPlaying) State.PLAYING else State.WAITING
            else -> State.WAITING
        }
    }

    /** Someone is there. */
    fun touched() = attention.touched(SystemClock.elapsedRealtime())

    /** After a long break it goes back a little, to pick up the thread. */
    fun play() {
        val p = playback ?: return
        answered()
        val back = if (pausedAt == 0L) 0 else rewind(SystemClock.elapsedRealtime() - pausedAt)
        val moved = abs(p.exo.currentPosition - pausedPosition) > 1000
        pausedAt = 0
        if (back > 0 && !moved && p.stage == Stage.On) p.skip(-back)
        p.play()
    }

    fun pause() { playback?.pause() }

    /** Goes there because someone wants to. In milliseconds. */
    fun seek(ms: Long) { playback?.seek(ms / 1000.0) }

    /** Goes there by itself, which doesn't mean that anybody is there. */
    fun jump(ms: Long) { playback?.takeIf { it.stage == Stage.On }?.exo?.seekTo(ms) }

    /** In milliseconds, also before the player has the film. */
    fun position(): Long = playback?.let { if (it.stage == Stage.On) it.position() else (it.here * 1000).toLong() } ?: 0
    /** In milliseconds, or 0 when unknown. */
    fun duration(): Long = playback?.let { (it.duration * 1000).toLong() } ?: 0
    /** How long until it is over, at the current speed. */
    fun remaining(): Long = playback?.let { ((duration() - position()) / it.speed).toLong() } ?: 0

    /** What follows by itself, or null. */
    fun next(): Item? = playback?.takeIf { !it.sleep.atEnd }?.now?.let { n -> n.next.takeIf { n.detail.partAfter(n.file) == null } }

    /** Counts down to what comes next, or stops counting. @param seconds 0 to go on at once */
    fun countDown(count: Boolean, seconds: Int = prefs.countdown) {
        val o = on ?: return
        if (!count || !prefs.autoplayNext) o.countdown = null else if (o.countdown == null) o.countdown = Countdown(seconds)
    }

    /** How many seconds are left of that, or -1 when the next one doesn't start by itself. */
    fun counted(): Double = on?.countdown?.left ?: -1.0

    /** For the remote's next and previous keys: to the next episode, or else through chapters. */
    fun skip(by: Int, chapters: List<Chapter>) {
        if (by > 0 && playback?.now?.next != null) return playback!!.next()
        val to = Chapter.beside(chapters, position(), by)
        if (to >= 0) seek(to)
    }

    // Stopping by itself

    private fun ask(q: Question) {
        val p = playback?.takeIf { it.stage == Stage.On } ?: return
        question = q
        p.pause()
        main.removeCallbacks(unanswered)
        main.postDelayed(unanswered, if (q == Question.SLEEP) SLEEP_ANSWER_MS else ANSWER_MS)
        screen?.refresh()
    }

    private fun answered() {
        question = null
        main.removeCallbacks(unanswered)
    }

    /** @param minutes 0 turns the timer off */
    fun setSleep(minutes: Int) {
        playback?.sleep?.off()
        main.removeCallbacks(sleep)
        sleepAt = if (minutes == 0) 0 else SystemClock.elapsedRealtime() + minutes * 60_000L
        if (minutes > 0) main.postDelayed(sleep, minutes * 60_000L)
    }

    fun sleepAtEnd() = playback?.sleep?.atEnd == true

    fun setSleepAtEnd() {
        setSleep(0)
        playback?.sleep?.endOfTitle()
    }

    /** How long until the sleep timer ends, or -1 if it is off. */
    fun sleepIn(): Long = if (sleepAt == 0L) -1 else maxOf(0, sleepAt - SystemClock.elapsedRealtime())

    // Sound and subtitles

    /** Night mode or clearer voices were turned on or off. */
    fun applySound() {
        val o = on ?: return
        val was = o.sound.changes()
        o.sound.set(settings.night, settings.voices)
        if (was == o.sound.changes() || !(if (was) o.sound.direct() else o.stats.undecoded)) return
        // The player only decides at the start of a track whether to decode it.
        val now = o.exo.trackSelectionParameters
        if (C.TRACK_TYPE_AUDIO in now.disabledTrackTypes) return
        o.exo.trackSelectionParameters = now.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_AUDIO, true).build()
        o.exo.trackSelectionParameters = now
    }

    /** Those Lex or the TV can show, with the TV's own language first. */
    fun subtitles(): List<Stream> = ordered(playback?.readable().orEmpty())
    /** Whether the server makes a smaller version for a slow connection. */
    val converts get() = graph.preferences.caps.value.transcode
    fun sounds(): List<Stream> = ordered(playback?.now?.file?.audio.orEmpty())

    private fun ordered(all: List<Stream>): List<Stream> {
        val own = Languages.toLex(Locale.getDefault().language)
        return all.sortedBy { it.language != own }
    }

    /** Someone went back to hear something again: shows subtitles until the film is back at this position. */
    fun peek(until: Long) {
        val p = playback ?: return
        val n = p.now ?: return
        if (peekUntil >= 0 || p.tracks.subtitle != null) return
        val best = transcript(p.readable().filter(n.plan::shows), p.tracks.audio?.language.orEmpty(), Languages.toLex(Locale.getDefault().language)) ?: return
        peekUntil = until
        p.tracks.peek(best)
    }

    /** Ends that when the film gets there, or when someone went much further back. */
    fun checkPeek() {
        if (peekUntil < 0) return
        val at = position()
        if (at <= peekUntil && at >= peekUntil - 60_000) return
        peekUntil = -1
        playback?.tracks?.endPeek()
    }
}

/** How many seconds to go back after a break of so many milliseconds. */
internal fun rewind(away: Long) = if (away < 60_000) 0 else if (away < 600_000) 5 else 10

/** The subtitles that say what is [spoken], or else the same in the TV's language. Null if none would help. */
internal fun transcript(all: List<Stream>, spoken: String, tv: String): Stream? {
    fun known(l: String) = l.isNotEmpty() && l != "und"
    fun fits(s: Stream) = if (s.partial) 0 else if (known(s.language) && s.language == spoken) 3 else if (known(s.language) && s.language == tv) 2 else if (!known(s.language)) 1 else 0
    return all.filter { fits(it) > 0 }.maxByOrNull(::fits)
}
