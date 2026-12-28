package app.plonk.tv;

import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.os.Build;

/** Holds the one player on a TV, where Plonk has a background service. Phones never start it. */
public class App extends ContextWrapper {
  static final String TAG = "LexTV";
  public static App running;
  /** Who Lex hears from. */
  public static String agent = "Lex";
  public Playback playback;
  /** Whether the TV's screensaver is on. */
  boolean dreaming;

  private App(Context c) { super(c.getApplicationContext()); }

  /** Every screen calls this first: Android may open any of them in a new process. */
  public static void start(Context c) {
    if (running != null) return;
    App app = running = new App(c);
    agent = app.agent();
    app.playback = new Playback(app);
    app.playback.host = Session.INSTANCE;
    IntentFilter dreams = new IntentFilter(Intent.ACTION_DREAMING_STARTED);
    dreams.addAction(Intent.ACTION_DREAMING_STOPPED);
    app.registerReceiver(new BroadcastReceiver() {
      @Override public void onReceive(Context c, Intent i) { app.dreaming = Intent.ACTION_DREAMING_STARTED.equals(i.getAction()); }
    }, dreams);
  }

  private String agent() {
    String version = "";
    try { version = "/" + getPackageManager().getPackageInfo(getPackageName(), 0).versionName; } catch (PackageManager.NameNotFoundException ignored) {}
    // A header takes plain letters only.
    return "Lex" + version + " (Android " + Build.VERSION.RELEASE + "; " + Build.MODEL.replaceAll("[^ -~]", "") + ")";
  }

  void show(Class<? extends Activity> screen) {
    startActivity(new Intent(this, screen).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NO_ANIMATION));
  }

  static void tidySoon() {}
}
