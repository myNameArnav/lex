package app.plonk.tv;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.text.format.DateFormat;
import android.view.KeyEvent;
import android.view.SurfaceView;
import android.view.View;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;
import androidx.annotation.OptIn;
import androidx.media3.common.Format;
import androidx.media3.common.Player;
import androidx.media3.common.VideoSize;
import androidx.media3.common.text.Cue;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.ui.AspectRatioFrameLayout;
import androidx.media3.ui.SubtitleView;
import app.plonk.tv.TvPlayer.State;
import io.github.mynamearnav.lex.data.Images;
import io.github.mynamearnav.lex.data.Item;
import io.github.mynamearnav.lex.data.Stream;
import io.github.mynamearnav.lex.data.TextKt;
import io.github.mynamearnav.lex.player.Names;
import io.github.mynamearnav.lex.player.Now;
import io.github.mynamearnav.lex.player.Playback;
import io.github.mynamearnav.lex.player.Stage;
import io.github.mynamearnav.lex.player.TrackControl;
import io.github.mynamearnav.lex.player.text.StyledText;
import io.github.mynamearnav.lex.player.text.StyledView;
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
public class PlayerActivity extends Activity implements TvPlayer.Screen, Player.Listener {
  private static final long HIDE_MS = 4000, SEEK_MS = 400, OFFER_MS = 10_000, UNDO_MS = 8000, NOTICE_MS = 8000, MAX_TIMING_MS = 30_000;
  /** Going back this far is to hear something again. */
  private static final long MAX_AGAIN_MS = 30_000;
  /** How long before the end the next in the queue is shown, and the shortest video it is done for. */
  private static final long NEXT_MS = 20_000, NEXT_MIN_MS = 120_000;
  private static final int[] SLEEP_MINUTES = {15, 30, 45, 60, 90, 120};
  private static final float[] SPEEDS = {0.75f, 1, 1.25f, 1.5f, 1.75f, 2};

  private final Handler main = new Handler(Looper.getMainLooper());
  private final Runnable wait = () -> this.buffering.setVisibility(View.VISIBLE), hide = this::hidePanel, seek = this::commitSeek, clock = this::clock, forgetNotice = this::forgetNotice;
  private final TvPlayer tv = TvPlayer.INSTANCE;
  /** What both the phone and the TV play with. Null once nothing is on any more. */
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
  private State lastState;
  /** The next in the queue, once its card is made, and the one playing when someone closed that card. */
  private Item nextUp, nextClosed;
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
  /** The picture behind the cover, and the film the cover is for. */
  private String artFor;
  private Now covering;
  private List<Cue> cues = List.of();
  /** The parts of the film, and what they were worked out from. */
  private List<Chapter> chapters = List.of();
  private Now chaptersOf;
  private long chaptersLength;

  @Override protected void onCreate(Bundle state) {
    tv.load(this);
    super.onCreate(state);
    getWindow().addFlags(WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON | WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED);
    setContentView(R.layout.player);
    surface = findViewById(R.id.surface);
    subtitles = findViewById(R.id.subtitles);
    styled = findViewById(R.id.styled);
    timeline = findViewById(R.id.timeline);
    panel = findViewById(R.id.panel);
    // It has no height yet when it first shows, and grows with what it says.
    panel.addOnLayoutChangeListener((v, l, t, r, b, wasL, wasT, wasR, wasB) -> { if (b - t != wasB - wasT) main.post(this::aboveThePanel); });
    menu = new Menu(this, this::menuClosed, this::besideTheMenu);
    timing = findViewById(R.id.timing);
    next = findViewById(R.id.next);
    findViewById(R.id.next_art).setClipToOutline(true);
    question = findViewById(R.id.question);
    findViewById(R.id.keep).setOnClickListener(v -> tv.play());
    findViewById(R.id.end).setOnClickListener(v -> tv.stop());
    error = findViewById(R.id.error);
    info = findViewById(R.id.info);
    header = findViewById(R.id.header);
    cover = findViewById(R.id.cover);
    buffering = findViewById(R.id.buffering);
    flash = findViewById(R.id.flash);
    audio = findViewById(R.id.audio);
    subtitle = findViewById(R.id.subtitle);
    styled.setClock(() -> shown == null ? 0 : shown.getCurrentPosition() - playback.getTracks().getOffset());
    look = new Look(this);
    lookCard = new LookCard(this, look, this::restyle);
    restyle();
    skip = findViewById(R.id.skip);
    offer = findViewById(R.id.offer);
    nextEpisode = findViewById(R.id.next_episode);
    nextEpisode.setOnClickListener(v -> tv.skip(1, chapters));
    skip.setOnClickListener(v -> skipChapter(true));
    audio.setOnClickListener(v -> openSounds(v));
    subtitle.setOnClickListener(v -> openSubtitles(v));
    more = findViewById(R.id.more);
    more.setOnClickListener(v -> openMore(0));
    findViewById(R.id.retry).setOnClickListener(v -> playback.again());
    findViewById(R.id.close).setOnClickListener(v -> tv.stop());
  }

  @Override protected void onNewIntent(Intent i) {
    super.onNewIntent(i);
    if (shown != null) attach();
  }

  @Override protected void onStart() {
    super.onStart();
    if (tv.getPlayback() == null) {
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
      @Override public void onPlay() { run(tv::play); }
      @Override public void onPause() { run(tv::pause); }
      @Override public void onStop() { if (shown != null) tv.stop(); }
      @Override public void onSkipToNext() { run(() -> tv.skip(1, chapters)); }
      @Override public void onSkipToPrevious() { run(() -> tv.skip(-1, chapters)); }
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
    tv.seek(ms);
  }

  /** Tells the TV what is playing, and where it is. */
  private void announce() {
    if (session == null || shown == null) return;
    State state = tv.state();
    session.setMetadata(new android.media.MediaMetadata.Builder()
        .putString(android.media.MediaMetadata.METADATA_KEY_TITLE, name(playback.getItem()))
        .putLong(android.media.MediaMetadata.METADATA_KEY_DURATION, tv.duration() > 0 ? tv.duration() : -1).build());
    long actions = android.media.session.PlaybackState.ACTION_PLAY | android.media.session.PlaybackState.ACTION_PAUSE | android.media.session.PlaybackState.ACTION_PLAY_PAUSE | android.media.session.PlaybackState.ACTION_STOP;
    if (tv.duration() > 0) actions |= android.media.session.PlaybackState.ACTION_SEEK_TO | android.media.session.PlaybackState.ACTION_FAST_FORWARD | android.media.session.PlaybackState.ACTION_REWIND;
    if (!chapters.isEmpty()) actions |= android.media.session.PlaybackState.ACTION_SKIP_TO_PREVIOUS;
    if (!chapters.isEmpty() || hasNext()) actions |= android.media.session.PlaybackState.ACTION_SKIP_TO_NEXT;
    session.setPlaybackState(new android.media.session.PlaybackState.Builder()
        .setActions(actions)
        .setState(state == State.FAILED ? android.media.session.PlaybackState.STATE_ERROR : state == State.PLAYING ? android.media.session.PlaybackState.STATE_PLAYING : state == State.WAITING ? android.media.session.PlaybackState.STATE_BUFFERING : android.media.session.PlaybackState.STATE_PAUSED,
            tv.position(), state == State.PLAYING ? shown.getPlaybackParameters().speed : 0).build());
  }

  /** The player is a new one after each stop, and this screen may outlive it for a moment. */
  private void attach() {
    if (shown != null) shown.removeListener(this);
    playback = tv.getPlayback();
    shown = playback.getExo();
    shown.addListener(this);
    menu.hide();
    hideCards();
    forgetSkips();
    infoShown = false;
    tv.show(this, surface);
    covering = null;
    cues = List.of();
    cover();
    onVideoSizeChanged(shown.getVideoSize());
    draw();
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
    tv.hide(this, surface);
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
    boolean zoom = tv.getPicture() == AspectRatioFrameLayout.RESIZE_MODE_ZOOM;
    frame.setResizeMode(tv.getPicture());
    // A picture larger than the screen would take the ends of its subtitles with it.
    text.setResizeMode(zoom ? AspectRatioFrameLayout.RESIZE_MODE_FILL : tv.getPicture());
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

  /** Shows the subtitles of this moment. */
  private void draw() {
    List<Cue> plain = new ArrayList<>();
    List<StyledText.Line> lines = new ArrayList<>();
    for (Cue c : cues) {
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
    if (shown != null) draw();
  }

  /** Another title, and not the same one sent in another way, takes the picture's place until it has one of its own. */
  private void cover() {
    Item item = playback.getItem();
    if (item == null) return;
    String picture = picture(item, 960);
    if (item.getUpdatedAt() > 0 && !picture.equals(artFor)) {
      artFor = picture;
      ImageView backdrop = findViewById(R.id.backdrop);
      backdrop.setImageDrawable(null);
      Artwork.find(picture, (sharp, soft) -> { if (picture.equals(artFor)) backdrop.setImageBitmap(soft); });
    }
    Now now = playback.getNow();
    if (now == covering && now != null) return;
    boolean fresh = covering != null || now == null;
    covering = now;
    // What it lists belongs to the film before.
    if (fresh && menu.isOpen()) {
      menu.hide();
      menuClosed();
    }
    if (!fresh || playback.getVisible()) return;
    cover.animate().cancel();
    cover.setAlpha(1);
    cover.setVisibility(View.VISIBLE);
    target = -1;
    hideCards();
    forgetSkips();
    if (now == null) return;
    showPanel();
    // OK pauses again. On "Next episode" it would skip this one too.
    timeline.requestFocus();
  }

  @Override public void onPositionDiscontinuity(Player.PositionInfo from, Player.PositionInfo to, int reason) {
    if (reason == Player.DISCONTINUITY_REASON_SEEK) wentTo = to.positionMs;
    announce();
  }

  @Override public void refresh() {
    if (shown == null || tv.getExo() != shown) return;
    findChapters();
    announce();
    cover();
    State state = tv.state();
    boolean moving = state == State.PLAYING || state == State.WAITING;
    TrackControl tracks = playback.getTracks();
    if (tracks.getCues() != cues) {
      cues = tracks.getCues();
      draw();
    }
    surface.setKeepScreenOn(moving);
    // Short waits, such as after a seek, need no announcement.
    if (state != State.WAITING) {
      main.removeCallbacks(wait);
      buffering.setVisibility(View.GONE);
    } else if (state != lastState) {
      main.postDelayed(wait, 400);
    }
    text(R.id.title, name(playback.getItem()));
    findViewById(R.id.paused).setVisibility(moving ? View.GONE : View.VISIBLE);
    trackButton(audio, R.string.audio, R.string.off, tracks.getAudio(), tv.sounds().size() > 1);
    trackButton(subtitle, R.string.subtitles, R.string.subtitles_off, tracks.getSubtitle(), !tv.subtitles().isEmpty());
    focusOrder();
    notice();
    showError(failure());
    showQuestion(tv.getQuestion());
    if (state != lastState) {
      if (!moving && failure() == null) showPanel();
      else if (panelShown()) hideSoon();
      lastState = state;
    }
    times();
  }

  /** Down goes from the timeline to the first button there is. */
  private void focusOrder() {
    // Not next to the button that skips an intro, which is easy to mistake for it.
    boolean show = hasNext() && skip.getVisibility() != View.VISIBLE;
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

  private Stage.Failed failure() { return playback.getStage() instanceof Stage.Failed f ? f : null; }

  private boolean hasNext() { return playback.getNow() != null && playback.getNow().getNext() != null; }

  private boolean isSpoiler(Item i) { return i != null && TextKt.isSpoiler(i, tv.getPrefs()); }

  /** Show, number and title, or just the title. */
  private String name(Item i) { return i == null ? "" : i.isEpisode() ? TextKt.facts(i.getShowTitle(), TextKt.number(i), isSpoiler(i) ? null : i.getTitle()) : i.getTitle(); }

  private String picture(Item i, int width) { return (isSpoiler(i) ? Images.INSTANCE.safeWide(i, width) : Images.INSTANCE.wide(i, width)).getPath(); }

  private void findChapters() {
    Now now = playback.getNow();
    long length = tv.duration();
    if (now == chaptersOf && length == chaptersLength) return;
    chaptersOf = now;
    chaptersLength = length;
    chapters = now == null ? List.of() : Chapter.find(now, length);
  }

  private void forgetNotice() { if (playback != null) playback.setNotice(null); }

  /** A line about something that takes a while, or that went wrong. */
  private void notice() {
    TrackControl tracks = playback.getTracks();
    boolean problem = false;
    String s = null;
    if (playback.getOffline()) {
      s = getString(R.string.offline);
      problem = true;
    } else if (playback.getStage() instanceof Stage.Queued) s = getString(R.string.queued);
    else if (playback.getChanging()) s = getString(R.string.changing);
    else if (tracks.getFetching() && tracks.getSubtitle() != null) s = getString(R.string.subtitle_fetching);
    else if (tracks.getFailed()) {
      s = getString(R.string.subtitle_failed);
      problem = true;
    } else if (playback.getNotice() != null) {
      s = playback.getNotice();
      problem = true;
      main.removeCallbacks(forgetNotice);
      main.postDelayed(forgetNotice, NOTICE_MS);
    }
    TextView notice = findViewById(R.id.notice);
    boolean fresh = s != null && !s.contentEquals(notice.getText()), gone = notice.getVisibility() == View.VISIBLE;
    notice.setText(s);
    // Waiting for something is not a problem.
    notice.setTextColor(getColor(problem ? R.color.problem : R.color.quiet));
    notice.setVisibility(s == null ? View.GONE : View.VISIBLE);
    // Nothing is known about the film yet when it has to wait. That leaves no gap above the reason.
    TextView about = findViewById(R.id.about);
    about.setVisibility(s != null && about.getText().length() == 0 ? View.GONE : View.VISIBLE);
    if (fresh) showPanel();
    else if (s == null && gone && panelShown()) hideSoon();
  }

  private void showError(Stage.Failed f) {
    boolean was = error.getVisibility() == View.VISIBLE;
    error.setVisibility(f == null ? View.GONE : View.VISIBLE);
    if (f == null) {
      if (was) showPanel();
      return;
    }
    menu.hide();
    hideCards();
    hidePanel();
    findViewById(R.id.retry).setVisibility(f.getAgain() ? View.VISIBLE : View.GONE);
    text(R.id.error_title, f.getTitle());
    text(R.id.error_help, f.getText());
    text(R.id.error_media, name(playback.getItem()));
    if (!was) findViewById(f.getAgain() ? R.id.retry : R.id.close).requestFocus();
  }

  private void showQuestion(TvPlayer.Question q) {
    boolean was = question.getVisibility() == View.VISIBLE;
    question.setVisibility(q == null ? View.GONE : View.VISIBLE);
    if (q == null || was) return;
    boolean sleep = q == TvPlayer.Question.SLEEP;
    text(R.id.question_title, getString(sleep ? R.string.sleep_title : R.string.watching_title));
    text(R.id.question_help, getString(sleep ? R.string.sleep_help : R.string.watching_help));
    menu.hide();
    hideCards();
    hidePanel();
    findViewById(R.id.keep).requestFocus();
  }

  // The panel

  private void showPanel() {
    if (menu.isOpen() || cardOpen() || tv.getQuestion() != null) return;
    if (panel.getVisibility() != View.VISIBLE) {
      panel.setVisibility(View.VISIBLE);
      panel.setAlpha(0);
      timeline.requestFocus();
      times();
    }
    panel.animate().alpha(1).setDuration(160).withEndAction(null);
    aboveThePanel();
    hideSoon();
  }

  private void aboveThePanel() {
    if (menu.isOpen() || panel.getVisibility() != View.VISIBLE) return;
    // The top of the panel is only shade.
    raiseSubtitles(panel.getHeight() - panel.getPaddingTop() * 4 / 5);
  }

  private void raiseSubtitles(int by) {
    int most = subtitles.getHeight();
    boolean raise = by > 0 && most > 0;
    styled.setTranslationY(raise ? -by : 0);
    // Making the view smaller would shrink what is in it too.
    if (look.cover(raise ? by / (float) most + 0.03f : 0)) restyle();
  }

  /** Moves the subtitles to the space the menu leaves, where they can be seen while choosing. */
  private void besideTheMenu() {
    int taken = menu.width(), screen = ((View) subtitles.getParent()).getWidth();
    float left = screen > 0 ? 1 - taken / (float) screen : 1;
    look.narrow(left);
    FrameLayout.LayoutParams p = (FrameLayout.LayoutParams) subtitles.getLayoutParams();
    p.setMarginEnd(taken);
    subtitles.setLayoutParams(p);
    // Styled ones have their places on the picture, so they only keep them by getting smaller as a whole.
    View frame = (View) styled.getParent();
    styled.setPivotX(getResources().getConfiguration().getLayoutDirection() == View.LAYOUT_DIRECTION_RTL ? screen - frame.getLeft() : -frame.getLeft());
    styled.setPivotY(styled.getHeight());
    styled.setScaleX(left);
    styled.setScaleY(left);
    if (shown != null) draw();
  }

  private void hideSoon() {
    main.removeCallbacks(hide);
    // They say why nothing plays for as long as that lasts.
    if (shown == null || !shown.getPlayWhenReady() || playback.getOffline() || playback.getStage() instanceof Stage.Queued) return;
    main.postDelayed(hide, HIDE_MS);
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
    tv.checkPeek();
    main.postDelayed(clock, 250);
  }

  private void times() {
    if (shown == null) return;
    long duration = tv.duration(), position = target >= 0 ? target : tv.position();
    text(R.id.position, time(position));
    boolean known = duration > 0;
    long left = known ? Math.max(0, duration - position) : 0;
    text(R.id.remaining, known ? "\u2212" + time(left) : "");
    timeline.set(known ? Math.min(1, position / (float) duration) : 0, known ? shown.getBufferedPosition() / (float) duration : 0, target >= 0 ? TrackNames.join(time(target), chapterTitle(Chapter.at(chapters, target))) : null);
    timeline.setChapters(chapters, duration);
    // The time being sought takes the place of the title.
    float fade = target >= 0 ? 0 : 1;
    if (header.getAlpha() != fade) header.setAlpha(fade);
    Format picture = playback.getExo().getVideoFormat();
    String ends = known ? getString(R.string.ends, clockTime((long) (left / shown.getPlaybackParameters().speed))) : null;
    String sleep = tv.sleepAtEnd() || tv.sleepIn() >= 0 ? TrackNames.join(getString(R.string.sleep), sleepName()) : null;
    text(R.id.about, TrackNames.join(picture == null ? null : TrackNames.picture(this, picture), ends, sleep));
  }

  /** Null if it says nothing, or too much. */
  private String chapterTitle(Chapter c) { return c != null && c.named() && (c.routine() || !isSpoiler(playback.getItem())) ? c.title().trim() : null; }

  // Skipping

  /** Offers to skip an intro: over the picture when it starts, and among the controls for as long as it lasts. */
  private void offer() {
    if (shown == null) return;
    List<Chapter> all = chapters;
    Chapter c = playback.getStage() != Stage.On.INSTANCE || target >= 0 ? null : Chapter.at(all, tv.position());
    if (c != null && !c.skippable(all)) c = null;
    long now = SystemClock.elapsedRealtime();
    if (!Objects.equals(c, skippable)) {
      skippable = c;
      skippableAt = now;
      if (c != null) {
        skip.setText(getString(switch (c.kind()) {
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
      skipped = along ? new Chapter(skipped.start(), c.end(), skipped.title(), skipped.kind()) : c;
      skippedAt = now;
      skipChapter(false);
      return;
    }
    if (skipped != null && now - skippedAt > UNDO_MS) skipped = null;
    boolean show = (skipped != null || c != null && !skipsItself(c) && now - skippableAt < OFFER_MS) && !panelShown() && !menu.isOpen() && !cardOpen() && tv.getQuestion() == null;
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
    return c.routine() && (c.credits() ? tv.getSettings().getSkipsCredits() : tv.getSettings().getSkips()) && !done.contains(c) && !(wentTo >= c.start() && wentTo < c.end());
  }

  private void forgetSkips() {
    done.clear();
    skipped = null;
    wentTo = -1;
  }

  /** OK on what is offered over the picture: skips a part, or goes back to one that was skipped. */
  private void acceptOffer() {
    if (skipped == null) {
      skipChapter(true);
      return;
    }
    Chapter back = skipped;
    skipped = null;
    tv.seek(back.start());
    offer();
  }

  /** Shows what comes next in the queue when the credits start, or shortly before the end. */
  private void next() {
    if (shown == null) return;
    Item m = tv.next(), current = playback.getItem();
    boolean show = false, atOnce = false;
    if (m != null && current != nextClosed && tv.duration() >= NEXT_MIN_MS && target < 0 && playback.getStage() == Stage.On.INSTANCE && tv.getQuestion() == null && !panelShown() && !menu.isOpen() && !cardOpen()) {
      long credits = Chapter.closing(chapters);
      boolean over = credits > tv.duration() / 2 && tv.position() >= credits;
      show = over || tv.remaining() <= Math.max(NEXT_MS, (tv.getPrefs().getCountdown() + 5) * 1000L);
      // Whoever went back to the credits wants to see them.
      atOnce = over && tv.getPrefs().getAutoSkipCredits() && tv.getPrefs().getAutoplayNext() && wentTo < credits;
    }
    if (atOnce) tv.countDown(true, 0);
    else tv.countDown(show, tv.getPrefs().getCountdown());
    show = show && !atOnce;
    if (show) {
      double left = tv.counted();
      long seconds = (long) Math.ceil(Math.min(left, tv.remaining() / 1000.0));
      text(R.id.next_time, left < 0 ? getString(R.string.next_episode) : getString(R.string.next_in, time(seconds * 1000)));
      if (m != nextUp) fillNext(m);
    }
    if (show == (next.getVisibility() == View.VISIBLE)) return;
    next.setVisibility(show ? View.VISIBLE : View.GONE);
    if (show) next.requestFocus();
  }

  private void fillNext(Item m) {
    nextUp = m;
    text(R.id.next_title, name(m));
    ImageView art = findViewById(R.id.next_art);
    art.setVisibility(View.GONE);
    Artwork.find(picture(m, 480), (sharp, soft) -> {
      if (m != nextUp) return;
      art.setImageBitmap(sharp);
      art.setVisibility(View.VISIBLE);
    });
  }

  /** @param asked whether somebody is there who asked for it */
  private void skipChapter(boolean asked) {
    if (skippable == null) return;
    if (asked) tv.seek(skippable.end());
    else tv.jump(skippable.end());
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
  private void trackButton(TextView button, int name, int none, Stream chosen, boolean show) {
    String value = chosen == null ? getString(none) : Names.INSTANCE.track(chosen);
    text(button.getId(), value);
    button.setContentDescription(getString(R.string.track_button, getString(name), value));
    if (!show && button.isFocused()) timeline.requestFocus();
    button.setVisibility(show ? View.VISIBLE : View.GONE);
  }

  private void openSounds(View from) {
    List<Stream> all = tv.sounds();
    if (all.isEmpty()) return;
    Stream now = playback.getTracks().getAudio();
    menu.start(getString(R.string.audio), null);
    for (Stream s : all) menu.add(Names.INSTANCE.track(s), Names.INSTANCE.audioDetail(s), s.equals(now), () -> { if (!s.equals(now)) playback.hear(s); });
    openMenu(from);
  }

  private void openSubtitles(View from) {
    List<Stream> all = tv.subtitles();
    if (all.isEmpty()) return;
    Stream now = playback.getTracks().getSubtitle();
    menu.start(getString(R.string.subtitles), null);
    // What Lex draws into the picture can't be moved or changed any more.
    if (now != null && !playback.getNow().getPlan().getBurnSubs()) {
      menu.pin(getString(R.string.timing), timingName(), this::openTiming);
      menu.pin(getString(R.string.look), look.name(Look.Part.SIZE), () -> openLook(Look.kind(now)));
    }
    menu.add(getString(R.string.off), "", now == null, () -> playback.read(null));
    for (Stream s : all) menu.add(Names.INSTANCE.track(s), Names.INSTANCE.subtitleDetail(s), s.equals(now), () -> { if (!s.equals(now)) playback.read(s); });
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
    tv.play();
  }

  private void moveTiming(int direction, int repeats) {
    long by = repeats < 10 ? 100 : 500;
    playback.shiftSubtitles(Math.max(-MAX_TIMING_MS, Math.min(MAX_TIMING_MS, playback.getTracks().getOffset() + direction * by)));
    text(R.id.timing_value, timingName());
  }

  private String timingName() {
    long ms = playback.getTracks().getOffset();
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
    if (!chapters.isEmpty()) menu.addLink(getString(R.string.chapters), chapterName(Chapter.at(chapters, tv.position())), from == R.string.chapters, this::openChapters);
    menu.addLink(getString(R.string.speed), speedName(shown.getPlaybackParameters().speed), from == R.string.speed, this::openSpeeds);
    if (tv.getConverts()) menu.addLink(getString(R.string.quality), Names.INSTANCE.quality(playback.getQuality()), from == R.string.quality, this::openQuality);
    if (!fitsScreen()) menu.addLink(getString(R.string.picture), getString(pictureName(tv.getPicture())), from == R.string.picture, this::openPicture);
    menu.addLink(getString(R.string.sound), soundName(), from == R.string.sound, this::openSound);
    menu.addLink(getString(R.string.sleep), sleepName(), from == R.string.sleep, this::openSleep);
    menu.addSwitch(getString(R.string.skips), getString(R.string.skips_help), tv.getSettings().getSkips(), tv.getSettings()::setSkips);
    menu.addSwitch(getString(R.string.info), getString(R.string.info_help), infoShown, on -> {
      infoShown = on;
      info();
    });
    openMenu(more);
  }

  private void openSound() {
    menu.start(getString(R.string.sound), () -> openMore(R.string.sound));
    Format now = shown instanceof androidx.media3.exoplayer.ExoPlayer x ? x.getAudioFormat() : null;
    boolean can = now == null || Sound.decodes(now);
    menu.addSwitch(getString(R.string.night), getString(can ? R.string.night_help : R.string.sound_fixed), tv.getSettings().getNight(), !can ? null : on -> {
      tv.getSettings().setNight(on);
      tv.applySound();
    });
    menu.addSwitch(getString(R.string.voices), getString(can ? R.string.voices_help : R.string.sound_fixed), tv.getSettings().getVoices(), !can ? null : on -> {
      tv.getSettings().setVoices(on);
      tv.applySound();
    });
    menu.show();
  }

  private String soundName() {
    String name = TrackNames.join(tv.getSettings().getNight() ? getString(R.string.night) : null, tv.getSettings().getVoices() ? getString(R.string.voices) : null);
    return name.isEmpty() ? getString(R.string.normal) : name;
  }

  // Playback info

  private void info() {
    boolean show = infoShown && shown != null && failure() == null && tv.getQuestion() == null && !cardOpen();
    info.setVisibility(show ? View.VISIBLE : View.GONE);
    if (!show) return;
    Stats s = tv.getStats();
    s.measure(playback.getExo());
    List<String[]> rows = new ArrayList<>();
    Format picture = playback.getExo().getVideoFormat(), sound = playback.getExo().getAudioFormat();
    if (picture != null) {
      rows.add(new String[] {getString(R.string.info_picture), TrackNames.pictureFacts(this, picture)});
      if (s.decoder != null) rows.add(new String[] {getString(R.string.info_decoder), s.decoder});
      int dropped = Stats.dropped(playback.getExo());
      rows.add(new String[] {getString(R.string.info_frames), TrackNames.join(s.shown > 0 ? getString(R.string.info_shown, new DecimalFormat("0.0").format(s.shown)) : null,
          getResources().getQuantityString(R.plurals.info_dropped, dropped, dropped))});
    }
    if (sound != null) rows.add(new String[] {getString(R.string.audio), TrackNames.join(TrackNames.soundFacts(this, sound), s.undecoded ? getString(R.string.info_undecoded) : null, soundName())});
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
    Chapter now = Chapter.at(chapters, tv.position());
    for (Chapter c : chapters) menu.add(chapterName(c), time(c.start()), c.equals(now), () -> tv.seek(c.start()));
    menu.show();
  }

  private String chapterName(Chapter c) {
    if (c == null) return "";
    String title = chapterTitle(c);
    return title != null ? title : getString(R.string.chapter_number, chapters.indexOf(c) + 1);
  }

  private void openSpeeds() {
    menu.start(getString(R.string.speed), () -> openMore(R.string.speed));
    for (float s : SPEEDS) menu.add(speedName(s), "", s == shown.getPlaybackParameters().speed, () -> playback.rate(s));
    menu.show();
  }

  private String speedName(float speed) { return speed == 1 ? getString(R.string.normal) : new DecimalFormat("0.##").format(speed) + "\u00d7"; }

  /** Less than the file has, for a slow connection. */
  private void openQuality() {
    menu.start(getString(R.string.quality), () -> openMore(R.string.quality));
    int now = playback.getQuality();
    for (kotlin.Pair<Integer, String> q : Names.INSTANCE.getQualities()) {
      int most = q.getFirst();
      menu.add(q.getSecond(), most == 0 ? getString(R.string.quality_original) : getString(R.string.quality_limit, Names.INSTANCE.megabits(most)), most == now, () -> { if (most != now) playback.limit(most); });
    }
    menu.show();
  }

  private void openSleep() {
    menu.start(getString(R.string.sleep), () -> openMore(R.string.sleep));
    long left = tv.sleepIn();
    menu.add(getString(R.string.off), "", left < 0 && !tv.sleepAtEnd(), () -> tv.setSleep(0));
    if (left >= 0) menu.add(sleepName(), "", true, () -> { });
    menu.add(getString(R.string.sleep_at_end), "", tv.sleepAtEnd(), () -> tv.setSleepAtEnd());
    for (int m : SLEEP_MINUTES) menu.add(getResources().getQuantityString(R.plurals.minutes, m, m), "", false, () -> tv.setSleep(m));
    menu.show();
  }

  private String sleepName() {
    long left = tv.sleepIn();
    return tv.sleepAtEnd() ? getString(R.string.sleep_at_end) : left < 0 ? getString(R.string.off) : getString(R.string.sleep_at, clockTime(left));
  }

  /** The time of day this many milliseconds from now. */
  private String clockTime(long in) { return DateFormat.getTimeFormat(this).format(new Date(System.currentTimeMillis() + in)); }

  private void openPicture() {
    menu.start(getString(R.string.picture), () -> openMore(R.string.picture));
    for (int p : new int[] {AspectRatioFrameLayout.RESIZE_MODE_FIT, AspectRatioFrameLayout.RESIZE_MODE_ZOOM, AspectRatioFrameLayout.RESIZE_MODE_FILL})
      menu.add(getString(pictureName(p)), getString(p == AspectRatioFrameLayout.RESIZE_MODE_FIT ? R.string.fit_help : p == AspectRatioFrameLayout.RESIZE_MODE_ZOOM ? R.string.zoom_help : R.string.stretch_help), p == tv.getPicture(), () -> {
        tv.setPicture(p);
        sizePicture();
      });
    menu.show();
  }

  private static int pictureName(int mode) {
    return mode == AspectRatioFrameLayout.RESIZE_MODE_ZOOM ? R.string.zoom : mode == AspectRatioFrameLayout.RESIZE_MODE_FILL ? R.string.stretch : R.string.fit;
  }

  // The remote

  @Override public boolean dispatchKeyEvent(KeyEvent e) {
    if (shown == null || tv.getExo() != shown) return super.dispatchKeyEvent(e);
    tv.touched();
    int key = e.getKeyCode();
    boolean down = e.getAction() == KeyEvent.ACTION_DOWN, first = down && e.getRepeatCount() == 0;
    if (failure() != null) return super.dispatchKeyEvent(e);
    // The controls behind it are only see-through, and would take the focus.
    if (menu.isOpen()) return key == KeyEvent.KEYCODE_DPAD_UP && menu.endsAt(getCurrentFocus(), View.FOCUS_UP) || key == KeyEvent.KEYCODE_DPAD_DOWN && menu.endsAt(getCurrentFocus(), View.FOCUS_DOWN) || super.dispatchKeyEvent(e);

    switch (key) {
      case KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_HEADSETHOOK, KeyEvent.KEYCODE_SPACE: if (first) toggle(); return true;
      case KeyEvent.KEYCODE_MEDIA_PLAY: if (first) { tv.play(); showPanel(); } return true;
      case KeyEvent.KEYCODE_MEDIA_PAUSE: if (first) { tv.pause(); showPanel(); } return true;
      case KeyEvent.KEYCODE_MEDIA_STOP: if (first) tv.stop(); return true;
      case KeyEvent.KEYCODE_MEDIA_NEXT: if (first) tv.skip(1, chapters); return true;
      case KeyEvent.KEYCODE_MEDIA_PREVIOUS: if (first) tv.skip(-1, chapters); return true;
      case KeyEvent.KEYCODE_MEDIA_FAST_FORWARD, KeyEvent.KEYCODE_MEDIA_SKIP_FORWARD: if (down) seekBy(1, e.getRepeatCount()); return true;
      case KeyEvent.KEYCODE_MEDIA_REWIND, KeyEvent.KEYCODE_MEDIA_SKIP_BACKWARD: if (down) seekBy(-1, e.getRepeatCount()); return true;
      case KeyEvent.KEYCODE_CAPTIONS: if (first) { showPanel(); openSubtitles(subtitle); } return true;
      case KeyEvent.KEYCODE_MEDIA_AUDIO_TRACK: if (first) { showPanel(); openSounds(audio); } return true;
      default:
    }
    if (tv.getQuestion() != null) return super.dispatchKeyEvent(e);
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
        if (first && next.getVisibility() == View.VISIBLE) tv.skip(1, chapters);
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
    if (tv.getQuestion() != null) tv.stop();
    else if (next.getVisibility() == View.VISIBLE) {
      nextClosed = playback.getItem();
      next();
    } else if (cardOpen()) closeCards();
    else if (menu.isOpen()) menu.back();
    else if (panelShown() && shown != null && shown.isPlaying()) hidePanel();
    else if (tv.getPlayback() != null) tv.stop();
    else super.onBackPressed();
  }

  private void toggle() {
    if (shown.getPlayWhenReady()) tv.pause();
    else tv.play();
    flash(shown.getPlayWhenReady() ? io.github.mynamearnav.lex.core.R.drawable.ic_play_fill : io.github.mynamearnav.lex.core.R.drawable.ic_pause_fill);
    showPanel();
  }

  private void flash(int icon) {
    flash.setImageResource(icon);
    flash.animate().cancel();
    flash.setAlpha(1f);
    flash.setScaleX(0.9f);
    flash.setScaleY(0.9f);
    flash.animate().alpha(0).scaleX(1.15f).scaleY(1.15f).setStartDelay(150).setDuration(350);
  }

  /** Moves 10 seconds a press, faster the longer the key is held. The video follows when the key rests. */
  private void seekBy(int direction, int repeats) {
    if (playback.getStage() != Stage.On.INSTANCE) return;
    long step = repeats < 10 ? 10_000 : repeats < 30 ? 30_000 : 60_000;
    if (target < 0) target = tv.position();
    target = Math.max(0, target + direction * step);
    if (tv.duration() > 0) target = Math.min(target, Math.max(0, tv.duration() - 1000));
    showPanel();
    times();
    main.removeCallbacks(seek);
    main.postDelayed(seek, SEEK_MS);
  }

  private void commitSeek() {
    if (shown == null || target < 0) return;
    long from = tv.position();
    if (target < from && from - target <= MAX_AGAIN_MS) tv.peek(from + 1000);
    tv.seek(target);
    target = -1;
  }
}
