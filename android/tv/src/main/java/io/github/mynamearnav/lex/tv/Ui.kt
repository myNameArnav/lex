package io.github.mynamearnav.lex.tv

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.graphics.Outline
import android.graphics.Rect
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.text.TextUtils
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.view.ViewOutlineProvider
import android.view.inputmethod.InputMethodManager
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.leanback.widget.HorizontalGridView
import androidx.recyclerview.widget.RecyclerView
import app.plonk.tv.R
import org.json.JSONObject

const val SIDE = 48 // dp kept free at the edges, for TVs that cut them off

fun Context.dp(n: Int) = (n * resources.displayMetrics.density).toInt()

fun Context.title(s: String, size: Float = 28f) = TextView(this, null, 0, R.style.Title).apply { text = s; textSize = size }
fun Context.body(s: String, size: Float = 16f) = TextView(this, null, 0, R.style.Body).apply { text = s; textSize = size }

fun Context.button(s: String, icon: Int = 0, click: (View) -> Unit) = TextView(this, null, 0, R.style.Button).apply {
    text = s
    if (icon != 0) setCompoundDrawablesRelativeWithIntrinsicBounds(icon, 0, 0, 0)
    setOnClickListener(click)
}

fun Context.column(vararg views: View) = LinearLayout(this).apply {
    orientation = LinearLayout.VERTICAL
    clipChildren = false
    clipToPadding = false
    views.forEach { addView(it, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT)) }
}

fun Context.line(gap: Int, vararg views: View) = LinearLayout(this).apply {
    gravity = Gravity.CENTER_VERTICAL
    clipChildren = false
    clipToPadding = false
    views.forEach { addView(it, LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = dp(gap) }) }
}

/** A row that scrolls when it is too long for the screen. */
fun Context.sideways(row: View) = HorizontalScrollView(this).apply {
    isHorizontalScrollBarEnabled = false
    isFocusable = false
    clipChildren = false
    addView(row)
}

/** Buttons of which one is chosen. Whoever comes from elsewhere lands on that one. */
class Picks(c: Context) : LinearLayout(c) {
    var chosen: View? = null

    init {
        gravity = Gravity.CENTER_VERTICAL
        clipChildren = false
        clipToPadding = false
    }

    override fun addFocusables(views: ArrayList<View>, direction: Int, mode: Int) {
        val c = chosen
        if (hasFocus() || c == null || descendantFocusability == FOCUS_BLOCK_DESCENDANTS) super.addFocusables(views, direction, mode)
        else c.addFocusables(views, direction, mode)
    }
}

fun View.below(top: Int): View { (layoutParams as ViewGroup.MarginLayoutParams).topMargin = context.dp(top); return this }

/**
 * A text box whose arrow keys move on while the TV's keyboard is away.
 * Gboard for TV keeps them to itself even then, and tells nobody whether it shows, so this keeps count.
 */
class Field(c: Context) : EditText(c) {
    companion object { var typing = false }

    override fun onKeyPreIme(key: Int, e: KeyEvent): Boolean {
        val way = when (key) {
            KeyEvent.KEYCODE_DPAD_CENTER -> { typing = true; 0 }
            KeyEvent.KEYCODE_BACK -> { if (e.action == KeyEvent.ACTION_UP) typing = false; 0 }
            KeyEvent.KEYCODE_DPAD_UP -> FOCUS_UP
            KeyEvent.KEYCODE_DPAD_DOWN -> FOCUS_DOWN
            KeyEvent.KEYCODE_DPAD_LEFT -> FOCUS_LEFT
            KeyEvent.KEYCODE_DPAD_RIGHT -> FOCUS_RIGHT
            else -> 0
        }
        if (typing || way == 0) return super.onKeyPreIme(key, e)
        if (e.action == KeyEvent.ACTION_DOWN) focusSearch(way)?.let { hideKeyboard(); it.requestFocus(way) }
        return true
    }

    fun hideKeyboard() {
        typing = false
        context.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(windowToken, 0)
    }

    fun showKeyboard() {
        typing = true
        context.getSystemService(InputMethodManager::class.java).showSoftInput(this, 0)
    }

    override fun onWindowFocusChanged(on: Boolean) {
        super.onWindowFocusChanged(on)
        if (!on) typing = false
    }

    override fun onDetachedFromWindow() {
        if (isFocused) hideKeyboard()
        super.onDetachedFromWindow()
    }
}

fun Context.field(hint: String, secret: Boolean, action: Int, address: Boolean = false, done: () -> Unit) = Field(this).apply {
    this.hint = hint
    textSize = 18f
    setTextColor(context.getColor(R.color.text))
    setHintTextColor(context.getColor(R.color.quiet))
    typeface = resources.getFont(R.font.fredoka_medium)
    inputType = InputType.TYPE_CLASS_TEXT or if (secret) InputType.TYPE_TEXT_VARIATION_PASSWORD else if (address) InputType.TYPE_TEXT_VARIATION_URI else InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
    if (secret) typeface = resources.getFont(R.font.fredoka_medium)
    imeOptions = action or EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_FLAG_NO_EXTRACT_UI
    setPadding(dp(18), dp(11), dp(18), dp(11))
    fun box(on: Boolean) = GradientDrawable().apply { cornerRadius = dp(12).toFloat(); setColor(Color.rgb(28, 31, 38)); setStroke(dp(2), context.getColor(if (on) R.color.brand else R.color.control)) }
    background = box(false)
    setOnFocusChangeListener { _, on -> background = box(on) }
    setOnEditorActionListener { v, a, e ->
        // A keyboard's Enter counts too. It must not reach whatever gets focus next.
        val enter = a == EditorInfo.IME_NULL && e != null && action != EditorInfo.IME_ACTION_NEXT
        if (a == EditorInfo.IME_ACTION_DONE || a == EditorInfo.IME_ACTION_SEARCH || enter) {
            (v as Field).hideKeyboard()
            done()
            true
        } else false
    }
}

/** Shelves under each other. The one with focus comes fully into view, with its title. */
class Shelves(c: Context) : ScrollView(c) {
    val list = c.column().apply { setPadding(0, 0, 0, c.dp(48)) }

    init {
        isVerticalScrollBarEnabled = false
        clipToPadding = false
        isFocusable = false
        addView(list)
    }

    override fun computeScrollDeltaToGetChildRectOnScreen(r: Rect) = 0

    override fun requestChildFocus(child: View?, focused: View?) {
        super.requestChildFocus(child, focused)
        post { reveal() }
    }

    private fun reveal() {
        var v: View = findFocus() ?: return
        while (v.parent !== list) v = v.parent as? View ?: return
        smoothScrollTo(0, if (list.indexOfChild(v) == 0) 0 else maxOf(0, v.top - (height - v.height) / 2))
    }
}

/** A picture with rounded corners and, in focus, a ring. */
private fun Context.art() = FrameLayout(this).apply {
    outlineProvider = object : ViewOutlineProvider() {
        override fun getOutline(v: View, o: Outline) = o.setRoundRect(0, 0, v.width, v.height, dp(10).toFloat())
    }
    clipToOutline = true
    setBackgroundColor(Color.rgb(28, 31, 38))
}

class Card(c: Context, val wide: Boolean) : LinearLayout(c) {
    private val frame = c.art()
    private val picture = ImageView(c).apply { scaleType = ImageView.ScaleType.CENTER_CROP }
    private val stand = c.title("", 15f).apply { gravity = Gravity.CENTER; setPadding(c.dp(10), 0, c.dp(10), 0); maxLines = 4 }
    private val badge = c.title("", 12f).apply { setTextColor(c.getColor(R.color.tv_ground)); gravity = Gravity.CENTER; setPadding(c.dp(7), c.dp(2), c.dp(7), c.dp(2)); background = GradientDrawable().apply { cornerRadius = c.dp(9).toFloat(); setColor(c.getColor(R.color.brand)) } }
    private fun pill(color: Int) = GradientDrawable().apply { cornerRadius = context.dp(2).toFloat(); setColor(color) }
    private val track = View(c).apply { background = pill(Color.argb(170, 60, 62, 68)) }
    private val bar = View(c).apply { background = pill(c.getColor(R.color.brand)); pivotX = 0f }
    private val name = c.title("", 14f).apply { isSingleLine = true; marqueeRepeatLimit = -1; ellipsize = TextUtils.TruncateAt.END; alpha = 0.85f }
    private val about = c.body("", 13f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END }

    init {
        orientation = VERTICAL
        isFocusable = true
        isClickable = true
        clipChildren = false
        val w = c.dp(if (wide) 244 else 128)
        val h = c.dp(if (wide) 137 else 192)
        frame.addView(stand, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        frame.addView(picture, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
        frame.addView(badge, FrameLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT, Gravity.TOP or Gravity.END).apply { setMargins(0, c.dp(7), c.dp(7), 0) })
        frame.addView(track, FrameLayout.LayoutParams(MATCH_PARENT, c.dp(4), Gravity.BOTTOM).apply { setMargins(c.dp(9), 0, c.dp(9), c.dp(9)) })
        frame.addView(bar, FrameLayout.LayoutParams(MATCH_PARENT, c.dp(4), Gravity.BOTTOM).apply { setMargins(c.dp(9), 0, c.dp(9), c.dp(9)) })
        addView(frame, LayoutParams(w, h))
        addView(name, LayoutParams(w, WRAP_CONTENT).apply { topMargin = c.dp(8) })
        addView(about, LayoutParams(w, WRAP_CONTENT))
        val ring = GradientDrawable().apply { cornerRadius = c.dp(10).toFloat(); setStroke(c.dp(3), c.getColor(R.color.text)) }
        setOnFocusChangeListener { _, on ->
            frame.foreground = if (on) ring else null
            name.alpha = if (on) 1f else 0.85f
            // A title that doesn't fit moves past.
            name.ellipsize = if (on) TextUtils.TruncateAt.MARQUEE else TextUtils.TruncateAt.END
            name.isSelected = on
            animate().scaleX(if (on) 1.07f else 1f).scaleY(if (on) 1.07f else 1f).setDuration(130)
        }
    }

    /** @param inShow whether the show's name goes without saying */
    fun fill(i: JSONObject, inShow: Boolean) {
        val episode = i.text("kind") == "episode"
        val code = if (episode) "S${i.optInt("season")} E${i.optInt("episode")}" else ""
        val data = i.optJSONObject("userData")
        val length = i.optDouble("duration", 0.0)
        val at = data?.optDouble("position", 0.0) ?: 0.0
        name.text = when {
            !episode -> i.text("title")
            inShow -> "${i.optInt("episode")}. ${i.text("title")}"
            else -> i.text("showTitle").ifEmpty { i.text("title") }
        }
        about.text = when {
            episode && !inShow -> listOf(code, i.text("title")).filter { it.isNotEmpty() }.joinToString("  ·  ")
            at > 0 && length > at -> "${minutes(length - at)} left"
            episode -> if (length > 0) minutes(length) else ""
            i.optInt("year") > 0 -> i.optInt("year").toString()
            else -> ""
        }
        stand.text = i.text("title")
        val unseen = i.optInt("unplayedCount")
        badge.visibility = if (data?.optBoolean("played") == true || unseen > 0) View.VISIBLE else View.GONE
        badge.text = if (unseen > 0) unseen.toString() else "✓"
        val progress = if (length > 0) (at / length).toFloat().coerceIn(0f, 1f) else 0f
        track.visibility = if (progress > 0) View.VISIBLE else View.GONE
        bar.visibility = track.visibility
        bar.scaleX = progress
        contentDescription = "${name.text}, ${about.text}"
        Art.show(picture, Art.url(i.getLong("id"), if (wide) "thumb" else "poster", if (wide) 480 else 240, i.optLong("updatedAt")))
    }

    fun clear() = Art.show(picture, null)
}

fun minutes(s: Double): String {
    val m = maxOf(1, Math.round(s / 60).toInt())
    return if (m >= 60) "${m / 60} h ${m % 60} min" else "$m min"
}

class Cards(private val wide: Boolean, private val inShow: Boolean, private val play: (JSONObject) -> Unit, private val hold: (JSONObject) -> Unit, private val open: (JSONObject) -> Unit) : RecyclerView.Adapter<Cards.Holder>() {
    class Holder(val card: Card) : RecyclerView.ViewHolder(card)
    var items: List<JSONObject> = emptyList(); private set

    init { setHasStableIds(true) }

    @SuppressLint("NotifyDataSetChanged")
    fun submit(new: List<JSONObject>) {
        val old = items
        // Lex may list a title twice, and a list may not.
        items = new.distinctBy { it.getLong("id") }
        if (old.isNotEmpty() && items.size > old.size && old.indices.all { items[it] === old[it] }) notifyItemRangeInserted(old.size, items.size - old.size)
        else if (old.map { it.toString() } != items.map { it.toString() }) notifyDataSetChanged()
    }

    override fun getItemCount() = items.size
    override fun getItemId(p: Int) = items[p].getLong("id")
    override fun onCreateViewHolder(parent: ViewGroup, type: Int) = Holder(Card(parent.context, wide)).also { h ->
        h.card.setOnClickListener { items.getOrNull(h.bindingAdapterPosition)?.let(open) }
        h.card.setOnLongClickListener { items.getOrNull(h.bindingAdapterPosition)?.let(hold); true }
        // The remote's Play button goes on right from the list.
        h.card.setOnKeyListener { _, key, e ->
            val i = items.getOrNull(h.bindingAdapterPosition)
            if (key == KeyEvent.KEYCODE_MENU && i != null) {
                if (e.action == KeyEvent.ACTION_DOWN && e.repeatCount == 0) hold(i)
                return@setOnKeyListener true
            }
            if ((key != KeyEvent.KEYCODE_MEDIA_PLAY && key != KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE) || i == null) return@setOnKeyListener false
            if (e.action == KeyEvent.ACTION_DOWN && e.repeatCount == 0) if (i.text("kind") == "show") open(i) else play(i)
            true
        }
    }
    override fun onBindViewHolder(h: Holder, p: Int) = h.card.fill(items[p], inShow)
    override fun onViewRecycled(h: Holder) = h.card.clear()
}

/** Brings a row up to date. Focus stays on the same title, also if that moved. */
fun HorizontalGridView.update(items: List<JSONObject>) {
    val cards = adapter as Cards
    val held = cards.items.getOrNull(selectedPosition)?.getLong("id")
    cards.submit(items)
    val at = cards.items.indexOfFirst { it.getLong("id") == held }
    if (at >= 0 && at != selectedPosition) selectedPosition = at
}

/** A row of cards that remembers where it was. */
fun Context.strip(cards: Cards) = HorizontalGridView(this).apply {
    setNumRows(1)
    setRowHeight(WRAP_CONTENT)
    setItemSpacing(dp(18))
    setPadding(dp(SIDE), dp(12), dp(SIDE), dp(12))
    clipToPadding = false
    clipChildren = false
    itemAnimator = null
    adapter = cards
}
