package app.plonk.tv;

import io.github.mynamearnav.lex.data.MediaInfo;
import io.github.mynamearnav.lex.data.Segment;
import io.github.mynamearnav.lex.player.Now;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

/** A part of a film, in milliseconds. */
public record Chapter(long start, long end, String title, Kind kind) {
  enum Kind { PLAIN, INTRO, RECAP, CREDITS, PREVIEW }

  private static final long MAX_INTRO_MS = 5 * 60_000;
  private static final Pattern
      INTRO = Pattern.compile("(?i)(intro|op|opening|main titles?|title sequence|theme song)( (theme|song|titles?|credits|sequence))?( ?\\d+)?"),
      RECAP = Pattern.compile("(?i)(recap|previously)\\b.*"),
      CREDITS = Pattern.compile("(?i)((end|closing|ending) )?(credits|ed|ending|end titles?|closing|outro)( (theme|song|titles?))?( ?\\d+)?"),
      PREVIEW = Pattern.compile("(?i)((next )?(episode )?preview|next (time|episode))\\b.*"),
      NUMBER = Pattern.compile("(?i)((chapter|scene|part|episode|track)?[ .#_-]*\\d*|[\\d:.,]+)");

  /** The intro and credits Lex found, and the file's own chapters where those leave room. */
  static List<Chapter> find(Now now, long duration) {
    MediaInfo info = now.getFile().getInfo();
    if (duration <= 0 || now.getExtra() != null) return List.of();
    List<Chapter> all = new ArrayList<>();
    for (Segment s : now.getDetail().getSegments()) if (s.getEnd() > s.getStart()) {
      String title = s.getKind().substring(0, 1).toUpperCase(Locale.ROOT) + s.getKind().substring(1);
      all.add(new Chapter(ms(s.getStart()), ms(s.getEnd()), title, kind(title)));
    }
    int found = all.size();
    if (info != null) for (io.github.mynamearnav.lex.data.Chapter c : info.getChapters()) {
      long start = ms(c.getStart());
      if (all.subList(0, found).stream().noneMatch(s -> start >= s.start - 1500 && start <= s.end - 1500)) all.add(new Chapter(start, ms(c.getEnd()), c.getTitle(), kind(c.getTitle())));
    }
    return tidy(all, duration);
  }

  private static long ms(double seconds) { return (long) (seconds * 1000); }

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
      // A long "Opening" is more likely the first scene.
      if ((kind == Kind.INTRO || kind == Kind.RECAP) && end - c.start > MAX_INTRO_MS) kind = Kind.PLAIN;
      all.add(new Chapter(c.start, end, c.title, kind));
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

  boolean credits() { return kind == Kind.CREDITS; }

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
