package app.plonk.tv;

import android.app.Activity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

/** Where someone changes how subtitles look. It's at the top, so that the subtitles show every change. */
final class LookCard {
  private final Activity activity;
  private final Look look;
  private final Runnable changed;
  private final View card;
  private final LinearLayout rows;
  private Look.Kind kind;

  LookCard(Activity a, Look look, Runnable changed) {
    activity = a;
    this.look = look;
    this.changed = changed;
    card = a.findViewById(R.id.look);
    rows = a.findViewById(R.id.look_rows);
  }

  boolean isOpen() { return card.getVisibility() == View.VISIBLE; }

  /** Whether an example helps while nobody speaks. The others are drawn from what is in the file. */
  boolean wantsExample() { return isOpen() && (kind == Look.Kind.TEXT || kind == Look.Kind.STYLED && !look.keepsStyles()); }

  void open(Look.Kind k) {
    kind = k;
    card.setVisibility(View.VISIBLE);
    fill(null);
    changed.run();
  }

  void hide() {
    if (!isOpen()) return;
    card.setVisibility(View.GONE);
    changed.run();
  }

  /** @param focus the row to go to, or null for the first */
  private void fill(Look.Part focus) {
    rows.removeAllViews();
    for (Look.Part p : look.parts(kind)) row(activity.getString(p.title), p);
    row(activity.getString(R.string.look_reset), null);
    View v = focus == null ? null : rows.findViewWithTag(focus);
    (v == null ? rows.getChildAt(0) : v).requestFocus();
  }

  private void row(String title, Look.Part p) {
    View v = activity.getLayoutInflater().inflate(R.layout.look_row, rows, false);
    v.setTag(p);
    v.<TextView>findViewById(R.id.look_title).setText(title);
    rows.addView(v);
    name(v, p);
  }

  private void name(View row, Look.Part p) {
    TextView value = row.findViewById(R.id.look_value);
    value.setText(p == null ? "" : look.name(p));
    if (p != null) value.setCompoundDrawablesRelativeWithIntrinsicBounds(io.github.mynamearnav.lex.core.R.drawable.ic_chevron_left, 0, io.github.mynamearnav.lex.core.R.drawable.ic_chevron_right, 0);
    if (p != null) row.setContentDescription(activity.getString(R.string.track_button, activity.getString(p.title), look.name(p)));
  }

  /** Left or right on the row that has the focus. */
  void change(int by, boolean held) {
    View row = rows.getFocusedChild();
    if (row == null || !(row.getTag() instanceof Look.Part p) || held && !p.amount()) return;
    look.change(p, by);
    if (p == Look.Part.STYLED) fill(p);
    else name(row, p);
    changed.run();
  }

  /** @return whether OK did something here, or else it means someone is done */
  boolean press() {
    View row = rows.getFocusedChild();
    if (row == null || row.getTag() != null) return false;
    look.reset();
    fill(null);
    changed.run();
    return true;
  }
}
