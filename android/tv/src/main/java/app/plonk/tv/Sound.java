package app.plonk.tv;

import android.content.Context;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.audio.AudioProcessor;
import androidx.media3.common.audio.BaseAudioProcessor;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.exoplayer.audio.AudioSink;
import androidx.media3.exoplayer.audio.DefaultAudioSink;
import androidx.media3.exoplayer.audio.ForwardingAudioSink;
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector;
import androidx.media3.exoplayer.mediacodec.MediaCodecUtil;
import java.nio.ByteBuffer;

/** Night mode and clearer voices. With both off, the sound passes through untouched. */
@OptIn(markerClass = UnstableApi.class)
final class Sound extends BaseAudioProcessor {
  /** Night mode: above this level, in dB, only a third of any difference is left, and then everything is raised. */
  private static final float FROM_DB = -32, KNEE_DB = 6, KEPT = 1 / 3f, RAISE_DB = 8;
  /** How often the level becomes a new gain, in frames. */
  private static final int STEP = 32;
  /** As loud as a sample may get. */
  private static final float CEILING = 0.94f;

  private volatile boolean night, voices;
  /** Whether the TV would take this sound undecoded, which leaves nothing to change. */
  private volatile boolean direct;

  private int channels;
  /** How far each is faded in, as switching at once would click. */
  private float nightNow, voicesNow, fade;
  private float level, gain = 1, gainStep, attack, release, limit = 1, recover;
  private int count;
  private float b0, b1, b2, a1, a2, x1, x2, y1, y2;
  private float[] frame = new float[0];

  void set(boolean night, boolean voices) {
    this.night = night;
    this.voices = voices;
  }

  /** Whether anything is on. */
  boolean changes() { return night || voices; }

  boolean direct() { return direct; }

  /** Whether the TV can decode this, so that there is something to change. */
  static boolean decodes(Format f) {
    if (MimeTypes.AUDIO_RAW.equals(f.sampleMimeType)) return true;
    try {
      return !MediaCodecUtil.getDecoderInfosSoftMatch(MediaCodecSelector.DEFAULT, f, false, false).isEmpty();
    } catch (MediaCodecUtil.DecoderQueryException e) {
      return false;
    }
  }

  AudioSink sink(Context c, boolean floats, boolean speeds) {
    direct = false;
    return new ForwardingAudioSink(new DefaultAudioSink.Builder(c).setEnableFloatOutput(floats).setEnableAudioOutputPlaybackParameters(speeds)
        .setAudioProcessors(new AudioProcessor[] {this}).build()) {
      @Override public boolean supportsFormat(Format f) { return getFormatSupport(f) != SINK_FORMAT_UNSUPPORTED; }

      @Override public int getFormatSupport(Format f) {
        int support = super.getFormatSupport(f);
        if (support == SINK_FORMAT_UNSUPPORTED || MimeTypes.AUDIO_RAW.equals(f.sampleMimeType) || !decodes(f)) return support;
        direct = true;
        return changes() ? SINK_FORMAT_UNSUPPORTED : support;
      }
    };
  }

  @Override protected AudioFormat onConfigure(AudioFormat f) throws UnhandledAudioFormatException {
    if (f.encoding != C.ENCODING_PCM_16BIT) throw new UnhandledAudioFormatException(f);
    return f;
  }

  @Override protected void onFlush(StreamMetadata m) {
    int rate = inputAudioFormat.sampleRate;
    channels = inputAudioFormat.channelCount;
    if (rate <= 0 || channels <= 0) return;
    frame = new float[channels];
    fade = 1 / (0.03f * rate);
    attack = follow(0.008, rate);
    release = follow(0.3, rate);
    recover = follow(0.1, rate);
    x1 = x2 = y1 = y2 = 0;
    // Raises what makes speech easy to follow, around 2.5 kHz, by 4 dB.
    double w = 2 * Math.PI * Math.min(2500, rate * 0.4) / rate, a = Math.pow(10, 4 / 40.0), q = Math.sin(w) / (2 * 0.7), a0 = 1 + q / a;
    b0 = (float) ((1 + q * a) / a0);
    b1 = a1 = (float) (-2 * Math.cos(w) / a0);
    b2 = (float) ((1 - q * a) / a0);
    a2 = (float) ((1 - q / a) / a0);
  }

  private static float follow(double seconds, int rate) { return (float) (1 - Math.exp(-1 / (seconds * rate))); }

  @Override public void queueInput(ByteBuffer in) {
    if (!in.hasRemaining()) return;
    ByteBuffer out = replaceOutputBuffer(in.remaining());
    if (!changes() && nightNow == 0 && voicesNow == 0) {
      out.put(in);
    } else {
      while (in.remaining() >= 2 * channels) {
        for (int c = 0; c < channels; c++) frame[c] = in.getShort() / 32768f;
        change();
        for (int c = 0; c < channels; c++) out.putShort((short) Math.max(-32768, Math.min(32767, Math.round(frame[c] * 32768))));
      }
    }
    out.flip();
  }

  private void change() {
    voicesNow = towards(voicesNow, voices);
    nightNow = towards(nightNow, night);
    if (voicesNow > 0) voices();
    if (nightNow > 0) night();
    float peak = 0;
    for (float s : frame) peak = Math.max(peak, Math.abs(s));
    limit += (1 - limit) * recover;
    if (peak * limit > CEILING) limit = CEILING / peak;
    for (int c = 0; c < channels; c++) frame[c] *= limit;
  }

  private float towards(float now, boolean on) { return on ? Math.min(1, now + fade) : Math.max(0, now - fade); }

  private void voices() {
    float v = voicesNow;
    if (channels == 1) {
      frame[0] += v * (presence(frame[0]) - frame[0]);
    } else if (channels == 2 || channels == 4) {
      // There is no channel for speech, but it's what both sides share.
      float middle = (frame[0] + frame[1]) / 2, side = (frame[0] - frame[1]) / 2;
      middle += v * (presence(middle) * 1.3f - middle);
      side *= 1 - 0.4f * v;
      frame[0] = middle + side;
      frame[1] = middle - side;
      for (int c = 2; c < channels; c++) frame[c] *= 1 - 0.3f * v;
    } else {
      for (int c = 0; c < channels; c++) frame[c] = c == 2 ? frame[c] + v * (presence(frame[c]) * 1.6f - frame[c]) : frame[c] * (1 - 0.3f * v);
    }
  }

  private float presence(float x) {
    float y = b0 * x + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2;
    x2 = x1;
    x1 = x;
    y2 = y1;
    y1 = y;
    return y;
  }

  /** One gain for all channels, so that nothing moves around the room. */
  private void night() {
    float power = 1e-10f;
    for (float s : frame) power += s * s;
    level += (power - level) * (power > level ? attack : release);
    if (count-- <= 0) {
      count = STEP - 1;
      gainStep = ((float) Math.pow(10, nightGain(10 * Math.log10(level + 1e-10f)) / 20) - gain) / STEP;
    }
    gain += gainStep;
    float g = 1 + nightNow * (gain - 1);
    for (int c = 0; c < channels; c++) frame[c] *= g;
  }

  /** Both in dB. */
  static double nightGain(double level) {
    double over = level - FROM_DB;
    double part = over <= -KNEE_DB / 2 ? 0 : over >= KNEE_DB / 2 ? over : (over + KNEE_DB / 2) * (over + KNEE_DB / 2) / (2 * KNEE_DB);
    return RAISE_DB - part * (1 - KEPT);
  }
}
