package app.plonk.tv.fcast;

import java.util.List;
import java.util.Map;

/** PROTOTYPE: Plonk's description of something to play, without the network protocol it comes from there. */
public record Media(String container, String url, String title, String thumbnail, long startMs, long playMs,
    Float volume, Float speed, Map<String, String> headers, Audio audio, List<Chapter> chapters) {
  public record Chapter(long startMs, long lengthMs, String title, String skipLabel) {}
  public record Audio(String artist, String album) {}
  public record Playlist(List<Media> items, int start, boolean queue, boolean autoplay) {}
}
