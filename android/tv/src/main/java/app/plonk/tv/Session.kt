// Plays Lex titles in Plonk's player.
package app.plonk.tv

import FCast.V4.ErrorKind
import FCast.V4.MediaTrackType
import android.content.Context
import android.media.AudioFormat
import android.media.MediaCodecInfo.CodecProfileLevel
import android.media.MediaCodecList
import android.media.MediaFormat
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import android.util.Log
import android.widget.Toast
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.AudioCapabilities
import app.plonk.tv.fcast.Media
import io.github.mynamearnav.lex.tv.Lex
import io.github.mynamearnav.lex.tv.Refusal
import io.github.mynamearnav.lex.tv.TAG
import io.github.mynamearnav.lex.tv.objects
import io.github.mynamearnav.lex.tv.text
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale

@OptIn(UnstableApi::class)
object Session : Host {
    private const val BEAT_MS = 10_000L

    /** What is playing. */
    private class Now(val id: Long, val item: JSONObject, val file: JSONObject, val upNext: Media?, val nextId: Long, var plan: JSONObject, val chapters: List<Media.Chapter>) {
        val sid: String = plan.getString("sessionId")
        val fileId = file.getLong("id")
        var began = SystemClock.elapsedRealtime()
        var fellBack = false
        /** Its end was reported, so nothing more is. */
        var over = false
        /** The subtitles Lex sent last, and all it sent for this load. */
        var sub: JSONObject? = null
        val added = HashSet<Int>()
        val hls get() = plan.optBoolean("hls")
        fun streams(type: String) = file.optJSONObject("info")?.optJSONArray("streams").objects().filter { it.text("type") == type }
    }

    private class Ready(val detail: JSONObject, val file: JSONObject, val answer: JSONObject, val start: Double)

    /** What was paused when the screensaver came on, and where in seconds. */
    var dozed: Pair<Long, Double>? = null

    private var now: Now? = null
    /** Counts requests, so that an answer nobody waits for any more is dropped. */
    private var asked = 0
    private var advancing = false
    private var replanning = false
    private var watched: ExoPlayer? = null
    private val beat = Runnable { beat() }
    private val playback get() = App.running.playback
    /** Something on the server changed because of playback. */
    var changed: () -> Unit = {}

    // Starting

    fun play(id: Long, from: Double?, paused: Boolean, failed: (String) -> Unit) = play(id, from, false, paused, failed)

    private fun play(id: Long, from: Double?, byItself: Boolean, paused: Boolean, failed: (String) -> Unit) {
        val turn = ++asked
        dozed = null
        Lex.run({
            val d = Lex.request("GET", "/api/items/$id")
            val file = d.optJSONArray("files").objects().firstOrNull { !it.optBoolean("unreadable") } ?: throw Refusal(404, "There is no video for this title that Lex can read.")
            val start = from ?: d.getJSONObject("item").optJSONObject("userData")?.optDouble("position", 0.0) ?: 0.0
            var r = plan(id, file.getLong("id"), start, null, -1, "", "auto")
            // In a converted stream there is only one sound, so ask for the usual language.
            val usual = lex3(playback.settings.audio())
            if (usual.isNotEmpty() && r.getJSONObject("plan").optBoolean("hls")) {
                val all = file.optJSONObject("info")?.optJSONArray("streams").objects().filter { it.text("type") == "audio" }
                val picked = r.getJSONObject("plan").optInt("audio", -1)
                val better = all.firstOrNull { it.text("language") == usual }
                // If that fails, the first answer still plays.
                if (better != null && all.none { it.optInt("index") == picked && it.text("language") == usual })
                    r = runCatching { plan(id, file.getLong("id"), start, r.getJSONObject("plan").getString("sessionId"), better.getInt("index"), "", "auto") }.getOrDefault(r)
            }
            Ready(d, file, r, start)
        }, { if (turn == asked) { advancing = false; failed(Lex.say(it)) } }, if (byItself) Lex.reports else Lex.net) {
            if (turn == asked) {
                begin(it, byItself)
                if (paused) playback.exo?.pause()
            }
            else close(it.answer.getJSONObject("plan").getString("sessionId"), -1.0)
        }
    }

    /** Someone doesn't want to wait for what they asked. */
    fun cancel() { asked++ }

    private fun plan(id: Long, file: Long, start: Double, sid: String?, audio: Int, language: String, mode: String): JSONObject {
        val body = JSONObject().put("itemId", id).put("fileId", file).put("audio", audio).put("audioLang", language).put("subtitle", -1).put("start", start).put("caps", caps).put("mode", mode)
        if (sid != null) body.put("sessionId", sid)
        val r = Lex.request("POST", "/api/playback/plan", body)
        if (r.has("wait")) throw Refusal(503, "Lex is busy converting for someone else. Try again in a while.")
        return r
    }

    private fun begin(r: Ready, byItself: Boolean) {
        advancing = false
        val item = r.detail.getJSONObject("item")
        val next = r.detail.optJSONObject("next")
        now?.let(::finish)
        now = Now(item.getLong("id"), item, r.file, next?.let { media(it, "", "", 0, emptyList(), "thumb", 480) }, next?.optLong("id") ?: 0, r.answer.getJSONObject("plan"),
            chapters(r.detail, r.file))
        load(r.start, byItself)
    }

    private fun load(start: Double, byItself: Boolean) {
        val n = now ?: return
        n.added.clear()
        n.began = SystemClock.elapsedRealtime()
        Log.i(TAG, "play: item ${n.id} at ${start.toInt()} s, ${n.plan.getString("method")}${if (n.hls) " over HLS" else ""}, ${n.plan.text("videoOut")} / ${n.plan.text("audioOut")}, reasons ${n.plan.optJSONArray("reasons")}")
        playback.byItself = byItself
        val m = media(n.item, Lex.base + n.plan.getString("url"), if (n.hls) MimeTypes.APPLICATION_M3U8 else "", (start * 1000).toLong(), n.chapters, "backdrop", 960)
        playback.load(Media.Playlist(listOf(m), 0, false, true))
        watch()
        Lex.ui.removeCallbacks(beat)
        Lex.ui.postDelayed(beat, BEAT_MS)
        val wanted = n.sub ?: usualSubtitles(n)
        if (wanted != null) addSubtitles(wanted, false)
    }

    private fun media(i: JSONObject, url: String, container: String, start: Long, chapters: List<Media.Chapter>, art: String, width: Int) =
        Media(container, url, name(i), "${Lex.base}/api/items/${i.getLong("id")}/image/$art?w=$width&v=${i.optLong("updatedAt")}", start, 0, null, null, Lex.headers(), null, chapters)

    private fun name(i: JSONObject): String =
        if (i.text("kind") != "episode") i.text("title")
        else listOf(i.text("showTitle"), "S${i.optInt("season")}\u00a0E${i.optInt("episode")}", i.text("title")).filter { it.isNotEmpty() }.joinToString("  ·  ")

    /** The file's chapters, and the intro and credits Lex found itself. */
    private fun chapters(detail: JSONObject, file: JSONObject): List<Media.Chapter> {
        fun ms(o: JSONObject, k: String) = (o.optDouble(k, 0.0) * 1000).toLong()
        val found = detail.optJSONArray("segments").objects().filter { ms(it, "end") > ms(it, "start") }
        val own = file.optJSONObject("info")?.optJSONArray("chapters").objects().filter { c -> found.none { ms(c, "start") in ms(it, "start") - 1500..ms(it, "end") - 1500 } }
        return (own.map { Media.Chapter(ms(it, "start"), ms(it, "end") - ms(it, "start"), it.text("title"), null) } +
            found.map { s -> Media.Chapter(ms(s, "start"), ms(s, "end") - ms(s, "start"), s.text("kind").replaceFirstChar { it.uppercase() }, null) }).sortedBy { it.startMs() }
    }

    private fun watch() {
        val exo = playback.exo ?: return
        if (watched === exo) return
        watched = exo
        exo.addListener(object : Player.Listener {
            override fun onRenderedFirstFrame() {
                val n = now ?: return
                Log.i(TAG, "result: item ${n.id}, first frame: ${SystemClock.elapsedRealtime() - n.began} ms, ${playback.stats.decoder}")
            }
        })
    }

    // Another way to play the same thing

    /** @param audio a stream of the file, or -1 for the usual one */
    private fun replan(audio: Int, mode: String, position: Double, failed: (String) -> Unit) {
        val n = now ?: return
        val turn = ++asked
        replanning = true
        Lex.run({ plan(n.id, n.fileId, position, n.sid, audio, "", mode) }, { if (turn == asked) { replanning = false; failed(Lex.say(it)) } }, Lex.reports) {
            // If it was stopped meanwhile, the stop went to the server after this plan and closed its session.
            if (turn != asked || now !== n) return@run
            replanning = false
            n.plan = it.getJSONObject("plan")
            val exo = playback.exo ?: return@run
            val sleepy = playback.sleepAtEnd()
            val (speed, timing, playing) = Triple(exo.playbackParameters.speed, playback.timing.get(), exo.playWhenReady)
            load(position, false)
            playback.setSpeed(speed)
            playback.timing.set(timing)
            if (sleepy) playback.setSleepAtEnd(true)
            if (!playing) exo.pause()
        }
    }

    override fun subtitlesChosen() {
        now?.sub = null
        playback.notice = null
    }

    override fun fallback(f: Playback.Failure, position: Long): Boolean {
        val n = now ?: return false
        if (f.kind() != ErrorKind.UnsupportedFormat || n.hls || n.fellBack) return false
        n.fellBack = true
        Log.i(TAG, "direct play failed, asking Lex to convert")
        replan(n.plan.optInt("audio", -1), "remux", position / 1000.0) {
            Log.w(TAG, "converting is no way out: $it")
            playback.fail(f)
        }
        return true
    }

    override fun next(): Media? = now?.upNext

    override fun playNext(byItself: Boolean) {
        val n = now ?: return
        if (n.upNext == null || advancing) return
        advancing = true
        say("Starting the next episode…")
        if (byItself) {
            // First tell Lex that this one is over, then ask for the next.
            finish(n)
        }
        play(n.nextId, null, byItself, false) {
            say(null)
            Toast.makeText(App.running, it, Toast.LENGTH_LONG).show()
            // At its end there is nothing left to show.
            if (byItself) playback.stop()
        }
    }

    /** Whoever leaves while something is being prepared doesn't want it to come up later. */
    override fun hidden(): Boolean = advancing || replanning

    // Reporting to the server

    override fun moved() {
        Lex.ui.removeCallbacks(beat)
        Lex.ui.postDelayed(beat, 400)
    }

    private fun beat() {
        val n = now ?: return
        Lex.ui.postDelayed(beat, BEAT_MS)
        report(n)
    }

    private fun report(n: Now) {
        val exo = playback.exo ?: return
        if (n.over || playback.failure != null || playback.working) return
        val c = exo.videoDecoderCounters
        val stats = JSONObject().put("bufferAhead", exo.totalBufferedDuration / 1000.0).put("buffering", exo.playbackState == Player.STATE_BUFFERING)
            .put("droppedFrames", c?.droppedBufferCount ?: 0).put("totalFrames", (c?.renderedOutputBufferCount ?: 0) + (c?.droppedBufferCount ?: 0))
            .put("resolution", exo.videoFormat?.let { "${it.width}x${it.height}" }.orEmpty()).put("rate", exo.playbackParameters.speed.toDouble()).put("volume", 1)
        val body = JSONObject().put("sessionId", n.sid).put("fileId", n.fileId).put("method", n.plan.getString("method"))
            .put("position", playback.position() / 1000.0).put("paused", !exo.playWhenReady).put("stats", stats)
        Lex.reports.execute {
            val e = runCatching { Lex.request("POST", "/api/playback/progress", body, wait = 8000) }.exceptionOrNull() as? Refusal ?: return@execute
            Lex.ui.post {
                if (now !== n) return@post
                if (e.code == 410) {
                    playback.stop()
                    Toast.makeText(App.running, "Someone stopped this from the Lex dashboard.", Toast.LENGTH_LONG).show()
                } else if (e.code == 401) {
                    playback.stop()
                    Lex.signedOut()
                }
            }
        }
    }

    /** Lex counts only time spent playing towards watched, so a film's end is reported before it is closed. */
    private fun finish(n: Now) {
        if (n.over) return
        val exo = playback.exo
        if (exo != null && exo.playbackState == Player.STATE_ENDED) report(n)
        n.over = true
        close(n.sid, if (exo == null || playback.failure != null || playback.working) -1.0 else playback.position() / 1000.0)
    }

    /** @param position in seconds, or negative if it says nothing */
    private fun close(sid: String, position: Double) {
        Lex.reports.execute {
            runCatching { Lex.request("POST", "/api/playback/stop", JSONObject().put("sessionId", sid).put("position", maxOf(position, 0.0))) }
            Lex.ui.post { changed() }
        }
    }

    override fun stopped(position: Long) {
        asked++
        advancing = false
        replanning = false
        watched = null
        Lex.ui.removeCallbacks(beat)
        val n = now ?: return
        Log.i(TAG, "stopped: item ${n.id} at ${position / 1000} s, dropped ${Stats.dropped(playback.exo)}")
        if (App.running.dreaming && playback.failure == null) dozed = n.id to position / 1000.0
        finish(n)
        now = null
    }

    // Tracks

    override fun converted() = now?.hls == true

    override fun extras(type: Int): List<Host.Extra> {
        val n = now ?: return emptyList()
        if (type == MediaTrackType.Audio) {
            val playable = caps.getJSONObject("nativeAudio")
            return n.streams("audio").filter { n.hls || !playable.optBoolean(it.text("codec")) }.map { s ->
                val chosen = n.hls && n.plan.optInt("audio", -1) == s.optInt("index")
                Host.Extra(title(s), TrackNames.join(listOf(channels(s.optInt("channels")), s.text("codec").uppercase()).joinToString(" "), if (n.hls) null else "Lex converts it"), chosen) {
                    if (!chosen) {
                        playback.settings.audio(Util.normalizeLanguageCode(s.text("language").ifEmpty { "und" }), false)
                        val at = playback.position() / 1000.0
                        replan(s.getInt("index"), "auto", at) { say("Can’t switch to this sound: $it") }
                    }
                }
            }
        }
        if (type != MediaTrackType.Subtitle) return emptyList()
        return n.file.optJSONArray("subtitles").objects().filter { (n.hls || it.optBoolean("external")) && it.getInt("index") !in n.added }.map { s ->
            val words = s.optBoolean("textSub")
            Host.Extra(title(s), if (words) s.text("title") else "Pictures, which only show without conversion", false, if (!words) null else Runnable {
                playback.settings.subtitles(kindOf(s))
                addSubtitles(s, true)
            })
        }
    }

    private fun title(s: JSONObject): String {
        val tag = s.text("language")
        val name = if (tag.isEmpty() || tag == "und") "" else Locale.forLanguageTag(Util.normalizeLanguageCode(tag)).displayLanguage
        return name.ifEmpty { s.text("title").ifEmpty { "Unknown language" } }
    }

    private fun channels(n: Int) = when (n) { 1 -> "Mono"; 2 -> "Stereo"; 6 -> "5.1"; 8 -> "7.1"; else -> "$n ch" }

    private fun kindOf(s: JSONObject) = TrackNames.Text(Util.normalizeLanguageCode(s.text("language").ifEmpty { "und" }), s.optBoolean("forced"))

    /** What someone chose before, if only Lex can show it. */
    private fun usualSubtitles(n: Now): JSONObject? {
        val usual = playback.settings.subtitles() ?: return null
        val all = n.file.optJSONArray("subtitles").objects().filter { it.optBoolean("textSub") }
        if (!n.hls && all.any { !it.optBoolean("external") && TrackNames.like(listOf(kindOf(it)), usual) >= 0 }) return null
        val here = all.filter { n.hls || it.optBoolean("external") }
        return here.getOrNull(TrackNames.like(here.map(::kindOf), usual))
    }

    private fun say(s: String?) {
        playback.notice = s
        playback.refresh()
        if (s != null) Lex.ui.postDelayed({ if (playback.notice == s) { playback.notice = null; playback.refresh() } }, 8000)
    }

    /** Lex reads them out of the film, which can take a while. Then the player gets them as a file. */
    private fun addSubtitles(s: JSONObject, asked: Boolean) {
        val n = now ?: return
        val index = s.getInt("index")
        val began = n.began
        n.sub = s
        val styled = s.text("codec") in setOf("ass", "ssa") && !s.optBoolean("downloaded")
        val ext = if (styled) "ass" else "vtt"
        if (asked) {
            playback.notice = "Getting the subtitles…"
            playback.refresh()
        }
        fun wanted() = now === n && n.sub === s && n.began == began
        Thread({
            val file = File(App.running.cacheDir, "subtitles/${n.fileId}-$index-${n.file.optLong("mtime")}.$ext")
            val r = runCatching {
                file.parentFile?.mkdirs()
                file.parentFile?.listFiles()?.filter { System.currentTimeMillis() - it.lastModified() > 86_400_000 }?.forEach { it.delete() }
                val until = SystemClock.elapsedRealtime() + 5 * 60_000
                var wait = 2000L
                while (s.optBoolean("external") || !file.exists()) {
                    val c = URL("${Lex.base}/api/files/${n.fileId}/subs/$index.$ext").openConnection() as HttpURLConnection
                    c.connectTimeout = 8000
                    c.readTimeout = 60000
                    c.setRequestProperty("Authorization", "Bearer ${Lex.token}")
                    if (c.responseCode != 200) throw Refusal(c.responseCode, "error ${c.responseCode}")
                    val bytes = c.inputStream.use { it.readBytes() }
                    if (c.getHeaderField("X-Lex-Partial") != "1") {
                        file.writeBytes(bytes)
                        break
                    }
                    if (SystemClock.elapsedRealtime() > until) throw Refusal(504, "it took too long")
                    Thread.sleep(wait)
                    wait = minOf(wait * 3 / 2, 10_000)
                    if (!wanted()) return@Thread
                }
            }
            Lex.ui.post {
                if (!wanted()) return@post
                val e = r.exceptionOrNull()
                if (e != null) {
                    Log.w(TAG, "subtitles: $e")
                    n.sub = null
                    return@post say("Couldn’t load the subtitles")
                }
                Log.i(TAG, "subtitles: stream $index ready as $ext")
                playback.notice = null
                n.added.add(index)
                playback.addFile(Uri.fromFile(file), if (styled) MimeTypes.TEXT_SSA else MimeTypes.TEXT_VTT, s.text("language").ifEmpty { null }, s.text("title").ifEmpty { null })
            }
        }, "subtitles").start()
    }

    /** Lex tags languages in the older three-letter way. */
    private fun lex3(tag: String?): String {
        if (tag.isNullOrEmpty()) return ""
        val three = runCatching { Locale.forLanguageTag(tag).isO3Language }.getOrDefault("")
        return mapOf("fra" to "fre", "deu" to "ger", "zho" to "chi", "nld" to "dut", "ces" to "cze", "ell" to "gre", "ron" to "rum", "msa" to "may")[three] ?: three
    }

    // What this TV decodes, in the words Lex's planner uses

    val caps: JSONObject by lazy {
        val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
        fun video(mime: String, profile: Int? = null): Boolean = runCatching {
            val f = MediaFormat.createVideoFormat(mime, 1920, 1080)
            if (profile != null) f.setInteger(MediaFormat.KEY_PROFILE, profile)
            list.findDecoderForFormat(f) != null
        }.getOrDefault(false)
        fun audio(mime: String) = runCatching { list.findDecoderForFormat(MediaFormat.createAudioFormat(mime, 48000, 2)) != null }.getOrDefault(false)
        val out = runCatching { AudioCapabilities.getCapabilities(App.running as Context, AudioAttributes.DEFAULT, null) }.getOrNull()
        fun pass(encoding: Int) = out?.supportsEncoding(encoding) == true
        val v = JSONObject()
            .put("h264", video(MimeTypes.VIDEO_H264)).put("h264_10", video(MimeTypes.VIDEO_H264, CodecProfileLevel.AVCProfileHigh10))
            .put("hevc", video(MimeTypes.VIDEO_H265)).put("hevc10", video(MimeTypes.VIDEO_H265, CodecProfileLevel.HEVCProfileMain10))
            .put("av1", video(MimeTypes.VIDEO_AV1)).put("av1_10", Build.VERSION.SDK_INT >= 29 && video(MimeTypes.VIDEO_AV1, CodecProfileLevel.AV1ProfileMain10))
            .put("vp9", video(MimeTypes.VIDEO_VP9)).put("vp9_10", video(MimeTypes.VIDEO_VP9, CodecProfileLevel.VP9Profile2))
            .put("vp8", video(MimeTypes.VIDEO_VP8)).put("dv5", video(MimeTypes.VIDEO_DOLBY_VISION, CodecProfileLevel.DolbyVisionProfileDvheStn))
            .put("mpeg4", video(MimeTypes.VIDEO_MP4V)).put("mpeg2video", video(MimeTypes.VIDEO_MPEG2))
        val a = JSONObject()
            .put("aac", audio(MimeTypes.AUDIO_AAC)).put("mp3", audio(MimeTypes.AUDIO_MPEG)).put("mp2", audio(MimeTypes.AUDIO_MPEG_L2))
            .put("opus", audio(MimeTypes.AUDIO_OPUS)).put("vorbis", audio(MimeTypes.AUDIO_VORBIS)).put("flac", audio(MimeTypes.AUDIO_FLAC)).put("alac", audio(MimeTypes.AUDIO_ALAC))
            .put("ac3", audio(MimeTypes.AUDIO_AC3) || pass(AudioFormat.ENCODING_AC3)).put("eac3", audio(MimeTypes.AUDIO_E_AC3) || pass(AudioFormat.ENCODING_E_AC3))
            .put("dts", audio(MimeTypes.AUDIO_DTS) || pass(AudioFormat.ENCODING_DTS)).put("truehd", audio(MimeTypes.AUDIO_TRUEHD) || pass(AudioFormat.ENCODING_DOLBY_TRUEHD))
        val containers = JSONObject()
        for (k in listOf("mp4", "mkv", "webm", "ts", "m2ts", "avi")) containers.put(k, true) // ExoPlayer reads these itself
        // mse=false: what can't play as it is comes as HLS.
        JSONObject().put("mse", false).put("direct", containers).put("nativeVideo", v).put("nativeAudio", a)
    }
}
