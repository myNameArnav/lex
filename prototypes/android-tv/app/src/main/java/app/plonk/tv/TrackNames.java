package app.plonk.tv;

import android.content.Context;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.util.UnstableApi;
import java.text.DecimalFormat;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

/** Names tracks so that someone can choose between them. */
@OptIn(markerClass = UnstableApi.class)
final class TrackNames {
  /** Titles are mostly the name of whoever made the file. These say something about the track. */
  private static final Pattern TELLING = Pattern.compile("(?i)\\b(comment\\w*|forced|sdh|cc|hearing|sign\\w*|songs?|lyrics|karaoke|full|dialogue|dub\\w*|original|descri\\w*|director\\w*|cast|score|music|isolated|stereo|surround|atmos|simplified|traditional|latin\\w*|brazil\\w*|canad\\w*|europe\\w*|castilian)\\b");

  private static final Pattern PARTIAL = Pattern.compile("(?i)\\b(sign\\w*|songs?|lyrics|karaoke|forced|comment\\w*)\\b");

  private TrackNames() {}

  /** The language, or else the best there is. */
  static String title(Context c, Format f, int index) {
    String language = language(f.language);
    if (language != null) return language;
    String label = label(f.label);
    return label.isEmpty() ? c.getString(R.string.track_number, index + 1) : label;
  }

  /** What tells it apart from others in the same language. */
  static String detail(Context c, List<Playback.Choice> all, int index) {
    Format f = all.get(index).format();
    String title = title(c, f, index), detail = known(c, f, all.size() > 1), label = label(f.label);
    boolean twin = false;
    for (int i = 0; i < all.size(); i++) {
      Format o = all.get(i).format();
      twin |= i != index && title(c, o, i).equals(title) && known(c, o, true).equals(known(c, f, true));
    }
    return join(detail, extra(title, label, twin));
  }

  private static String known(Context c, Format f, boolean codec) {
    List<String> parts = new ArrayList<>();
    parts.add(channels(c, f));
    if (codec && MimeTypes.isAudio(f.sampleMimeType)) parts.add(codec(f));
    if ((f.selectionFlags & C.SELECTION_FLAG_FORCED) != 0) parts.add(c.getString(R.string.forced));
    if ((f.roleFlags & C.ROLE_FLAG_COMMENTARY) != 0) parts.add(c.getString(R.string.commentary));
    if ((f.roleFlags & C.ROLE_FLAG_DESCRIBES_MUSIC_AND_SOUND) != 0) parts.add(c.getString(R.string.sdh));
    return join(parts.toArray(new String[0]));
  }

  private static String channels(Context c, Format f) {
    return switch (f.channelCount) {
      case 1 -> c.getString(R.string.mono);
      case 2 -> c.getString(R.string.stereo);
      case 6 -> "5.1";
      case 7 -> "6.1";
      case 8 -> "7.1";
      default -> "";
    };
  }

  /** The part of a label worth showing next to the title. */
  static String extra(String title, String label, boolean twin) {
    // "English (Signs) [Group]" next to "English" only has to say "Signs".
    String s = label.replaceAll("\\[[^]]*]", "").trim();
    if (s.regionMatches(true, 0, title, 0, title.length())) s = s.substring(title.length()).trim();
    if (s.matches("\\([^()]*\\)")) s = s.substring(1, s.length() - 1).trim();
    if (s.isEmpty() && twin && !label.equalsIgnoreCase(title)) s = label;
    return !twin && !TELLING.matcher(s).find() ? "" : s;
  }

  /** Some files carry their own file name as the title of every track. */
  static String label(String s) {
    String t = s == null ? "" : s.trim();
    return t.matches("\\S+\\.\\S+\\.\\S+\\.\\S+") ? "" : t;
  }

  /** A subtitle track's language, and whether it leaves out most of what is said. */
  record Text(String language, boolean partial) {}

  static Text text(Format f) {
    boolean partial = (f.selectionFlags & C.SELECTION_FLAG_FORCED) != 0 || (f.roleFlags & C.ROLE_FLAG_COMMENTARY) != 0 || PARTIAL.matcher(label(f.label)).find();
    return new Text(f.language, partial);
  }

  /** The track that best says what is being spoken: in the same language, or else in the TV's. -1 if none would help. */
  static int transcript(List<Text> all, String spoken, String tv) {
    int best = -1, most = 0;
    for (int i = 0; i < all.size(); i++) {
      Text t = all.get(i);
      int fits = t.partial ? 0 : same(t.language, spoken) ? 3 : same(t.language, tv) ? 2 : unknown(t.language) ? 1 : 0;
      if (fits > most) {
        most = fits;
        best = i;
      }
    }
    return best;
  }

  /** The track most like the one someone chose before: in its language, and as complete. -1 if none is. */
  static int like(List<Text> all, Text usual) {
    int best = -1, most = 0;
    for (int i = 0; i < all.size(); i++) {
      Text t = all.get(i);
      // Whoever wants everything is better off with a part than with nothing, but not the other way round.
      if (!same(t.language, usual.language) || usual.partial && !t.partial) continue;
      int fits = 1 + (t.partial == usual.partial ? 2 : 0) + (t.language.equals(usual.language) ? 1 : 0);
      if (fits > most) {
        most = fits;
        best = i;
      }
    }
    return best;
  }

  /** The track a file starts with: the first that is marked so, or else the first there is. */
  static int own(List<Boolean> marked) { return Math.max(0, marked.indexOf(true)); }

  /** The places of these languages, with the TV's own first. A film can have dozens. */
  static List<Integer> order(List<String> languages, String tv) {
    List<Integer> own = new ArrayList<>(), others = new ArrayList<>();
    for (int i = 0; i < languages.size(); i++) (same(languages.get(i), tv) ? own : others).add(i);
    own.addAll(others);
    return own;
  }

  static boolean unknown(String tag) { return tag == null || tag.equals("und"); }

  private static boolean same(String a, String b) { return !unknown(a) && !unknown(b) && a.split("-")[0].equals(b.split("-")[0]); }

  static String join(String... parts) {
    StringBuilder all = new StringBuilder();
    for (String p : parts) if (p != null && !p.isEmpty()) all.append(all.length() == 0 ? "" : " · ").append(p);
    return all.toString();
  }

  private static String language(String tag) {
    if (tag == null || tag.equals("und")) return null;
    Locale l = Locale.forLanguageTag(tag);
    String name = l.getCountry().isEmpty() ? l.getDisplayLanguage() : l.getDisplayName();
    return name.isEmpty() ? tag : name.substring(0, 1).toUpperCase(Locale.getDefault()) + name.substring(1);
  }

  /** How sharp the picture is, in the words on the box. */
  static String picture(Context c, Format f) {
    int width = Math.max(f.width, f.height * 16 / 9);
    String size = width >= 3800 ? "4K" : width >= 2500 ? "1440p" : width >= 1900 ? "1080p" : width >= 1260 ? "720p" : null;
    return join(size, MimeTypes.VIDEO_DOLBY_VISION.equals(f.sampleMimeType) ? "Dolby Vision" : hdr(c, f));
  }

  private static String hdr(Context c, Format f) {
    return f.colorInfo != null && (f.colorInfo.colorTransfer == C.COLOR_TRANSFER_ST2084 || f.colorInfo.colorTransfer == C.COLOR_TRANSFER_HLG) ? c.getString(R.string.hdr) : null;
  }

  /** Everything the file says about its picture. */
  static String pictureFacts(Context c, Format f) {
    return join(codec(f), hdr(c, f), f.width > 0 && f.height > 0 ? f.width + " \u00d7 " + f.height : null,
        f.frameRate > 0 ? c.getString(R.string.info_rate, new DecimalFormat("0.###").format(f.frameRate)) : null, bitrate(c, f));
  }

  static String soundFacts(Context c, Format f) {
    return join(codec(f), channels(c, f), f.sampleRate > 0 ? new DecimalFormat("0.#").format(f.sampleRate / 1000f) + " kHz" : null, bitrate(c, f));
  }

  private static String bitrate(Context c, Format f) {
    return f.bitrate <= 0 ? null : f.bitrate < 1_000_000 ? f.bitrate / 1000 + " kbit/s" : c.getString(R.string.info_speed, new DecimalFormat("0.#").format(f.bitrate / 1e6));
  }

  static String codec(Format f) {
    String type = f.sampleMimeType == null ? "" : f.sampleMimeType;
    String depth = f.colorInfo != null && f.colorInfo.lumaBitdepth > 8 ? f.colorInfo.lumaBitdepth + "-bit " : "";
    return switch (type) {
      case MimeTypes.VIDEO_H264 -> depth + "H.264";
      case MimeTypes.VIDEO_H265 -> depth + "HEVC";
      case MimeTypes.VIDEO_DOLBY_VISION -> "Dolby Vision";
      case MimeTypes.VIDEO_AV1 -> depth + "AV1";
      case MimeTypes.VIDEO_VP9 -> depth + "VP9";
      case MimeTypes.AUDIO_DTS -> "DTS";
      case MimeTypes.AUDIO_DTS_HD, MimeTypes.AUDIO_DTS_X -> "DTS-HD";
      case MimeTypes.AUDIO_TRUEHD -> "Dolby TrueHD";
      case MimeTypes.AUDIO_AC3 -> "Dolby Digital";
      case MimeTypes.AUDIO_E_AC3 -> "Dolby Digital Plus";
      case MimeTypes.AUDIO_E_AC3_JOC -> "Dolby Atmos";
      case MimeTypes.AUDIO_AAC -> "AAC";
      case MimeTypes.AUDIO_FLAC -> "FLAC";
      case MimeTypes.AUDIO_OPUS -> "Opus";
      case MimeTypes.AUDIO_MPEG -> "MP3";
      default -> type.substring(type.indexOf('/') + 1).toUpperCase(Locale.ROOT);
    };
  }
}
