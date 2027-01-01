// From Plonk, MIT licence: see android/licenses/Plonk-MIT.txt.
package io.github.mynamearnav.lex.player.text;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.AttributeSet;
import android.util.Log;
import android.view.View;
import io.github.mynamearnav.lex.player.text.StyledText.Font;
import io.github.mynamearnav.lex.player.text.StyledText.Line;
import io.github.mynamearnav.lex.player.text.StyledText.Script;
import io.github.peerless2012.ass.Ass;
import io.github.peerless2012.ass.AssFrame;
import io.github.peerless2012.ass.AssRender;
import io.github.peerless2012.ass.AssTex;
import io.github.peerless2012.ass.AssTexType;
import io.github.peerless2012.ass.AssTrack;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.function.LongSupplier;

/** Draws styled subtitles over the video. libass works them out on its own thread, so a hard one can't hold up the screen. */
public final class StyledView extends View {
  /** Often enough for a line that moves. */
  private static final int EVERY_MS = 33;

  private final Paint paint = new Paint();
  private final Runnable tick = this::tick;
  private LongSupplier clock;
  private Artist artist;
  private AssTex[] images;
  private boolean active, busy;
  private long drawn;
  private int videoWidth, videoHeight;
  private float scale = 1;

  public StyledView(Context c) { super(c); }

  public StyledView(Context c, AttributeSet a) { super(c, a); }

  /** The time to draw for, in milliseconds. */
  public void setClock(LongSupplier c) { clock = c; }

  /** How much larger than usual the text should be. */
  public void setScale(float s) {
    if (s == scale) return;
    scale = s;
    resize();
  }

  /** The video this covers exactly, or 0 if it covers something else. */
  public void setVideoSize(int width, int height) {
    videoWidth = width;
    videoHeight = height;
    resize();
  }

  /** The lines on screen from now on. */
  public void show(List<Line> lines) {
    active = !lines.isEmpty();
    removeCallbacks(tick);
    if (!active) {
      put(null);
      return;
    }
    if (artist == null) {
      artist = new Artist();
      resize();
    }
    Artist a = artist;
    a.handler.post(() -> a.add(lines));
    drawn = -1;
    tick();
  }

  private void resize() {
    Artist a = artist;
    int w = getWidth(), h = getHeight(), vw = videoWidth, vh = videoHeight;
    float s = scale;
    if (a == null || w == 0 || h == 0) return;
    a.handler.post(() -> a.size(w, h, vw, vh, s));
    drawn = -1;
  }

  @Override protected void onSizeChanged(int w, int h, int oldW, int oldH) { resize(); }

  @Override protected void onDetachedFromWindow() {
    super.onDetachedFromWindow();
    show(List.of());
    if (artist != null) artist.close();
    artist = null;
    busy = false;
  }

  private void tick() {
    if (!active) return;
    postDelayed(tick, EVERY_MS);
    long now = clock.getAsLong();
    if (busy || now == drawn) return;
    drawn = now;
    busy = true;
    Artist a = artist;
    a.handler.post(() -> {
      AssTex[] next = a.draw(now);
      post(() -> {
        if (a != artist) return;
        busy = false;
        if (active) put(next);
      });
    });
  }

  private void put(AssTex[] next) {
    if (images == next) return;
    images = next;
    invalidate();
  }

  @Override protected void onDraw(Canvas c) {
    if (images == null) return;
    for (AssTex t : images) {
      if (t.getBitmap() == null) continue;
      int rgba = t.getColor();
      paint.setColor(Color.argb(255 - (rgba & 255), rgba >>> 24, rgba >> 16 & 255, rgba >> 8 & 255)); // design: what the subtitles ask for
      c.drawBitmap(t.getBitmap(), t.getX(), t.getY(), paint);
    }
  }

  /** Everything that touches libass. Used only on its own thread. */
  private static final class Artist {
    final Handler handler;
    private Script script;
    private Ass ass;
    private AssRender render;
    private AssTrack track;
    private AssTex[] last;
    private int width, height, videoWidth, videoHeight;
    private float scale = 1;
    private boolean broken;

    Artist() {
      HandlerThread t = new HandlerThread("styled");
      t.start();
      handler = new Handler(t.getLooper());
    }

    void size(int w, int h, int vw, int vh, float s) {
      width = w;
      height = h;
      videoWidth = vw;
      videoHeight = vh;
      scale = s;
      apply();
    }

    private void apply() {
      if (render == null || width == 0) return;
      render.setFrameSize(width, height);
      render.setStorageSize(videoWidth > 0 ? videoWidth : width, videoWidth > 0 ? videoHeight : height);
      render.setFontScale(scale);
    }

    void add(List<Line> lines) {
      Script s = lines.get(0).script();
      if (s == null || broken) return;
      if (s != script) start(s);
      if (track == null) return;
      // libass skips the ones it already has.
      for (Line l : lines) if (l.script() == s) {
        byte[] b = l.text().getBytes(StandardCharsets.UTF_8);
        track.readChunk(l.start(), l.duration(), b, 0, b.length);
      }
    }

    private void start(Script s) {
      release();
      script = s;
      try {
        ass = new Ass();
      } catch (LinkageError e) {
        Log.w("LexPlayer", "can't draw styled subtitles: " + e);
        broken = true;
        return;
      }
      for (Font f : s.fonts()) ass.addFont(f.name(), f.data());
      render = ass.createRender();
      // The library's own limits are meant for a computer.
      render.setCacheLimit(2000, 24);
      track = ass.createTrack();
      track.readBuffer(s.header(), 0, s.header().length);
      render.setTrack(track);
      apply();
    }

    AssTex[] draw(long time) {
      if (render == null || width == 0) return null;
      AssFrame f = render.renderFrame(time, AssTexType.BITMAP_ALPHA);
      if (f == null) last = null;
      else if (f.getChanged() != 0) last = f.getImages();
      return last;
    }

    private void release() {
      if (render != null) render.release();
      if (track != null) track.release();
      if (ass != null) ass.release();
      render = null;
      track = null;
      ass = null;
      last = null;
    }

    void close() {
      handler.post(() -> {
        release();
        handler.getLooper().quitSafely();
      });
    }
  }
}
