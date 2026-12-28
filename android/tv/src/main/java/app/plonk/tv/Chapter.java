package app.plonk.tv;

import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.util.UnstableApi;
import app.plonk.tv.fcast.Media;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.regex.Pattern;

/** A part of a film, in milliseconds. The label is the sender's own text for skipping it, or null. */
@OptIn(markerClass = UnstableApi.class)
record Chapter(long start, long end, String title, Kind kind, String label) {
  enum Kind { PLAIN, INTRO, RECAP, CREDITS, PREVIEW, OTHER }

  private static final long MAX_INTRO_MS = 5 * 60_000;
  private static final Pattern
      INTRO = Pattern.compile("(?i)(intro|op|opening|main titles?|title sequence|theme song)( (theme|song|titles?|credits|sequence))?( ?\\d+)?"),
      RECAP = Pattern.compile("(?i)(recap|previously)\\b.*"),
      CREDITS = Pattern.compile("(?i)((end|closing|ending) )?(credits|ed|ending|end titles?|closing|outro)( (theme|song|titles?))?( ?\\d+)?"),
      PREVIEW = Pattern.compile("(?i)((next )?(episode )?preview|next (time|episode))\\b.*"),
      NUMBER = Pattern.compile("(?i)((chapter|scene|part|episode|track)?[ .#_-]*\\d*|[\\d:.,]+)");

  /** The sender's chapters, or else the ones inside the file. */
  static List<Chapter> find(Media m, List<Format> tracks, long duration) {
    if (duration <= 0) return List.of();
    List<Chapter> all = new ArrayList<>();
    for (Media.Chapter c : m.chapters()) all.add(new Chapter(c.startMs(), c.lengthMs() > 0 ? c.startMs() + c.lengthMs() : -1, c.title(), kind(c.title()), c.skipLabel()));
    for (Format f : tracks) {
      if (!all.isEmpty()) break;
      if (f.metadata == null) continue;
      for (int i = 0; i < f.metadata.length(); i++)
        if (f.metadata.get(i) instanceof androidx.media3.extractor.metadata.Chapter c && !c.isHidden() && c.getStartTimeMs() != C.TIME_UNSET) {
          String title = c.getTitle() == null ? "" : c.getTitle().value;
          all.add(new Chapter(c.getStartTimeMs(), c.getEndTimeMs(), title, kind(title), null));
        }
    }
    return tidy(all, duration);
  }

  /** Puts them in order and gives each an end. */
  static List<Chapter> tidy(List<Chapter> found, long duration) {
    List<Chapter> sorted = new ArrayList<>();
    for (Chapter c : found) if (c.start >= 0 && c.start < duration) sorted.add(c);
    sorted.sort(Comparator.comparingLong(Chapter::start));
    List<Chapter> all = new ArrayList<>();
    for (int i = 0; i < sorted.size(); i++) {
      Chapter c = sorted.get(i);
      long next = i + 1 < sorted.size() ? sorted.get(i + 1).start : duration;
      if (next <= c.start) continue;
      long end = c.end > c.start ? Math.min(c.end, next) : next;
      Kind kind = c.kind;
      if (kind == Kind.PLAIN && c.label != null) {
        kind = kind(c.label.trim().replaceFirst("(?i)^skip (the )?", ""));
        if (kind == Kind.PLAIN) kind = Kind.OTHER;
      }
      // A long "Opening" is more likely the first scene.
      if (c.label == null && (kind == Kind.INTRO || kind == Kind.RECAP) && end - c.start > MAX_INTRO_MS) kind = Kind.PLAIN;
      all.add(new Chapter(c.start, end, c.title, kind, c.label));
    }
    // One chapter over the whole film says nothing.
    return all.size() == 1 && all.get(0).kind == Kind.PLAIN ? List.of() : all;
  }

  static Kind kind(String title) {
    String t = title.trim();
    return INTRO.matcher(t).matches() ? Kind.INTRO : RECAP.matcher(t).matches() ? Kind.RECAP : CREDITS.matcher(t).matches() ? Kind.CREDITS
        : PREVIEW.matcher(t).matches() ? Kind.PREVIEW : Kind.PLAIN;
  }

  /** Whether the title says more than a number. */
  boolean named() { return !NUMBER.matcher(title.trim()).matches(); }

  static Chapter at(List<Chapter> all, long position) {
    for (Chapter c : all) if (position >= c.start && position < c.end) return c;
    return null;
  }

  /** Where the closing credits begin, if nothing but credits and a preview follows. Otherwise -1. */
  static long closing(List<Chapter> all) {
    long start = -1;
    for (int i = all.size() - 1; i >= 0; i--) {
      Chapter c = all.get(i);
      if (c.kind == Kind.CREDITS) start = c.start;
      else if (c.kind != Kind.PREVIEW) break;
    }
    return start;
  }

  /** Whether there is something to skip to: after closing credits there is only the end. */
  boolean skippable(List<Chapter> all) {
    if (kind == Kind.PLAIN || kind == Kind.PREVIEW) return false;
    long closing = closing(all);
    return closing < 0 || start < closing;
  }

  /** Whether this is something nobody has to be asked about, once they want such parts skipped. */
  boolean routine() { return kind == Kind.INTRO || kind == Kind.RECAP || kind == Kind.CREDITS; }

  /** Where to go for the next chapter (1) or the one before (-1), or -1 if there is none. Going back first returns to the start of this one. */
  static long beside(List<Chapter> all, long position, int by) {
    long before = -1;
    for (Chapter c : all) {
      if (by > 0 && c.start > position) return c.start;
      if (by < 0 && c.start < position - 3000) before = c.start;
    }
    return by < 0 && before < 0 && !all.isEmpty() ? 0 : before;
  }
}
