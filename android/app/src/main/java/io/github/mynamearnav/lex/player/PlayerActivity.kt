package io.github.mynamearnav.lex.player

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.view.KeyEvent
import android.view.WindowManager
import android.app.PictureInPictureUiState
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.annotation.RequiresApi
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import io.github.mynamearnav.lex.MainActivity
import io.github.mynamearnav.lex.data.Item
import io.github.mynamearnav.lex.data.lexJson
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.ui.PlayerScreen
import io.github.mynamearnav.lex.ui.theme.LexTheme
import kotlinx.coroutines.launch

/** The player's screen. What plays lives in [PlaybackService], so that turning the phone or picture-in-picture don't touch it. */
class PlayerActivity : ComponentActivity() {
    private var playback by mutableStateOf<Playback?>(null)
    /** Shown until the service is there, which takes a moment. */
    private var item by mutableStateOf<Item?>(null)
    /** What to start once it is. */
    private var asked: (Playback) -> Unit = {}
    /** In picture-in-picture, or on the way there: only the film shows. */
    private var small by mutableStateOf(false)
    private var turned by mutableStateOf(Turn.Usual)
    private lateinit var pip: PictureInPicture
    private var bound = false
    private val closed: () -> Unit = ::leave
    /** On the way back to Lex already. */
    private var left = false

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            val p = (binder as PlaybackService.Local).playback
            p.onClosed = closed
            asked(p)
            asked = {}
            playback = p
            pip.follow(p)
            lifecycleScope.launch { snapshotFlow { p.playing && p.stage in setOf(Stage.On, Stage.Starting) }.collect(::stayOn) }
            lifecycleScope.launch { snapshotFlow { turned to upright(p) }.collect { turn() } }
        }

        override fun onServiceDisconnected(name: ComponentName) { playback = null }
    }

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val dark = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
        enableEdgeToEdge(dark, dark)
        hideBars()
        if (Build.VERSION.SDK_INT >= 29) window.isNavigationBarContrastEnforced = false
        pip = PictureInPicture(this)
        val request = Request.from(intent)
        if (request == null || graph.account.current.value == null) {
            // From a notification that outlived the app.
            finishAndRemoveTask()
            return
        }
        item = request.item
        if (state == null) asked = { open(it, request) }
        else {
            // Android ended the app meanwhile, unless it still plays. Then it waits where it was.
            turned = Turn.entries[state.getInt("turned")]
            val saved = state.getString("item")?.let { lexJson.decodeFromString<Item>(it) } ?: request.item
            item = saved
            asked = { if (it.item == null) it.open(saved, state.getDouble("at"), state.getLong("file"), play = false) }
        }
        turn()
        bound = bindService(Intent(this, PlaybackService::class.java).setAction(PlaybackService.LOCAL), connection, BIND_AUTO_CREATE)
        setContent {
            LexTheme(dark = true) {
                PlayerScreen(playback, playback?.item ?: item, small, turned, { turned = it }, pip::enter.takeIf { pip.possible }, pip::moved, ::close)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        // Tapping the notification only brings back what is on.
        val request = Request.from(intent) ?: return
        setIntent(intent)
        turned = Turn.Usual
        val p = playback
        if (p != null) open(p, request) else asked = { open(it, request) }
    }

    private fun open(p: Playback, r: Request) {
        // The same title again, such as from its page while it is in picture-in-picture.
        val on = p.has(r.item.id, r.file) && p.stage !is Stage.Failed && p.stage != Stage.Ended && r.from == null
        if (on) p.play() else p.open(r.item, r.from, r.file)
    }

    private fun close() {
        playback?.close() ?: leave()
    }

    /** Back to where someone was browsing, also when picture-in-picture had left that behind. */
    private fun leave() {
        if (isFinishing) return
        val dismissed = isInPictureInPictureMode || !lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        left = true
        finishAndRemoveTask()
        if (!dismissed) showLex()
    }

    private fun showLex() = startActivity(Intent(this, MainActivity::class.java).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))

    // Coming and going

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        // Dialogs and Android's own panels bring them back.
        if (hasFocus) hideBars()
    }

    private fun hideBars() = WindowCompat.getInsetsController(window, window.decorView).run {
        systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        hide(WindowInsetsCompat.Type.systemBars())
    }

    override fun onStart() {
        super.onStart()
        small = isInPictureInPictureMode
    }

    /** Someone left, or turned the screen off. In picture-in-picture this only comes when that closes. */
    override fun onStop() {
        super.onStop()
        playback?.takeIf { !isFinishing }?.let {
            it.pause()
            it.report()
        }
    }

    /** Went back: silent at once, not when Android gets round to ending this. */
    override fun onPause() {
        super.onPause()
        if (!isFinishing) return
        // Android's own Back only ends this, and Lex isn't behind it any more after picture-in-picture.
        // To handle Back here instead would lose the animation that shows what is behind.
        if (!left && !isInPictureInPictureMode) showLex()
        playback?.close()
    }

    override fun onDestroy() {
        if (::pip.isInitialized) pip.close()
        // The next one may have come already.
        playback?.let { if (it.onClosed === closed) it.onClosed = {} }
        if (bound) unbindService(connection)
        super.onDestroy()
    }

    override fun onSaveInstanceState(state: Bundle) {
        super.onSaveInstanceState(state)
        val p = playback ?: return
        state.putString("item", p.item?.let(::slim))
        state.putDouble("at", p.here)
        state.putLong("file", p.now?.file?.id ?: 0)
        state.putInt("turned", turned.ordinal)
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        // Newer versions of Android do this by themselves.
        if (Build.VERSION.SDK_INT < 31 && playback?.playing == true && playback?.stage == Stage.On) pip.enter()
    }

    @RequiresApi(35)
    override fun onPictureInPictureUiStateChanged(state: PictureInPictureUiState) {
        super.onPictureInPictureUiStateChanged(state)
        small = state.isTransitioningToPip || isInPictureInPictureMode
    }

    override fun onPictureInPictureModeChanged(on: Boolean, config: Configuration) {
        super.onPictureInPictureModeChanged(on, config)
        small = on
        // Its window was closed, not made large again.
        if (!on && !lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) close()
    }

    override fun onKeyDown(code: Int, event: KeyEvent): Boolean {
        val p = playback ?: return super.onKeyDown(code, event)
        when (code) {
            KeyEvent.KEYCODE_SPACE, KeyEvent.KEYCODE_K -> p.toggle()
            KeyEvent.KEYCODE_J -> p.skip(-graph.preferences.current.value.skipBack)
            KeyEvent.KEYCODE_L -> p.skip(graph.preferences.current.value.skipForward)
            KeyEvent.KEYCODE_ESCAPE -> onBackPressedDispatcher.onBackPressed()
            else -> return super.onKeyDown(code, event)
        }
        return true
    }

    private fun stayOn(on: Boolean) = if (on) window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) else window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

    // Turning

    private fun upright(p: Playback) = p.now?.file?.let { it.width in 1..<it.height } == true

    /** A phone turns to fit the film. Larger screens show it well either way. */
    private fun turn() {
        val phone = resources.configuration.smallestScreenWidthDp < 600
        requestedOrientation = when (turned) {
            Turn.Usual -> if (!phone) ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED else if (playback?.let(::upright) == true) ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT else ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            Turn.Free -> ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR
            Turn.Landscape -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            Turn.Portrait -> ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
        }
    }

    private class Request(val item: Item, val from: Double?, val file: Long) {
        companion object {
            fun from(i: Intent) = i.getStringExtra("item")?.let { Request(lexJson.decodeFromString(it), if (i.hasExtra("from")) i.getDoubleExtra("from", 0.0) else null, i.getLongExtra("file", 0)) }
        }
    }

    companion object {
        /** @param from seconds, or null to go on where someone stopped. @param file 0 for the best one, or an extra's */
        fun intent(context: Context, item: Item, from: Double?, file: Long): Intent = Intent(context, PlayerActivity::class.java)
            .putExtra("item", slim(item)).putExtra("file", file).apply { if (from != null) putExtra("from", from) }

        /** Enough for its name and pictures. An intent has little room. */
        private fun slim(i: Item) = lexJson.encodeToString(Item.serializer(), i.copy(overview = "", cast = emptyList(), genres = emptyList(), studios = emptyList()))
    }
}

/** How the screen turns. */
enum class Turn { /** As the film is. */ Usual, Landscape, Portrait, /** With the phone. */ Free }
