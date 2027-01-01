package app.plonk.tv;

import android.app.Activity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.util.function.Consumer;

/** The card with a list to choose from. A choice closes it, unless it leads to another list. */
final class Menu {
  private final Activity activity;
  private final View card;
  private final LinearLayout pinned, options;
  private final Runnable closed, moved;
  private Runnable back;
  private View chosen, first;

  /** @param closed someone is done with it. @param moved it came or went */
  Menu(Activity a, Runnable closed, Runnable moved) {
    activity = a;
    card = a.findViewById(R.id.menu);
    pinned = a.findViewById(R.id.pinned);
    options = a.findViewById(R.id.options);
    this.closed = closed;
    this.moved = moved;
  }

  /** Whether there is nothing more of the menu that way. */
  boolean endsAt(View focus, int way) {
    View to = focus == null ? null : focus.focusSearch(way);
    while (to != null && to != card) to = to.getParent() instanceof View v ? v : null;
    return to == null;
  }

  boolean isOpen() { return card.getVisibility() == View.VISIBLE; }

  /** How much of the screen’s width it takes, with some room beside it, or 0 while it is closed. Known before it is drawn. */
  int width() { return isOpen() && card.getLayoutParams() instanceof ViewGroup.MarginLayoutParams p ? p.width + p.getMarginEnd() + activity.getResources().getDimensionPixelSize(R.dimen.gap) : 0; }

  /** Begins a new list. The Back key runs {@code back}, or closes the menu if that is null. */
  void start(String title, Runnable back) {
    this.back = back;
    options.removeAllViews();
    pinned.removeAllViews();
    activity.findViewById(R.id.pinned_line).setVisibility(View.GONE);
    chosen = first = null;
    activity.<TextView>findViewById(R.id.menu_title).setText(title);
  }

  /** Something to choose. Null means it can't be. */
  void add(String title, String detail, boolean isChosen, Runnable choose) {
    View v = row(title, detail);
    if (choose == null) {
      v.setFocusable(false);
      v.setAlpha(0.45f);
      return;
    }
    if (first == null) first = v;
    if (isChosen) {
      chosen = v;
      mark(v, io.github.mynamearnav.lex.core.R.drawable.ic_check, R.color.on_mark, activity.getString(R.string.selected));
    }
    v.setOnClickListener(x -> {
      choose.run();
      close();
    });
  }

  /** Something to turn on or off. The list stays open. Null means it can't be. */
  void addSwitch(String title, String detail, boolean on, Consumer<Boolean> change) {
    View v = row(title, detail);
    if (change == null) {
      v.setFocusable(false);
      v.setAlpha(0.45f);
      return;
    }
    if (first == null) first = v;
    turn(v, on);
    v.setOnClickListener(x -> {
      boolean now = !Boolean.TRUE.equals(v.getTag());
      turn(v, now);
      change.accept(now);
    });
  }

  /** Leads somewhere else: to another list, or out of the menu. */
  void addLink(String title, String detail, boolean from, Runnable open) {
    View v = row(title, detail);
    if (first == null) first = v;
    if (from) chosen = v;
    mark(v, io.github.mynamearnav.lex.core.R.drawable.ic_chevron_right, R.color.quiet_text, null);
    v.setOnClickListener(x -> open.run());
  }

  /** Like {@link #addLink}, but above the list, where it stays in view however long the list is. */
  void pin(String title, String value, Runnable open) {
    View v = activity.getLayoutInflater().inflate(R.layout.look_row, pinned, false);
    v.<TextView>findViewById(R.id.look_title).setText(title);
    v.<TextView>findViewById(R.id.look_value).setText(value);
    v.<TextView>findViewById(R.id.look_value).setCompoundDrawablesRelativeWithIntrinsicBounds(0, 0, io.github.mynamearnav.lex.core.R.drawable.ic_chevron_right, 0);
    v.setOnClickListener(x -> open.run());
    pinned.addView(v);
    activity.findViewById(R.id.pinned_line).setVisibility(View.VISIBLE);
  }

  /** What the end of a row says about it: chosen, on or off, or that there is more behind it. */
  private void mark(View row, int icon, int color, String spoken) {
    ImageView end = row.findViewById(R.id.option_check);
    end.setImageResource(icon);
    end.setImageTintList(activity.getColorStateList(color));
    end.setContentDescription(spoken);
    end.setVisibility(View.VISIBLE);
  }

  private void turn(View row, boolean on) {
    row.setTag(on);
    mark(row, on ? io.github.mynamearnav.lex.core.R.drawable.ic_toggle_right : io.github.mynamearnav.lex.core.R.drawable.ic_toggle_left, on ? R.color.on_mark : R.color.quiet_text, activity.getString(on ? R.string.on : R.string.off));
  }

  private View row(String title, String detail) {
    View v = activity.getLayoutInflater().inflate(R.layout.option, options, false);
    v.<TextView>findViewById(R.id.option_title).setText(title);
    TextView more = v.findViewById(R.id.option_detail);
    more.setText(detail);
    more.setVisibility(detail.isEmpty() ? View.GONE : View.VISIBLE);
    v.findViewById(R.id.option_check).setVisibility(View.INVISIBLE);
    options.addView(v);
    return v;
  }

  void show() {
    if (!isOpen()) {
      card.setAlpha(0);
      card.setTranslationX(28 * activity.getResources().getDisplayMetrics().density);
      card.setVisibility(View.VISIBLE);
      card.animate().alpha(1).translationX(0).setDuration(180);
      moved.run();
    }
    View focus = chosen != null ? chosen : first;
    if (focus != null) focus.requestFocus();
  }

  void back() {
    if (back != null) back.run();
    else close();
  }

  void close() {
    hide();
    closed.run();
  }

  /** Closes it without going back to the controls. */
  void hide() {
    if (!isOpen()) return;
    card.setVisibility(View.GONE);
    moved.run();
  }
}
