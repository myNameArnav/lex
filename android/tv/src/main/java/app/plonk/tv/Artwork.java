package app.plonk.tv;

import android.graphics.Bitmap;
import android.util.Log;
import io.github.mynamearnav.lex.tv.Art;
import io.github.mynamearnav.lex.tv.Lex;
import java.io.IOException;
import java.util.function.BiConsumer;

/** Pictures for what is playing. */
final class Artwork {
  private Artwork() {}

  /** Gives the picture at a path and a blurred copy on the main thread, or nothing if there is no usable one. */
  static void find(String path, BiConsumer<Bitmap, Bitmap> found) {
    new Thread(() -> {
      try {
        Bitmap b = Art.INSTANCE.read(path);
        if (b == null) return;
        Bitmap soft = blur(b);
        Lex.INSTANCE.getUi().post(() -> found.accept(b, soft));
      } catch (IOException | RuntimeException | OutOfMemoryError e) {
        Log.w(TvPlayer.TAG, "no artwork: " + e);
      }
    }, "artwork").start();
  }

  /** Shrinks it to a few pixels and grows it back in steps, which looks like a wide blur and costs next to nothing. */
  private static Bitmap blur(Bitmap b) {
    while (b.getWidth() > 24 && b.getHeight() > 24) b = Bitmap.createScaledBitmap(b, b.getWidth() / 2, b.getHeight() / 2, true);
    for (int i = 0; i < 4; i++) b = Bitmap.createScaledBitmap(b, b.getWidth() * 2, b.getHeight() * 2, true);
    return b;
  }
}
