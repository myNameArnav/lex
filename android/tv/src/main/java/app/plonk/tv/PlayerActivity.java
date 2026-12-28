package app.plonk.tv;

import FCast.V4.MediaTrackType;
import FCast.V4.PlaybackState;
import android.app.Activity;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.text.format.DateFormat;
import android.view.KeyEvent;
import android.view.SurfaceView;
import android.view.View;
import android.view.WindowManager;
import android.widget.ImageView;
import android.widget.TextView;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MediaMetadata;
import androidx.media3.common.Player;
import androidx.media3.common.VideoSize;
import androidx.media3.common.text.Cue;
import androidx.media3.common.text.CueGroup;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.ui.AspectRatioFrameLayout;
import androidx.media3.ui.SubtitleView;
import app.plonk.tv.fcast.Media;
import java.text.DecimalFormat;
import java.util.ArrayList;
import java.util.Date;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Objects;
import java.util.Set;

/** The video, and the controls for the TV's remote. */
@OptIn(markerClass = UnstableApi.class)
public class PlayerActivity extends Activity implements Playback.Screen, Player.Listener {
  private static final long HIDE_MS = 4000, SEEK_MS = 400, OFFER_MS = 10_000, UNDO_MS = 8000, MAX_TIMING_MS = 30_000;
  /** Going back this far is to hear something again. */
  private static final long MAX_AGAIN_MS = 30_000;
  /** How long before the end the next in the queue is shown, and the shortest video it is done for. */
  private static final long NEXT_MS = 20_000, NEXT_MIN_MS = 120_000;
  private static final int[] SLEEP_MINUTES = {15, 30, 45, 60, 90, 120};
  private static final float[] SPEEDS = {0.75f, 1, 1.25f, 1.5f, 1.75f, 2};

  private final Handler main = new Handler(Looper.getMainLooper());
  private final Runnable wait = () -> this.buffering.setVisibility(View.VISIBLE), hide = this::hidePanel, seek = this::commitSeek, clock = this::clock;
  private Playback playback;
  /** For voice commands, and for remotes and phones that talk to the TV and not to this app. */
  private android.media.session.MediaSession session;
  private Player shown;
  private SurfaceView surface;
  private SubtitleView subtitles;
  private StyledView styled;
  private Timeline timeline;
  private Menu menu;
  private Look look;
  private LookCard lookCard;
  private View next, question, timing, panel, header, error, cover, buffering, info;
  private ImageView flash;
  private TextView audio, subtitle, more, skip, offer, nextEpisode;
  private View menuFrom;
  /** Where the arrow keys have got to, or -1. */
  private long target = -1;
  private int lastState = -1;
  /** The next in the queue, once its card is made, and the one playing when someone closed that card. */
  private Media nextUp, nextClosed;
  /** The part that can be skipped now, and since when. */
  private Chapter skippable;
  private long skippableAt;
  /** The part that was skipped without asking, for as long as someone can go back to it. */
  private Chapter skipped;
  private long skippedAt;
  /** Every part of this video that was, as someone who goes back to one wants to see it. */
  private final Set<Chapter> done = new HashSet<>();
  /** Where someone last went by hand, or -1. */
  private long wentTo = -1;
  private boolean infoShown;
  private Media artFor;
  private boolean artIsCover;

  @Override protected void onCreate(Bundle state) {
    App.start(this);
    super.onCreate(state);
    getWindow().addFlags(WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON | WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED);
    setContentView(R.layout.player);
    surface = findViewById(R.id.surface);
    subtitles = findViewById(R.id.subtitles);
    styled = findViewById(R.id.styled);
    timeline = findViewById(R.id.timeline);
    panel = findViewById(R.id.panel);
    menu = new Menu(this, this::menuClosed);
    timing = findViewById(R.id.timing);
    next = findViewById(R.id.next);
    findViewById(R.id.next_art).setClipToOutline(true);
    question = findViewById(R.id.question);
    findViewById(R.id.keep).setOnClickListener(v -> playback.play());
    findViewById(R.id.end).setOnClickListener(v -> playback.stop());
    error = findViewById(R.id.error);
    info = findViewById(R.id.info);
    header = findViewById(R.id.header);
    cover = findViewById(R.id.cover);
    buffering = findViewById(R.id.buffering);
    flash = findViewById(R.id.flash);
    findViewById(R.id.art).setClipToOutline(true);
    audio = findViewById(R.id.audio);
    subtitle = findViewById(R.id.subtitle);
    styled.setClock(() -> shown == null ? 0 : shown.getCurrentPosition() - playback.timing.get());
    look = new Look(this);
    lookCard = new LookCard(this, look, this::restyle);
    restyle();
    skip = findViewById(R.id.skip);
    offer = findViewById(R.id.offer);
    nextEpisode = findViewById(R.id.next_episode);
    nextEpisode.setOnClickListener(v -> playback.skip(1));
    skip.setOnClickListener(v -> skipChapter());
    audio.setOnClickListener(v -> openTracks(MediaTrackType.Audio, v));
    subtitle.setOnClickListener(v -> openTracks(MediaTrackType.Subtitle, v));
    more = findViewById(R.id.more);
    more.setOnClickListener(v -> openMore(0));
    findViewById(R.id.retry).setOnClickListener(v -> playback.retry());
    findViewById(R.id.close).setOnClickListener(v -> playback.stop());
  }

  @Override protected void onNewIntent(Intent i) {
    super.onNewIntent(i);
    if (shown != null) attach();
  }

  @Override protected void onStart() {
    super.onStart();
    App service = App.running;
    playback = service == null ? null : service.playback;
    if (playback == null || playback.exo == null) {
      finish();
      return;
    }
    listen();
    attach();
  }

  private void listen() {
    session = new android.media.session.MediaSession(this, "Lex");
    session.setCallback(new android.media.session.MediaSession.Callback() {
      private void run(Runnable r) { if (shown != null) { r.run(); showPanel(); } }
      @Override public void onPlay() { run(() -> playback.play()); }
      @Override public void onPause() { run(() -> shown.pause()); }
      @Override public void onStop() { if (shown != null) playback.stop(); }
      @Override public void onSkipToNext() { run(() -> playback.skip(1)); }
      @Override public void onSkipToPrevious() { run(() -> playback.skip(-1)); }
      @Override public void onFastForward() { run(() -> go(shown.getCurrentPosition() + 30_000)); }
      @Override public void onRewind() { run(() -> go(shown.getCurrentPosition() - 30_000)); }
      @Override public void onSeekTo(long ms) { run(() -> go(ms)); }
    }, main);
    session.setActive(true);
  }

  private void go(long ms) {
    // An arrow key that was still being counted no longer matters.
    main.removeCallbacks(seek);
    target = -1;
    long end = shown.getDuration();
    if (shown.isCurrentMediaItemSeekable()) shown.seekTo(Math.max(0, end == C.TIME_UNSET ? ms : Math.min(ms, end)));
  }

  /** Tells the TV what is playing, and where it is. */
  private void announce() {
    if (session == null || shown == null) return;
    Media m = playback.current();
    int state = playback.state();
    session.setMetadata(new android.media.MediaMetadata.Builder()
        .putString(android.media.MediaMetadata.METADATA_KEY_TITLE, m == null || m.title() == null ? "" : m.title())
        .putLong(android.media.MediaMetadata.METADATA_KEY_DURATION, Math.max(-1, shown.getDuration())).build());
    long actions = android.media.session.PlaybackState.ACTION_PLAY | android.media.session.PlaybackState.ACTION_PAUSE | android.media.session.PlaybackState.ACTION_PLAY_PAUSE | android.media.session.PlaybackState.ACTION_STOP;
    boolean chapters = !playback.chapters().isEmpty();
    if (shown.isCurrentMediaItemSeekable()) actions |= android.media.session.PlaybackState.ACTION_SEEK_TO | android.media.session.PlaybackState.ACTION_FAST_FORWARD | android.media.session.PlaybackState.ACTION_REWIND;
    if (chapters) actions |= android.media.session.PlaybackState.ACTION_SKIP_TO_PREVIOUS;
    if (chapters || playback.host.next() != null) actions |= android.media.session.PlaybackState.ACTION_SKIP_TO_NEXT;
    session.setPlaybackState(new android.media.session.PlaybackState.Builder()
        .setActions(actions)
        .setState(playback.failure != null ? android.media.session.PlaybackState.STATE_ERROR : state == PlaybackState.Playing ? android.media.session.PlaybackState.STATE_PLAYING : state == PlaybackState.Buffering ? android.media.session.PlaybackState.STATE_BUFFERING : android.media.session.PlaybackState.STATE_PAUSED,
            shown.getCurrentPosition(), state == PlaybackState.Playing ? shown.getPlaybackParameters().speed : 0).build());
  }

  /** The player is a new one after each stop, and this screen may outlive it for a moment. */
  private void attach() {
    if (shown != null) shown.removeListener(this);
    shown = playback.exo;
    shown.addListener(this);
    menu.hide();
    hideCards();
    forgetSkips();
    infoShown = false;
    playback.show(this, surface);
    artwork();
    onVideoSizeChanged(shown.getVideoSize());
    onCues(shown.getCurrentCues());
    refresh();
    showPanel();
    timeline.requestFocus();
    clock();
  }

  @Override protected void onStop() {
    super.onStop();
    main.removeCallbacksAndMessages(null);
    target = -1;
    if (session != null) session.release();
    session = null;
    if (shown != null) shown.removeListener(this);
    shown = null;
    if (playback != null) playback.hide(this, surface);
    App.tidySoon();
  }

  @Override public void close() {
    shown = null;
    menu.hide();
    main.removeCallbacksAndMessages(null);
    finish();
  }

  // Playback

  @Override public void onVideoSizeChanged(VideoSize s) {
    sizePicture();
  }

  private void sizePicture() {
    VideoSize s = shown.getVideoSize();
    AspectRatioFrameLayout frame = findViewById(R.id.frame), text = findViewById(R.id.styled_frame);
    boolean zoom = playback.picture == AspectRatioFrameLayout.RESIZE_MODE_ZOOM;
    frame.setResizeMode(playback.picture);
    // A picture larger than the screen would take the ends of its subtitles with it.
    text.setResizeMode(zoom ? AspectRatioFrameLayout.RESIZE_MODE_FILL : playback.picture);
    styled.setVideoSize(zoom ? 0 : s.width, zoom ? 0 : s.height);
    if (s.height == 0) return;
    frame.setAspectRatio(aspect(s));
    text.setAspectRatio(aspect(s));
  }

  private static float aspect(VideoSize s) { return s.width * s.pixelWidthHeightRatio / s.height; }

  /** Whether the picture already has the screen's shape, or there is none. */
  private boolean fitsScreen() {
    VideoSize s = shown.getVideoSize();
    View screen = (View) findViewById(R.id.frame).getParent();
    return s.height == 0 || screen.getHeight() == 0 || Math.abs(aspect(s) * screen.getHeight() / screen.getWidth() - 1) < 0.02f;
  }

  @Override public void onRenderedFirstFrame() {
    if (cover.getVisibility() == View.VISIBLE) cover.animate().alpha(0).setDuration(200).withEndAction(() -> cover.setVisibility(View.GONE));
  }

  @Override public void onMediaMetadataChanged(MediaMetadata m) {
    artwork();
    song();
  }

  @Override public void onCues(CueGroup g) {
    List<Cue> plain = new ArrayList<>();
    List<StyledText.Line> lines = new ArrayList<>();
    for (Cue c : g.cues) {
      StyledText.Line line = StyledText.line(c);
      if (line == null) plain.add(c);
      else lines.add(line);
    }
    if (!look.keepsStyles()) {
      plain.addAll(StyledText.plain(lines));
      lines.clear();
    }
    if (lookCard.wantsExample() && plain.isEmpty()) plain.add(new Cue.Builder().setText(getString(R.string.look_example)).build());
    plain.replaceAll(look::fit);
    subtitles.setCues(plain);
    styled.show(lines);
  }

  /** Shows the subtitles as they should look from now on. */
  private void restyle() {
    look.apply(subtitles);
    styled.setScale(look.size());
    if (shown != null) onCues(shown.getCurrentCues());
  }

  @Override public void onMediaItemTransition(androidx.media3.common.MediaItem item, int reason) {
    // Subtitles were added to what is playing. The picture can stay.
    if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_PLAYLIST_CHANGED && cover.getVisibility() == View.GONE && playback.current() == artFor) return;
    cover.animate().cancel();
    cover.setAlpha(1);
    cover.setVisibility(View.VISIBLE);
    target = -1;
    hideCards();
    forgetSkips();
    artwork();
    showPanel();
    // OK pauses again. On "Next episode" it would skip this one too.
    timeline.requestFocus();
  }

  @Override public void onPositionDiscontinuity(Player.PositionInfo from, Player.PositionInfo to, int reason) {
    if (reason == Player.DISCONTINUITY_REASON_SEEK) wentTo = to.positionMs;
    announce();
  }

  @Override public void refresh() {
    if (shown == null || playback.exo != shown) return;
    announce();
    Media m = playback.current();
    int state = playback.state();
    boolean moving = state == PlaybackState.Playing || state == PlaybackState.Buffering;
    surface.setKeepScreenOn(moving);
    // Short waits, such as after a seek, need no announcement.
    if (state != PlaybackState.Buffering) {
      main.removeCallbacks(wait);
      buffering.setVisibility(View.GONE);
    } else if (state != lastState) {
      main.postDelayed(wait, 400);
    }
    song();
    text(R.id.title, m.title() == null ? "" : m.title());
    findViewById(R.id.title).setVisibility(m.title() == null || m.title().isEmpty() || music() ? View.GONE : View.VISIBLE);
    findViewById(R.id.paused).setVisibility(moving ? View.GONE : View.VISIBLE);
    trackButton(audio, R.string.audio, MediaTrackType.Audio, 2);
    trackButton(subtitle, R.string.subtitles, MediaTrackType.Subtitle, 1);
    focusOrder();
    notice();
    showError(playback.failure);
    showQuestion(playback.question);
    if (state != lastState) {
      if (!moving && playback.failure == null) showPanel();
      else if (panelShown()) hideSoon();
      lastState = state;
    }
    times();
  }

  /** Down goes from the timeline to the first button there is. */
  private void focusOrder() {
    // Not next to the button that skips an intro, which is easy to mistake for it.
    boolean show = playback.host.next() != null && skip.getVisibility() != View.VISIBLE;
    if (!show && nextEpisode.isFocused()) timeline.requestFocus();
    nextEpisode.setVisibility(show ? View.VISIBLE : View.GONE);
    int first = R.id.timeline;
    for (View v : new View[] {nextEpisode, more, subtitle, audio, skip}) if (v.getVisibility() == View.VISIBLE) first = v.getId();
    timeline.setNextFocusDownId(first);
    timeline.setNextFocusUpId(R.id.timeline);
    for (View v : new View[] {nextEpisode, more, subtitle, audio, skip}) {
      v.setNextFocusUpId(R.id.timeline);
      v.setNextFocusDownId(v.getId());
    }
  }

  private boolean music() { return playback.choices(MediaTrackType.Video).isEmpty() && !playback.choices(MediaTrackType.Audio).isEmpty(); }

  /** Music gets its cover, title and artist in place of a picture. */
  private void song() {
    if (shown == null) return;
    boolean music = music();
    findViewById(R.id.song).setVisibility(music ? View.VISIBLE : View.GONE);
    // Nothing to darken, and the shade would fall on the cover.
    if (music != (panel.getBackground() == null)) panel.setBackgroundResource(music ? 0 : R.drawable.scrim);
    if (!music) return;
    MediaMetadata d = shown.getMediaMetadata();
    Media m = playback.current();
    CharSequence title = m.title() != null && !m.title().isEmpty() ? m.title() : d.title;
    text(R.id.song_title, title == null ? "" : title.toString());
    text(R.id.song_artist, TrackNames.join(given(m.audio() == null ? null : m.audio().artist(), d.artist), given(m.audio() == null ? null : m.audio().album(), d.albumTitle)));
  }

  /** What the sender says goes before what is in the file. */
  private static String given(String sent, CharSequence inside) { return sent != null && !sent.isBlank() ? sent : inside == null ? null : inside.toString(); }

  private void artwork() {
    Media m = playback.current();
    if (shown == null || m == null) return;
    byte[] inside = shown.getMediaMetadata().artworkData;
    if (m == artFor && (artIsCover || inside == null)) return;
    ImageView art = findViewById(R.id.art), backdrop = findViewById(R.id.backdrop);
    if (m != artFor) {
      int space = getResources().getDimensionPixelSize(R.dimen.art_space);
      art.setImageResource(io.github.mynamearnav.lex.core.R.drawable.ic_music);
      art.setImageTintList(ColorStateList.valueOf(getColor(R.color.tv_ground)));
      art.setScaleType(ImageView.ScaleType.FIT_CENTER);
      art.setPadding(space, space, space, space);
      backdrop.setImageDrawable(null);
    }
    artFor = m;
    artIsCover = inside != null;
    Artwork.find(m, inside, (sharp, soft) -> {
      if (m != artFor) return;
      art.setImageTintList(null);
      art.setScaleType(ImageView.ScaleType.CENTER_CROP);
      art.setPadding(0, 0, 0, 0);
      art.setImageBitmap(sharp);
      backdrop.setImageBitmap(soft);
    });
  }

  private void notice() {
    String s = null;
    List<Playback.Choice> tracks = playback.choices(MediaTrackType.Audio);
    if (!tracks.isEmpty() && tracks.stream().noneMatch(Playback.Choice::supported))
      s = getString(R.string.audio_unsupported, TrackNames.codec(tracks.get(0).format()));
    else if (playback.notice != null) s = playback.notice;
    else if (playback.subtitleFailed) s = getString(R.string.subtitle_failed);
    TextView notice = findViewById(R.id.notice);
    notice.setText(s);
    // Waiting for something is not a problem.
    notice.setTextColor(getColor(s != null && s.endsWith("…") ? R.color.quiet : R.color.problem));
    notice.setVisibility(s == null ? View.GONE : View.VISIBLE);
  }

  private void showError(Playback.Failure f) {
    boolean was = error.getVisibility() == View.VISIBLE;
    error.setVisibility(f == null ? View.GONE : View.VISIBLE);
    if (f == null) return;
    menu.hide();
    hideCards();
    hidePanel();
    String format = f.format() == null ? "" : TrackNames.codec(f.format());
    // Trying again can't help when the TV has no decoder for it.
    boolean hopeless = f.kind() == FCast.V4.ErrorKind.UnsupportedFormat;
    findViewById(R.id.retry).setVisibility(hopeless ? View.GONE : View.VISIBLE);
    text(R.id.error_help, f.http() == 404 || f.http() == 410 ? getString(R.string.error_gone) : f.http() > 0 ? getString(R.string.error_http, f.http()) : !format.isEmpty() ? getString(R.string.error_format_named, format) : getString(switch (f.kind()) {
      case FCast.V4.ErrorKind.ResourceNotFound -> R.string.error_network;
      case FCast.V4.ErrorKind.UnsupportedFormat -> R.string.error_format;
      default -> R.string.error_other;
    }));
    Media m = playback.current();
    text(R.id.error_media, m.title() == null ? "" : m.title());
    if (!was) findViewById(hopeless ? R.id.close : R.id.retry).requestFocus();
  }

  private void showQuestion(Playback.Question q) {
    boolean was = question.getVisibility() == View.VISIBLE;
    question.setVisibility(q == null ? View.GONE : View.VISIBLE);
    if (q == null || was) return;
    boolean sleep = q == Playback.Question.SLEEP;
    text(R.id.question_title, getString(sleep ? R.string.sleep_title : R.string.watching_title));
    text(R.id.question_help, getString(sleep ? R.string.sleep_help : R.string.watching_help));
    menu.hide();
    hideCards();
    hidePanel();
    findViewById(R.id.keep).requestFocus();
  }

  // The panel

  private void showPanel() {
    if (menu.isOpen() || cardOpen() || playback.question != null) return;
    if (panel.getVisibility() != View.VISIBLE) {
      panel.setVisibility(View.VISIBLE);
      panel.setAlpha(0);
      timeline.requestFocus();
      times();
    }
    panel.animate().alpha(1).setDuration(160).withEndAction(null);
    // The top of the panel is only shade.
    raiseSubtitles(panel.getHeight() - panel.getPaddingTop() * 4 / 5);
    hideSoon();
  }

  private void raiseSubtitles(int by) {
    int most = subtitles.getHeight();
    boolean raise = by > 0 && most > 0;
    styled.setTranslationY(raise ? -by : 0);
    // Making the view smaller would shrink what is in it too.
    if (look.cover(raise ? by / (float) most + 0.03f : 0)) restyle();
  }

  private void hideSoon() {
    main.removeCallbacks(hide);
    // Music has nothing else to show.
    if (shown != null && shown.getPlayWhenReady() && !music()) main.postDelayed(hide, HIDE_MS);
  }

  private void hidePanel() {
    main.removeCallbacks(hide);
    if (menu.isOpen() || panel.getVisibility() != View.VISIBLE) return;
    raiseSubtitles(0);
    panel.animate().alpha(0).setDuration(180).withEndAction(() -> panel.setVisibility(View.INVISIBLE));
  }

  private boolean panelShown() { return panel.getVisibility() == View.VISIBLE; }

  private void clock() {
    main.removeCallbacks(clock);
    if (panelShown()) times();
    offer();
    next();
    info();
    playback.checkPeek();
    main.postDelayed(clock, 250);
  }

  private void times() {
    if (shown == null) return;
    long duration = shown.getDuration(), position = target >= 0 ? target : playback.position();
    boolean live = shown.isCurrentMediaItemLive();
    text(R.id.position, time(position));
    boolean known = !live && duration > 0;
    long left = known ? Math.max(0, duration - position) : 0;
    text(R.id.remaining, live ? getString(R.string.live) : known ? "\u2212" + time(left) : "");
    timeline.set(known ? Math.min(1, position / (float) duration) : 0, known ? shown.getBufferedPosition() / (float) duration : 0, target >= 0 ? TrackNames.join(time(target), named(Chapter.at(playback.chapters(), target))) : null);
    timeline.setChapters(playback.chapters(), duration);
    // The time being sought takes the place of the title.
    float fade = target >= 0 ? 0 : 1;
    if (header.getAlpha() != fade) header.setAlpha(fade);
    Format picture = playback.exo.getVideoFormat();
    String place = playback.queued() > 1 ? getString(R.string.place, shown.getCurrentMediaItemIndex() + 1, playback.queued()) : null;
    String ends = known && !music() ? getString(R.string.ends, clockTime((long) (left / shown.getPlaybackParameters().speed))) : null;
    String sleep = playback.sleepAtEnd() || playback.sleepIn() >= 0 ? TrackNames.join(getString(R.string.sleep), sleepName()) : null;
    text(R.id.about, TrackNames.join(place, picture == null || music() ? null : TrackNames.picture(this, picture), ends, sleep));
  }

  private static String named(Chapter c) { return c != null && c.named() ? c.title().trim() : null; }

  // Skipping

  /** Offers to skip an intro: over the picture when it starts, and among the controls for as long as it lasts. */
  private void offer() {
    if (shown == null) return;
    List<Chapter> all = playback.chapters();
    Chapter c = playback.failure != null || target >= 0 ? null : Chapter.at(all, playback.position());
    if (c != null && !c.skippable(all)) c = null;
    long now = SystemClock.elapsedRealtime();
    if (!Objects.equals(c, skippable)) {
      skippable = c;
      skippableAt = now;
      if (c != null) {
        skip.setText(c.label() != null ? c.label() : getString(switch (c.kind()) {
          case RECAP -> R.string.skip_recap;
          case CREDITS -> R.string.skip_credits;
          default -> R.string.skip_intro;
        }));
        if (!skipsItself(c)) skipped = null;
      }
      if (c == null && skip.isFocused()) timeline.requestFocus();
      skip.setVisibility(c == null ? View.GONE : View.VISIBLE);
      focusOrder();
    }
    // Right after going somewhere it still loads.
    if (c != null && skipsItself(c) && shown.isPlaying()) {
      done.add(c);
      // A recap right after the intro goes along with it, and OK goes back to where that began.
      boolean along = skipped != null && now - skippedAt < UNDO_MS && c.start() - skipped.end() < 1000;
      skipped = along ? new Chapter(skipped.start(), c.end(), skipped.title(), skipped.kind(), skipped.label()) : c;
      skippedAt = now;
      skipChapter();
      return;
    }
    if (skipped != null && now - skippedAt > UNDO_MS) skipped = null;
    boolean show = (skipped != null || c != null && !skipsItself(c) && now - skippableAt < OFFER_MS) && !panelShown() && !menu.isOpen() && !cardOpen() && playback.question == null;
    if (show) text(R.id.offer, skipped == null ? skip.getText().toString() : getString(switch (skipped.kind()) {
      case RECAP -> R.string.skipped_recap;
      case CREDITS -> R.string.skipped_credits;
      default -> R.string.skipped_intro;
    }));
    if (show == (offer.getVisibility() == View.VISIBLE)) return;
    offer.setVisibility(show ? View.VISIBLE : View.GONE);
    if (show) offer.requestFocus();
  }

  /** Whether to skip this without asking: the first time the film gets there by itself. */
  private boolean skipsItself(Chapter c) {
    return playback.settings.skips() && c.routine() && !done.contains(c) && !(wentTo >= c.start() && wentTo < c.end()) && shown.isCurrentMediaItemSeekable();
  }

  private void forgetSkips() {
    done.clear();
    skipped = null;
    wentTo = -1;
  }

  /** OK on what is offered over the picture: skips a part, or goes back to one that was skipped. */
  private void acceptOffer() {
    if (skipped == null) {
      skipChapter();
      return;
    }
    Chapter back = skipped;
    skipped = null;
    shown.seekTo(back.start());
    offer();
  }

  /** Shows what comes next in the queue when the credits start, or shortly before the end. */
  private void next() {
    if (shown == null) return;
    Media m = playback.next(), current = playback.current();
    boolean show = false;
    if (m != null && current != nextClosed && playback.length() >= NEXT_MIN_MS && !music() && target < 0 && playback.failure == null && playback.question == null && !panelShown() && !menu.isOpen() && !cardOpen()) {
      long credits = Chapter.closing(playback.chapters());
      show = playback.remaining() <= NEXT_MS || credits > shown.getDuration() / 2 && playback.position() >= credits;
    }
    if (show) {
      long seconds = (long) Math.ceil(playback.remaining() / 1000.0);
      text(R.id.next_time, getString(R.string.next_in, time(seconds * 1000)));
      if (m != nextUp) fillNext(m);
    }
    if (show == (next.getVisibility() == View.VISIBLE)) return;
    next.setVisibility(show ? View.VISIBLE : View.GONE);
    if (show) next.requestFocus();
  }

  private void fillNext(Media m) {
    nextUp = m;
    text(R.id.next_title, m.title() == null || m.title().isEmpty() ? getString(R.string.next_untitled) : m.title());
    ImageView art = findViewById(R.id.next_art);
    art.setVisibility(View.GONE);
    Artwork.find(m, null, (sharp, soft) -> {
      if (m != nextUp) return;
      art.setImageBitmap(sharp);
      art.setVisibility(View.VISIBLE);
    });
  }

  private void skipChapter() {
    if (skippable == null) return;
    shown.seekTo(skippable.end());
    // The part after it may be one to skip too.
    wentTo = -1;
    offer();
  }

  private static String time(long ms) {
    long s = Math.max(0, ms) / 1000;
    return s >= 3600 ? String.format(Locale.ROOT, "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String.format(Locale.ROOT, "%d:%02d", s / 60, s % 60);
  }

  private void text(int id, String s) {
    TextView t = findViewById(id);
    if (!s.contentEquals(t.getText())) t.setText(s);
  }

  // Tracks

  /** Shows what is chosen now. Left out when there is nothing to choose. */
  private void trackButton(TextView button, int name, int type, int atLeast) {
    List<Playback.Choice> tracks = playback.choices(type);
    List<Host.Extra> extras = playback.host.extras(type);
    String value = getString(type == MediaTrackType.Subtitle ? R.string.subtitles_off : R.string.off);
    for (int i = 0; i < tracks.size(); i++) if (tracks.get(i).selected() && tracks.get(i).supported()) value = TrackNames.title(this, tracks.get(i).format(), i);
    if (type == MediaTrackType.Audio && playback.host.converted()) for (Host.Extra x : extras) if (x.selected()) value = x.title();
    text(button.getId(), value);
    button.setContentDescription(getString(R.string.track_button, getString(name), value));
    boolean show = (type == MediaTrackType.Audio ? Math.max(tracks.size(), extras.size()) : tracks.size() + extras.size()) >= atLeast;
    if (!show && button.isFocused()) timeline.requestFocus();
    button.setVisibility(show ? View.VISIBLE : View.GONE);
  }

  private void openTracks(int type, View from) {
    List<Playback.Choice> tracks = playback.choices(type);
    List<Host.Extra> extras = playback.host.extras(type);
    if (tracks.isEmpty() && extras.isEmpty()) return;
    boolean text = type == MediaTrackType.Subtitle, server = !text && playback.host.converted();
    menu.start(getString(text ? R.string.subtitles : R.string.audio), null);
    if (text) for (Playback.Choice c : tracks) if (c.selected() && c.supported()) {
      menu.pin(getString(R.string.timing), timingName(), this::openTiming);
      menu.pin(getString(R.string.look), look.name(Look.Part.SIZE), () -> openLook(Look.kind(c.format())));
      break;
    }
    if (text) menu.add(getString(R.string.off), "", tracks.stream().noneMatch(c -> c.selected() && c.supported()), playback::noSubtitles);
    List<String> languages = new ArrayList<>();
    for (Playback.Choice c : tracks) languages.add(c.format().language);
    for (int i : TrackNames.order(languages, Locale.getDefault().getLanguage())) {
      Playback.Choice c = tracks.get(i);
      // Lex lists these itself.
      if (server || !text && !c.supported() && !extras.isEmpty()) continue;
      String detail = TrackNames.detail(this, tracks, i);
      menu.add(TrackNames.title(this, c.format(), i), c.supported() ? detail : TrackNames.join(detail, getString(R.string.unsupported)),
          c.selected(), c.supported() ? () -> playback.pick(c) : null);
    }
    for (Host.Extra x : extras) menu.add(x.title(), x.detail(), x.selected(), x.choose());
    openMenu(from);
  }

  /** The menu takes the panel's place. */
  private void openMenu(View from) {
    menuFrom = from;
    hideCards();
    main.removeCallbacks(hide);
    panel.animate().alpha(0).setDuration(120).withEndAction(null);
    raiseSubtitles(0);
    menu.show();
  }

  private void menuClosed() {
    if (menuFrom != null && menuFrom.getVisibility() == View.VISIBLE) menuFrom.requestFocus();
    else timeline.requestFocus();
    showPanel();
  }

  // Subtitle timing

  private void openTiming() {
    menu.hide();
    hidePanel();
    text(R.id.timing_value, timingName());
    timing.setVisibility(View.VISIBLE);
    // Subtitles only move along with the film.
    playback.play();
  }

  private void moveTiming(int direction, int repeats) {
    long by = repeats < 10 ? 100 : 500;
    playback.timing.set(Math.max(-MAX_TIMING_MS, Math.min(MAX_TIMING_MS, playback.timing.get() + direction * by)));
    text(R.id.timing_value, timingName());
  }

  private String timingName() {
    long ms = playback.timing.get();
    return ms == 0 ? getString(R.string.on_time) : getString(ms > 0 ? R.string.later : R.string.earlier, new DecimalFormat("0.0").format(Math.abs(ms) / 1000f));
  }

  private boolean timingOpen() { return timing.getVisibility() == View.VISIBLE; }

  // Subtitle size and style

  private void openLook(Look.Kind kind) {
    menu.hide();
    hidePanel();
    lookCard.open(kind);
  }

  // Both are cards over the video

  private boolean cardOpen() { return timingOpen() || lookCard.isOpen(); }

  private void hideCards() {
    timing.setVisibility(View.GONE);
    lookCard.hide();
  }

  private void closeCards() {
    hideCards();
    subtitle.requestFocus();
    showPanel();
  }

  // Everything else there is to choose

  /** @param from the list someone comes back from, or 0 */
  private void openMore(int from) {
    menu.start(getString(R.string.more), null);
    if (!playback.chapters().isEmpty()) menu.addLink(getString(R.string.chapters), chapterName(Chapter.at(playback.chapters(), playback.position())), from == R.string.chapters, this::openChapters);
    menu.addLink(getString(R.string.speed), speedName(shown.getPlaybackParameters().speed), from == R.string.speed, this::openSpeeds);
    if (!fitsScreen()) menu.addLink(getString(R.string.picture), getString(pictureName(playback.picture)), from == R.string.picture, this::openPicture);
    if (!music()) menu.addLink(getString(R.string.sound), soundName(), from == R.string.sound, this::openSound);
    menu.addLink(getString(R.string.sleep), sleepName(), from == R.string.sleep, this::openSleep);
    if (!music()) menu.addSwitch(getString(R.string.skips), getString(R.string.skips_help), playback.settings.skips(), playback.settings::skips);
    menu.addSwitch(getString(R.string.info), getString(R.string.info_help), infoShown, on -> {
      infoShown = on;
      info();
    });
    openMenu(more);
  }

  private void openSound() {
    menu.start(getString(R.string.sound), () -> openMore(R.string.sound));
    boolean can = playback.choices(MediaTrackType.Audio).stream().noneMatch(c -> c.selected() && !Sound.decodes(c.format()));
    menu.addSwitch(getString(R.string.night), getString(can ? R.string.night_help : R.string.sound_fixed), playback.settings.night(), !can ? null : on -> {
      playback.settings.night(on);
      playback.applySound();
    });
    menu.addSwitch(getString(R.string.voices), getString(can ? R.string.voices_help : R.string.sound_fixed), playback.settings.voices(), !can ? null : on -> {
      playback.settings.voices(on);
      playback.applySound();
    });
    menu.show();
  }

  private String soundName() {
    String name = TrackNames.join(playback.settings.night() ? getString(R.string.night) : null, playback.settings.voices() ? getString(R.string.voices) : null);
    return name.isEmpty() ? getString(R.string.normal) : name;
  }

  // Playback info

  private void info() {
    boolean show = infoShown && shown != null && playback.failure == null && playback.question == null && !cardOpen();
    info.setVisibility(show ? View.VISIBLE : View.GONE);
    if (!show) return;
    Stats s = playback.stats;
    s.measure(playback.exo);
    List<String[]> rows = new ArrayList<>();
    Format picture = playback.exo.getVideoFormat(), sound = playback.exo.getAudioFormat();
    if (picture != null && !music()) {
      rows.add(new String[] {getString(R.string.info_picture), TrackNames.pictureFacts(this, picture)});
      if (s.decoder != null) rows.add(new String[] {getString(R.string.info_decoder), s.decoder});
      int dropped = Stats.dropped(playback.exo);
      rows.add(new String[] {getString(R.string.info_frames), TrackNames.join(s.shown > 0 ? getString(R.string.info_shown, new DecimalFormat("0.0").format(s.shown)) : null,
          getResources().getQuantityString(R.plurals.info_dropped, dropped, dropped))});
    }
    if (sound != null) rows.add(new String[] {getString(R.string.audio), TrackNames.join(TrackNames.soundFacts(this, sound), s.undecoded ? getString(R.string.info_undecoded) : null, music() ? null : soundName())});
    rows.add(new String[] {getString(R.string.info_buffer), TrackNames.join(getString(R.string.info_ahead, shown.getTotalBufferedDuration() / 1000),
        getResources().getQuantityString(R.plurals.info_waits, s.waits, s.waits))});
    if (s.speed > 0) rows.add(new String[] {getString(R.string.info_network), getString(R.string.info_speed, new DecimalFormat("0.#").format(s.speed / 1e6))});
    StringBuilder names = new StringBuilder(), values = new StringBuilder();
    for (String[] r : rows) {
      String line = names.length() == 0 ? "" : "\n";
      names.append(line).append(r[0]);
      values.append(line).append(r[1]);
    }
    text(R.id.info_names, names.toString());
    text(R.id.info_values, values.toString());
  }

  private void openChapters() {
    menu.start(getString(R.string.chapters), () -> openMore(R.string.chapters));
    Chapter now = Chapter.at(playback.chapters(), playback.position());
    for (Chapter c : playback.chapters()) menu.add(chapterName(c), time(c.start()), c.equals(now), () -> shown.seekTo(c.start()));
    menu.show();
  }

  private String chapterName(Chapter c) {
    return c == null ? "" : c.named() ? c.title().trim() : getString(R.string.chapter_number, playback.chapters().indexOf(c) + 1);
  }

  private void openSpeeds() {
    menu.start(getString(R.string.speed), () -> openMore(R.string.speed));
    for (float s : SPEEDS) menu.add(speedName(s), "", s == shown.getPlaybackParameters().speed, () -> playback.setSpeed(s));
    menu.show();
  }

  private String speedName(float speed) { return speed == 1 ? getString(R.string.normal) : new DecimalFormat("0.##").format(speed) + "\u00d7"; }

  private void openSleep() {
    menu.start(getString(R.string.sleep), () -> openMore(R.string.sleep));
    long left = playback.sleepIn();
    menu.add(getString(R.string.off), "", left < 0 && !playback.sleepAtEnd(), () -> playback.setSleep(0));
    if (left >= 0) menu.add(sleepName(), "", true, () -> { });
    menu.add(getString(R.string.sleep_at_end), "", playback.sleepAtEnd(), () -> playback.setSleepAtEnd(true));
    for (int m : SLEEP_MINUTES) menu.add(getResources().getQuantityString(R.plurals.minutes, m, m), "", false, () -> playback.setSleep(m));
    menu.show();
  }

  private String sleepName() {
    long left = playback.sleepIn();
    return playback.sleepAtEnd() ? getString(R.string.sleep_at_end) : left < 0 ? getString(R.string.off) : getString(R.string.sleep_at, clockTime(left));
  }

  /** The time of day this many milliseconds from now. */
  private String clockTime(long in) { return DateFormat.getTimeFormat(this).format(new Date(System.currentTimeMillis() + in)); }

  private void openPicture() {
    menu.start(getString(R.string.picture), () -> openMore(R.string.picture));
    for (int p : new int[] {AspectRatioFrameLayout.RESIZE_MODE_FIT, AspectRatioFrameLayout.RESIZE_MODE_ZOOM, AspectRatioFrameLayout.RESIZE_MODE_FILL})
      menu.add(getString(pictureName(p)), getString(p == AspectRatioFrameLayout.RESIZE_MODE_FIT ? R.string.fit_help : p == AspectRatioFrameLayout.RESIZE_MODE_ZOOM ? R.string.zoom_help : R.string.stretch_help), p == playback.picture, () -> {
        playback.picture = p;
        sizePicture();
      });
    menu.show();
  }

  private static int pictureName(int mode) {
    return mode == AspectRatioFrameLayout.RESIZE_MODE_ZOOM ? R.string.zoom : mode == AspectRatioFrameLayout.RESIZE_MODE_FILL ? R.string.stretch : R.string.fit;
  }

  // The remote

  @Override public boolean dispatchKeyEvent(KeyEvent e) {
    if (shown == null || playback.exo != shown) return super.dispatchKeyEvent(e);
    playback.touched();
    int key = e.getKeyCode();
    boolean down = e.getAction() == KeyEvent.ACTION_DOWN, first = down && e.getRepeatCount() == 0;
    if (playback.failure != null) return super.dispatchKeyEvent(e);
    if (menu.isOpen()) return super.dispatchKeyEvent(e);

    switch (key) {
      case KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_HEADSETHOOK, KeyEvent.KEYCODE_SPACE: if (first) toggle(); return true;
      case KeyEvent.KEYCODE_MEDIA_PLAY: if (first) { playback.play(); showPanel(); } return true;
      case KeyEvent.KEYCODE_MEDIA_PAUSE: if (first) { shown.pause(); showPanel(); } return true;
      case KeyEvent.KEYCODE_MEDIA_STOP: if (first) playback.stop(); return true;
      case KeyEvent.KEYCODE_MEDIA_NEXT: if (first) playback.skip(1); return true;
      case KeyEvent.KEYCODE_MEDIA_PREVIOUS: if (first) playback.skip(-1); return true;
      case KeyEvent.KEYCODE_MEDIA_FAST_FORWARD, KeyEvent.KEYCODE_MEDIA_SKIP_FORWARD: if (down) seekBy(1, e.getRepeatCount()); return true;
      case KeyEvent.KEYCODE_MEDIA_REWIND, KeyEvent.KEYCODE_MEDIA_SKIP_BACKWARD: if (down) seekBy(-1, e.getRepeatCount()); return true;
      case KeyEvent.KEYCODE_CAPTIONS: if (first) { showPanel(); openTracks(MediaTrackType.Subtitle, subtitle); } return true;
      case KeyEvent.KEYCODE_MEDIA_AUDIO_TRACK: if (first) { showPanel(); openTracks(MediaTrackType.Audio, audio); } return true;
      default:
    }
    if (playback.question != null) return super.dispatchKeyEvent(e);
    boolean center = key == KeyEvent.KEYCODE_DPAD_CENTER || key == KeyEvent.KEYCODE_ENTER || key == KeyEvent.KEYCODE_NUMPAD_ENTER;
    boolean left = key == KeyEvent.KEYCODE_DPAD_LEFT, right = key == KeyEvent.KEYCODE_DPAD_RIGHT;
    if (timingOpen()) {
      if (down && (left || right)) moveTiming(right ? 1 : -1, e.getRepeatCount());
      else if (first && center) closeCards();
      boolean arrow = left || right || key == KeyEvent.KEYCODE_DPAD_UP || key == KeyEvent.KEYCODE_DPAD_DOWN;
      return arrow || center || super.dispatchKeyEvent(e);
    }
    if (lookCard.isOpen()) {
      if (down && (left || right)) lookCard.change(right ? 1 : -1, !first);
      else if (first && center && !lookCard.press()) closeCards();
      return left || right || center || super.dispatchKeyEvent(e);
    }
    if (!panelShown() || timeline.isFocused()) {
      if (center) {
        if (first && next.getVisibility() == View.VISIBLE) playback.skip(1);
        else if (first && !panelShown() && offer.getVisibility() == View.VISIBLE) acceptOffer();
        else if (first) toggle();
        return true;
      }
      if (left || right) { if (down) seekBy(right ? 1 : -1, e.getRepeatCount()); return true; }
      if (!panelShown() && (key == KeyEvent.KEYCODE_DPAD_UP || key == KeyEvent.KEYCODE_DPAD_DOWN || key == KeyEvent.KEYCODE_MENU)) {
        if (first) showPanel();
        return true;
      }
    }
    if (panelShown()) hideSoon();
    return super.dispatchKeyEvent(e);
  }

  @SuppressWarnings("deprecation")
  @Override public void onBackPressed() {
    if (playback != null && playback.question != null) playback.stop();
    else if (next.getVisibility() == View.VISIBLE) {
      nextClosed = playback.current();
      next();
    } else if (cardOpen()) closeCards();
    else if (menu.isOpen()) menu.back();
    else if (panelShown() && shown != null && shown.isPlaying() && !playback.choices(MediaTrackType.Video).isEmpty()) hidePanel();
    else if (playback != null) playback.stop();
    else super.onBackPressed();
  }

  private void toggle() {
    if (shown.getPlayWhenReady()) shown.pause();
    else playback.play();
    flash(shown.getPlayWhenReady() ? io.github.mynamearnav.lex.core.R.drawable.ic_play_fill : io.github.mynamearnav.lex.core.R.drawable.ic_pause_fill);
    showPanel();
  }

  private void flash(int icon) {
    if (music()) return;
    flash.setImageResource(icon);
    flash.animate().cancel();
    flash.setAlpha(1f);
    flash.setScaleX(0.9f);
    flash.setScaleY(0.9f);
    flash.animate().alpha(0).scaleX(1.15f).scaleY(1.15f).setStartDelay(150).setDuration(350);
  }

  /** Moves 10 seconds a press, faster the longer the key is held. The video follows when the key rests. */
  private void seekBy(int direction, int repeats) {
    if (!shown.isCurrentMediaItemSeekable()) {
      showPanel();
      return;
    }
    long step = repeats < 10 ? 10_000 : repeats < 30 ? 30_000 : 60_000;
    if (target < 0) target = shown.getCurrentPosition();
    target = Math.max(0, target + direction * step);
    if (shown.getDuration() != C.TIME_UNSET) target = Math.min(target, Math.max(0, shown.getDuration() - 1000));
    showPanel();
    times();
    main.removeCallbacks(seek);
    main.postDelayed(seek, SEEK_MS);
  }

  private void commitSeek() {
    if (shown == null || target < 0) return;
    long from = shown.getCurrentPosition();
    if (target < from && from - target <= MAX_AGAIN_MS) playback.peek(from + 1000);
    shown.seekTo(target);
    target = -1;
  }
}
