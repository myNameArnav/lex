package app.plonk.tv;

import android.app.Activity;
import android.app.Application;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;

/** PROTOTYPE: holds the one player, where Plonk has a background service. */
public class App extends Application {
  static final String TAG = "LexProto";
  public static App running;
  public Playback playback;
  /** Whether the TV's screensaver is on. */
  boolean dreaming;

  @Override public void onCreate() {
    super.onCreate();
    running = this;
    playback = new Playback(this);
    playback.host = Session.INSTANCE;
    IntentFilter dreams = new IntentFilter(Intent.ACTION_DREAMING_STARTED);
    dreams.addAction(Intent.ACTION_DREAMING_STOPPED);
    registerReceiver(new BroadcastReceiver() {
      @Override public void onReceive(Context c, Intent i) { dreaming = Intent.ACTION_DREAMING_STARTED.equals(i.getAction()); }
    }, dreams);
  }

  void show(Class<? extends Activity> screen) {
    startActivity(new Intent(this, screen).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NO_ANIMATION));
  }

  static void tidySoon() {}
}
