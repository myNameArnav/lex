// Browsing Lex with a TV remote. Plonk's player does the playing.
// See ../../../../../../../README.md.
package io.github.mynamearnav.lex.tv

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Build
import android.os.Bundle
import android.speech.RecognizerIntent
import android.text.Editable
import android.text.TextUtils
import android.text.TextWatcher
import android.text.method.PasswordTransformationMethod
import android.util.Log
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextClock
import android.widget.TextView
import android.widget.Toast
import androidx.leanback.widget.HorizontalGridView
import androidx.leanback.widget.OnChildViewHolderSelectedListener
import androidx.leanback.widget.VerticalGridView
import androidx.recyclerview.widget.RecyclerView
import app.plonk.tv.R
import io.github.mynamearnav.lex.core.R as Icons
import app.plonk.tv.App
import app.plonk.tv.Session
import io.github.mynamearnav.lex.data.Detail
import io.github.mynamearnav.lex.data.Home
import io.github.mynamearnav.lex.data.Images
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.Languages
import io.github.mynamearnav.lex.data.LexRepository
import io.github.mynamearnav.lex.data.Library
import io.github.mynamearnav.lex.data.MediaFile
import io.github.mynamearnav.lex.data.NoServer
import io.github.mynamearnav.lex.data.Server
import io.github.mynamearnav.lex.data.ServerAddress
import io.github.mynamearnav.lex.data.facts
import io.github.mynamearnav.lex.data.left
import io.github.mynamearnav.lex.data.length
import io.github.mynamearnav.lex.data.number
import io.github.mynamearnav.lex.data.words
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import okhttp3.HttpUrl.Companion.toHttpUrl

private const val LISTEN = 1 // what the voice window's answer comes back as

class MainActivity : Activity() {
    /** A page that stays as it was while another is on top. */
    private class Screen(val view: View) {
        var focus: View? = null
        var stale = false
        var search = false
        var refresh: () -> Unit = {}
        /** The title this page is about, and how to show one of its seasons. */
        var item = 0L
        var season: (Int, Long) -> Unit = { _, _ -> }
        /** What Back does here first. Whether it did anything. */
        var back: () -> Boolean = { false }
    }

    private lateinit var root: FrameLayout
    private lateinit var busy: View
    private val screens = ArrayList<Screen>()
    private var resumed = false
    private var heard: (String) -> Unit = {}
    private var behind: View? = null // what the TV's listening window covers

    private val scope = MainScope()
    /** Whether the pages for someone signed in are on. */
    private var inside = false

    override fun onCreate(state: Bundle?) {
        App.start(this)
        super.onCreate(state)
        Lex.load(this)
        root = object : FrameLayout(this) {
            // Left and right stay in their row. At its end, Android would look for something further up or down.
            override fun focusSearch(from: View?, way: Int): View? {
                val to = super.focusSearch(from, way)
                if (from == null || to == null || (way != View.FOCUS_LEFT && way != View.FOCUS_RIGHT)) return to
                val a = IntArray(2).also(from::getLocationInWindow)[1]
                val b = IntArray(2).also(to::getLocationInWindow)[1]
                return if (a < b + to.height && b < a + from.height) to else from
            }
        }
        busy = FrameLayout(this).apply {
            setBackgroundColor(getColor(R.color.veil))
            addView(ProgressBar(this@MainActivity).apply { indeterminateTintList = getColorStateList(R.color.text) }, FrameLayout.LayoutParams(dp(56), dp(56), Gravity.CENTER))
            visibility = View.GONE
        }
        setContentView(FrameLayout(this).apply { addView(root); addView(busy) })
        Log.i(TAG, "device: ${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})")
        // The server may end a sign-in, and so may a page that asks it something.
        scope.launch {
            Lex.graph.account.current.collect {
                if (it != null || !inside) return@collect
                Toast.makeText(this@MainActivity, "Please sign in again.", Toast.LENGTH_LONG).show()
                start()
            }
        }
        scope.launch {
            Lex.graph.repository.version.drop(1).collect {
                screens.forEach { s -> s.stale = true }
                if (resumed) refreshTop()
            }
        }
        // For tests of debug builds over adb: --es url, name and password sign in, and --el item plays something.
        // Any app could send these, so a released one doesn't listen.
        val name = if (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0) intent.getStringExtra("name") else null
        if (name == null) return start()
        val url = intent.getStringExtra("url").orEmpty()
        Lex.signOut()
        Lex.signIn(url, "", name, intent.getStringExtra("password").orEmpty(), { Log.e(TAG, "sign-in failed: $it"); start() }) {
            start()
            val item = intent.getLongExtra("item", 0)
            if (item > 0) play(item, if (intent.hasExtra("from")) intent.getIntExtra("from", 0).toDouble() else null)
        }
    }

    override fun onResume() {
        super.onResume()
        behind?.alpha = 1f
        behind = null
        resumed = true
        waiting(false)
        refreshTop()
        // The screensaver came on over a paused film, and someone is back.
        if (Lex.signedIn) Session.dozed?.let { (id, at) -> play(id, at, true) }
    }

    override fun onPause() {
        super.onPause()
        resumed = false
    }

    override fun onStop() {
        super.onStop()
        // The player may be over this now, or someone left. Either way nobody waits here.
        if (busy.visibility == View.VISIBLE) Session.cancel()
        Art.trim()
    }

    override fun onDestroy() {
        super.onDestroy()
        scope.cancel()
    }

    /** @param elsewhere whether to look for other servers than the last one */
    private fun start(elsewhere: Boolean = false) {
        screens.clear()
        root.removeAllViews()
        inside = Lex.signedIn
        val last = Lex.graph.account.lastUrl
        if (!inside) return signIn(if (last.isEmpty() || elsewhere) null else Server(last, "", false))
        scope.launch { Lex.graph.me() }
        home()
    }

    // Voice

    /** A button to speak instead of typing, on TVs that can listen. The TV's own voice window does the work. */
    private fun mic(ask: String, said: (String) -> Unit): TextView? {
        val listen = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            .putExtra(RecognizerIntent.EXTRA_PROMPT, ask)
            .putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1)
        if (listen.resolveActivity(packageManager) == null) return null
        lateinit var speak: TextView
        speak = button("", Icons.drawable.ic_mic) {
            heard = said
            try {
                startActivityForResult(listen, LISTEN)
                behind = (speak.parent as? View)?.apply { alpha = 0f }
            } catch (e: ActivityNotFoundException) { Toast.makeText(this, "This TV can’t listen right now.", Toast.LENGTH_LONG).show() }
        }.apply { compoundDrawablePadding = 0; setPadding(dp(12), 0, dp(12), 0); contentDescription = "Speak" }
        return speak
    }

    @Deprecated("The way that works on every Android version")
    override fun onActivityResult(request: Int, result: Int, data: Intent?) {
        super.onActivityResult(request, result, data)
        val said = data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull().orEmpty().trim()
        if (request == LISTEN && result == RESULT_OK && said.isNotEmpty()) heard(said)
    }

    /** For tests over adb: --es said answers the last microphone button, as nobody can speak there. */
    override fun onNewIntent(i: Intent) {
        super.onNewIntent(i)
        i.getStringExtra("said")?.let { heard(it) }
    }

    /** The search key some remotes have. */
    override fun onSearchRequested(): Boolean {
        if (Lex.signedIn && screens.isNotEmpty() && busy.visibility != View.VISIBLE && !screens.last().search) search()
        return true
    }

    // Pages

    /**
     * @param instead whether it takes the place of the page on top
     * @param above whether that page stays in view behind it
     */
    private fun open(view: FrameLayout, instead: Boolean = false, above: Boolean = false): Screen {
        view.clipChildren = false // room for buttons that grow in focus
        val s = Screen(view)
        val under = screens.lastOrNull()
        under?.focus = under?.view?.findFocus()
        if (instead && screens.size > 1) screens.removeAt(screens.size - 1)
        screens.add(s)
        root.addView(view, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        view.alpha = 0f
        view.animate().alpha(1f).setDuration(160).withEndAction {
            if (under != null && under !in screens) root.removeView(under.view)
            else if (!above && screens.lastOrNull() === s) under?.view?.visibility = View.INVISIBLE
        }
        under?.view?.let { block(it, true) }
        return s
    }

    /** Keeps the arrow keys out of a page that is under another. */
    private fun block(v: View, on: Boolean) { (v as FrameLayout).descendantFocusability = if (on) FrameLayout.FOCUS_BLOCK_DESCENDANTS else FrameLayout.FOCUS_AFTER_DESCENDANTS }

    @Deprecated("The way that works on every Android version")
    override fun onBackPressed() {
        if (busy.visibility == View.VISIBLE) {
            Session.cancel()
            waiting(false)
            return
        }
        if (screens.lastOrNull()?.back?.invoke() == true) return
        if (screens.size < 2) return finish()
        goBack(screens.size - 2)
    }

    /** Goes back to an earlier page. */
    private fun goBack(to: Int) {
        val gone = screens.removeAt(screens.size - 1)
        while (screens.size > to + 1) root.removeView(screens.removeAt(screens.size - 1).view)
        val s = screens.last()
        s.view.visibility = View.VISIBLE
        block(s.view, false)
        if (s.focus?.isAttachedToWindow != true || s.focus?.requestFocus() != true) s.view.requestFocus()
        gone.view.animate().alpha(0f).setDuration(120).withEndAction { root.removeView(gone.view) }
        block(gone.view, true)
        refreshTop()
    }

    private fun refreshTop() {
        val s = screens.lastOrNull() ?: return
        if (!s.stale) return
        s.stale = false
        s.refresh()
    }

    private fun top(s: Screen) = screens.lastOrNull() === s

    override fun dispatchKeyEvent(e: KeyEvent): Boolean =
        if (busy.visibility == View.VISIBLE && e.keyCode != KeyEvent.KEYCODE_BACK) true else super.dispatchKeyEvent(e)

    private fun waiting(on: Boolean) { busy.visibility = if (on) View.VISIBLE else View.GONE }

    private fun play(id: Long, from: Double? = null, paused: Boolean = false) {
        waiting(true)
        Session.play(id, from, paused) {
            waiting(false)
            Log.w(TAG, "can't start item $id: $it")
            problem(plainly(it))
        }
    }

    /** Lex's reason for refusing, for people who don't know what a codec is. */
    private fun plainly(s: String): String {
        if (!s.contains("must be transcoded")) return s
        val names = mapOf("av1" to "AV1", "hevc" to "HEVC", "h264" to "H.264", "vp9" to "VP9", "vp8" to "VP8", "mpeg2video" to "MPEG-2", "mpeg4" to "MPEG-4", "vc1" to "VC-1")
        val format = Regex("video codec ([a-z0-9]+)").find(s)?.groupValues?.get(1)?.let { names[it] ?: it.uppercase() }
        return "This TV can’t show the video format of this title${if (format == null) "" else " ($format)"}, and your Lex server isn’t set up to convert it."
    }

    /** A card in the middle, over the page it is about. */
    private fun over(width: Int, content: View, focus: View): Screen {
        val s = open(FrameLayout(this).apply {
            setBackgroundColor(getColor(R.color.veil))
            addView(content.apply { setBackgroundResource(R.drawable.card) }, FrameLayout.LayoutParams(dp(width), WRAP_CONTENT, Gravity.CENTER))
        }, above = true)
        focus.requestFocus()
        return s
    }

    /** Something said in a card, and what can be done about it. */
    private fun say(head: String, words: View, vararg buttons: View) = over(560, column(title(head, 28f), words, line(GAP, *buttons)).apply {
        setPadding(dp(32), dp(32), dp(32), dp(32))
        getChildAt(1).below(8)
        getChildAt(2).below(24)
    }, buttons[0])

    /** Asks before something that can't be undone in one go. */
    private fun ask(head: String, text: String, yes: String, act: () -> Unit) {
        say(head, body(text), button("Cancel") { onBackPressed() }, button(yes) { onBackPressed(); act() })
    }

    /** What holding OK on a card offers. The same words and icons as on the phone. */
    private fun options(i: Item) {
        val col = column(title(if (i.isEpisode) i.showTitle.ifEmpty { i.title } else i.title, 20f).apply { maxLines = 2; ellipsize = TextUtils.TruncateAt.END; setPadding(dp(16), dp(8), dp(16), 0) })
        col.addView(body(if (i.isEpisode) facts(i.number(), i.title) else facts(i.year.takeIf { it > 0 }?.toString(), i.progress?.let { _ -> i.left() }), 14f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END; setPadding(dp(16), 0, dp(16), dp(8)) })
        fun add(text: String, icon: Int, act: () -> Unit) = col.addView(button(text, icon, R.style.Row) { onBackPressed(); act() }, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        if (i.isShow) add("Open show", Icons.drawable.ic_info) { detail(i.id) }
        else {
            add(if (i.position > 0) "Resume" else "Play", Icons.drawable.ic_play) { play(i.id) }
            if (i.position > 0) add("Start over", Icons.drawable.ic_rotate_ccw) { play(i.id, 0.0) }
            add(if (i.isEpisode) "About this episode" else "About this movie", Icons.drawable.ic_info) { detail(i.id) }
            if (i.showId > 0 && screens.none { it.item == i.showId }) add("Go to show", Icons.drawable.ic_tv) { detail(i.showId, i.season, episode = i.id) }
        }
        if (!i.isEpisode) {
            val listed = i.userData?.watchlist == true
            add(if (listed) "Remove from watchlist" else "Add to watchlist", if (listed) Icons.drawable.ic_bookmark_fill else Icons.drawable.ic_bookmark) { change(if (listed) "Removed from your watchlist" else "Added to your watchlist") { setWatchlist(i, !listed) } }
        }
        if (!i.isShow) {
            add(if (i.watched) "Mark as not watched" else "Mark as watched", Icons.drawable.ic_circle_check) { change(if (i.watched) "Marked as not watched" else "Marked as watched") { setPlayed(i, !i.watched) } }
            if (i.position > 0) add("Remove from Continue Watching", Icons.drawable.ic_x) { change { forgetProgress(i) } }
        }
        col.setPadding(dp(12), dp(12), dp(12), dp(12))
        over(400, col, (0 until col.childCount).map(col::getChildAt).first { it.isFocusable })
    }

    /** Marks a title. The pages bring themselves up to date. */
    private fun change(done: String = "", act: suspend LexRepository.() -> Unit) = Lex.ask({ Lex.graph.repository.act() }, ::toast) { if (done.isNotEmpty()) Toast.makeText(this, done, Toast.LENGTH_SHORT).show() }

    private fun toast(text: String) = Toast.makeText(this, text, Toast.LENGTH_LONG).show()

    private fun problem(text: String) { say("Can’t play this", body(text), button("Close") { onBackPressed() }) }

    /** Fills a page's empty space: waiting, nothing there, or an error with another try. */
    private fun note(into: LinearLayout, text: String, more: View? = null, retry: (() -> Unit)? = null) {
        into.removeAllViews()
        val side = if (into.paddingStart > 0) 0 else dp(SIDE)
        val words = if (text.isEmpty()) ProgressBar(this).apply { indeterminateTintList = getColorStateList(R.color.quiet) } else body(text)
        into.addView(words, LinearLayout.LayoutParams(if (text.isEmpty()) dp(40) else dp(620), WRAP_CONTENT).apply { setMargins(side, dp(48), 0, 0) })
        if (retry == null) return
        val again = button("Try again") { note(into, ""); retry() }
        into.addView(if (more == null) line(GAP, again) else line(GAP, again, more), LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { setMargins(side, dp(24), 0, 0) })
        if (into.rootView.findFocus() == null) again.requestFocus()
    }

    // Signing in

    /** @param to where to sign in, or null to look for servers */
    private fun signIn(to: Server?) {
        val view = FrameLayout(this)
        val s = open(view)
        val col = column()
        view.addView(col, FrameLayout.LayoutParams(dp(440), WRAP_CONTENT, Gravity.CENTER))
        /** @param typing leaves room for the TV's keyboard, which takes the lower half */
        fun shell(head: String, help: String, typing: Boolean = false) {
            col.layoutParams = FrameLayout.LayoutParams(dp(440), WRAP_CONTENT, if (typing) Gravity.TOP or Gravity.CENTER_HORIZONTAL else Gravity.CENTER).apply { topMargin = if (typing) dp(TOP) else 0 }
            col.removeAllViews()
            col.addView(ImageView(this).apply { setImageResource(R.drawable.tv_wordmark) }, LinearLayout.LayoutParams(dp(96), dp(59)).apply { marginStart = -dp(2) }) // design: the wordmark’s own shape
            col.addView(title(head), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(if (typing) 8 else 16) })
            col.addView(body(help), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(4); bottomMargin = dp(if (typing) 0 else 8) })
        }
        fun add(v: View) = col.addView(v, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(12) })

        lateinit var servers: () -> Unit
        var looking: Job? = null
        val unready = "This server is new. Set it up in a browser first, then choose it again."
        fun account(server: Server) {
            looking?.cancel()
            shell("Sign in", facts(server.name, ServerAddress.short(server.url).removeSuffix(":${ServerAddress.PORT}")), true)
            s.back = { servers(); true }
            val wrong = body("").apply { setTextColor(getColor(R.color.problem)); visibility = View.GONE }
            lateinit var name: EditText
            lateinit var pass: EditText
            lateinit var go: TextView
            var sending = false
            fun send() {
                if (sending) return
                sending = true
                val form = col.getChildAt(0)
                wrong.visibility = View.GONE
                go.text = "Signing in…"
                Lex.signIn(server.url, server.name, name.text.toString(), pass.text.toString(), {
                    if (!form.isAttachedToWindow) return@signIn
                    sending = false
                    go.text = "Sign in"
                    wrong.text = it
                    wrong.visibility = View.VISIBLE
                    if (go.isFocused) pass.requestFocus()
                }, { form.isAttachedToWindow }) { start() }
            }
            name = field("Name", false, EditorInfo.IME_ACTION_NEXT) {}
            pass = field("Password", true, EditorInfo.IME_ACTION_DONE) { send() }
            go = button("Sign in", look = R.style.MainButton) { send() }
            // Typing with a remote goes wrong easily.
            lateinit var show: TextView
            show = button("Show password") {
                val on = pass.transformationMethod != null
                pass.transformationMethod = if (on) null else PasswordTransformationMethod.getInstance()
                pass.setSelection(pass.text.length)
                show.text = if (on) "Hide password" else "Show password"
            }
            listOf(name, pass, wrong).forEach(::add)
            col.addView(line(GAP, go, show, button("Other server") { servers() }), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(24) })
            name.requestFocus()
        }
        fun byHand(asked: Boolean = true) {
            looking?.cancel()
            shell("Where is Lex?", "The address you open Lex with in a browser, such as 192.168.1.10", true)
            // The search that led here by itself would only lead here again.
            s.back = { if (asked) servers(); asked }
            lateinit var at: EditText
            val wrong = body("").apply { setTextColor(getColor(R.color.problem)); visibility = View.GONE }
            lateinit var go: TextView
            fun no(why: String) {
                go.text = "Continue"
                wrong.text = why
                wrong.visibility = View.VISIBLE
                at.requestFocus()
            }
            fun next() {
                if (looking?.isActive == true) return
                val typed = at.text.trim().toString()
                if (typed.isEmpty() || typed.endsWith(".")) return no("The rest of the address is missing.")
                wrong.visibility = View.GONE
                go.text = "Connecting…"
                looking = scope.launch {
                    val server = try { Lex.finder.at(typed) } catch (e: NoServer) { return@launch no(e.why.words(typed, "TV")) }
                    if (server.isNew) no(unready) else account(server)
                }
            }
            at = field("Address", false, EditorInfo.IME_ACTION_DONE, true) { next() }
            add(at)
            add(wrong)
            go = button("Continue", look = R.style.MainButton) { next() }
            col.addView(line(GAP, go, button("Search again") { servers() }), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { topMargin = dp(24) })
            // Most likely it is on the same network as the TV.
            scope.launch {
                val network = Lex.finder.networks().first().singleOrNull() ?: return@launch
                if (at.text.isNotEmpty()) return@launch
                at.setText("$network.")
                at.setSelection(at.text.length)
            }
            at.requestFocus()
        }
        servers = {
            shell("Welcome", "Looking for Lex on your home network…")
            s.back = { false }
            col.requestFocus()
            val typed = button("Type an address") { byHand() }
            add(typed)
            typed.requestFocus()
            looking?.cancel()
            looking = scope.launch {
                val found = Lex.finder.scan(Lex.finder.networks().first(), Lex.graph.account.lastUrl).toList().distinctBy { it.url }.sortedBy { it.url }
                if (!top(s) || !typed.isAttachedToWindow) return@launch
                Log.i(TAG, "found ${found.size} servers")
                if (found.isEmpty()) return@launch byHand(false)
                shell("Welcome", if (found.size == 1) "Found Lex on your network" else "Choose your Lex server")
                val all = found.map { server -> button("${server.name} · ${server.url.toHttpUrl().host}") { if (server.isNew) toast(unready) else account(server) } }
                (all + button("Type an address") { byHand() }).forEach(::add)
                all[0].requestFocus()
            }
        }
        if (to == null) servers() else account(to)
    }

    // Home

    private fun home() {
        val view = FrameLayout(this)
        val s = open(view)
        val shelves = Shelves(this)
        view.addView(shelves)
        val tabs = line(GAP).apply { setPadding(dp(SIDE), dp(TOP), dp(SIDE), 0) }
        tabs.addView(ImageView(this).apply { setImageResource(R.drawable.tv_wordmark) }, LinearLayout.LayoutParams(dp(64), dp(39)).apply { marginEnd = dp(16) }) // design: the wordmark’s own shape
        val places = line(GAP).apply { setPadding(dp(8), dp(4), dp(8), dp(4)) }
        tabs.addView(sideways(places).apply { clipChildren = true; isHorizontalFadingEdgeEnabled = true }, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        // Libraries on the left, everything else on the right.
        val tools = line(GAP)
        tabs.addView(tools)
        tabs.addView(TextClock(this).apply { textSize = 16f; setTextColor(getColor(R.color.quiet)) })
        val content = column()
        shelves.list.addView(tabs, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        val rows = LinkedHashMap<String, HorizontalGridView>()
        note(content, "")
        shelves.list.addView(content)
        // Back goes to the top first, and only leaves from there.
        s.back = back@{
            if (tabs.hasFocus()) return@back false
            (places.getChildAt(0) ?: tools.getChildAt(0))?.requestFocus() == true
        }

        fun fill(r: Home) {
            if (places.childCount == 0) {
                for (l in r.libraries) places.addView(button(l.name) { library(l) })
                tools.addView(button("Search", Icons.drawable.ic_search) { search() })
                tools.addView(button("Account", Icons.drawable.ic_user) { account() }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginStart = dp(12); marginEnd = dp(24) })
                for (i in 0 until places.childCount) (places.getChildAt(i).layoutParams as LinearLayout.LayoutParams).marginEnd = dp(GAP)
            }
            val found = r.rows
            Log.i(TAG, "home: ${found.size} rows")
            val ids = found.map { it.id }
            if (ids == rows.keys.toList() && rows.isNotEmpty()) {
                for (row in found) rows[row.id]?.update(row.items)
                return
            }
            val held = shelves.list.indexOfChild(content) >= 0 && content.hasFocus()
            // Shelves come and go. Focus stays on its title if that is still there, and else nearby.
            val shelf = rows.values.indexOfFirst { it.hasFocus() }
            val shelfId = rows.keys.elementAtOrNull(shelf).orEmpty()
            val card = rows[shelfId]?.let { (it.adapter as Cards).items.getOrNull(it.selectedPosition)?.id }
            val fresh = rows.isEmpty()
            rows.clear()
            // The shelves sit directly in the list, which scrolls to them one by one.
            while (shelves.list.childCount > 1) shelves.list.removeViewAt(1)
            if (found.isEmpty()) {
                shelves.list.addView(content)
                return note(content, "Nothing here yet. Titles appear once Lex has found them.") { s.refresh() }
            }
            for (row in found) {
                val cards = Cards(row.kind == "landscape", false, { play(it.id) }, ::options) { detail(it.id) }
                cards.submit(row.items)
                val grid = strip(cards)
                rows[row.id] = grid
                shelves.list.addView(column(title(row.title, 20f).apply { setPadding(dp(SIDE), dp(12), dp(SIDE), 0) }, grid), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
            }
            if (!top(s)) return
            if (Lex.first("tip")) Toast.makeText(this, "Tip: hold OK on a poster for more choices.", Toast.LENGTH_LONG).show()
            if (shelf >= 0) {
                val grid = rows[shelfId] ?: rows.values.elementAt(minOf(shelf, rows.size - 1))
                grid.selectedPosition = maxOf(0, (grid.adapter as Cards).items.indexOfFirst { it.id == card })
                grid.requestFocus()
            } else if (fresh || held || view.findFocus() == null) shelves.list.getChildAt(1).requestFocus()
        }
        s.refresh = {
            Lex.ask({ Lex.graph.repository.home() }, { if (rows.isEmpty()) note(content, it, button("Other server") { leave(true) }) { s.refresh() } else toast(it) }, ::fill)
        }
        s.refresh()
    }

    private fun leave(elsewhere: Boolean) {
        inside = false
        Lex.signOut()
        start(elsewhere)
    }

    private fun account() {
        val at = ServerAddress.short(Lex.base)
        val words = body("Connected to $at")
        say("Account", words, button("Close") { onBackPressed() }, button("Sign out", Icons.drawable.ic_log_out) { leave(false) })
        Lex.ask({ me() }, {}) { words.text = "Signed in as ${it.user.name}\n${it.serverName.ifEmpty { "Lex" }} ${it.version.substringBefore(" (")} at $at\n\nTip: hold OK on a poster for more choices." }
    }

    // A library

    private data class Sort(val by: String, val descending: Boolean)

    private fun library(l: Library) {
        val view = FrameLayout(this).apply { setBackgroundColor(getColor(R.color.tv_ground)) }
        val s = open(view)
        val head = title(l.name)
        val sorts = Picks(this)
        val empty = column()
        val grid = (layoutInflater.inflate(R.layout.grid, root, false) as VerticalGridView).apply {
            setNumColumns(6)
            setColumnWidth(dp(POSTER))
            horizontalSpacing = dp(BETWEEN)
            verticalSpacing = dp(20)
            setPadding(dp(SIDE), dp(16), dp(SIDE), dp(40))
            clipToPadding = false
            clipChildren = false // the ring goes around the picture
            itemAnimator = null
        }
        val cards = Cards(false, false, { play(it.id) }, ::options) { detail(it.id) }
        grid.adapter = cards
        view.addView(column(line(24, head, sorts).apply { setPadding(dp(SIDE), dp(TOP), dp(SIDE), dp(8)) }, empty).apply {
            // In a frame of its own, so that it scrolls away under the buttons and not over them.
            addView(FrameLayout(context).apply { addView(grid) }, LinearLayout.LayoutParams(MATCH_PARENT, 0, 1f))
        })
        var sort = Sort("latest", true)
        var filter: String? = null
        var turn = 0
        var loading = false
        var more = true
        fun load(from: Int, count: Int, focus: Boolean, keep: Boolean = false) {
            val t = ++turn
            loading = true
            if (from == 0 && cards.items.isEmpty()) note(empty, "")
            Lex.ask({ items(l.id, sort.by, sort.descending, filter = filter, offset = from, limit = count) }, {
                if (t != turn) return@ask
                loading = false
                if (cards.items.isEmpty()) note(empty, it) { load(0, count, true) }
            }) { r ->
                if (t != turn) return@ask
                loading = false
                val got = r.items
                // Lex gives at most 500 at once. What lies beyond stays as it was.
                val rest = if (keep && got.size == count) cards.items.drop(count) else emptyList()
                if (rest.isEmpty()) more = got.size == count
                cards.submit(if (from == 0) got + rest else cards.items + got)
                empty.removeAllViews()
                if (cards.items.isEmpty()) note(empty, if (filter == null) "Nothing here yet." else "You’ve watched everything here.")
                head.text = l.name
                if (focus && top(s)) grid.requestFocus()
            }
        }
        val chips = listOf("Recently added" to sort, "A to Z" to Sort("title", false), "Release date" to Sort("premiere", true), "Rating" to Sort("rating", true))
        lateinit var unwatched: TextView
        fun mark() {
            sorts.chosen = sorts.getChildAt(chips.indexOfFirst { it.second == sort })
            chips.forEachIndexed { i, c -> sorts.getChildAt(i).isSelected = c.second == sort }
            unwatched.setCompoundDrawablesRelativeWithIntrinsicBounds(if (filter == null) Icons.drawable.ic_toggle_left else Icons.drawable.ic_toggle_right, 0, 0, 0)
            unwatched.stateDescription(if (filter == null) "Off" else "On")
        }
        fun again() {
            mark()
            grid.scrollToPosition(0)
            grid.selectedPosition = 0
            load(0, 60, false)
        }
        for ((n, by) in chips) sorts.addView(button(n, look = R.style.Pick) { sort = by; again() }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = dp(4) })
        unwatched = button("Only unwatched") { filter = if (filter == null) "unplayed" else null; again() }
        sorts.addView(unwatched, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginStart = dp(20) })
        mark()
        grid.addOnChildViewHolderSelectedListener(object : OnChildViewHolderSelectedListener() {
            override fun onChildViewHolderSelected(parent: RecyclerView, child: RecyclerView.ViewHolder?, position: Int, sub: Int) {
                if (more && !loading && position >= cards.items.size - 18) grid.post { if (more && !loading) load(cards.items.size, 60, false) }
            }
        })
        s.refresh = { if (cards.items.isNotEmpty()) load(0, cards.items.size.coerceIn(60, 500), false, true) }
        load(0, 60, true)
        sorts.getChildAt(0).requestFocus()
    }

    // Search

    private fun search() {
        val view = FrameLayout(this).apply { setBackgroundColor(getColor(R.color.tv_ground)) }
        val s = open(view)
        s.search = true
        val shelves = Shelves(this)
        view.addView(shelves)
        lateinit var found: () -> Unit
        val box = field("Movie, show or episode", false, EditorInfo.IME_ACTION_SEARCH) { found() }
        val speak = mic("Say a movie, show or episode") { if (top(s)) { box.setText(it); box.setSelection(box.text.length); found() } }
        shelves.list.addView(LinearLayout(this).apply {
            setPadding(dp(SIDE), dp(TOP), dp(SIDE), dp(8))
            gravity = Gravity.CENTER_VERTICAL
            addView(title("Search"), LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = dp(24) })
            if (speak != null) addView(speak, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = dp(GAP) })
            addView(box, LinearLayout.LayoutParams(dp(520), WRAP_CONTENT))
        })
        // The text box beside it counts as below it, by a hair.
        speak?.setOnKeyListener { _, key, e ->
            if (key != KeyEvent.KEYCODE_DPAD_DOWN) return@setOnKeyListener false
            if (e.action == KeyEvent.ACTION_DOWN) (1 until shelves.list.childCount).firstOrNull { shelves.list.getChildAt(it).requestFocus(View.FOCUS_DOWN) }
            true
        }
        var turn = 0
        val rows = LinkedHashMap<String, HorizontalGridView>()
        // Someone is done typing and waits for what was found.
        var eager = false
        fun look(again: Boolean) {
            val q = box.text.toString().trim()
            val t = ++turn
            fun clear() {
                rows.clear()
                while (shelves.list.childCount > 1) shelves.list.removeViewAt(1)
                if (top(s) && view.findFocus() == null) (speak ?: box).requestFocus()
            }
            fun tell(text: String) { clear(); shelves.list.addView(body(text).apply { setPadding(dp(SIDE), dp(32), dp(SIDE), 0) }) }
            if (q.isEmpty()) {
                tell(if (speak != null) "Press OK and say what you want to watch, or go right to type." else "Type part of a title. Results appear as you type.")
                if (Lex.searches.isNotEmpty()) shelves.list.addView(title("Searched before", 20f).apply { setPadding(dp(SIDE), dp(24), dp(SIDE), 0) })
                for (old in Lex.searches) shelves.list.addView(button(old) { box.setText(old); box.setSelection(old.length); found() }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { setMargins(dp(SIDE), dp(12), dp(SIDE), 0) })
                if (Lex.searches.isNotEmpty()) shelves.list.addView(button("Clear these") { Lex.graph.settings.forgetSearches(); look(false) }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { setMargins(dp(SIDE), dp(24), dp(SIDE), 0) })
                return
            }
            Lex.ask({ search(q) }, { if (t == turn && !(again && rows.isNotEmpty())) tell(it) }) { r ->
                if (t != turn) return@ask
                val all = listOf("Movies" to r.movies, "Shows" to r.shows, "Episodes" to r.episodes).filter { it.second.isNotEmpty() }
                if (again && rows.isNotEmpty() && all.map { it.first } == rows.keys.toList()) {
                    for ((name, items) in all) rows[name]?.update(items)
                    return@ask
                }
                val held = rows.values.any { it.hasFocus() }
                clear()
                for ((name, found) in all) {
                    // Only a search that led somewhere is worth keeping.
                    val cards = Cards(name == "Episodes", false, { Lex.graph.settings.searched(q); play(it.id) }, { Lex.graph.settings.searched(q); options(it) }) { Lex.graph.settings.searched(q); detail(it.id) }
                    cards.submit(found)
                    val grid = strip(cards)
                    rows[name] = grid
                    shelves.list.addView(column(title(name, 20f).apply { setPadding(dp(SIDE), dp(12), dp(SIDE), 0) }, grid), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
                }
                if (shelves.list.childCount == 1) tell("Nothing found for “$q”. Try fewer words, or another spelling.")
                if (eager && top(s) && rows.isNotEmpty()) rows.values.first().requestFocus()
                else if (held && top(s)) box.requestFocus()
                eager = false
            }
        }
        val soon = Runnable { look(false) }
        found = {
            box.removeCallbacks(soon)
            eager = box.text.isNotBlank()
            look(false)
        }
        look(false)
        box.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(t: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(t: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(t: Editable?) { eager = false; turn++; box.removeCallbacks(soon); box.postDelayed(soon, 350) }
        })
        s.refresh = { look(true) }
        if (speak != null) speak.requestFocus()
        else {
            box.requestFocus()
            box.post { box.showKeyboard() }
        }
    }

    // One title

    private fun detail(id: Long, season: Int = -1, instead: Boolean = false, episode: Long = 0) {
        val view = FrameLayout(this).apply { setBackgroundColor(getColor(R.color.tv_ground)) }
        val s = open(view, instead)
        s.item = id
        val back = ImageView(this).apply { scaleType = ImageView.ScaleType.CENTER_CROP }
        val shade = View(this)
        val picture = FrameLayout(this).apply {
            val ground = getColor(R.color.tv_ground)
            addView(back, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
            addView(View(context).apply { background = GradientDrawable(GradientDrawable.Orientation.LEFT_RIGHT, intArrayOf(ground, ground and 0x99FFFFFF.toInt(), ground and 0x22FFFFFF)) }, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
            addView(shade.apply { background = GradientDrawable(GradientDrawable.Orientation.BOTTOM_TOP, intArrayOf(ground, ground and 0x00FFFFFF)) }, FrameLayout.LayoutParams(MATCH_PARENT, dp(160), Gravity.BOTTOM))
        }
        view.addView(picture, FrameLayout.LayoutParams(dp(660), dp(372), Gravity.TOP or Gravity.END))
        val shelves = Shelves(this)
        view.addView(shelves)
        val head = column().apply { setPadding(dp(SIDE), dp(TOP), 0, 0) }
        shelves.list.addView(head)
        note(head, "")
        var buttons: LinearLayout? = null
        var seasons: Picks? = null
        var picked = season

        var wanted = episode
        s.season = { n, e -> picked = n; wanted = e; s.stale = true }
        var episodes: HorizontalGridView? = null
        var turn = 0
        var shown = -1
        fun mark(n: Int) { seasons?.let { row -> for (i in 0 until row.childCount) row.getChildAt(i).apply { isSelected = tag == n; if (tag == n) row.chosen = this } } }
        /** Until a season is there, nobody can open an episode of the one before. */
        fun ready(on: Boolean) { episodes?.apply { alpha = if (on) 1f else 0.35f; descendantFocusability = if (on) FrameLayout.FOCUS_AFTER_DESCENDANTS else FrameLayout.FOCUS_BLOCK_DESCENDANTS } }

        fun showSeason(it: Item, focusOn: Long?) {
            val n = it.season
            val t = ++turn
            picked = n
            mark(n)
            ready(n == shown)
            Lex.ask({ detail(it.id) }, { m ->
                if (t != turn) return@ask
                if (shown >= 0) picked = shown
                mark(picked)
                ready(true)
                toast(m)
            }) { r ->
                if (t != turn) return@ask
                val list = r.children
                val grid = episodes ?: strip(Cards(true, true, { e -> play(e.id) }, ::options) { e -> detail(e.id) }).also { g ->
                    episodes = g
                    shelves.list.addView(g, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
                }
                if (shown == n && focusOn == null) grid.update(list)
                else {
                    (grid.adapter as Cards).submit(list)
                    grid.selectedPosition = maxOf(0, list.indexOfFirst { e -> e.id == focusOn })
                }
                shown = n
                ready(true)
            }
        }

        fun fill(r: Detail) {
            val item = r.item
            val children = r.children
            val show = r.show
            val file = r.files.firstOrNull()
            // Keeps focus on the same button when the page is brought up to date.
            val held = buttons?.let { b -> (0 until b.childCount).firstOrNull { i -> b.getChildAt(i).isFocused }?.let { i -> b.getChildAt(i).tag } }
            val inHead = head.hasFocus()
            if (children.isEmpty()) {
                // Nothing goes under this, so the picture fills the screen and the words sit at its foot.
                picture.layoutParams = FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT)
                shade.layoutParams = FrameLayout.LayoutParams(MATCH_PARENT, dp(400), Gravity.BOTTOM)
                head.gravity = Gravity.BOTTOM
                head.minimumHeight = resources.displayMetrics.heightPixels - dp(24)
            }
            head.removeAllViews()
            fun words(v: View, top: Int, width: Int = 560) = head.addView(v, LinearLayout.LayoutParams(dp(width), WRAP_CONTENT).apply { topMargin = dp(top) })
            if (item.isEpisode && show != null) words(body(show.title).apply { setTextColor(getColor(R.color.brand)) }, 0)
            words(title(item.title, 36f).apply { maxLines = 2; ellipsize = TextUtils.TruncateAt.END }, 4)
            val length = file?.duration ?: 0.0
            words(body(facts(
                if (item.isEpisode) "Season ${item.season}, episode ${item.episode}" else "",
                item.year.takeIf { y -> y > 0 }?.toString().orEmpty(),
                if (length > 0) length(length) else "",
                item.contentRating,
                item.rating.takeIf { n -> n > 0 }?.let { n -> "%.1f/10".format(n) }.orEmpty(),
                item.genres.take(3).joinToString(", "),
            ), 14f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END }, 8)
            val about = item.overview.ifEmpty { item.tagline }
            if (about.isNotEmpty()) words(body(about, 16f).apply { maxLines = if (children.isEmpty()) 6 else 3; ellipsize = TextUtils.TruncateAt.END; setTextColor(getColor(R.color.text)) }, 16)
            if (file != null) words(body(facts(file), 14f).apply { maxLines = 2; ellipsize = TextUtils.TruncateAt.END }, 12)

            val row = line(GAP)
            buttons = row
            fun add(key: String, b: TextView) = row.addView(b.apply { tag = key })
            if (children.isEmpty()) {
                val at = item.position
                add("play", button(if (at > 0) "Resume, ${length(length - at)} left" else "Play", Icons.drawable.ic_play_fill, R.style.MainButton) { play(id) })
                if (at > 0) add("start", button("Start over", Icons.drawable.ic_rotate_ccw) { play(id, 0.0) })
                r.next?.let { n -> add("next", button("Next episode", Icons.drawable.ic_skip_forward) { detail(n.id, instead = true) }) }
                if (show != null) add("all", button("All episodes", Icons.drawable.ic_list_video) {
                    val page = screens.indexOfLast { p -> p.item == show.id }
                    if (page < 0) detail(show.id, item.season, true, id)
                    else {
                        screens[page].season(item.season, id)
                        goBack(page)
                    }
                })
            } else r.nextEpisode?.let { n ->
                add("play", button("${if (n.position > 0) "Resume" else "Play"} ${n.number()}", Icons.drawable.ic_play_fill, R.style.MainButton) { play(n.id) })
            }
            val seen = if (children.isEmpty()) item.watched else children.all { c -> c.unplayedCount == 0 }
            add("seen", button(if (seen) "Watched" else "Mark as watched", if (seen) Icons.drawable.ic_check else Icons.drawable.ic_circle_check) {
                val mark = { change { setPlayed(item, !seen) } }
                if (children.isEmpty()) mark()
                else ask(if (seen) "Mark all of it as not watched?" else "Mark all of it as watched?", "This changes every episode of ${item.title}${if (seen) "" else ", ${children.sumOf { c -> c.unplayedCount }} in all"}.", if (seen) "Mark as not watched" else "Mark as watched") { mark() }
            })
            if (!item.isEpisode) {
                val listed = item.userData?.watchlist == true
                add("list", button(if (listed) "On your watchlist" else "Add to watchlist", if (listed) Icons.drawable.ic_bookmark_fill else Icons.drawable.ic_bookmark) { change { setWatchlist(item, !listed) } })
            }
            for (i in 0 until row.childCount) (row.getChildAt(i).layoutParams as LinearLayout.LayoutParams).marginEnd = dp(GAP)
            // It scrolls when the buttons are too many, and clips nothing that grows in focus.
            row.setPadding(dp(SIDE), dp(4), dp(SIDE), dp(4))
            head.addView(sideways(row), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { marginStart = -dp(SIDE); topMargin = dp(16); bottomMargin = dp(12) })
            if (top(s) && (inHead || view.findFocus() == null)) ((0 until row.childCount).map(row::getChildAt).firstOrNull { b -> b.tag == held } ?: row.getChildAt(0)).requestFocus()

            if (back.drawable == null) Art.show(back, if (item.isEpisode) Images.wide(item, 1280) else Images.backdrop(item))
            if (children.isEmpty()) return
            // A show: its seasons, and the episodes of one.
            val next = r.nextEpisode
            val all = children.filter { c -> c.isSeason }
            if (all.isEmpty()) return
            val open = all.firstOrNull { c -> c.season == picked } ?: all.firstOrNull { c -> c.season == (next?.season ?: 1) } ?: all[0]
            if (seasons == null) {
                val names = Picks(this).apply { setPadding(dp(SIDE), dp(4), dp(SIDE), dp(4)) }
                // Resting on a season shows it. Whoever then goes down gets that season's episodes.
                for (c in all) names.addView(button(c.title.ifEmpty { "Season ${c.season}" }, look = R.style.Pick) { showSeason(c, 0) }.apply {
                    tag = c.season
                    val soon = Runnable { if (picked != tag) showSeason(c, 0) }
                    setOnFocusChangeListener { v, on -> v.removeCallbacks(soon); if (on) v.postDelayed(soon, 250) }
                }, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = dp(4) })
                seasons = names
                shelves.list.addView(sideways(names), LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
                showSeason(open, wanted.takeIf { e -> e > 0 } ?: next?.id)
            } else showSeason(open, wanted.takeIf { e -> e > 0 })
            wanted = 0
        }
        s.refresh = { Lex.ask({ detail(id) }, { if (buttons == null) note(head, it) { s.refresh() } }, ::fill) }
        s.refresh()
    }

    /** What is in the file: picture, sound and subtitles. */
    private fun facts(file: MediaFile): String {
        val (w, h) = file.width to file.height
        val size = when { w >= 3200 || h >= 2000 -> "4K"; w >= 1800 || h >= 1000 -> "1080p"; w >= 1200 || h >= 700 -> "720p"; h > 0 -> "${h}p"; else -> "" }
        val sound = file.audio.map { listOf(Languages.name(it.language), when (it.channels) { 0 -> ""; 1 -> "mono"; 2 -> "stereo"; 6 -> "5.1"; 8 -> "7.1"; else -> "" }).filter(String::isNotEmpty).joinToString(" ") }.filter(String::isNotEmpty).distinct()
        val text = file.subtitles.orEmpty().map { Languages.name(it.language) }.filter(String::isNotEmpty).distinct()
        fun few(l: List<String>) = l.take(3).joinToString(", ") + if (l.size > 3) " and ${l.size - 3} more" else ""
        return listOf(listOf(size, file.hdr).filter(String::isNotEmpty).joinToString(" "), few(sound), if (text.isEmpty()) "" else "Subtitles: ${few(text)}").let { facts(*it.toTypedArray()) }
    }
}
