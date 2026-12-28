package app.plonk.tv;

import android.content.Context;
import android.os.Looper;
import androidx.annotation.OptIn;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.exoplayer.DefaultRenderersFactory;
import androidx.media3.exoplayer.ExoPlaybackException;
import androidx.media3.exoplayer.ForwardingRenderer;
import androidx.media3.exoplayer.Renderer;
import androidx.media3.exoplayer.text.TextOutput;
import java.util.ArrayList;

/** Can show subtitles earlier or later than the file says, by telling only their part of the player another time. */
@OptIn(markerClass = UnstableApi.class)
class ShiftedText extends DefaultRenderersFactory {
  /** How much later, in microseconds. The player reads it on its own thread. */
  private volatile long shiftUs;

  ShiftedText(Context c) { super(c); }

  /** @param ms how much later, or negative for earlier */
  void set(long ms) { shiftUs = ms * 1000; }

  long get() { return shiftUs / 1000; }

  @Override protected void buildTextRenderers(Context c, TextOutput output, Looper looper, int extensions, ArrayList<Renderer> out) {
    int from = out.size();
    super.buildTextRenderers(c, output, looper, extensions, out);
    for (int i = from; i < out.size(); i++) out.set(i, new ForwardingRenderer(out.get(i)) {
      @Override public void render(long positionUs, long elapsedRealtimeUs) throws ExoPlaybackException {
        super.render(positionUs - shiftUs, elapsedRealtimeUs);
      }

      // The player only tells its own class when the film ends. Without this, a subtitle that
      // lasts longer than the film would hold up the end.
      @Override public boolean isEnded() { return super.isEnded() || isCurrentStreamFinal(); }
    });
  }
}
