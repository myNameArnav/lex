package app.plonk.tv;

import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.util.AttributeSet;
import android.view.View;
import java.util.List;

/** Where the film is and how much is buffered. Grows a handle while it has focus, and shows the time above it while seeking. */
public class Timeline extends View {
  private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
  private final float unit = getResources().getDisplayMetrics().density;
  private final ValueAnimator grow = new ValueAnimator();
  private float played, buffered, focus;
  private String label;
  private List<Chapter> chapters = List.of();
  private long duration;

  public Timeline(Context c, AttributeSet a) {
    super(c, a);
    setFocusable(true);
    paint.setTypeface(getResources().getFont(R.font.ui));
    paint.setFontFeatureSettings("tnum");
    paint.setTextAlign(Paint.Align.CENTER);
    paint.setTextSize(26 * unit);
    grow.setDuration(140);
    grow.addUpdateListener(v -> {
      focus = (float) v.getAnimatedValue();
      invalidate();
    });
  }

  /** The label is the time being sought, or null. */
  void set(float played, float buffered, String label) {
    if (this.played == played && this.buffered == buffered && java.util.Objects.equals(this.label, label)) return;
    this.played = played;
    this.buffered = Math.max(played, buffered);
    this.label = label;
    invalidate();
  }

  /** Shows where chapters begin. */
  void setChapters(List<Chapter> chapters, long duration) {
    if (this.chapters == chapters && this.duration == duration) return;
    this.chapters = chapters;
    this.duration = duration;
    invalidate();
  }

  @Override protected void onFocusChanged(boolean gained, int direction, android.graphics.Rect from) {
    super.onFocusChanged(gained, direction, from);
    grow.cancel();
    grow.setFloatValues(focus, gained ? 1 : 0);
    grow.start();
  }

  @Override protected void onDraw(Canvas canvas) {
    float half = (2 + 1.5f * focus) * unit, knob = 9 * unit * focus, width = getWidth(), y = getHeight() / 2f, x = width * played;
    bar(canvas, width, y, half, 0x40F7F5EF);
    bar(canvas, width * buffered, y, half, 0x59F7F5EF);
    bar(canvas, x, y, half, getContext().getColor(R.color.brand));
    paint.setColor(getContext().getColor(R.color.tv_ground));
    for (Chapter c : chapters) {
      float at = width * c.start() / duration;
      if (at > 4 * unit) canvas.drawRect(at - unit, y - half, at + unit, y + half, paint);
    }
    paint.setColor(getContext().getColor(R.color.text));
    if (knob > 0) canvas.drawCircle(Math.max(knob, Math.min(width - knob, x)), y, knob, paint);
    if (label != null) {
      float space = paint.measureText(label) / 2;
      canvas.drawText(label, Math.max(space, Math.min(width - space, x)), y - 24 * unit, paint);
    }
  }

  private void bar(Canvas canvas, float to, float y, float half, int color) {
    paint.setColor(color);
    if (to > 0) canvas.drawRoundRect(0, y - half, Math.max(to, 2 * half), y + half, half, half, paint);
  }
}
