package io.github.mynamearnav.lex.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.MediaMetadata
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.FileDataSource
import androidx.media3.datasource.HttpDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.text.ShiftedText
import io.github.mynamearnav.lex.player.text.StyledText

/** Whoever has a [Playback]: the phone's service, or the TV. What each of them does in its own way is in here. */
interface Host {
    /** Made with [shift]. [Playback.release] ends it. */
    val exo: ExoPlayer
    val shift: ShiftedText
    /** What someone holds or looks at, for sentences: phone or TV. */
    val device: String
    val choices: Choices
    val pilot: Pilot
    /** Whether a seek bar shows small pictures of the film. */
    val previews: Boolean get() = false

    /** What the notification and the lock screen say. */
    fun metadata(now: Now): MediaMetadata = MediaMetadata.EMPTY
    /** The player has a film. @param again whether it is the one from before, sent another way */
    fun loaded(now: Now, again: Boolean) {}
}

/** Which sound and subtitles someone wants, and for how much of what they watch a choice counts. */
interface Choices {
    fun wishes(item: Item): Wishes
    /** Someone picked [track] among [all]. @return what they want from now on */
    fun heard(item: Item, before: Wishes, track: Stream, all: List<Stream>): Wishes
    /** Someone picked [track], or null for none, in place of [shown]. */
    fun read(item: Item, before: Wishes, track: Stream?, shown: Stream?): Wishes
    /** Someone moved the subtitles. */
    fun shifted(item: Item, before: Wishes, ms: Long): Wishes
}

/** What playback does without being asked. */
interface Pilot {
    sealed interface Move {
        /** @param to in seconds */
        data class Jump(val to: Double, val words: String) : Move
        data object Next : Move
    }

    val upNext: UpNext? get() = null
    /** Asks whether someone is still there, instead of playing on. */
    val asks: Boolean get() = false
    /** Someone said no to what comes next. */
    val declined: Boolean get() = false
    /** Whether the next title starts when one is over. */
    val goesOn: Boolean

    /** Someone is there. */
    fun touched() {}
    fun introSkipped() {}
    fun decline() {}
    /** For a new title. @param onItsOwn whether nobody asked for it */
    fun startOver(onItsOwn: Boolean = false) {}
    /** @return whether to go on with the next title. If not, it asks first. */
    fun mayGoOn(): Boolean = true

    /**
     * To be called over and over while the film plays.
     * @param t where it is, and [passed] the time since the last call, in seconds
     * @param stay whether it is to end with this title
     */
    fun pass(t: Double, passed: Double, moments: Moments, next: Item?, stay: Boolean): Move? = null
}

/** Reads films from Lex, or from this phone if they are [local]. A new one for each film, as it keeps the styles and fonts of its subtitles. */
@OptIn(UnstableApi::class)
internal fun Graph.source(local: Boolean): MediaSource.Factory {
    val styled = StyledText()
    return DefaultMediaSourceFactory(if (local) FileDataSource.Factory() else OkHttpDataSource.Factory(http), styled).setSubtitleParserFactory(styled).setLoadErrorHandlingPolicy(Refused)
}

/** Asking again doesn't help when Lex refuses. A new plan may, so the player should say so at once. */
@OptIn(UnstableApi::class)
private object Refused : DefaultLoadErrorHandlingPolicy() {
    override fun getRetryDelayMsFor(info: LoadErrorHandlingPolicy.LoadErrorInfo): Long =
        if ((info.exception as? HttpDataSource.InvalidResponseCodeException)?.responseCode in 400..499) C.TIME_UNSET else super.getRetryDelayMsFor(info)
}
