// PROTOTYPE, throwaway: which files does this TV play straight from Lex, and
// does HLS work for the rest? See ../../../../../../../README.md.
package lex.prototype.tv

import android.app.Activity
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.media.AudioFormat
import android.media.MediaCodecInfo.CodecProfileLevel
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.text.InputType
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.view.WindowManager
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.audio.AudioCapabilities
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.ui.PlayerView
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors

private const val TAG = "LexProto"

@OptIn(UnstableApi::class)
class MainActivity : Activity() {
    private val ui = Handler(Looper.getMainLooper())
    private val net = Executors.newSingleThreadExecutor()
    private val images = Executors.newFixedThreadPool(3)
    private lateinit var root: FrameLayout
    private var base = ""
    private var token = ""
    private val back = ArrayDeque<() -> Unit>() // screens under the current one
    private var current: () -> Unit = {}
    private val results = mutableListOf<Attempt>() // memory only
    private var player: ExoPlayer? = null
    private var attempt: Attempt? = null

    /** One try at playing something: all we want to learn. */
    class Attempt(val title: String, val mode: String) {
        var source = ""; var plan = ""; var reasons = ""
        var video = ""; var audio = ""; var videoDecoder = "none"; var audioDecoder = "none (passthrough?)"
        var firstFrameMs = -1L; var dropped = 0; var rendered = 0; var rebuffers = 0; var state = "planning"; var error = ""
        override fun toString() = listOf(
            "$title [$mode] -> $state", "file: $source", "plan: $plan", "why: ${reasons.ifEmpty { "-" }}",
            "video: $video via $videoDecoder", "audio: $audio via $audioDecoder",
            "first frame: ${if (firstFrameMs < 0) "-" else "$firstFrameMs ms"}, dropped: $dropped of ${dropped + rendered}, rebuffers: $rebuffers",
        ).joinToString("\n") + if (error.isEmpty()) "" else "\nERROR: $error"
    }

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        root = FrameLayout(this).apply { setBackgroundColor(Color.rgb(16, 18, 22)) }
        setContentView(root)
        Log.i(TAG, "device: ${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})")
        Log.i(TAG, "caps: ${caps()}")
        val name = intent.getStringExtra("name")
        val pass = intent.getStringExtra("password")
        val url = intent.getStringExtra("url").orEmpty()
        if (name != null && pass != null) signIn(url, name, pass) else open(remember = false) { loginScreen(url, "") }
    }

    // ---- network ----

    private fun request(method: String, path: String, body: JSONObject?): JSONObject {
        val c = URL(base + path).openConnection() as HttpURLConnection
        c.requestMethod = method
        c.connectTimeout = 8000
        c.readTimeout = 30000
        if (token.isNotEmpty()) c.setRequestProperty("Authorization", "Bearer $token")
        if (body != null) {
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            c.outputStream.use { it.write(body.toString().toByteArray()) }
        }
        val ok = c.responseCode in 200..299
        val text = (if (ok) c.inputStream else c.errorStream)?.use { it.readBytes().decodeToString() }.orEmpty()
        if (!ok) throw Exception("HTTP ${c.responseCode}: " + (runCatching { JSONObject(text).getString("error") }.getOrNull() ?: text.take(200)))
        return if (text.trimStart().startsWith("{")) JSONObject(text) else JSONObject()
    }

    private fun api(method: String, path: String, body: JSONObject? = null, fail: (String) -> Unit = ::message, done: (JSONObject) -> Unit = {}) {
        net.execute {
            val r = runCatching { request(method, path, body) }
            ui.post {
                if (isDestroyed) return@post
                r.fold(done) { Log.e(TAG, "$method $path failed: $it"); fail(it.message ?: it.toString()) }
            }
        }
    }

    // ---- screens ----

    private fun open(remember: Boolean = true, screen: () -> Unit) {
        if (remember) back.addLast(current)
        current = screen
        screen()
    }

    @Deprecated("fine for a prototype")
    override fun onBackPressed() {
        stopPlayer()
        val previous = back.removeLastOrNull() ?: return finish()
        current = previous
        previous()
    }

    private fun page(): LinearLayout {
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(48), dp(27), dp(48), dp(27)) }
        root.removeAllViews()
        root.addView(ScrollView(this).apply { addView(col) }, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        return col
    }

    private fun message(text: String) = open { page().apply { addView(label("Something went wrong", 26f)); addView(label(text, 18f)); addView(button("Back") { onBackPressed() }) } }

    private fun loginScreen(url: String, error: String) {
        val col = page()
        col.addView(label("Lex prototype", 30f))
        val server = field("Server, e.g. http://192.168.1.10:8420", url, InputType.TYPE_TEXT_VARIATION_URI)
        val name = field("Name", "", InputType.TYPE_CLASS_TEXT)
        val pass = field("Password", "", InputType.TYPE_TEXT_VARIATION_PASSWORD)
        listOf(server, name, pass).forEach(col::addView)
        col.addView(button("Sign in") { signIn(server.text.toString(), name.text.toString(), pass.text.toString()) })
        if (error.isNotEmpty()) col.addView(label(error, 18f).apply { setTextColor(Color.rgb(255, 130, 120)) })
        (if (url.isEmpty()) server else name).requestFocus()
    }

    private fun signIn(url: String, name: String, pass: String) {
        base = url.trim().trimEnd('/').let { if (it.contains("://")) it else "http://$it" }
        token = ""
        api("POST", "/api/auth/login", JSONObject().put("name", name.trim()).put("password", pass), fail = { loginScreen(url, it) }) { r ->
            token = r.getString("token")
            Log.i(TAG, "signed in")
            back.clear()
            open(remember = false, ::homeScreen)
            // For trying it from adb: --el item <id> --es mode auto|direct|hls
            val item = intent.getLongExtra("item", 0)
            if (item > 0) play(item, intent.getStringExtra("mode") ?: "auto")
        }
    }

    private fun homeScreen() {
        val col = page()
        col.addView(row(label("Lex", 30f), button("Results (${results.size})") { open(screen = ::resultsScreen) }, button("What this TV decodes") { open(screen = ::capsScreen) }))
        api("GET", "/api/home") { r ->
            if (player != null || !col.isAttachedToWindow) return@api
            var first: View? = null
            for (shelf in r.getJSONArray("rows").objects()) {
                col.addView(label(shelf.getString("title"), 20f))
                val strip = LinearLayout(this)
                for (it in shelf.getJSONArray("items").objects()) strip.addView(card(it).also { c -> if (first == null) first = c })
                col.addView(HorizontalScrollView(this).apply { isHorizontalScrollBarEnabled = false; addView(strip) })
            }
            if (first == null) col.addView(label("No titles yet.", 18f))
            first?.requestFocus()
            Log.i(TAG, "home: ${r.getJSONArray("rows").length()} rows")
        }
    }

    private fun card(it: JSONObject): View {
        val id = it.getLong("id")
        val art = ImageView(this).apply { scaleType = ImageView.ScaleType.CENTER_CROP; setBackgroundColor(Color.rgb(40, 44, 52)) }
        images.execute {
            val bmp = runCatching {
                val c = URL("$base/api/items/$id/image/poster").openConnection()
                c.setRequestProperty("Authorization", "Bearer $token")
                c.connectTimeout = 8000; c.readTimeout = 15000
                val bytes = c.getInputStream().use { s -> s.readBytes() }
                val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
                o.inSampleSize = maxOf(1, o.outWidth / 300); o.inJustDecodeBounds = false
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
            }.getOrNull()
            if (bmp != null) ui.post { art.setImageBitmap(bmp) }
        }
        return LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(6), dp(6), dp(6), dp(6))
            focusable { open { detailScreen(id) } }
            addView(art, LinearLayout.LayoutParams(dp(120), dp(180)))
            addView(label(name(it), 14f).apply { maxLines = 2; width = dp(120) })
        }
    }

    private fun detailScreen(id: Long) {
        val col = page()
        api("GET", "/api/items/$id") { r ->
            if (player != null || !col.isAttachedToWindow) return@api
            val it = r.getJSONObject("item")
            col.addView(label(name(it), 30f))
            col.addView(label(it.optString("overview"), 16f).apply { maxLines = 5 })
            val children = r.optJSONArray("children")
            var focus: View? = null
            if (children == null) {
                val at = it.optJSONObject("userData")?.optDouble("position", 0.0) ?: 0.0
                val auto = button(if (at > 0) "Resume at ${clock(at)}" else "Play") { play(id, "auto") }
                focus = auto
                col.addView(row(auto, button("Force direct") { play(id, "direct") }, button("Force HLS") { play(id, "hls") }, button("No Dolby Vision") { play(id, "nodv") }, button("From the start") { play(id, "auto", 0.0) }))
            } else {
                r.optJSONObject("nextEpisode")?.let { n -> focus = button("Play ${name(n)}") { play(n.getLong("id"), "auto") }.also(col::addView) }
                for (c in children.objects()) {
                    val b = button(name(c)) { open { detailScreen(c.getLong("id")) } }
                    if (focus == null) focus = b
                    col.addView(b)
                }
            }
            focus?.requestFocus()
        }
    }

    private fun resultsScreen() {
        val col = page()
        col.addView(label("Results", 30f))
        if (results.isEmpty()) col.addView(label("Nothing played yet.", 18f))
        // Focusable so the remote can scroll through them.
        results.asReversed().forEach { a -> col.addView(label(a.toString(), 15f).apply { setPadding(dp(12), dp(12), dp(12), dp(12)); focusable {} }) }
    }

    private fun capsScreen() {
        val col = page()
        col.addView(label("${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE}", 26f))
        val c = caps()
        for (k in listOf("nativeVideo", "nativeAudio", "direct")) {
            val m = c.getJSONObject(k)
            val (yes, no) = m.keys().asSequence().toList().partition { m.getBoolean(it) }
            col.addView(label("$k\n  yes: ${yes.joinToString()}\n  no: ${no.joinToString()}", 18f).apply { focusable {} })
        }
    }

    // ---- what this TV decodes, in the keys Lex's planner uses ----

    private fun caps(): JSONObject {
        val list = MediaCodecList(MediaCodecList.REGULAR_CODECS)
        fun video(mime: String, profile: Int? = null): Boolean = runCatching {
            val f = MediaFormat.createVideoFormat(mime, 1920, 1080)
            if (profile != null) f.setInteger(MediaFormat.KEY_PROFILE, profile)
            list.findDecoderForFormat(f) != null
        }.getOrDefault(false)
        fun audio(mime: String) = runCatching { list.findDecoderForFormat(MediaFormat.createAudioFormat(mime, 48000, 2)) != null }.getOrDefault(false)
        val out = runCatching { AudioCapabilities.getCapabilities(this, AudioAttributes.DEFAULT, null) }.getOrNull()
        fun pass(encoding: Int) = out?.supportsEncoding(encoding) == true
        val v = JSONObject()
            .put("h264", video(MimeTypes.VIDEO_H264)).put("h264_10", video(MimeTypes.VIDEO_H264, CodecProfileLevel.AVCProfileHigh10))
            .put("hevc", video(MimeTypes.VIDEO_H265)).put("hevc10", video(MimeTypes.VIDEO_H265, CodecProfileLevel.HEVCProfileMain10))
            .put("av1", video(MimeTypes.VIDEO_AV1)).put("av1_10", video(MimeTypes.VIDEO_AV1, CodecProfileLevel.AV1ProfileMain10))
            .put("vp9", video(MimeTypes.VIDEO_VP9)).put("vp9_10", video(MimeTypes.VIDEO_VP9, CodecProfileLevel.VP9Profile2))
            .put("vp8", video(MimeTypes.VIDEO_VP8)).put("dv5", video(MimeTypes.VIDEO_DOLBY_VISION, CodecProfileLevel.DolbyVisionProfileDvheStn))
            .put("mpeg4", video(MimeTypes.VIDEO_MP4V)).put("mpeg2video", video(MimeTypes.VIDEO_MPEG2))
        val a = JSONObject()
            .put("aac", audio(MimeTypes.AUDIO_AAC)).put("mp3", audio(MimeTypes.AUDIO_MPEG)).put("mp2", audio(MimeTypes.AUDIO_MPEG_L2))
            .put("opus", audio(MimeTypes.AUDIO_OPUS)).put("vorbis", audio(MimeTypes.AUDIO_VORBIS)).put("flac", audio(MimeTypes.AUDIO_FLAC)).put("alac", audio(MimeTypes.AUDIO_ALAC))
            .put("ac3", audio(MimeTypes.AUDIO_AC3) || pass(AudioFormat.ENCODING_AC3))
            .put("eac3", audio(MimeTypes.AUDIO_E_AC3) || pass(AudioFormat.ENCODING_E_AC3))
            .put("dts", audio(MimeTypes.AUDIO_DTS) || pass(AudioFormat.ENCODING_DTS))
            .put("truehd", audio(MimeTypes.AUDIO_TRUEHD) || pass(AudioFormat.ENCODING_DOLBY_TRUEHD))
        val containers = JSONObject()
        for (k in listOf("mp4", "mkv", "webm", "ts", "m2ts", "avi")) containers.put(k, true) // ExoPlayer's own extractors
        // mse=false: what can't play directly comes as HLS.
        return JSONObject().put("mse", false).put("direct", containers).put("nativeVideo", v).put("nativeAudio", a)
    }

    // ---- playback ----

    private fun play(id: Long, mode: String, from: Double? = null, replace: Boolean = false) {
        val a = Attempt("item $id", mode)
        api("GET", "/api/items/$id") { d ->
            val it = d.getJSONObject("item")
            val start = from ?: it.optJSONObject("userData")?.optDouble("position", 0.0) ?: 0.0
            val req = JSONObject().put("itemId", id).put("audio", -1).put("subtitle", -1).put("start", start).put("caps", caps())
                .put("mode", when (mode) { "direct" -> "direct"; "hls" -> "remux"; else -> "auto" }).put("forceHls", mode == "hls")
            api("POST", "/api/playback/plan", req) { r ->
                val plan = r.getJSONObject("plan")
                if (r.has("wait")) return@api message("The server is busy converting for someone else. Try again later.")
                val shown = Attempt(name(it), mode)
                results.add(shown)
                val file = r.optJSONObject("file")
                shown.source = file?.optString("name").orEmpty()
                shown.plan = "${plan.getString("method")}${if (plan.optBoolean("hls")) " over HLS" else ""}, ${plan.optString("videoOut")} / ${plan.optString("audioOut")}"
                shown.reasons = plan.optJSONArray("reasons")?.let { j -> (0 until j.length()).joinToString("; ") { i -> j.getString(i) } }.orEmpty()
                shown.state = "loading"
                val screen = { playerScreen(id, shown, plan, start, d.optJSONObject("next")) }
                if (replace) { stopPlayer(); root.removeAllViews(); screen() } else open(screen = screen)
            }
        }
        Log.i(TAG, "play: ${a.title} [$mode]")
    }

    private fun playerScreen(id: Long, a: Attempt, plan: JSONObject, start: Double, next: JSONObject?) {
        stopPlayer()
        attempt = a
        root.removeAllViews()
        val view = PlayerView(this).apply { setShowSubtitleButton(true); setShowNextButton(false); setShowPreviousButton(false); isFocusable = true }
        val info = label("", 13f).apply { setBackgroundColor(Color.argb(170, 0, 0, 0)); setPadding(dp(10), dp(8), dp(10), dp(8)); isFocusable = false }
        root.addView(view, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        root.addView(info, FrameLayout.LayoutParams(dp(560), WRAP_CONTENT, Gravity.TOP or Gravity.START).apply { setMargins(dp(24), dp(24), 0, 0) })

        val http = DefaultHttpDataSource.Factory().setUserAgent("Lex Android TV prototype").setReadTimeoutMs(30000)
            .setDefaultRequestProperties(mapOf("Authorization" to "Bearer $token"))
        // "nodv" plays Dolby Vision profile 8 as the HDR10 HEVC it contains.
        val renderers = DefaultRenderersFactory(this).setMediaCodecSelector { mime, secure, tunneling ->
            if (a.mode == "nodv" && mime == MimeTypes.VIDEO_DOLBY_VISION) emptyList() else MediaCodecSelector.DEFAULT.getDecoderInfos(mime, secure, tunneling)
        }
        val p = ExoPlayer.Builder(this, renderers).setMediaSourceFactory(DefaultMediaSourceFactory(this).setDataSourceFactory(http)).build()
        player = p
        val began = SystemClock.elapsedRealtime()
        fun show() { info.text = a.toString() }
        fun log() { show(); Log.i(TAG, "result: " + a.toString().replace("\n", " | ")) }
        p.addAnalyticsListener(object : AnalyticsListener {
            override fun onVideoDecoderInitialized(e: AnalyticsListener.EventTime, decoderName: String, at: Long, took: Long) { a.videoDecoder = decoderName; show() }
            override fun onAudioDecoderInitialized(e: AnalyticsListener.EventTime, decoderName: String, at: Long, took: Long) { a.audioDecoder = decoderName; show() }
            override fun onVideoInputFormatChanged(e: AnalyticsListener.EventTime, format: Format, reuse: DecoderReuseEvaluation?) { a.video = "${format.sampleMimeType} ${format.codecs} ${format.width}x${format.height}"; show() }
            override fun onAudioInputFormatChanged(e: AnalyticsListener.EventTime, format: Format, reuse: DecoderReuseEvaluation?) { a.audio = "${format.sampleMimeType} ${format.channelCount}ch"; show() }
            override fun onRenderedFirstFrame(e: AnalyticsListener.EventTime, output: Any, at: Long) {
                if (a.firstFrameMs < 0) { a.firstFrameMs = SystemClock.elapsedRealtime() - began; log() }
            }
        })
        p.addListener(object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                if (state == Player.STATE_BUFFERING && a.firstFrameMs >= 0) a.rebuffers++ // seeks count too
                a.state = when (state) { Player.STATE_READY -> "playing"; Player.STATE_BUFFERING -> "buffering"; Player.STATE_ENDED -> "ended"; else -> a.state }
                log()
                // Another onBackPressed-free step: go on to the next episode.
                if (state == Player.STATE_ENDED) { if (next != null) play(next.getLong("id"), "auto", replace = true) else ui.post { if (player === p) onBackPressed() } }
            }
            override fun onPlayerError(e: PlaybackException) {
                a.state = "failed"
                a.error = "${e.errorCodeName}: ${e.cause?.message ?: e.message}"
                log()
                val at = maxOf(p.currentPosition / 1000.0, 0.0)
                if (a.mode == "auto") play(id, "hls", if (at > 0) at else start, replace = true) // what a real app would do
            }
        })
        // Lex closes sessions that stop reporting, and saves the resume point from these.
        val sid = plan.getString("sessionId")
        val beat = object : Runnable {
            override fun run() {
                if (player !== p) return
                count(p, a); log()
                val body = JSONObject().put("sessionId", sid).put("fileId", fileId(plan)).put("method", plan.getString("method"))
                    .put("position", p.currentPosition / 1000.0).put("paused", !p.isPlaying)
                api("POST", "/api/playback/progress", body, fail = { })
                ui.postDelayed(this, 10000)
            }
        }
        closing = { api("POST", "/api/playback/stop", JSONObject().put("sessionId", sid).put("position", it), fail = { }) }
        view.player = p
        p.setMediaItem(MediaItem.Builder().setUri(base + plan.getString("url")).apply { if (plan.optBoolean("hls")) setMimeType(MimeTypes.APPLICATION_M3U8) }.build(), if (start > 0) (start * 1000).toLong() else C.TIME_UNSET)
        p.playWhenReady = true
        p.prepare()
        view.requestFocus()
        ui.postDelayed(beat, 5000)
        show()
    }

    // From the decoder itself: ExoPlayer's callback only reports drops 50 at a time.
    private fun count(p: ExoPlayer, a: Attempt) {
        val c = p.videoDecoderCounters ?: return
        c.ensureUpdated()
        a.dropped = c.droppedBufferCount
        a.rendered = c.renderedOutputBufferCount
    }

    private var closing: ((Double) -> Unit)? = null

    private fun fileId(plan: JSONObject) = Regex("/api/files/(\\d+)/").find(plan.getString("url"))?.groupValues?.get(1)?.toLong() ?: 0

    private fun stopPlayer() {
        val p = player ?: return
        attempt?.let { count(p, it) }
        player = null
        closing?.invoke(p.currentPosition / 1000.0)
        closing = null
        attempt?.let { if (it.state != "failed") it.state = "stopped at ${clock(p.currentPosition / 1000.0)}"; Log.i(TAG, "final: " + it.toString().replace("\n", " | ")) }
        p.release()
    }

    override fun onStop() {
        super.onStop()
        if (player != null) onBackPressed() // Home pressed: free the decoder
    }

    // ---- view helpers ----

    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt()
    private fun clock(s: Double) = "%d:%02d:%02d".format(s.toInt() / 3600, s.toInt() / 60 % 60, s.toInt() % 60)
    private fun JSONArray.objects() = (0 until length()).map(::getJSONObject)

    private fun name(it: JSONObject): String {
        val title = it.optString("title")
        if (it.optString("kind") != "episode") return title
        val show = it.optString("showTitle")
        return (if (show.isEmpty()) "" else "$show ") + "S%02dE%02d %s".format(it.optInt("season"), it.optInt("episode"), title)
    }

    private fun label(text: String, size: Float) = TextView(this).apply { this.text = text; textSize = size; setTextColor(Color.WHITE); setPadding(0, dp(6), dp(12), dp(6)) }
    private fun row(vararg views: View) = LinearLayout(this).apply { gravity = Gravity.CENTER_VERTICAL; views.forEach { addView(it, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT)) } }
    private fun button(text: String, click: () -> Unit) = Button(this).apply {
        this.text = text; isAllCaps = false; textSize = 16f; setTextColor(Color.WHITE); setPadding(dp(16), dp(8), dp(16), dp(8))
        layoutParams = LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT)
        focusable(click)
    }
    private fun field(hint: String, value: String, type: Int) = EditText(this).apply {
        this.hint = hint; setText(value); inputType = InputType.TYPE_CLASS_TEXT or type; textSize = 18f; setTextColor(Color.WHITE); setHintTextColor(Color.GRAY)
        layoutParams = LinearLayout.LayoutParams(dp(480), WRAP_CONTENT)
    }

    private fun View.focusable(click: () -> Unit) {
        fun box(on: Boolean) = GradientDrawable().apply { cornerRadius = dp(6).toFloat(); setColor(if (on) Color.rgb(60, 66, 78) else Color.TRANSPARENT); setStroke(dp(2), if (on) Color.rgb(242, 184, 75) else Color.TRANSPARENT) }
        isFocusable = true
        isClickable = true
        background = box(false)
        setOnFocusChangeListener { _, on -> background = box(on) }
        setOnClickListener { click() }
    }

    override fun onDestroy() {
        super.onDestroy()
        stopPlayer()
        net.shutdown()
        images.shutdownNow()
    }
}
