package app.plonk.tv;

import android.content.Context;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.util.UnstableApi;
import java.text.DecimalFormat;
import java.util.Locale;

/** What the player says about the picture and the sound it plays. */
@OptIn(markerClass = UnstableApi.class)
final class TrackNames {
  private TrackNames() {}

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

  static String join(String... parts) {
    StringBuilder all = new StringBuilder();
    for (String p : parts) if (p != null && !p.isEmpty()) all.append(all.length() == 0 ? "" : " · ").append(p);
    return all.toString();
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
