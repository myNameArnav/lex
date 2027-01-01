package app.plonk.tv;

import android.content.Context;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.graphics.Typeface;
import android.text.SpannableString;
import android.text.style.BackgroundColorSpan;
import android.text.style.ForegroundColorSpan;
import android.view.accessibility.CaptioningManager;
import androidx.annotation.OptIn;
import androidx.media3.common.text.Cue;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.ui.CaptionStyleCompat;
import androidx.media3.ui.SubtitleView;
import io.github.mynamearnav.lex.data.Stream;
import java.util.List;

/** How subtitles look: what someone chose here, and the TV's own caption settings for the rest. Kept for every video. */
@OptIn(markerClass = UnstableApi.class)
final class Look {
  /** What can be changed. These names, and the places of the choices below, are what is saved. */
  enum Part {
    SIZE(R.string.look_size, 16, 5), STYLED(R.string.look_styled, 2, 0), HEIGHT(R.string.look_height, 11, 2), FONT(R.string.look_font, 4, 0),
    COLOUR(R.string.look_colour, 5, 0), EDGE(R.string.look_edge, 3, 0), BACKGROUND(R.string.look_background, 3, 0);

    final int title, choices, normal;

    Part(int title, int choices, int normal) {
      this.title = title;
      this.choices = choices;
      this.normal = normal;
    }

    /** An amount stops at its ends. The others go round. */
    boolean amount() { return this == SIZE || this == HEIGHT; }

    int after(int now, int by) { return amount() ? Math.max(0, Math.min(choices - 1, now + by)) : Math.floorMod(now + by, choices); }
  }

  /** What a subtitle track is made of, as not everything can be changed for each. */
  enum Kind { TEXT, STYLED, IMAGE }

  private static final int[] FONTS = {R.string.font_normal, R.string.font_bold, R.string.font_serif, R.string.font_typewriter};
  private static final int[] COLOURS = {Color.WHITE, 0xFFB8B8B8, 0xFFFFE14D, 0xFF7CE38B, 0xFF7FD9FF};
  private static final int[] COLOUR_NAMES = {R.string.colour_white, R.string.colour_grey, R.string.colour_yellow, R.string.colour_green, R.string.colour_blue};
  private static final int[] EDGES = {CaptionStyleCompat.EDGE_TYPE_OUTLINE, CaptionStyleCompat.EDGE_TYPE_DROP_SHADOW, CaptionStyleCompat.EDGE_TYPE_NONE};
  private static final int[] EDGE_NAMES = {R.string.edge_outline, R.string.edge_shadow, R.string.none};
  private static final int[] BACKGROUNDS = {Color.TRANSPARENT, 0x99000000, Color.BLACK};
  private static final int[] BACKGROUND_NAMES = {R.string.none, R.string.background_dim, R.string.background_black};
  /** Text that a file puts this far down is at the bottom, where the height is ours to choose. */
  private static final float LOW = 0.8f;

  private final Context context;
  private final SharedPreferences saved;
  private final CaptioningManager tv;
  private float covered;
  /** How much of the screen's width subtitles have. */
  private float width = 1;

  Look(Context c) {
    context = c;
    saved = c.getSharedPreferences("look", Context.MODE_PRIVATE);
    tv = c.getSystemService(CaptioningManager.class);
  }

  static Kind kind(Stream s) {
    if (!s.getTextSub()) return Kind.IMAGE;
    return (s.getCodec().equals("ass") || s.getCodec().equals("ssa")) && !s.getDownloaded() ? Kind.STYLED : Kind.TEXT;
  }

  List<Part> parts(Kind k) {
    if (k == Kind.IMAGE) return List.of(Part.SIZE, Part.HEIGHT);
    if (k == Kind.TEXT) return List.of(Part.SIZE, Part.HEIGHT, Part.FONT, Part.COLOUR, Part.EDGE, Part.BACKGROUND);
    // Their author chose the rest.
    return keepsStyles() ? List.of(Part.STYLED, Part.SIZE) : List.of(Part.STYLED, Part.SIZE, Part.HEIGHT, Part.FONT, Part.COLOUR, Part.EDGE, Part.BACKGROUND);
  }

  private boolean chosen(Part p) { return saved.contains(p.name()); }

  private int get(Part p) { return Math.max(0, Math.min(p.choices - 1, saved.getInt(p.name(), p.normal))); }

  /** Whether the TV's settings decide this one. */
  private boolean fromTv(Part p) { return tv.isEnabled() && !chosen(p) && (p == Part.FONT || p == Part.COLOUR || p == Part.EDGE || p == Part.BACKGROUND); }

  void change(Part p, int by) {
    int next = fromTv(p) ? by > 0 ? 0 : p.choices - 1 : p.after(get(p), by);
    saved.edit().putInt(p.name(), next).apply();
  }

  void reset() { saved.edit().clear().apply(); }

  String name(Part p) {
    if (fromTv(p)) return context.getString(R.string.look_tv);
    int i = get(p);
    return switch (p) {
      case SIZE -> context.getString(R.string.percent, percent());
      case HEIGHT -> context.getString(R.string.percent, i * 4);
      case STYLED -> context.getString(i == 0 ? R.string.styled_original : R.string.styled_mine);
      case FONT -> context.getString(FONTS[i]);
      case COLOUR -> context.getString(COLOUR_NAMES[i]);
      case EDGE -> context.getString(EDGE_NAMES[i]);
      case BACKGROUND -> context.getString(BACKGROUND_NAMES[i]);
    };
  }

  private int percent() { return 50 + 10 * get(Part.SIZE); }

  /** Whether styled subtitles stay as their author made them. */
  boolean keepsStyles() { return get(Part.STYLED) == 0; }

  /** How much larger than usual text should be. */
  float size() { return (tv.isEnabled() ? tv.getFontScale() : 1) * percent() / 100; }

  private float height() { return get(Part.HEIGHT) * 0.04f; }

  /** @param part how much of the bottom of the screen something else needs
   *  @return whether that is a change */
  boolean cover(float part) {
    if (part == covered) return false;
    covered = part;
    return true;
  }

  /** @param part how much of the screen's width is left for subtitles, from its start */
  void narrow(float part) { width = part; }

  void apply(SubtitleView v) {
    v.setFractionalTextSize(SubtitleView.DEFAULT_TEXT_SIZE_FRACTION * size());
    v.setBottomPaddingFraction(Math.max(height(), covered));
    CaptionStyleCompat s = tv.isEnabled() ? CaptionStyleCompat.createFromCaptionStyle(tv.getUserStyle())
        : new CaptionStyleCompat(Color.WHITE, Color.TRANSPARENT, Color.TRANSPARENT, CaptionStyleCompat.EDGE_TYPE_OUTLINE, Color.BLACK, null);
    v.setStyle(new CaptionStyleCompat(chosen(Part.COLOUR) ? COLOURS[get(Part.COLOUR)] : s.foregroundColor,
        chosen(Part.BACKGROUND) ? BACKGROUNDS[get(Part.BACKGROUND)] : s.backgroundColor, s.windowColor,
        chosen(Part.EDGE) ? EDGES[get(Part.EDGE)] : s.edgeType, chosen(Part.EDGE) ? Color.BLACK : s.edgeColor,
        chosen(Part.FONT) ? font() : s.typeface));
  }

  private Typeface font() {
    return switch (get(Part.FONT)) {
      case 1 -> Typeface.DEFAULT_BOLD;
      case 2 -> Typeface.SERIF;
      case 3 -> Typeface.MONOSPACE;
      default -> Typeface.DEFAULT;
    };
  }

  /** The cue with what the view can't do by itself: images in another size, and our choices before the file's. */
  Cue fit(Cue c) {
    if (c.bitmap != null) return image(c);
    if (c.text == null) return c;
    Cue.Builder b = c.buildUpon();
    if (c.lineType == Cue.LINE_TYPE_FRACTION && c.line >= Math.min(LOW, 0.9f - covered)) b.setLine(Cue.DIMEN_UNSET, Cue.TYPE_UNSET);
    // WebVTT counts lines up from the very edge of the screen, from -1. They go up from our height instead, and stay apart.
    if (c.lineType == Cue.LINE_TYPE_NUMBER && c.line < 0)
      b.setLine(1 - Math.max(height(), covered) + (c.line + 1) * SubtitleView.DEFAULT_TEXT_SIZE_FRACTION * size() * 1.2f, Cue.LINE_TYPE_FRACTION).setLineAnchor(Cue.ANCHOR_TYPE_END);
    if (chosen(Part.COLOUR) || chosen(Part.BACKGROUND)) {
      SpannableString s = new SpannableString(c.text);
      if (chosen(Part.COLOUR)) for (Object o : s.getSpans(0, s.length(), ForegroundColorSpan.class)) s.removeSpan(o);
      if (chosen(Part.BACKGROUND)) for (Object o : s.getSpans(0, s.length(), BackgroundColorSpan.class)) s.removeSpan(o);
      b.setText(s);
    }
    return b.build();
  }

  private Cue image(Cue c) {
    boolean placed = c.lineType == Cue.LINE_TYPE_FRACTION && c.lineAnchor == Cue.ANCHOR_TYPE_START && c.positionAnchor == Cue.ANCHOR_TYPE_START
        && c.line >= 0 && c.position >= 0 && c.size > 0 && c.bitmapHeight > 0;
    if (!placed) return c;
    float chosen = height() - Part.HEIGHT.normal * 0.04f, raise = covered > 0 ? Math.max(chosen, covered) : chosen;
    Box b = resize(widen(new Box(c.position, c.line, c.size, c.bitmapHeight), width), percent() / 100f, raise);
    return c.buildUpon().setPosition(b.x).setLine(b.y, Cue.LINE_TYPE_FRACTION).setSize(b.width).setBitmapHeight(b.height).build();
  }

  /** A place on the screen, in parts of it. */
  record Box(float x, float y, float width, float height) { }

  /** The same size on the screen in a view that has only a part of its width. It is left to {@link #resize} to make it fit. */
  static Box widen(Box b, float width) { return new Box(b.x + (b.width - b.width / width) / 2, b.y, b.width / width, b.height); }

  /** Grows from the middle, and away from the nearest edge. Only what is at the bottom is raised. */
  static Box resize(Box b, float scale, float raise) {
    float s = Math.min(scale, Math.min(1 / b.width, 1 / b.height)), w = b.width * s, h = b.height * s;
    boolean low = b.y + b.height / 2 > 0.5f;
    return new Box(within(b.x + (b.width - w) / 2, 1 - w), within(low ? b.y + b.height - h - raise : b.y, 1 - h), w, h);
  }

  private static float within(float v, float most) { return Math.max(0, Math.min(most, v)); }
}
