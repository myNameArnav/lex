package io.github.mynamearnav.lex.player

import android.util.Log
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.TrackSelectionParameters
import androidx.media3.common.Tracks
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.Stream
import io.github.mynamearnav.lex.player.text.ShiftedText
import io.github.mynamearnav.lex.player.text.SubtitleFile
import io.github.mynamearnav.lex.player.text.SubtitleLoader
import io.github.mynamearnav.lex.player.text.fetchable
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Which sound and subtitles are on.
 *
 * A file that plays as it is has all its tracks in the player. Subtitles beside it, and all of them
 * when Lex repackages the film, are fetched from Lex and shown here, without touching the film.
 */
@OptIn(UnstableApi::class)
class TrackControl(private val exo: ExoPlayer, private val shift: ShiftedText, private val loader: SubtitleLoader, private val scope: CoroutineScope, private val position: () -> Long) {
    /** What is heard and read, as streams of the file. */
    var audio by mutableStateOf<Stream?>(null)
        private set
    var subtitle by mutableStateOf<Stream?>(null)
        private set
    /** On for a moment, for someone who went back to hear something again. [subtitle] knows nothing of it. */
    private var peeking: Stream? = null
    private val reading get() = peeking ?: subtitle
    /** The text or pictures on screen. Styled lines are in here too, see StyledText.line. */
    var cues by mutableStateOf<List<Cue>>(emptyList())
        private set
    /** Lex is still getting the first lines. */
    var fetching by mutableStateOf(false)
        private set
    var failed by mutableStateOf(false)
        private set
    /** How much later than the file says subtitles show, in milliseconds. */
    var offset by mutableLongStateOf(0L)
        private set

    private var file: MediaFile? = null
    private var hls = false
    private var burned = false
    private var job: Job? = null

    /** Before the player gets a film. */
    fun prepare(file: MediaFile, plan: Plan, audio: Stream?, subtitle: Stream?) {
        this.file = file
        hls = plan.hls
        burned = plan.burnSubs
        this.audio = audio
        exo.trackSelectionParameters = TrackSelectionParameters.Builder()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true)
            .setPreferredAudioLanguage(audio?.language?.takeIf { it.isNotEmpty() }?.let(Languages::toTag))
            .build()
        show(subtitle)
    }

    fun clear() {
        job?.cancel()
        file = null
        audio = null
        subtitle = null
        peeking = null
        cues = emptyList()
        fetching = false
        failed = false
    }

    fun shift(ms: Long) {
        offset = ms
        shift.shift = ms
    }

    /** Whether the player has this one itself. */
    private fun own(s: Stream) = !hls && !s.external

    fun hear(s: Stream) {
        audio = s
        apply(exo.currentTracks)
    }

    fun show(s: Stream?) {
        peeking = null
        subtitle = s
        read()
    }

    /** Shows [s] until [endPeek], if nothing is on. */
    fun peek(s: Stream) {
        if (reading != null || burned) return
        peeking = s
        read()
    }

    fun endPeek() {
        if (peeking == null) return
        peeking = null
        read()
    }

    private fun read() {
        val s = reading
        job?.cancel()
        cues = emptyList()
        failed = false
        fetching = false
        apply(exo.currentTracks)
        Log.i(Playback.TAG, "subtitles: ${s?.index} ${s?.codec.orEmpty()} ${s?.language.orEmpty()}")
        val file = file
        if (s == null || file == null || own(s) || burned || !s.fetchable) return
        fetching = true
        job = scope.launch {
            var show: Job? = null
            try {
                loader.load(file, s).collect {
                    fetching = false
                    show?.cancel()
                    show = launch { follow(it) }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                Log.w(Playback.TAG, "no subtitles", e)
                fetching = false
                if (peeking != null) peeking = null
                else if (show == null) {
                    failed = true
                    subtitle = null
                }
            }
        }
    }

    private suspend fun follow(f: SubtitleFile) {
        while (true) {
            cues = f.at(position() - offset)
            delay(if (exo.isPlaying) 40 else 150)
        }
    }

    /** From the player, for the tracks it shows itself. */
    fun onCues(all: List<Cue>) { if (reading?.let(::own) == true) cues = all }

    /** The player only knows its tracks once it has read the start of the file, and then may have picked others. */
    fun apply(tracks: Tracks) {
        val file = file ?: return
        if (hls || tracks.isEmpty) return
        val sounds = groups(tracks, C.TRACK_TYPE_AUDIO)
        val texts = groups(tracks, C.TRACK_TYPE_TEXT)
        val sound = find(sounds, file.audio, audio)
        val text = reading?.takeIf(::own)?.let { find(texts, file.subtitles.orEmpty().filter { s -> !s.external }, it) }
        val now = exo.trackSelectionParameters
        val next = now.buildUpon()
            .clearOverridesOfType(C.TRACK_TYPE_AUDIO).clearOverridesOfType(C.TRACK_TYPE_TEXT)
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, text == null)
            .apply { listOfNotNull(sound, text).forEach { setOverrideForType(TrackSelectionOverride(it.mediaTrackGroup, 0)) } }
            .build()
        if (next != now) exo.trackSelectionParameters = next
    }

    private fun groups(tracks: Tracks, type: Int) = tracks.groups.filter { it.type == type && it.getTrackFormat(0).sampleMimeType != MimeTypes.APPLICATION_CEA608 }

    private fun find(groups: List<Tracks.Group>, streams: List<Stream>, wanted: Stream?): Tracks.Group? {
        if (wanted == null) return null
        val names = TrackChoice.match(streams, groups.map { g -> g.getTrackFormat(0).let { TrackChoice.Found(it.id, it.language) } })
        return groups.getOrNull(names.indexOfFirst { it?.index == wanted.index })
    }
}
