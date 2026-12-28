package io.github.mynamearnav.lex.player

import android.app.ActivityManager
import android.app.PendingIntent
import android.content.Intent
import android.os.Binder
import android.os.IBinder
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.datasource.HttpDataSource
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import androidx.media3.session.CommandButton
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.text.ShiftedText
import io.github.mynamearnav.lex.player.text.StyledText
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel

/**
 * Keeps the player, so that playback doesn't depend on a screen, and tells Android about it: the
 * notification, the lock screen, headset buttons. The player's screen binds to it and uses [Playback] directly.
 */
@OptIn(UnstableApi::class)
class PlaybackService : MediaSessionService() {
    private val scope = MainScope()
    private lateinit var playback: Playback
    private lateinit var session: MediaSession
    private lateinit var reports: Reports

    inner class Local(val playback: Playback) : Binder()

    override fun onCreate() {
        super.onCreate()
        val shift = ShiftedText(this).apply { setEnableDecoderFallback(true) }
        // Media3 would buffer up to 130 MB, which is more than some phones let an app have.
        val room = minOf(getSystemService(ActivityManager::class.java).memoryClass / 3 * 1024 * 1024, DefaultLoadControl.DEFAULT_VIDEO_BUFFER_SIZE)
        val exo = ExoPlayer.Builder(this)
            .setRenderersFactory(shift)
            // What was just seen is kept, so that skipping back is instant.
            .setLoadControl(DefaultLoadControl.Builder().setTargetBufferBytes(room).setBackBuffer(15_000, true).build())
            .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .build()
        reports = Reports(graph)
        val data = OkHttpDataSource.Factory(graph.http)
        playback = Playback(this, graph, exo, shift, reports, scope) {
            // One for each film, as it keeps the styles and fonts of its subtitles.
            val styled = StyledText()
            DefaultMediaSourceFactory(data, styled).setSubtitleParserFactory(styled).setLoadErrorHandlingPolicy(Refused)
        }
        val screen = PendingIntent.getActivity(this, 0, Intent(this, PlayerActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        session = MediaSession.Builder(this, Remote(exo, playback)).setSessionActivity(screen).build()
        playback.onItem = { session.setMediaButtonPreferences(buttons()) }
        addSession(session)
        graph.ending = {
            playback.close()
            reports.sent()
        }
    }

    private fun buttons(): List<CommandButton> {
        val p = graph.preferences.current.value
        val back = when (p.skipBack) { 5 -> CommandButton.ICON_SKIP_BACK_5; 10 -> CommandButton.ICON_SKIP_BACK_10; 15 -> CommandButton.ICON_SKIP_BACK_15; 30 -> CommandButton.ICON_SKIP_BACK_30; else -> CommandButton.ICON_SKIP_BACK }
        val forward = when (p.skipForward) { 5 -> CommandButton.ICON_SKIP_FORWARD_5; 10 -> CommandButton.ICON_SKIP_FORWARD_10; 15 -> CommandButton.ICON_SKIP_FORWARD_15; 30 -> CommandButton.ICON_SKIP_FORWARD_30; else -> CommandButton.ICON_SKIP_FORWARD }
        return listOfNotNull(
            CommandButton.Builder(back).setPlayerCommand(Player.COMMAND_SEEK_BACK).setDisplayName("Back ${p.skipBack} seconds").setSlots(CommandButton.SLOT_BACK).build(),
            CommandButton.Builder(forward).setPlayerCommand(Player.COMMAND_SEEK_FORWARD).setDisplayName("Forward ${p.skipForward} seconds").setSlots(CommandButton.SLOT_FORWARD).build(),
            if (playback.now?.next == null) null
            else CommandButton.Builder(CommandButton.ICON_NEXT).setPlayerCommand(Player.COMMAND_SEEK_TO_NEXT).setDisplayName("Next episode").setSlots(CommandButton.SLOT_FORWARD_SECONDARY, CommandButton.SLOT_OVERFLOW).build(),
        )
    }

    override fun onBind(intent: Intent?): IBinder? {
        val theirs = super.onBind(intent)
        return if (intent?.action == LOCAL) Local(playback) else theirs
    }

    override fun onGetSession(info: MediaSession.ControllerInfo) = session

    /** Swiped away in the overview. Lex itself may go there while the film stays in picture-in-picture. */
    override fun onTaskRemoved(rootIntent: Intent?) {
        if (rootIntent?.component?.className != PlayerActivity::class.java.name) return
        playback.close()
        stopSelf()
    }

    override fun onDestroy() {
        graph.ending = {}
        session.release()
        playback.release()
        reports.close()
        scope.cancel()
        super.onDestroy()
    }

    /** The player as Android sees it: its next is the next episode, and it skips as far as someone likes. */
    private inner class Remote(player: Player, private val playback: Playback) : ForwardingPlayer(player) {
        private val hasNext get() = playback.now?.next != null

        override fun getAvailableCommands(): Player.Commands = super.getAvailableCommands().buildUpon()
            .addIf(Player.COMMAND_SEEK_TO_NEXT, hasNext).addIf(Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM, hasNext).build()

        override fun isCommandAvailable(command: Int) = availableCommands.contains(command)
        override fun hasNextMediaItem() = hasNext
        override fun seekToNext() = playback.next()
        override fun seekToNextMediaItem() = playback.next()
        override fun getSeekBackIncrement() = graph.preferences.current.value.skipBack * 1000L
        override fun getSeekForwardIncrement() = graph.preferences.current.value.skipForward * 1000L
        override fun seekBack() = playback.skip(-graph.preferences.current.value.skipBack)
        override fun seekForward() = playback.skip(graph.preferences.current.value.skipForward)
        override fun seekTo(positionMs: Long) = playback.seek(if (positionMs == C.TIME_UNSET) 0.0 else positionMs / 1000.0)
        override fun seekTo(mediaItemIndex: Int, positionMs: Long) = seekTo(positionMs)
        override fun seekToDefaultPosition() = playback.seek(0.0)
        override fun seekToDefaultPosition(mediaItemIndex: Int) = playback.seek(0.0)
        override fun seekToPrevious() = playback.seek(0.0)
        override fun seekToPreviousMediaItem() = playback.seek(0.0)
        override fun play() = playback.play()
        override fun pause() = playback.pause()
        override fun setPlayWhenReady(playWhenReady: Boolean) = if (playWhenReady) playback.play() else playback.pause()
        override fun stop() = playback.close()
    }

    companion object {
        const val LOCAL = "io.github.mynamearnav.lex.PLAYER"
    }
}

/** Asking again doesn't help when Lex refuses. A new plan may, so the player should say so at once. */
@OptIn(UnstableApi::class)
private object Refused : DefaultLoadErrorHandlingPolicy() {
    override fun getRetryDelayMsFor(info: LoadErrorHandlingPolicy.LoadErrorInfo): Long =
        if ((info.exception as? HttpDataSource.InvalidResponseCodeException)?.responseCode in 400..499) C.TIME_UNSET else super.getRetryDelayMsFor(info)
}
