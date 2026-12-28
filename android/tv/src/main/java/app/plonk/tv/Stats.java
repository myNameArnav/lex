package app.plonk.tv;

import android.os.SystemClock;
import androidx.annotation.OptIn;
import androidx.media3.common.Player;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.common.util.Util;
import androidx.media3.exoplayer.DecoderCounters;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.analytics.AnalyticsListener;
import androidx.media3.exoplayer.audio.AudioSink;

/** What the player has been doing, for someone who wonders why a video isn't smooth. */
@OptIn(markerClass = UnstableApi.class)
public final class Stats implements AnalyticsListener {
  private static final long MEASURE_MS = 2000;

  /** The TV's name for what decodes the picture, or null. */
  String decoder;
  /** Whether the TV passes the sound on without decoding it. */
  boolean undecoded;
  /** How fast it comes in while it is being fetched, in bits a second, or 0. */
  long speed;
  /** How often it had to wait in the middle. */
  int waits;
  /** Frames shown a second, or 0 while that isn't known. */
  float shown;
  private boolean ready, moved;
  private DecoderCounters counters;
  private int frames;
  private long since;

  /** Another video begins. */
  void reset() {
    waits = 0;
    ready = false;
    shown = since = 0;
  }

  @Override public void onVideoDecoderInitialized(EventTime t, String name, long at, long took) { decoder = name; }

  @Override public void onAudioTrackInitialized(EventTime t, AudioSink.AudioTrackConfig c) { undecoded = !Util.isEncodingLinearPcm(c.encoding); }

  @Override public void onBandwidthEstimate(EventTime t, int ms, long bytes, long estimate) { speed = estimate; }

  @Override public void onPositionDiscontinuity(EventTime t, Player.PositionInfo from, Player.PositionInfo to, int reason) {
    if (reason != Player.DISCONTINUITY_REASON_AUTO_TRANSITION) moved = true;
  }

  @Override public void onPlaybackStateChanged(EventTime t, int state) {
    if (state == Player.STATE_BUFFERING && ready && !moved) waits++;
    ready = state == Player.STATE_READY;
    if (ready) moved = false;
  }

  /** Counts frames. To be called every now and then while someone is looking. */
  void measure(ExoPlayer p) {
    DecoderCounters c = p.getVideoDecoderCounters();
    long now = SystemClock.elapsedRealtime();
    if (c == null || !p.isPlaying()) {
      shown = since = 0;
      return;
    }
    c.ensureUpdated();
    if (c == counters && since > 0 && now - since < MEASURE_MS) return;
    shown = c == counters && since > 0 ? (c.renderedOutputBufferCount - frames) * 1000f / (now - since) : 0;
    counters = c;
    frames = c.renderedOutputBufferCount;
    since = now;
  }

  static int dropped(ExoPlayer p) {
    DecoderCounters c = p.getVideoDecoderCounters();
    if (c == null) return 0;
    c.ensureUpdated();
    return c.droppedBufferCount;
  }
}
