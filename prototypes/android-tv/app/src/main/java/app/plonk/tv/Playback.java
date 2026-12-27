package app.plonk.tv;

import FCast.V4.ErrorKind;
import FCast.V4.MediaTrackType;
import FCast.V4.PlaybackState;
import android.app.ActivityManager;
import android.content.Context;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Log;
import android.view.SurfaceView;
import androidx.annotation.OptIn;
import androidx.media3.common.AudioAttributes;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MediaItem;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.common.TrackSelectionOverride;
import androidx.media3.common.TrackSelectionParameters;
import androidx.media3.common.Tracks;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.common.util.Util;
import androidx.media3.datasource.DefaultDataSource;
import androidx.media3.datasource.DefaultHttpDataSource;
import androidx.media3.datasource.HttpDataSource;
import androidx.media3.exoplayer.DefaultLoadControl;
import androidx.media3.exoplayer.ExoPlaybackException;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.audio.AudioSink;
import androidx.media3.exoplayer.drm.DrmSessionManagerProvider;
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory;
import androidx.media3.exoplayer.source.MediaSource;
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy;
import androidx.media3.ui.AspectRatioFrameLayout;
import app.plonk.tv.fcast.Media;
import app.plonk.tv.fcast.Refused;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.stream.Collectors;

/** The player. It exists only while there is something to play, so an idle TV keeps its memory. */
@OptIn(markerClass = UnstableApi.class)
public final class Playback implements Player.Listener {
  /** How long the player's screen may be hidden before playback ends, and how often it is brought back while starting. */
  private static final long HIDDEN_MS = 3000, SETTLED_MS = 2000;
  /** How long to keep trying when the network goes away in the middle of a film. */
  private static final long RECONNECT_MS = 60_000;

  /** What the screen shows. */
  interface Screen {
    void refresh();
    void close();
  }

  /** @param http the HTTP status, or 0; @param format what the TV can't play, or null */
  public record Failure(int kind, int http, Format format, String detail) {}

  /** A track, with what it takes to select it. */
  public record Choice(long id, int type, Tracks.Group group, int index, Format format, boolean supported, boolean selected) {}

  /** Asked over the paused film. Without an answer, playback ends. */
  enum Question { STILL_WATCHING, SLEEP }

  private static final long ANSWER_MS = 5 * 60_000, SLEEP_ANSWER_MS = 60_000;

  private final App service;
  private final Handler main = new Handler(Looper.getMainLooper());
  private final Runnable tick = this::tick, hidden = this::hidden;
  private final Runnable unanswered = this::stop, sleep = this::sleep, enough = this::enough;
  private final Attention attention = new Attention();
  private final List<Media> items = new ArrayList<>();
  /** For subtitles that don't match the sound. It belongs to one file, so the next one starts without it. */
  final ShiftedText timing;
  final Settings settings;
  final Stats stats = new Stats();
  private final Sound sound = new Sound();
  /** The sound is being taken up again, and for a moment there is none. */
  private boolean resounding;
  /** Whether the sender chose the subtitles, so that ours don't matter. */
  private boolean sendersSubtitles;
  /** The item whose subtitles have been compared with what someone usually wants. */
  private Media compared;
  Host host;
  /** Something to say above the controls, or null. */
  String notice;
  /** Lex is looking for another way to send this. */
  boolean working;
  /** The next load is not somebody's doing. */
  boolean byItself;
  ExoPlayer exo;
  Failure failure;
  boolean subtitleFailed;
  Question question;
  /** When the sleep timer ends, on the clock of {@link SystemClock#elapsedRealtime}, or 0. It stays set when something else is played. */
  private long sleepAt;
  /** Stop at the end of this item instead. */
  private boolean sleepAtEnd;
  /** How the picture fills the screen: an AspectRatioFrameLayout.ResizeMode. */
  int picture = AspectRatioFrameLayout.RESIZE_MODE_FIT;
  private List<Choice> choices = List.of();
  private List<Chapter> chapters = List.of();
  /** What the chapters were worked out from. */
  private List<Choice> chaptersFrom;
  private Media chaptersOf;
  private long chaptersLength;
  private Screen screen;
  private boolean queue, autoplay;
  private int state = PlaybackState.Idle, subtitles;
  private float volume = 1;
  private long loadedAt, shownAt;
  /** When this last played, or 0 if it hasn't yet. */
  private long playedAt;
  /** Someone could see it playing, so if the screen goes away now, they left. */
  private boolean settled;
  /** Waiting at the end of an item in a queue that doesn't move on by itself. */
  private boolean atEnd;
  /** The film's position when subtitles that were turned on for a moment go off again, or -1. */
  private long peekUntil = -1;
  private TrackSelectionParameters beforePeek;
  /** How much longer this item plays before the queue moves on, or -1 to play it to its end; and since when that has been running down. */
  private long left = -1, leftSince;
  private long pausedAt, pausedPosition;
  /** The id of an added subtitle that should be turned on once it is there. */
  private String wanted;

  Playback(App service) {
    this.service = service;
    settings = new Settings(service);
    timing = new ShiftedText(service) {
      @Override protected AudioSink buildAudioSink(Context c, boolean floats, boolean speeds) { return sound.sink(c, floats, speeds); }
    };
    timing.setEnableDecoderFallback(true);
  }

  // Requests from senders

  void load(Media.Playlist p) {
    if (!byItself) touched();
    answered();
    sleepAtEnd = false;
    notice = null;
    boolean fresh = exo == null;
    if (fresh) create();
    working = false;
    items.clear();
    items.addAll(p.items());
    queue = p.queue();
    autoplay = p.autoplay();
    failure = null;
    wanted = null;
    peekUntil = -1;
    pausedAt = 0;
    subtitleFailed = false;
    settled = false;
    timing.set(0);
    atEnd = false;
    playedAt = 0;
    loadedAt = SystemClock.elapsedRealtime();
    List<MediaItem> list = new ArrayList<>();
    for (Media m : items) list.add(item(m));
    exo.setPauseAtEndOfMediaItems(!autoplay);
    exo.setTrackSelectionParameters(settings.start());
    sendersSubtitles = resounding = false;
    compared = null;
    stats.reset();
    sound.set(settings.night(), settings.voices());
    exo.setMediaItems(list, p.start(), items.get(p.start()).startMs());
    apply(items.get(p.start()), true);
    limit(items.get(p.start()));
    exo.prepare();
    exo.play();
    if (fresh || screen == null) service.show(PlayerActivity.class);
    update();
    if (byItself) {
      Media it = items.get(0);
      main.postDelayed(() -> { if (exo != null && current() == it) movedOn(); }, 8000);
    }
    byItself = false;
  }

  private void create() {
    // Media3 would buffer up to 130 MB, more than a TV's heap may hold.
    int heap = service.getSystemService(ActivityManager.class).getMemoryClass() * 1024 * 1024;
    exo = new ExoPlayer.Builder(service)
        .setRenderersFactory(timing)
        .setMediaSourceFactory(new Sources(service))
        .setLoadControl(new DefaultLoadControl.Builder().setTargetBufferBytes(Math.min(heap / 3, DefaultLoadControl.DEFAULT_VIDEO_BUFFER_SIZE)).build())
        .setAudioAttributes(new AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
        .setHandleAudioBecomingNoisy(true)
        .setWakeMode(C.WAKE_MODE_NETWORK)
        .build();
    exo.setVolume(volume);
    exo.addListener(this);
    exo.addAnalyticsListener(stats);
    main.post(tick);
  }

  private static MediaItem item(Media m) {
    String type = m.container().toLowerCase(Locale.ROOT);
    int semicolon = type.indexOf(';');
    if (semicolon >= 0) type = type.substring(0, semicolon).trim();
    // Only streaming manifests need naming. Files are recognised by their content, which is
    // more reliable than what the sender says.
    String manifest = switch (type) {
      case "application/vnd.apple.mpegurl", "application/x-mpegurl", "audio/mpegurl", "audio/x-mpegurl" -> MimeTypes.APPLICATION_M3U8;
      case "application/dash+xml" -> MimeTypes.APPLICATION_MPD;
      default -> null;
    };
    return new MediaItem.Builder().setUri(m.url()).setMimeType(manifest).setTag(m).build();
  }

  private void apply(Media m, boolean fresh) {
    if (m.volume() != null) setVolume(m.volume());
    if (m.speed() != null || fresh) setSpeed(m.speed() == null ? 1 : m.speed());
  }

  /** Starts counting down how long the sender wants this item to play. */
  private void limit(Media m) {
    main.removeCallbacks(enough);
    left = queue && autoplay && m.playMs() > 0 ? m.playMs() : -1;
    leftSince = 0;
    countDown(exo.isPlaying());
  }

  /** Only time spent playing counts. */
  private void countDown(boolean playing) {
    if (left < 0 || playing == leftSince > 0) return;
    if (playing) {
      leftSince = SystemClock.elapsedRealtime();
      main.postDelayed(enough, left);
    } else {
      left = left();
      leftSince = 0;
      main.removeCallbacks(enough);
    }
  }

  private long left() { return leftSince == 0 ? left : Math.max(0, left - (SystemClock.elapsedRealtime() - leftSince)); }

  /** Whether the sender wants less than all of it. The file's own length says nothing, and would cut it short after going back. */
  private boolean limited() { return left >= 0 && (exo.getDuration() == C.TIME_UNSET || current().playMs() + 1000 < exo.getDuration()); }

  private void enough() {
    if (exo == null || failure != null || !limited()) return;
    left = -1;
    int next = exo.getCurrentMediaItemIndex() + 1;
    if (sleepAtEnd) {
      stop();
    } else if (next < items.size()) {
      exo.seekTo(next, items.get(next).startMs());
      movedOn();
    }
  }

  /** How long this item plays in all, or C.TIME_UNSET. */
  long length() { return limited() ? current().playMs() : exo.getDuration(); }

  /** How long until it is over, at the current speed. Needs a known {@link #length}. */
  long remaining() {
    long end = exo.getDuration(), natural = end == C.TIME_UNSET ? Long.MAX_VALUE : (long) ((end - position()) / exo.getPlaybackParameters().speed);
    return limited() ? Math.min(natural, left()) : natural;
  }

  private ExoPlayer loaded() throws Refused {
    if (exo == null || failure != null) throw new Refused(ErrorKind.InvalidState);
    return exo;
  }

  void resume() throws Refused {
    touched();
    loaded();
    play();
  }

  /** After a long break it goes back a little, to pick up the thread. */
  void play() {
    long back = pausedAt == 0 ? 0 : rewind(SystemClock.elapsedRealtime() - pausedAt), position = exo.getCurrentPosition();
    boolean moved = Math.abs(position - pausedPosition) > 1000;
    pausedAt = 0;
    if (back > 0 && !moved && !choices(MediaTrackType.Video).isEmpty() && exo.isCurrentMediaItemSeekable() && !exo.isCurrentMediaItemLive()) exo.seekTo(Math.max(0, position - back));
    exo.play();
  }

  static long rewind(long away) { return away < 60_000 ? 0 : away < 600_000 ? 5000 : 10_000; }

  void pause() throws Refused {
    touched();
    loaded().pause();
  }

  void seek(long ms) throws Refused {
    touched();
    ExoPlayer p = loaded();
    long end = p.getDuration();
    p.seekTo(end == C.TIME_UNSET ? ms : Math.min(ms, end));
    if (end != C.TIME_UNSET && ms > end) throw new Refused(ErrorKind.SeekOutOfRange);
  }

  void setSpeed(float speed) { if (exo != null) exo.setPlaybackSpeed(speed); }

  /** This is relative to the TV's own volume, so a sender can't make the TV louder than it was set to. */
  void setVolume(float v) {
    touched();
    volume = v;
    if (exo != null) exo.setVolume(v);
  }

  void selectTrack(int type, Long id) throws Refused {
    touched();
    loaded();
    if (type == MediaTrackType.Subtitle) sendersSubtitles = true;
    if (id == null) {
      turnOff(type);
      return;
    }
    for (Choice c : choices) if (c.id == id && c.type == type && c.supported) {
      select(c);
      return;
    }
    throw new Refused(ErrorKind.ResourceNotFound);
  }

  /** Someone at the TV chose this, so other videos start with the same language. */
  void pick(Choice c) {
    if (c.type == MediaTrackType.Audio) {
      List<Choice> all = choices(MediaTrackType.Audio);
      int own = TrackNames.own(all.stream().map(a -> (a.format.selectionFlags & C.SELECTION_FLAG_DEFAULT) != 0).collect(Collectors.toList()));
      settings.audio(c.format.language, all.get(own).id == c.id);
    } else {
      settings.subtitles(TrackNames.text(c.format));
      host.subtitlesChosen();
      sendersSubtitles = false;
    }
    select(c);
  }

  /** Someone at the TV turned the subtitles off, and other videos start without them too. */
  void noSubtitles() {
    host.subtitlesChosen();
    settings.noSubtitles(choices(MediaTrackType.Subtitle).stream().anyMatch(c -> c.selected && (c.format.selectionFlags & C.SELECTION_FLAG_FORCED) != 0));
    turnOff(MediaTrackType.Subtitle);
  }

  /** The player goes by language alone, and may have picked the one that only translates signs. */
  private void compare(List<Choice> found) {
    if (found.isEmpty() || compared == current()) return;
    compared = current();
    TrackNames.Text usual = settings.subtitles();
    if (usual == null || sendersSubtitles || wanted != null || exo.getTrackSelectionParameters().disabledTrackTypes.contains(C.TRACK_TYPE_TEXT)) return;
    List<Choice> all = choices(MediaTrackType.Subtitle);
    all.removeIf(c -> !c.supported);
    int best = TrackNames.like(all.stream().map(c -> TrackNames.text(c.format)).collect(Collectors.toList()), usual);
    if (best < 0 || all.get(best).selected) return;
    // Not from inside the player's own callback.
    main.post(() -> { if (exo != null && choices == found && !sendersSubtitles) select(all.get(best)); });
  }

  /** Night mode and clearer voices are for films. */
  void applySound() {
    boolean was = sound.changes(), film = choices(MediaTrackType.Audio).isEmpty() || !choices(MediaTrackType.Video).isEmpty();
    sound.set(film && settings.night(), film && settings.voices());
    if (exo == null || was == sound.changes() || !(was ? sound.direct() : stats.undecoded)) return;
    // The player only decides at the start of a track whether to decode it.
    TrackSelectionParameters now = exo.getTrackSelectionParameters();
    if (now.disabledTrackTypes.contains(C.TRACK_TYPE_AUDIO)) return;
    resounding = true;
    exo.setTrackSelectionParameters(now.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_AUDIO, true).build());
    exo.setTrackSelectionParameters(now);
  }

  void turnOff(int type) {
    if (type == MediaTrackType.Subtitle) peekUntil = -1;
    int t = trackType(type);
    exo.setTrackSelectionParameters(exo.getTrackSelectionParameters().buildUpon().clearOverridesOfType(t).setTrackTypeDisabled(t, true).build());
  }

  /** Someone went back to hear something again: shows subtitles until the film is back at this position. */
  void peek(long until) {
    if (peekUntil >= 0) return;
    List<Choice> all = choices(MediaTrackType.Subtitle);
    all.removeIf(c -> !c.supported);
    if (all.stream().anyMatch(Choice::selected)) return;
    String spoken = null;
    for (Choice c : choices(MediaTrackType.Audio)) if (c.selected) spoken = c.format.language;
    int best = TrackNames.transcript(all.stream().map(c -> TrackNames.text(c.format)).collect(Collectors.toList()), spoken, Locale.getDefault().getLanguage());
    if (best < 0) return;
    peekUntil = until;
    beforePeek = exo.getTrackSelectionParameters();
    Choice c = all.get(best);
    exo.setTrackSelectionParameters(beforePeek.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false)
        .setOverrideForType(new TrackSelectionOverride(c.group.getMediaTrackGroup(), c.index)).build());
  }

  /** Ends that when the film gets there, or when someone went much further back. */
  void checkPeek() {
    if (exo == null || peekUntil < 0) return;
    long position = exo.getCurrentPosition();
    if (position > peekUntil || position < peekUntil - 60_000) endPeek();
  }

  private void endPeek() {
    if (peekUntil < 0) return;
    peekUntil = -1;
    exo.setTrackSelectionParameters(beforePeek);
  }

  void select(Choice c) {
    peekUntil = -1;
    TrackSelectionParameters.Builder b = exo.getTrackSelectionParameters().buildUpon()
        .setTrackTypeDisabled(trackType(c.type), false)
        .setOverrideForType(new TrackSelectionOverride(c.group.getMediaTrackGroup(), c.index));
    // The next item in the queue has other tracks. The language carries the choice over.
    if (c.type == MediaTrackType.Audio) {
      b.setPreferredAudioLanguage(c.format.language);
      // The player would otherwise pick new subtitles to go with the new language.
      Choice shown = null;
      for (Choice s : choices) if (s.type == MediaTrackType.Subtitle && s.selected) shown = s;
      if (shown == null) b.setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true);
      else b.setOverrideForType(new TrackSelectionOverride(shown.group.getMediaTrackGroup(), shown.index)).setPreferredTextLanguage(shown.format.language);
    }
    if (c.type == MediaTrackType.Subtitle) b.setPreferredTextLanguage(c.format.language);
    exo.setTrackSelectionParameters(b.build());
  }

  private static int trackType(int fcast) {
    return fcast == MediaTrackType.Video ? C.TRACK_TYPE_VIDEO : fcast == MediaTrackType.Audio ? C.TRACK_TYPE_AUDIO : C.TRACK_TYPE_TEXT;
  }

  /** Subtitles Lex took out of the film, or that lie next to it. */
  void addFile(Uri file, String mime, String language, String label) {
    if (exo == null || failure != null) return;
    String id = "added-" + ++subtitles;
    wanted = id;
    sendersSubtitles = true;
    long position = exo.getCurrentPosition();
    MediaItem now = exo.getMediaItemAt(0);
    List<MediaItem.SubtitleConfiguration> subs = new ArrayList<>(now.localConfiguration.subtitleConfigurations);
    subs.add(new MediaItem.SubtitleConfiguration.Builder(file).setId(id).setMimeType(mime).setLanguage(language).setLabel(label).build());
    exo.setMediaItem(now.buildUpon().setSubtitleConfigurations(subs).build(), position);
    exo.prepare();
  }

  /** For the remote's next and previous keys: through a queue, or else through chapters. */
  void skip(int by) {
    if (by > 0 && host.next() != null) {
      host.playNext(false);
      return;
    }
    long to = Chapter.beside(chapters, position(), by);
    if (to >= 0 && exo.isCurrentMediaItemSeekable()) exo.seekTo(to);
  }

  void stop() {
    main.removeCallbacks(hidden);
    answered();
    sleepAtEnd = false;
    if (exo == null) return;
    host.stopped(position());
    notice = null;
    main.removeCallbacks(tick);
    main.removeCallbacks(enough);
    left = -1;
    // An app may send episodes one by one, so this lasts until playback ends.
    picture = AspectRatioFrameLayout.RESIZE_MODE_FIT;
    ExoPlayer old = exo;
    exo = null;
    old.release();
    items.clear();
    choices = List.of();
    failure = null;
    working = false;
    if (volume != 1) setVolume(1);
    update();
    if (screen != null) screen.close();
  }

  void retry() {
    if (exo == null || failure == null) return;
    failure = null;
    loadedAt = SystemClock.elapsedRealtime();
    exo.prepare();
    exo.play();
    update();
  }

  // Stopping by itself

  /** Someone is there. */
  void touched() { attention.touched(SystemClock.elapsedRealtime()); }

  private void ask(Question q) {
    if (exo == null || failure != null) return;
    question = q;
    exo.pause();
    main.removeCallbacks(unanswered);
    main.postDelayed(unanswered, q == Question.SLEEP ? SLEEP_ANSWER_MS : ANSWER_MS);
    refresh();
  }

  private void answered() {
    question = null;
    main.removeCallbacks(unanswered);
  }

  /** @param minutes 0 turns the timer off */
  void setSleep(int minutes) {
    setSleepAtEnd(false);
    main.removeCallbacks(sleep);
    sleepAt = minutes == 0 ? 0 : SystemClock.elapsedRealtime() + minutes * 60_000L;
    if (minutes > 0) main.postDelayed(sleep, minutes * 60_000L);
  }

  void setSleepAtEnd(boolean on) {
    if (on) setSleep(0);
    sleepAtEnd = on;
    if (exo != null) exo.setPauseAtEndOfMediaItems(!autoplay || on);
  }

  boolean sleepAtEnd() { return sleepAtEnd; }

  /** How long until the sleep timer ends, or -1 if it is off. */
  long sleepIn() { return sleepAt == 0 ? -1 : Math.max(0, sleepAt - SystemClock.elapsedRealtime()); }

  private void sleep() {
    sleepAt = 0;
    if (exo != null && exo.getPlayWhenReady()) ask(Question.SLEEP);
  }

  /** What follows by itself, or null. */
  Media next() { return exo == null || sleepAtEnd ? null : host.next(); }

  // The screen

  void show(Screen s, SurfaceView surface) {
    main.removeCallbacks(hidden);
    screen = s;
    shownAt = SystemClock.elapsedRealtime();
    if (exo != null) exo.setVideoSurfaceView(surface);
  }

  /**
   * The screen went away. Before playback has got going that may be the TV waking up, with its home
   * screen or screensaver getting in between, so it is brought back. Later it means someone left.
   */
  void hide(Screen s, SurfaceView surface) {
    if (screen != s) return;
    screen = null;
    if (exo == null) return;
    if (exo.isPlaying() && SystemClock.elapsedRealtime() - shownAt > SETTLED_MS) settled = true;
    exo.pause();
    exo.clearVideoSurfaceView(surface);
    if (host.hidden()) stop();
    else main.postDelayed(hidden, HIDDEN_MS);
  }

  private void hidden() {
    if (exo == null || screen != null) return;
    stop();
  }

  Media current() { return exo == null || items.isEmpty() ? null : items.get(Math.min(exo.getCurrentMediaItemIndex(), items.size() - 1)); }

  int state() { return state; }

  int queued() { return items.size(); }

  List<Chapter> chapters() { return chapters; }

  private void findChapters() {
    long length = exo == null || exo.isCurrentMediaItemLive() ? 0 : exo.getDuration();
    if (choices == chaptersFrom && length == chaptersLength && current() == chaptersOf) return;
    chaptersOf = current();
    chaptersFrom = choices;
    chaptersLength = length;
    List<Format> formats = new ArrayList<>();
    for (Choice c : choices) formats.add(c.format);
    chapters = exo == null ? List.of() : Chapter.find(current(), formats, length);
  }

  List<Choice> choices(int type) {
    List<Choice> some = new ArrayList<>();
    for (Choice c : choices) if (c.type == type) some.add(c);
    return some;
  }

  // Player events

  @Override public void onEvents(Player p, Player.Events e) {
    if (exo == null) return;
    if (e.contains(Player.EVENT_POSITION_DISCONTINUITY) || e.contains(Player.EVENT_IS_PLAYING_CHANGED)) host.moved();
    update();
  }

  private void update() {
    findChapters();
    int now;
    if (exo == null || failure != null) now = PlaybackState.Idle;
    else if (working) now = PlaybackState.Buffering;
    else now = switch (exo.getPlaybackState()) {
      case Player.STATE_BUFFERING -> exo.getPlayWhenReady() ? PlaybackState.Buffering : PlaybackState.Paused;
      case Player.STATE_READY -> exo.isPlaying() ? PlaybackState.Playing : atEnd ? PlaybackState.Ended : PlaybackState.Paused;
      case Player.STATE_ENDED -> PlaybackState.Ended;
      case Player.STATE_IDLE -> PlaybackState.Idle;
      default -> PlaybackState.Idle;
    };
    if (now != state) {
      state = now;
    }
    refresh();
    // Not from inside the player's own callback.
    if (now == PlaybackState.Ended && (!atEnd || sleepAtEnd || exo.getCurrentMediaItemIndex() == items.size() - 1))
      main.post(() -> {
        if (state != PlaybackState.Ended) return;
        if (next() == null) stop();
        else host.playNext(true);
      });
  }

  void refresh() { if (screen != null) screen.refresh(); }

  @Override public void onPlayWhenReadyChanged(boolean play, int reason) {
    atEnd = !play && reason == Player.PLAY_WHEN_READY_CHANGE_REASON_END_OF_MEDIA_ITEM;
    if (play) answered();
    if (play || atEnd) {
      pausedAt = 0;
    } else {
      pausedAt = SystemClock.elapsedRealtime();
      pausedPosition = exo.getCurrentPosition();
    }
  }

  @Override public void onIsPlayingChanged(boolean playing) { countDown(playing); }

  @Override public void onMediaItemTransition(MediaItem item, int reason) {
    if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_PLAYLIST_CHANGED || item == null || !queue) return;
    int index = exo.getCurrentMediaItemIndex();
    Media m = items.get(index);
    playedAt = 0;
    timing.set(0);
    stats.reset();
    endPeek();
    apply(m, false);
    limit(m);
    if (reason != Player.MEDIA_ITEM_TRANSITION_REASON_AUTO) return;
    if (m.startMs() > 0) exo.seekTo(m.startMs());
    movedOn();
  }

  /** The queue went to the next item by itself. */
  private void movedOn() {
    // Music may well play all day.
    if (attention.movedOn(SystemClock.elapsedRealtime()) && !choices(MediaTrackType.Video).isEmpty()) main.post(() -> ask(Question.STILL_WATCHING));
  }

  @Override public void onTracksChanged(Tracks tracks) {
    List<Choice> found = new ArrayList<>();
    long id = 0;
    for (Tracks.Group g : tracks.getGroups()) {
      int type = switch (g.getType()) {
        case C.TRACK_TYPE_VIDEO -> MediaTrackType.Video;
        case C.TRACK_TYPE_AUDIO -> MediaTrackType.Audio;
        case C.TRACK_TYPE_TEXT -> MediaTrackType.Subtitle;
        default -> -1;
      };
      if (type < 0) continue;
      // The tracks in a video group are the same picture at different sizes. The player chooses.
      int n = type == MediaTrackType.Video ? 1 : g.length;
      // Some TVs understate their decoders, so a track that only exceeds what one claims still counts.
      // The player tries those too.
      // Subtitles that are only on for a moment still count as off, here and for senders.
      boolean hidden = type == MediaTrackType.Subtitle && peekUntil >= 0;
      for (int i = 0; i < n; i++)
        // Media3 supposes TV captions in every converted stream. Lex never sends any there.
        if (!(host.converted() && MimeTypes.APPLICATION_CEA608.equals(g.getTrackFormat(i).sampleMimeType))) found.add(new Choice(id++, type, g, i, g.getTrackFormat(i), g.isTrackSupported(i, true), !hidden && (n == 1 ? g.isSelected() : g.isTrackSelected(i))));
    }
    if (resounding && found.stream().anyMatch(c -> c.type == MediaTrackType.Audio) && found.stream().noneMatch(c -> c.type == MediaTrackType.Audio && c.selected)) return;
    resounding = false;
    if (found.equals(choices)) return;
    choices = found;
    if (!found.isEmpty()) applySound();
    // Without this the player would go on with only the sound, and the sender would think all is well.
    List<Choice> video = choices(MediaTrackType.Video);
    if (failure == null && !video.isEmpty() && video.stream().noneMatch(Choice::supported)) {
      Format format = video.get(0).format;
      // Not from inside the player's own callback.
      main.post(() -> {
        if (exo == null || failure != null || choices != found) return;
        fail(new Failure(ErrorKind.UnsupportedFormat, 0, format, String.valueOf(format.sampleMimeType)));
        exo.stop();
      });
    }
    for (Choice c : found) Log.i(App.TAG, "track " + c.id + (c.selected ? " on " : " ") + Format.toLogString(c.format));
    if (wanted != null) for (Choice c : found) if (c.type == MediaTrackType.Subtitle && c.format.id != null && c.format.id.endsWith(wanted)) {
      wanted = null;
      main.post(() -> { if (exo != null && choices == found) select(c); });
      break;
    }
    compare(found);
  }

  @Override public void onPlayerError(PlaybackException e) {
    if (e.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW) {
      exo.seekToDefaultPosition();
      exo.prepare();
      return;
    }
    boolean network = e.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED || e.errorCode == PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT;
    if (network && playedAt > 0 && SystemClock.elapsedRealtime() - playedAt < RECONNECT_MS) {
      Log.i(App.TAG, "lost the connection, trying again");
      exo.prepare();
      return;
    }
    Log.w(App.TAG, "playback failed: " + e.getErrorCodeName(), e);
    int http = 0;
    for (Throwable t = e; t != null; t = t.getCause()) if (t instanceof HttpDataSource.InvalidResponseCodeException r) http = r.responseCode;
    int kind = switch (e.errorCode / 1000) {
      case 2 -> ErrorKind.ResourceNotFound;
      case 3, 4 -> ErrorKind.UnsupportedFormat;
      default -> ErrorKind.Internal;
    };
    Format format = kind == ErrorKind.UnsupportedFormat && e instanceof ExoPlaybackException x ? x.rendererFormat : null;
    fail(new Failure(kind, http, format, e.getErrorCodeName()));
  }

  void fail(Failure f) {
    working = failure == null && host.fallback(f, position());
    if (working) {
      update();
      return;
    }
    failure = f;
    Log.w(App.TAG, "can't play: " + f.detail());
    update();
  }

  private void tick() {
    if (exo == null) return;
    if (exo.isPlaying()) {
      playedAt = SystemClock.elapsedRealtime();
    }
    main.postDelayed(tick, 1000);
  }

  /** The player's own position can run past the end while a longer track, such as subtitles, finishes. */
  long position() {
    long p = exo.getCurrentPosition(), end = exo.getDuration();
    return end == C.TIME_UNSET ? p : Math.min(p, end);
  }

  /** Requests each item with its own headers. */
  private static final class Sources implements MediaSource.Factory {
    private final Context context;

    Sources(Context c) { context = c; }

    @Override public MediaSource.Factory setDrmSessionManagerProvider(DrmSessionManagerProvider p) { return this; }
    @Override public MediaSource.Factory setLoadErrorHandlingPolicy(LoadErrorHandlingPolicy p) { return this; }
    @Override public int[] getSupportedTypes() { return new int[] {C.CONTENT_TYPE_DASH, C.CONTENT_TYPE_HLS, C.CONTENT_TYPE_OTHER}; }

    @Override public MediaSource createMediaSource(MediaItem item) {
      Map<String, String> headers = ((Media) item.localConfiguration.tag).headers();
      StyledText styled = new StyledText();
      return new DefaultMediaSourceFactory(new DefaultDataSource.Factory(context, http(headers)), styled).setSubtitleParserFactory(styled).createMediaSource(item);
    }
  }

  static DefaultHttpDataSource.Factory http(Map<String, String> headers) {
    String agent = null;
    for (Map.Entry<String, String> h : headers.entrySet()) if (Util.areEqual(h.getKey().toLowerCase(Locale.ROOT), "user-agent")) agent = h.getValue();
    return new DefaultHttpDataSource.Factory()
        .setUserAgent(agent != null ? agent : "Lex Android TV prototype")
        .setAllowCrossProtocolRedirects(true)
        .setDefaultRequestProperties(headers);
  }
}
