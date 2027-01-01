package app.plonk.tv;

/** Notices when a queue has been playing by itself for so long that maybe nobody is watching. Times are in milliseconds. */
final class Attention {
  static final int ITEMS = 3;
  static final long TIME_MS = 90 * 60_000;

  private long touchedAt;
  private int items;

  /** Someone did something, on the remote or from an app. */
  void touched(long now) {
    touchedAt = now;
    items = 0;
  }

  /** The queue moved on by itself. Returns whether to ask. */
  boolean movedOn(long now) { return ++items >= ITEMS && now - touchedAt >= TIME_MS; }
}
