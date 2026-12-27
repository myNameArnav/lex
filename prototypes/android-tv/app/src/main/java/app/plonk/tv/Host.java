package app.plonk.tv;

import app.plonk.tv.fcast.Media;
import java.util.List;

/** PROTOTYPE: what the player asks of Lex, in place of Plonk's network protocol. */
public interface Host {
  /** A track the player can't see or play by itself. Choose is null when Lex can't help either. */
  record Extra(String title, String detail, boolean selected, Runnable choose) {}

  /** Playing, paused or moved. */
  void moved();
  void stopped(long position);
  /** Whether Lex will try to send it another way. */
  boolean fallback(Playback.Failure f, long position);
  /** Someone picked subtitles the player already has, or none. */
  void subtitlesChosen();
  /** The screen went away. Whether playback should end at once. */
  boolean hidden();
  Media next();
  void playNext(boolean byItself);
  List<Extra> extras(int type);
  /** Whether Lex converts this, so that the player sees only the sound Lex picked. */
  boolean converted();
}
