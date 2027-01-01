package io.github.mynamearnav.lex.player

import android.app.PendingIntent
import android.app.PictureInPictureParams
import android.app.RemoteAction
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.graphics.Rect
import android.graphics.drawable.Icon
import android.os.Build
import android.util.Rational
import androidx.activity.ComponentActivity
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.core.content.ContextCompat
import androidx.lifecycle.lifecycleScope
import androidx.media3.common.util.UnstableApi
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.graph
import kotlinx.coroutines.launch

/** The small window that stays when someone goes elsewhere while a film plays. */
@OptIn(UnstableApi::class)
class PictureInPicture(private val activity: ComponentActivity) {
    val possible = activity.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)
    private var playback: Playback? = null
    /** Where the film is in the window. Android starts the small window from there. */
    private var place by mutableStateOf(Rect())
    private val action = "${activity.packageName}.PIP"

    private val buttons = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val p = playback ?: return
            when (val by = intent.getIntExtra("skip", 0)) { 0 -> p.toggle(); else -> p.skip(by) }
        }
    }

    fun follow(p: Playback) {
        if (!possible) return
        playback = p
        ContextCompat.registerReceiver(activity, buttons, IntentFilter(action), ContextCompat.RECEIVER_NOT_EXPORTED)
        activity.lifecycleScope.launch { snapshotFlow { params(p) }.collect { runCatching { activity.setPictureInPictureParams(it) } } }
    }

    fun moved(to: Rect) { place = to }

    fun enter() {
        val p = playback ?: return
        runCatching { activity.enterPictureInPictureMode(params(p)) }
    }

    fun close() { if (playback != null) activity.unregisterReceiver(buttons) }

    private fun params(p: Playback): PictureInPictureParams {
        val prefs = activity.graph.preferences.current.value
        val on = p.playing && p.stage == Stage.On
        return PictureInPictureParams.Builder()
            .setAspectRatio(shape(p.size.width * p.size.pixelWidthHeightRatio, p.size.height.toFloat()))
            .setSourceRectHint(place.takeIf { !it.isEmpty })
            .setActions(
                listOf(
                    button(R.drawable.ic_rotate_ccw, "Back ${prefs.skipBack} seconds", -prefs.skipBack),
                    if (p.playing) button(R.drawable.ic_pause_fill, "Pause", 0) else button(R.drawable.ic_play_fill, "Play", 0),
                    button(R.drawable.ic_rotate_cw, "Forward ${prefs.skipForward} seconds", prefs.skipForward),
                ),
            )
            .apply { if (Build.VERSION.SDK_INT >= 31) setAutoEnterEnabled(on).setSeamlessResizeEnabled(true) }
            .build()
    }

    private fun button(icon: Int, name: String, skip: Int) = RemoteAction(
        Icon.createWithResource(activity, icon), name, name,
        PendingIntent.getBroadcast(activity, skip, Intent(action).setPackage(activity.packageName).putExtra("skip", skip), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT),
    )

    companion object {
        /** Android refuses anything wider than 2.39:1, which many films are, and as tall. */
        fun shape(width: Float, height: Float): Rational {
            val ratio = if (width > 0 && height > 0) (width / height).coerceIn(1 / 2.39f, 2.39f) else 16 / 9f
            return Rational((ratio * 1000).toInt().coerceIn(419, 2389), 1000)
        }
    }
}
