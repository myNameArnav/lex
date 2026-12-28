package app.plonk.tv;

import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.datasource.DataSource;
import androidx.media3.datasource.DataSpec;
import app.plonk.tv.fcast.Media;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.util.function.BiConsumer;

/** Pictures for what is playing: the sender's thumbnail, or the cover inside a music file. */
@OptIn(markerClass = UnstableApi.class)
final class Artwork {
  private static final int MAX_BYTES = 8 << 20, SIZE = 640;

  private Artwork() {}

  /** Gives the picture and a blurred copy on the main thread, or nothing if there is no usable one. */
  static void find(Media m, byte[] cover, BiConsumer<Bitmap, Bitmap> found) {
    if (cover == null && (m.thumbnail() == null || m.thumbnail().isEmpty())) return;
    new Thread(() -> {
      try {
        Bitmap b = decode(cover != null ? cover : read(m));
        if (b == null) return;
        Bitmap soft = blur(b);
        new Handler(Looper.getMainLooper()).post(() -> found.accept(b, soft));
      } catch (IOException | RuntimeException | OutOfMemoryError e) {
        Log.w(App.TAG, "no artwork: " + e);
      }
    }, "artwork").start();
  }

  private static byte[] read(Media m) throws IOException {
    DataSource source = Playback.http(m.headers()).createDataSource();
    try {
      source.open(new DataSpec(android.net.Uri.parse(m.thumbnail())));
      ByteArrayOutputStream all = new ByteArrayOutputStream();
      byte[] part = new byte[16384];
      for (int n; (n = source.read(part, 0, part.length)) != C.RESULT_END_OF_INPUT; ) {
        all.write(part, 0, n);
        if (all.size() > MAX_BYTES) throw new IOException("too large");
      }
      return all.toByteArray();
    } finally {
      source.close();
    }
  }

  private static Bitmap decode(byte[] b) {
    BitmapFactory.Options o = new BitmapFactory.Options();
    o.inJustDecodeBounds = true;
    BitmapFactory.decodeByteArray(b, 0, b.length, o);
    o.inJustDecodeBounds = false;
    o.inSampleSize = 1;
    while (Math.max(o.outWidth, o.outHeight) / o.inSampleSize > SIZE * 2) o.inSampleSize *= 2;
    return BitmapFactory.decodeByteArray(b, 0, b.length, o);
  }

  /** Shrinks it to a few pixels and grows it back in steps, which looks like a wide blur and costs next to nothing. */
  private static Bitmap blur(Bitmap b) {
    while (b.getWidth() > 24 && b.getHeight() > 24) b = Bitmap.createScaledBitmap(b, b.getWidth() / 2, b.getHeight() / 2, true);
    for (int i = 0; i < 4; i++) b = Bitmap.createScaledBitmap(b, b.getWidth() * 2, b.getHeight() * 2, true);
    return b;
  }
}
