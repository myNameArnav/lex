package io.github.mynamearnav.lex.player.text

import android.content.Context
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ForwardingRenderer
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.text.TextOutput

/** Shows subtitles earlier or later than the file says, by telling only their part of the player another time. */
@OptIn(UnstableApi::class)
open class ShiftedText(context: Context) : DefaultRenderersFactory(context) {
    /** How much later, in milliseconds. The player reads it on its own thread. */
    @Volatile var shift = 0L

    override fun buildTextRenderers(context: Context, output: TextOutput, outputLooper: Looper, extensionRendererMode: Int, out: ArrayList<Renderer>) {
        val from = out.size
        super.buildTextRenderers(context, output, outputLooper, extensionRendererMode, out)
        for (i in from..<out.size) out[i] = object : ForwardingRenderer(out[i]) {
            override fun render(positionUs: Long, elapsedRealtimeUs: Long) = super.render(positionUs - shift * 1000, elapsedRealtimeUs)

            // A subtitle that lasts longer than the film would hold up its end: the player only
            // tells its own class when the film is over.
            override fun isEnded() = super.isEnded() || isCurrentStreamFinal
        }
    }
}
