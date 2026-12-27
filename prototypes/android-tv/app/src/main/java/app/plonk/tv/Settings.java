package app.plonk.tv;

import android.content.Context;
import android.content.SharedPreferences;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.TrackSelectionParameters;
import androidx.media3.common.util.UnstableApi;

/** What someone chose on the TV, kept for every video. How subtitles look is in {@link Look}. */
@OptIn(markerClass = UnstableApi.class)
final class Settings {
  private static final String AUDIO = "audio", SUBTITLES = "subtitles", PARTIAL = "partial", NIGHT = "night", VOICES = "voices", SKIP = "skip";
  /** In place of a language: no subtitles, except for the parts in another language than the film; or none at all. */
  private static final String OFF = "off", NONE = "none";

  private final SharedPreferences saved;

  Settings(Context c) { saved = c.getSharedPreferences("settings", Context.MODE_PRIVATE); }

  /** Quieter loud scenes, and louder quiet ones. */
  boolean night() { return saved.getBoolean(NIGHT, false); }

  void night(boolean on) { saved.edit().putBoolean(NIGHT, on).apply(); }

  /** Speech louder than the rest. */
  boolean voices() { return saved.getBoolean(VOICES, false); }

  void voices(boolean on) { saved.edit().putBoolean(VOICES, on).apply(); }

  /** Whether intros are skipped without asking. */
  boolean skips() { return saved.getBoolean(SKIP, false); }

  void skips(boolean on) { saved.edit().putBoolean(SKIP, on).apply(); }

  /** @param own whether this is what the file would have played anyway. Then other films may keep to their own language too. */
  void audio(String language, boolean own) {
    if (own) saved.edit().remove(AUDIO).apply();
    else if (!TrackNames.unknown(language)) saved.edit().putString(AUDIO, language).apply();
  }

  /** The usual language, or null. */
  String audio() { return saved.getString(AUDIO, null); }

  void subtitles(TrackNames.Text t) { if (!TrackNames.unknown(t.language())) saved.edit().putString(SUBTITLES, t.language()).putBoolean(PARTIAL, t.partial()).apply(); }

  /** @param forced whether the ones turned off were for the parts in another language */
  void noSubtitles(boolean forced) { saved.edit().putString(SUBTITLES, forced ? NONE : OFF).remove(PARTIAL).apply(); }

  /** The kind of subtitles to look for, or null. */
  TrackNames.Text subtitles() {
    String s = saved.getString(SUBTITLES, null);
    return s == null || s.equals(OFF) || s.equals(NONE) ? null : new TrackNames.Text(s, saved.getBoolean(PARTIAL, false));
  }

  /** How a new video starts, until the sender or someone at the TV asks for something else. */
  TrackSelectionParameters start() {
    TrackSelectionParameters.Builder b = TrackSelectionParameters.DEFAULT.buildUpon().setPreferredAudioLanguage(saved.getString(AUDIO, null));
    String s = saved.getString(SUBTITLES, null);
    if (s == null) return b.build();
    TrackNames.Text t = subtitles();
    if (t != null) return t.partial() ? b.build() : b.setPreferredTextLanguage(t.language()).build();
    return b.setPreferredTextLanguage(null).setIgnoredTextSelectionFlags(C.SELECTION_FLAG_DEFAULT).setTrackTypeDisabled(C.TRACK_TYPE_TEXT, s.equals(NONE)).build();
  }
}
