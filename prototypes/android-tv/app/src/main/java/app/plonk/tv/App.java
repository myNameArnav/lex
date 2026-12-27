package app.plonk.tv;

import android.app.Activity;
import android.app.Application;
import android.content.Intent;

/** PROTOTYPE: holds the one player, where Plonk has a background service. */
public class App extends Application {
  static final String TAG = "LexProto";
  public static App running;
  public Playback playback;

  @Override public void onCreate() {
    super.onCreate();
    running = this;
    playback = new Playback(this);
    playback.host = Session.INSTANCE;
  }

  void show(Class<? extends Activity> screen) {
    startActivity(new Intent(this, screen).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NO_ANIMATION));
  }

  static void tidySoon() {}
}
