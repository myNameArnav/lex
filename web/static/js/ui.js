/** @typedef {import('../../types/api.gen').Item} Item */
/** @typedef {import('../../types/api.gen').Stream} Stream */

// Small DOM + formatting helpers shared by all views.

/**
 * h creates an element. attrs: class, style (string or object), dataset,
 * html (innerHTML), on* listeners, value/checked/selected/disabled as
 * properties, anything else as an attribute (true → '', null/false → unset).
 * children: nodes, text, nested arrays; null and false are skipped.
 * @template {string} K
 * @param {K} tag
 * @param {Record<string, any> | null} [attrs]
 * @param {...any} children
 * @returns {K extends keyof HTMLElementTagNameMap ? HTMLElementTagNameMap[K] : HTMLElement}
 */
export function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v == null || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
      else if (k === 'dataset') Object.assign(el.dataset, v);
      else if (k === 'html') el.innerHTML = v;
      else if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2).toLowerCase(), v);
      else if (k === 'value' || k === 'checked' || k === 'selected' || k === 'disabled') el[k] = v;
      else el.setAttribute(k, v === true ? '' : v);
    }
  }
  append(el, children);
  return /** @type {any} */ (el);
}

function append(el, children) {
  for (const c of children) {
    if (c == null || c === false) continue;
    if (Array.isArray(c)) append(el, c);
    else if (c instanceof Node) el.appendChild(c);
    else el.appendChild(document.createTextNode(String(c)));
  }
}

/** @type {(sel: string, root?: ParentNode) => HTMLElement | null} */
export const $ = (sel, root = document) => root.querySelector(sel);
/** @type {(sel: string, root?: ParentNode) => HTMLElement[]} */
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

export function clear(el) { while (el.firstChild) el.removeChild(el.firstChild); return el; }

// Replaces el's children the way h() adds them: null, undefined and false
// are skipped and arrays are flattened. The DOM's own append() and
// replaceChildren() would print "null" for a `cond ? node : null` child.
export function fill(el, ...children) { clear(el); append(el, children); return el; }

// This module and the release build's shared chunks live directly in js/.
// Keep subtitle workers, fonts and Wasm under the same /b/<build>/ prefix.
export const vendorURL = (p) => new URL(`../vendor/${p}`, import.meta.url).href;

// The parts that load on demand (Settings and the dashboard, the player,
// Pocket) keep their styles in their own sheet next to app.css (#245), so a
// page load only waits for the styles it shows. loadStyle adds the sheet
// once, from this build's prefix, and resolves when it applies: callers
// wait for it with the module, so nothing renders unstyled. A failed load
// is forgotten, and the retry asks for a fresh URL.
/** @type {Map<string, Promise<void>>} */
const sheets = new Map();
let sheetFails = 0;
/** @param {'admin' | 'player' | 'pocket'} name */
export function loadStyle(name) {
  let p = sheets.get(name);
  if (!p) {
    const url = new URL(`../css/${name}.css`, import.meta.url);
    if (sheetFails) url.searchParams.set('retry', String(sheetFails));
    p = new Promise((resolve, reject) => {
      const link = h('link', { rel: 'stylesheet', href: url.href });
      link.onload = () => resolve();
      link.onerror = () => {
        link.remove();
        sheets.delete(name);
        sheetFails++;
        reject(new TypeError(`Couldn’t load ${name}.css`));
      };
      document.head.append(link);
    });
    sheets.set(name, p);
  }
  return p;
}

export function fmtTime(sec) {
  if (!isFinite(sec) || sec < 0) sec = 0;
  sec = Math.floor(sec);
  const hh = Math.floor(sec / 3600), mm = Math.floor((sec % 3600) / 60), ss = sec % 60;
  const p = (n) => String(n).padStart(2, '0');
  return hh ? `${hh}:${p(mm)}:${p(ss)}` : `${mm}:${p(ss)}`;
}

// Time left as VLC shows it: −32:17. Whole seconds of each side, so the
// current time plus this always adds up to the duration shown.
export function fmtLeft(t, d) {
  return `−${fmtTime(Math.max(0, Math.floor(d || 0) - Math.floor(t || 0)))}`;
}

// timeLeft: what's left of a started title, as cards and Pocket show it
// ("1h 12m left"); '' when it hasn't been started.
export function timeLeft(position, duration) {
  return position > 0 && duration ? `${fmtDuration(Math.max(60, duration - position))} left` : '';
}

export function fmtDuration(sec) {
  if (!sec) return '';
  const m = Math.round(sec / 60);
  if (m < 60) return `${m}m`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

export function fmtBytes(n, digits = 1) {
  if (!n) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i ? digits : 0)} ${u[i]}`;
}

export function fmtBitrate(bps) {
  if (!bps) return '0 kbps';
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(1)} Mbps`;
  return `${Math.round(bps / 1e3)} kbps`;
}

export function fmtDate(ts) {
  if (!ts) return '';
  return new Date(ts * 1000).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

// fmtDateShort is for table cells: the time today, the day this year, the
// day and year before that ("9:27 PM", "Nov 18", "Sep 30, 2025"). Pair it
// with fmtDate in a title for the full time.
export function fmtDateShort(ts, now = new Date()) {
  if (!ts) return '';
  const d = new Date(ts * 1000);
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString(undefined, { timeStyle: 'short' });
  return d.toLocaleDateString(undefined, d.getFullYear() === now.getFullYear() ? { month: 'short', day: 'numeric' } : { dateStyle: 'medium' });
}

// Air dates are date-only strings ("2024-03-05"), which Date parses as UTC
// midnight; format them in UTC so they don't shift a day west of Greenwich.
export function fmtAirDate(d) {
  if (!d) return '';
  const date = new Date(d);
  if (Number.isNaN(date.getTime())) return '';
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(d);
  return date.toLocaleDateString(undefined, { dateStyle: 'medium', ...(dateOnly && { timeZone: 'UTC' }) });
}

export function timeAgo(ts) {
  if (!ts) return 'never';
  const s = Date.now() / 1000 - ts;
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  if (s < 86400 * 30) return `${Math.floor(s / 86400)}d ago`;
  return new Date(ts * 1000).toLocaleDateString(undefined, { dateStyle: 'medium' });
}

export function fmtUptime(sec) {
  const d = Math.floor(sec / 86400), hh = Math.floor((sec % 86400) / 3600), mm = Math.floor((sec % 3600) / 60);
  return d ? `${d}d ${hh}h` : hh ? `${hh}h ${mm}m` : `${mm}m`;
}

const LANGS = { eng: 'English', jpn: 'Japanese', spa: 'Spanish', fre: 'French', ger: 'German', ita: 'Italian', hin: 'Hindi', rus: 'Russian', por: 'Portuguese', chi: 'Chinese', kor: 'Korean', ara: 'Arabic', dut: 'Dutch', swe: 'Swedish', pol: 'Polish', tur: 'Turkish', tam: 'Tamil', tel: 'Telugu', nor: 'Norwegian', dan: 'Danish', fin: 'Finnish', ukr: 'Ukrainian', heb: 'Hebrew', tha: 'Thai', vie: 'Vietnamese', ind: 'Indonesian', may: 'Malay', cze: 'Czech', gre: 'Greek', hun: 'Hungarian', rum: 'Romanian' };
export const langName = (c) => LANGS[c] || (c ? c.toUpperCase() : 'Unknown');
export const LANG_OPTIONS = Object.entries(LANGS);

// Resolution label by width, so 2.39:1 scope films (1920x800) read as 1080p.
export function resLabel(w, h) {
  if (!w && !h) return '';
  if (w >= 3200 || h >= 2000) return '4K';
  if (w >= 1800 || h >= 1000) return '1080p';
  if (w >= 1200 || h >= 700) return '720p';
  if (w >= 900 || h >= 540) return '576p';
  return `${h}p`;
}

export function channelName(ch) {
  return { 1: 'Mono', 2: 'Stereo', 6: '5.1', 8: '7.1' }[ch] || (ch ? `${ch}ch` : '');
}

// Language plus the track title, or just the title when it already names
// the language ("English SDH") or the track has no language tag.
/** @param {Stream} s */
export function trackName(s, sep = ' · ') {
  const lang = langName(s.language);
  const t = s.title && s.title !== lang ? s.title : '';
  if (!t) return lang;
  return !s.language || t.toLowerCase().includes(lang.toLowerCase()) ? t : `${lang}${sep}${t}`;
}

/** @param {Stream} s */
export function streamLabel(s) {
  const codec = (s.codec || '').toUpperCase().replace('HDMV_PGS_SUBTITLE', 'PGS').replace('SUBRIP', 'SRT');
  if (s.type === 'audio') {
    return [trackName(s, ' · '), codec, channelName(s.channels)].filter(Boolean).join(' · ') + (s.default ? ' (default)' : '');
  }
  if (s.type === 'subtitle') {
    const parts = [trackName(s, ' – ')];
    if (s.forced) parts.push('Forced');
    parts.push(codec);
    if (s.external) parts.push('External');
    // PGS is drawn by the player (pgs.js); other image subtitles are burned in.
    if (!s.textSub && s.codec !== 'hdmv_pgs_subtitle') parts.push('burn-in');
    return parts.filter(Boolean).join(' · ');
  }
  return s.codec;
}

// datedEpisode: a date-named daily-show episode its provider hasn't placed
// yet. The scanner groups those by year (season) and numbers them by date
// (episode = MMDD), which means nothing to show as "S2024 E305".
/** @param {Item} it */
export function datedEpisode(it) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(it?.premiere || '');
  return !!m && it.season === +m[1] && it.episode === +m[2] * 100 + +m[3];
}

// "S1 E3", or "S1 E3–4" for a multi-episode file; the air date for an
// unplaced daily-show episode.
/** @param {Item} it */
export function fmtEpisode(it) {
  if (datedEpisode(it)) return fmtAirDate(it.premiere);
  if (it?.episode == null) return it?.season != null ? `S${it.season}` : '';
  return `S${it.season ?? 0} E${it.episode}${it.episodeEnd ? `–${it.episodeEnd}` : ''}`;
}

// fmtProgram: a movie or episode as one line, e.g. "Show · S1 E2 · Pilot".
export function fmtProgram(it) {
  return it.kind === 'episode' ? `${it.showTitle || ''} · ${fmtEpisode(it)} · ${it.title}` : it.title;
}

// fmtClock: a time of day (Unix ms) in the viewer's locale, e.g. "9:30 PM".
// One formatter for every call: the TV guide formats hundreds of times.
const clockFmt = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' });
export const fmtClock = (ms) => clockFmt.format(ms);

// debounce: fn runs ms after the last call; .cancel() drops a pending run.
export function debounce(fn, ms) {
  let t;
  const d = (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
  d.cancel = () => clearTimeout(t);
  return d;
}

// latest returns next(): each call aborts the signal the last one handed
// out and returns a fresh one, so only the newest request runs. A request
// whose signal is aborted has been superseded.
export function latest() {
  let ac = null;
  return () => { ac?.abort(); ac = new AbortController(); return ac.signal; };
}

// plural: a count and its noun, e.g. "1 file", "1,024 files".
export const plural = (n, one, many = one + 's') => `${n.toLocaleString()} ${n === 1 ? one : many}`;

// The A–Z rail's letters: "#" stands for titles that sort before "a"
// (digits, punctuation).
export const RAIL_LETTERS = ['#', ...'abcdefghijklmnopqrstuvwxyz'];

// letterOffsets turns /api/letters counts into where a title-sorted grid
// reaches each rail letter: the offset of its first title, or where it would
// be (the next title after it). "~" counts titles past "z", which come after
// the letters in A→Z order and before them in Z→A order.
export function letterOffsets(counts, desc = false) {
  const seq = [...RAIL_LETTERS, '~'];
  if (desc) seq.reverse();
  const out = {};
  let off = 0;
  for (const b of seq) { out[b] = off; off += counts[b] || 0; }
  delete out['~'];
  return out;
}

export const KIND_LABELS = { movies: 'Movies', shows: 'TV shows', mixed: 'Mixed' };

// Playback method names, Title Case everywhere in the UI.
export const METHOD_LABEL = { direct: 'Direct Play', remux: 'Direct Stream', transcode: 'Transcode' };

const REASONS = {
  'forced direct play': 'Direct Play chosen in player settings',
  'non-default audio track': 'another audio track is selected',
  'burning in hdmv_pgs_subtitle subtitles': 'image subtitles are added to the picture',
  'burning in dvd_subtitle subtitles': 'image subtitles are added to the picture',
  'remuxed in the browser': 'repackaged in the browser',
};
const REASON_CODECS = { h264: 'H.264', ac3: 'AC-3', eac3: 'E-AC-3', truehd: 'TrueHD', h264_10: 'H.264 10-bit', hevc10: 'HEVC 10-bit', av1_10: 'AV1 10-bit' };

// reasonLabel turns a server conversion reason into UI copy ("forced remux"
// means the user picked the method in the player). The server's wording is
// kept in the playback history, so it's translated here rather than there.
export function reasonLabel(r) {
  if (Object.hasOwn(REASONS, r)) return REASONS[r];
  const name = (/** @type {string} */ c) => REASON_CODECS[c] || c.toUpperCase();
  let m;
  if ((m = /^forced (direct|remux|transcode)$/.exec(r))) return `${METHOD_LABEL[m[1]]} chosen in player settings`;
  if ((m = /^container (\S+) not supported$/.exec(r))) return `player can’t open ${name(m[1])} files`;
  if ((m = /^(audio|video) codec (\S+) not supported$/.exec(r))) return `player can’t play ${name(m[2])} ${m[1]}`;
  if ((m = /^audio codec (\S+) converted in the browser$/.exec(r))) return `${name(m[1])} audio converted in the browser`;
  if ((m = /^bitrate (\d+) kbps over (\d+) kbps limit$/.exec(r))) return `bitrate (${fmtBitrate(+m[1] * 1000)}) over the ${fmtBitrate(+m[2] * 1000)} limit`;
  return r;
}

export const motionOK = () => !matchMedia('(prefers-reduced-motion: reduce)').matches;

// leave plays node's exit (the .leaving class: a CSS animation) and then runs
// done. With motion off, or no exit animation, done runs at once. A timer
// backs up animationend (a background tab doesn't run animations).
/** @param {HTMLElement} node @param {() => void} done */
export function leave(node, done) {
  if (!motionOK() || !node.isConnected) { done(); return; }
  node.classList.add('leaving');
  const names = getComputedStyle(node).animationName;
  if (!names || names === 'none') { done(); return; }
  let ran = false;
  const t = setTimeout(() => fin(), 300);
  const fin = () => { if (!ran) { ran = true; clearTimeout(t); done(); } };
  node.addEventListener('animationend', (e) => { if (e.target === node) fin(); });
}

// ---------- toasts & modals ----------

let toastBox;
// An open dialog is in the top layer, so toasts go inside the topmost one;
// otherwise into the fullscreen element (only its subtree is drawn) or the
// player (aria-modal hides everything outside it from screen readers).
function toastHost() {
  const fs = document.fullscreenElement;
  // A player playing its exit has closed: toasts don't go in it.
  const player = document.querySelector('.player');
  return [...document.querySelectorAll('dialog[open]')].at(-1) || (fs?.isConnected && fs.tagName !== 'VIDEO' ? fs : null) || (player && !/\bleaving\b/.test(player.className) ? player : null) || document.body;
}
function rehomeToasts() {
  if (toastBox?.childElementCount) { const host = toastHost(); if (toastBox.parentNode !== host) host.appendChild(toastBox); }
}
document.addEventListener('fullscreenchange', rehomeToasts);

// releaseToasts moves visible toasts out of el, a dialog or the player that
// is closing (call it once el is closed or removed), so they outlive it.
export function releaseToasts(el) {
  if (toastBox && el.contains(toastBox)) rehomeToasts();
}

// A toast that times out or is dismissed leaves (fades and drops a
// little); one pushed out by a newer toast goes at once.
function dropToast(t, animate = false) {
  if (t._gone) return;
  t._gone = true;
  clearTimeout(t._timer);
  if (animate) leave(t, () => t.remove()); else t.remove();
}
// Over three: the oldest status toast goes first, so an error (which has a
// Dismiss button) isn't pushed out by later status messages.
function capToasts() {
  while (toastBox.childElementCount > 3) dropToast([...toastBox.children].find((t) => !/\berror\b/.test(t.className)) || toastBox.firstElementChild);
}

// Toasts waiting for the next frame: a live region only announces changes
// made after it is in the page, so a newly attached box gets them a frame
// late. A timer backs the frame up: frames don't run in a background tab.
let toastQueue = null;

// toast shows a short status message. kind: '' | 'ok' | 'error'.
// A visible toast with the same key (or, without a key, the same text) is
// updated and its timer restarted instead of stacking another one.
// ms defaults to 3s, or 7s for errors and long messages.
/** @param {any} msg @param {string} [kind] @param {{ key?: string, ms?: number }} [options] */
export function toast(msg, kind = '', { key, ms } = {}) {
  msg = String(msg ?? '');
  msg = msg.charAt(0).toUpperCase() + msg.slice(1);
  if (!toastBox) toastBox = h('div', { class: 'toasts', role: 'status', 'aria-live': 'polite' });
  const host = toastHost();
  const attached = toastBox.parentNode === host;
  if (!attached) host.appendChild(toastBox);
  const dur = ms ?? (kind === 'error' || msg.length > 60 ? 7000 : 3000);
  let t = [...toastBox.children, ...(toastQueue || [])].find((x) => !x._gone && (key ? x.dataset.key === key : !x.dataset.key && x._msg === msg));
  if (t) {
    clearTimeout(t._timer);
  } else {
    t = h('div', { dataset: key ? { key } : null });
    if (attached && !toastQueue) {
      toastBox.appendChild(t);
      capToasts();
    } else {
      if (!toastQueue) {
        const q = toastQueue = [];
        const flush = () => {
          if (toastQueue !== q) return;
          toastQueue = null;
          q.forEach((x) => { if (!x._gone) toastBox.appendChild(x); });
          capToasts();
        };
        requestAnimationFrame(flush);
        setTimeout(flush, 100);
      }
      toastQueue.push(t);
    }
  }
  t._msg = msg;
  t.className = `toast ${kind}`;
  if (kind === 'error') t.setAttribute('role', 'alert'); else t.removeAttribute('role');
  const ic = kind === 'ok' ? icons.check : kind === 'error' ? icons.alertCircle : null;
  t.replaceChildren(...[h('span', null, msg), ic && h('span', { class: 'toast-ic', 'aria-hidden': 'true', html: ic })].filter(Boolean)); // the icon shows first (CSS order)
  if (kind === 'error') t.appendChild(h('button', { class: 'toast-x', type: 'button', 'aria-label': 'Dismiss', html: icons.close, onclick: () => dropToast(t, true) }));
  t._timer = setTimeout(() => dropToast(t, true), dur);
}

// Keep keyboard focus in an overlay while allowing native controls to handle
// their own keys. Hidden and disabled controls do not participate in the loop.
export function containTab(e, root) {
  if (e.key !== 'Tab') return;
  const controls = [...root.querySelectorAll('a[href], button, input, select, textarea, [tabindex]')].filter((el) => el.tabIndex >= 0 && !el.disabled && el.getClientRects().length && getComputedStyle(el).visibility !== 'hidden');
  const first = controls[0], last = controls.at(-1);
  const active = document.activeElement;
  if (first && ((!e.shiftKey && (active === last || active === root)) || (e.shiftKey && (active === first || active === root)))) {
    e.preventDefault();
    (e.shiftKey ? last : first).focus();
  }
}

let modalId = 0;
// modal opens a dialog. It closes on ×, Escape, navigation (hashchange) and,
// when dismissible, a click on the backdrop.
/**
 * @param {object} options
 * @param {any} options.title
 * @param {any} options.body
 * @param {any[]} [options.actions]
 * @param {boolean} [options.wide]
 * @param {boolean} [options.sheet] on phones, dock to the bottom of the screen, within a thumb's reach (a centred dialog elsewhere)
 * @param {() => void} [options.onClose]
 * @param {HTMLElement} [options.parent]
 * @param {boolean} [options.dismissible]
 */
export function modal({ title, body, actions = [], wide = false, sheet = false, onClose, parent = document.body, dismissible = true }) {
  const titleId = `dialog-title-${++modalId}`;
  const bg = h('dialog', { class: `modal-bg${sheet ? ' sheet' : ''}`, 'aria-labelledby': titleId, 'aria-modal': 'true' });
  let closed = false;
  // Closing from the dialog itself (×, Escape, backdrop, a button)
  // plays its exit first; a navigation or a native close removes it at once.
  const close = (e) => {
    if (closed) return;
    closed = true;
    window.removeEventListener('hashchange', close);
    const done = () => {
      if (bg.open) bg.close();
      releaseToasts(bg);
      bg.remove();
      onClose && onClose();
    };
    if (e?.type === 'hashchange' || !bg.open) done(); else leave(bg, done);
  };
  window.addEventListener('hashchange', close);
  bg.addEventListener('cancel', (e) => { e.preventDefault(); close(); });
  bg.addEventListener('close', close);
  bg.addEventListener('keydown', (e) => {
    if (/** @type {Element} */ (e.target).closest('dialog') !== bg) return;
    // Help that is open in the dialog closes first, by itself.
    if (e.key === 'Escape' && bg.querySelector(':popover-open')) return;
    // Escape is taken here, before it becomes the browser's close
    // request (which would hide the dialog at once), so the exit can play.
    if (e.key === 'Escape' && !e.defaultPrevented && motionOK()) { e.preventDefault(); close(); return; }
    containTab(e, bg);
  });
  bg.addEventListener('mousedown', (e) => { if (e.target === bg && dismissible) close(); });
  const foot = actions.length ? h('div', { class: 'modal-foot' }, actions) : null;
  bg.appendChild(h('div', { class: `modal ${wide ? 'wide' : ''}` },
    h('div', { class: 'modal-head' }, h('h2', { id: titleId }, title), h('button', { class: 'btn icon ghost sm', 'aria-label': 'Close dialog', onclick: () => close(), html: icons.close })),
    h('div', { class: 'modal-body' }, body),
    foot));
  // A dialog opened over a popup menu (e.g. the ? key) returns focus to its anchor.
  activeMenu?.close(true);
  parent.appendChild(bg);
  bg.showModal(); // Native focus containment, background inertness and focus restoration.
  return { close, el: bg };
}

// confirmDialog resolves true when the user confirms. Call it positionally,
// confirmDialog(message, okLabel, danger, title), or with an object
// { message, okLabel, danger, title }. danger gives a solid red button.
/** @param {any} message @param {string} [okLabel] @param {boolean} [danger] @param {string} [title] @param {HTMLElement} [parent] */
export function confirmDialog(message, okLabel = 'OK', danger = false, title = 'Confirm', parent = document.body) {
  if (message && typeof message === 'object' && !(message instanceof Node)) ({ message, okLabel = 'OK', danger = false, title = 'Confirm' } = message);
  return new Promise((resolve) => {
    let done = false;
    const cancel = h('button', { class: 'btn', onclick: () => { done = true; m.close(); resolve(false); } }, 'Cancel');
    const m = modal({
      title, parent, body: h('p', { style: { margin: 0 } }, message),
      actions: [
        cancel,
        h('button', { class: `btn ${danger ? 'danger solid' : 'primary'}`, onclick: () => { done = true; m.close(); resolve(true); } }, okLabel),
      ],
      onClose: () => { if (!done) resolve(false); },
    });
    // Start on the safe choice, next to the action, not on the header's ×.
    cancel.focus();
  });
}

// run performs an async action for a button: while fn runs the button is
// disabled and aria-busy (optionally showing busyLabel), so double clicks
// can't submit twice. A failure toasts its message; okMsg (a string, or a
// function of fn's result) toasts on success. Resolves true on success and
// false on failure or when the button was already busy. btn may be null.
/**
 * @param {HTMLButtonElement | null | undefined} btn
 * @param {() => any} fn
 * @param {string | ((result: any) => string | null | undefined | false)} [okMsg]
 * @param {{ busyLabel?: string }} [options]
 */
export async function run(btn, fn, okMsg, { busyLabel } = {}) {
  if (btn?.disabled) return false;
  let saved = null, hadFocus = false;
  if (btn) {
    hadFocus = document.activeElement === btn;
    btn.disabled = true;
    btn.setAttribute('aria-busy', 'true');
    // A shorter busy label mustn't shrink the button (and move what's beside it).
    if (busyLabel) { saved = [...btn.childNodes]; if (btn.offsetWidth) btn.style.minWidth = `${btn.offsetWidth}px`; btn.textContent = busyLabel; }
  }
  try {
    const res = await fn();
    const ok = typeof okMsg === 'function' ? okMsg(res) : okMsg;
    if (ok) toast(ok, 'ok');
    if (btn?.isConnected && !btn.closest?.('.settings') && motionOK()) btn.animate?.([{ scale: '1' }, { scale: '1.035' }, { scale: '1' }], 180);
    return true;
  } catch (e) {
    if (e?.name !== 'AbortError') toast(e?.message || String(e), 'error');
    return false;
  } finally {
    if (btn?.isConnected) {
      if (saved) { btn.replaceChildren(...saved); btn.style.minWidth = ''; }
      btn.disabled = false;
      btn.removeAttribute('aria-busy');
      // Disabling a focused button drops focus to <body>; put it back.
      if (hadFocus && (!document.activeElement || document.activeElement === document.body)) btn.focus({ preventScroll: true });
    }
  }
}

// staleBanner marks a polled view as out of date while the server can't be
// reached. Put .el (an empty live region until needed) above the view and
// pass hooks(key) to every() for each poller: after repeated failures the
// banner says how old the data is and target is dimmed; it clears once every
// failing poller has recovered. fail(t, key) / ok(key) can also be called
// directly; t = null means nothing has loaded yet.
export function staleBanner(target) {
  const el = h('div', { role: 'status' });
  const failing = new Map();
  const show = () => {
    target?.classList.toggle('stale', failing.size > 0);
    if (!failing.size) { el.replaceChildren(); return; }
    const times = [...failing.values()];
    const since = times.includes(null) ? null : Math.min(...times);
    el.replaceChildren(h('p', { class: 'stale-banner small warn-ic' }, h('span', { 'aria-hidden': 'true', html: icons.alertTriangle, style: { display: 'contents' } }), since
      ? `Can’t reach the server. Showing data from ${new Date(since).toLocaleTimeString()}. Retrying…`
      : 'Can’t reach the server. Retrying…'));
  };
  const b = {
    el,
    fail(t = Date.now(), key = '') { if (!failing.has(key)) { failing.set(key, t); show(); } },
    ok(key = '') { if (failing.delete(key)) show(); },
    hooks: (key = '') => ({ onFail: (t) => b.fail(t, key), onRecover: () => b.ok(key) }),
  };
  return b;
}

// emptyState renders a centred message for empty, error and not-found views.
// actions: buttons or links; alert announces it; level: heading tag.
/** @param {{ title?: any, text?: any, actions?: any[], alert?: boolean, level?: string }} [options] */
export function emptyState({ title, text, actions = [], alert = false, level = 'h1' } = {}) {
  return h('div', { class: 'empty', role: alert ? 'alert' : null },
    h(level, null, title),
    text ? h('p', null, text) : null,
    actions.length ? h('div', { class: 'row wrap empty-actions' }, actions) : null);
}

// ---------- popup menus ----------

// The open popup menu: { anchor, close(restoreFocus) }.
let activeMenu = null;
// closePopupMenu closes it; with within, only if its button is in there.
/** @param {Element | null} [within] */
export function closePopupMenu(within) {
  if (!within || within.contains(activeMenu?.anchor)) activeMenu?.close(false);
}

// popupMenu opens a menu for anchor (a button). items: { label, icon?,
// checked?, onClick } | '-' (separator) | { note } (dim text). Opening it again from
// the same anchor closes it. Arrow keys, Home/End and Escape work as in a
// native menu; it closes on outside clicks, navigation, resize and when the
// page scroll moves the anchor. onClick may be async: a rejection toasts.
// checked (true or false) makes it a choice with a check mark on the current one.
// disabled says why an item can't be chosen: in its tooltip, and when it is
// chosen anyway, as a touch screen has no tooltips.
/**
 * @typedef {{ label?: string, icon?: string, checked?: boolean, onClick?: () => any, note?: string, disabled?: string } | '-'} PopupItem
 * @param {HTMLElement} anchor
 * @param {(PopupItem | SwitchItem)[]} items
 */
export function popupMenu(anchor, items) {
  if (activeMenu) {
    const same = activeMenu.anchor === anchor;
    activeMenu.close(false);
    if (same) return null;
  }
  const buttons = [];
  const menu = h('div', { class: 'menu popup', role: 'menu', style: { position: 'fixed' } }, items.map((it) => {
    if (it === '-') return h('hr', { role: 'separator' });
    if ('onToggle' in it) { buttons.push(switchItem(it)); return buttons.at(-1); }
    if (it.note) return h('div', { class: 'menu-note', role: 'none' }, it.note);
    const choice = it.checked != null, icon = choice ? (it.checked ? 'check' : 'blank') : it.icon;
    const b = h('button', { type: 'button', role: choice ? 'menuitemradio' : 'menuitem', 'aria-checked': choice ? String(it.checked) : null, 'aria-disabled': it.disabled ? 'true' : null, title: it.disabled || null, tabindex: '-1', onclick: () => {
      close(true);
      if (it.disabled) { toast(it.disabled); return; }
      Promise.resolve().then(it.onClick).catch((e) => { if (e?.name !== 'AbortError') toast(e?.message || String(e), 'error'); });
    } }, icon ? h('span', { html: icons[icon] }) : null, it.label);
    buttons.push(b);
    return b;
  }));
  // Kept on <body>: the top bar's backdrop-filter would make it the
  // containing block of a fixed-position child. Inside a dialog or the
  // player it joins that layer, since everything outside it is inert or
  // covered.
  (anchor.closest('dialog, .player') || document.body).appendChild(menu);
  const r = anchor.getBoundingClientRect();
  const vw = document.documentElement.clientWidth;
  menu.style.maxWidth = `${vw - 16}px`;
  // Measured before placing, so its width isn't squeezed by the space left
  // of the anchor (a long item would wrap, or the menu would run off-screen).
  const mh = menu.offsetHeight, mw = menu.offsetWidth, vh = innerHeight;
  if (r.bottom + 6 + mh <= vh - 8) menu.style.top = `${r.bottom + 6}px`;
  else if (r.top - 6 - mh >= 8) menu.style.bottom = `${vh - r.top + 6}px`;
  else menu.style.top = `${Math.max(8, Math.min(r.bottom + 6, vh - mh - 8))}px`;
  // Right edge on the anchor's, both edges kept 8px inside the screen.
  const left = Math.max(8, Math.min(r.right - mw, vw - 8 - mw));
  menu.style.left = `${left}px`;
  const x = Math.max(0, Math.min(mw, r.left + r.width / 2 - left));
  menu.style.transformOrigin = `${x}px ${menu.style.bottom ? '100%' : '0'}`;

  const onDown = (e) => { if (!menu.contains(e.target) && !anchor.contains(e.target)) close(false); };
  const onScroll = (e) => {
    if (menu.contains(e.target)) return;
    const n = anchor.getBoundingClientRect();
    if (Math.abs(n.top - r.top) > 1 || Math.abs(n.left - r.left) > 1) close(false);
  };
  const onAway = () => close(false);
  const onKey = (e) => {
    const i = buttons.indexOf(document.activeElement), n = buttons.length;
    let next = null;
    if (e.key === 'ArrowDown') next = buttons[i < 0 ? 0 : (i + 1) % n];
    else if (e.key === 'ArrowUp') next = buttons[i < 0 ? n - 1 : (i - 1 + n) % n];
    else if (e.key === 'Home') next = buttons[0];
    else if (e.key === 'End') next = buttons[n - 1];
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(true); return; }
    // Without preventDefault the browser moves on from the anchor.
    else if (e.key === 'Tab') { close(false); anchor.focus({ preventScroll: true }); return; }
    if (next) { e.preventDefault(); next.focus(); }
  };
  const close = (restore) => {
    if (activeMenu?.menu !== menu) return;
    activeMenu = null;
    // A pick or Escape fades it out; switching to another menu or
    // navigating away removes it at once.
    if (restore) leave(menu, () => menu.remove()); else menu.remove();
    anchor.setAttribute('aria-expanded', 'false');
    document.removeEventListener('mousedown', onDown, true);
    document.removeEventListener('scroll', onScroll, true);
    window.removeEventListener('hashchange', onAway);
    window.removeEventListener('resize', onAway);
    if (restore && anchor.isConnected) anchor.focus({ preventScroll: true });
  };
  activeMenu = { anchor, menu, close };
  menu.addEventListener('keydown', onKey);
  document.addEventListener('mousedown', onDown, true);
  document.addEventListener('scroll', onScroll, { capture: true, passive: true });
  window.addEventListener('hashchange', onAway);
  window.addEventListener('resize', onAway);
  anchor.setAttribute('aria-haspopup', 'menu');
  anchor.setAttribute('aria-expanded', 'true');
  buttons[0]?.focus({ preventScroll: true });
  return menu;
}

// A SwitchItem in popupMenu's items turns something on or off and leaves
// the menu open, so its effect on the page behind shows.
/** @typedef {{ label: string, icon: string, on: boolean, onToggle: (on: boolean) => void }} SwitchItem */
/** @param {SwitchItem} it */
function switchItem(it) {
  const b = h('button', { type: 'button', role: 'menuitemcheckbox', tabindex: '-1', 'aria-checked': String(it.on), onclick: () => {
    const on = b.getAttribute('aria-checked') !== 'true';
    b.setAttribute('aria-checked', String(on));
    it.onToggle(on);
  } }, h('span', { html: icons[it.icon] }), it.label, h('span', { class: 'switch', 'aria-hidden': 'true' }, h('i')));
  return b;
}

// spinner: a loading state. Its note (empty on screen at first) sits under
// the spinner without taking room, so slow() can say more without moving it.
export function spinner() {
  const note = h('p', { class: 'loading-note' }, h('span', { class: 'sr-only' }, 'Loading'));
  const el = h('div', { class: 'loading', role: 'status' }, h('div', { class: 'spinner', 'aria-hidden': 'true' }), note);
  return Object.assign(el, { slow: (text = 'Still loading…') => { note.textContent = text; } });
}

// lazyImg loads when near the viewport. priority (the page's main artwork):
// load at once, ahead of the other images.
/** @param {string} src @param {string} [alt] @param {() => void} [onFail] @param {{ priority?: boolean }} [opts] */
export function lazyImg(src, alt = '', onFail, { priority = false } = {}) {
  const img = h('img', { alt, loading: priority ? 'eager' : 'lazy', decoding: 'async', fetchpriority: priority ? 'high' : null });
  img.addEventListener('load', () => img.classList.add('loaded'));
  img.addEventListener('error', () => { img.remove(); onFail && onFail(); });
  img.src = src;
  return img;
}

// linkPopover makes btn open text (an element with popover="auto") as a
// floating box under it, or above it when there's no room, with an arrow
// pointing back at btn. Opening it never moves the page; scrolling or
// resizing closes it. Style the box with .info-text.
let popId = 0;
/** @param {HTMLElement} btn @param {HTMLElement} text */
export function linkPopover(btn, text) {
  text.id ||= `pop-${++popId}`;
  btn.setAttribute('aria-expanded', 'false');
  btn.setAttribute('aria-controls', text.id);
  // Native activation handles taps, repeated clicks and Escape, including
  // clicks on an invoker inside a label. Only descriptive help previews.
  btn.setAttribute('popovertarget', text.id);
  if (text.getAttribute('role') === 'tooltip') {
    btn.setAttribute('aria-describedby', text.id);
    let timer;
    const cancel = () => clearTimeout(timer);
    const show = () => {
      cancel();
      if (text.isConnected && !text.matches(':popover-open')) text.showPopover();
    };
    const leave = () => {
      cancel();
      // Allow the pointer to cross the gap to the help text.
      timer = setTimeout(() => {
        if (text.isConnected && text.matches(':popover-open') && !btn.matches(':focus-visible')) text.hidePopover();
      }, 200);
    };
    btn.addEventListener('pointerenter', e => {
      if (e.pointerType !== 'mouse') return;
      cancel();
      timer = setTimeout(show, 180);
    });
    btn.addEventListener('pointerleave', e => { if (e.pointerType === 'mouse') leave(); });
    text.addEventListener('pointerenter', cancel);
    text.addEventListener('pointerleave', e => { if (e.pointerType === 'mouse') leave(); });
    btn.addEventListener('click', cancel);
    btn.addEventListener('focus', () => { if (btn.matches(':focus-visible')) show(); });
    btn.addEventListener('blur', () => {
      if (!btn.matches(':hover') && !text.matches(':hover')) leave();
    });
  }
  const close = () => text.hidePopover();
  text.addEventListener('toggle', (e) => {
    const open = /** @type {ToggleEvent} */ (e).newState === 'open';
    btn.setAttribute('aria-expanded', String(open));
    btn.classList.toggle('on', open);
    if (open) {
      placePopover(btn, text);
      addEventListener('scroll', close, { capture: true, once: true });
      addEventListener('resize', close, { once: true });
    } else {
      removeEventListener('scroll', close, { capture: true });
      removeEventListener('resize', close);
    }
  });
}

export function placePopover(btn, text) {
  const r = btn.getBoundingClientRect();
  const pad = 12;
  const w = Math.min(text.offsetWidth, innerWidth - pad * 2);
  const left = Math.max(pad, Math.min(r.left + r.width / 2 - w / 2, innerWidth - pad - w));
  const below = r.bottom + 10;
  const fitsBelow = below + text.offsetHeight <= innerHeight - pad;
  text.style.left = `${left}px`;
  text.style.top = `${fitsBelow ? below : Math.max(pad, r.top - 10 - text.offsetHeight)}px`;
  text.style.setProperty('--arrow-x', `${r.left + r.width / 2 - left}px`);
  text.dataset.side = fitsBelow ? 'below' : 'above';
}

export function toggle(checked, onchange, label) {
  const input = h('input', { type: 'checkbox', checked, 'aria-label': label, onchange: (e) => onchange && onchange(e.target.checked) });
  return h('span', { class: 'switch' }, input, h('i'));
}

// ---------- icons (inline SVG, stroke-based) ----------
const svg = (d, fill = false) => `<svg viewBox="0 0 24 24" fill="${fill ? 'currentColor' : 'none'}" stroke="${fill ? 'none' : 'currentColor'}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`;
export const icons = {
  play: svg('<path d="M7 4.5v15a1 1 0 0 0 1.5.86l12.3-7.5a1 1 0 0 0 0-1.72L8.5 3.64A1 1 0 0 0 7 4.5z"/>', true),
  pause: svg('<rect x="6" y="4.5" width="4" height="15" rx="1"/><rect x="14" y="4.5" width="4" height="15" rx="1"/>', true),
  back10: svg('<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/><text x="12" y="15.5" font-size="7.5" text-anchor="middle" fill="currentColor" stroke="none" font-weight="700" font-family="system-ui">10</text>'),
  fwd30: svg('<path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/><text x="12" y="15.5" font-size="7.5" text-anchor="middle" fill="currentColor" stroke="none" font-weight="700" font-family="system-ui">30</text>'),
  volume: svg('<path d="M11 5 6 9H2v6h4l5 4V5z"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M19 5a10 10 0 0 1 0 14"/>'),
  mute: svg('<path d="M11 5 6 9H2v6h4l5 4V5z"/><path d="m22 9-6 6M16 9l6 6"/>'),
  cc: svg('<rect x="2" y="5" width="20" height="14" rx="3"/><path d="M10 10.5a2.5 2.5 0 1 0 0 3M17 10.5a2.5 2.5 0 1 0 0 3"/>'),
  audio: svg('<path d="M3 14v-2a9 9 0 0 1 18 0v2"/><path d="M21 15a2 2 0 0 1-2 2h-1a1 1 0 0 1-1-1v-3a1 1 0 0 1 1-1h3zM3 15a2 2 0 0 0 2 2h1a1 1 0 0 0 1-1v-3a1 1 0 0 0-1-1H3z"/>'),
  gear: svg('<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>'),
  fullscreen: svg('<path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/>'),
  exitfs: svg('<path d="M8 3v3a2 2 0 0 1-2 2H3M21 8h-3a2 2 0 0 1-2-2V3M3 16h3a2 2 0 0 1 2 2v3M16 21v-3a2 2 0 0 1 2-2h3"/>'),
  // lucide "cast"
  cast: svg('<path d="M2 8V6a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6"/><path d="M2 12a9 9 0 0 1 8 8"/><path d="M2 16a5 5 0 0 1 4 4"/><line x1="2" x2="2.01" y1="20" y2="20"/>'),
  pip: svg('<rect x="2" y="4" width="20" height="16" rx="2"/><rect x="12" y="11" width="8" height="6" rx="1" fill="currentColor"/>'),
  next: svg('<path d="M5 4.5v15l10-7.5z" fill="currentColor"/><path d="M19 5v14"/>'),
  tv: svg('<rect x="2" y="7" width="20" height="15" rx="2"/><path d="m17 2-5 5-5-5"/>'),
  stop: svg('<rect x="6" y="6" width="12" height="12" rx="1.5"/>', true),
  blank: svg(''),
  close: svg('<path d="M18 6 6 18M6 6l12 12"/>'),
  copy: svg('<rect x="8" y="8" width="14" height="14" rx="2"/><path d="M4 16a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2"/>'),
  back: svg('<path d="M19 12H5M12 19l-7-7 7-7"/>'),
  check: svg('<path d="M20 6 9 17l-5-5"/>'),
  alert: svg('<path d="M12 5v9M12 19h.01"/>'),
  heart: svg('<path d="M20.8 4.6a5.5 5.5 0 0 0-7.8 0L12 5.7l-1-1.1a5.5 5.5 0 0 0-7.8 7.8l1 1.1L12 21l7.8-7.5 1-1.1a5.5 5.5 0 0 0 0-7.8z"/>'),
  heartFill: svg('<path d="M20.8 4.6a5.5 5.5 0 0 0-7.8 0L12 5.7l-1-1.1a5.5 5.5 0 0 0-7.8 7.8l1 1.1L12 21l7.8-7.5 1-1.1a5.5 5.5 0 0 0 0-7.8z"/>', true),
  search: svg('<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>'),
  textSearch: svg('<path d="M21 6H3M10 12H3M10 18H3"/><circle cx="17" cy="15" r="3"/><path d="m21 19-1.9-1.9"/>'),
  more: svg('<circle cx="12" cy="5" r="1.5" fill="currentColor"/><circle cx="12" cy="12" r="1.5" fill="currentColor"/><circle cx="12" cy="19" r="1.5" fill="currentColor"/>'),
  info: svg('<circle cx="12" cy="12" r="10"/><path d="M12 16v-4M12 8h.01"/>'),
  stats: svg('<path d="M3 3v18h18"/><path d="M7 15l4-4 3 3 5-6"/>'),
  refresh: svg('<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/>'),
  folder: svg('<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>'),
  up: svg('<path d="M12 19V5M5 12l7-7 7 7"/>'),
  user: svg('<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>'),
  keyboard: svg('<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M8 14h8"/>'),
  logout: svg('<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/>'),
  library: svg('<rect x="3" y="3" width="7" height="18" rx="1"/><rect x="14" y="3" width="7" height="18" rx="1"/>'),
  users: svg('<circle cx="9" cy="8" r="4"/><path d="M1 21a8 8 0 0 1 16 0M17 4a4 4 0 0 1 0 8M23 21a8 8 0 0 0-5-7.4"/>'),
  film: svg('<rect x="2" y="3" width="20" height="18" rx="2"/><path d="M7 3v18M17 3v18M2 8h5M17 8h5M2 16h5M17 16h5M2 12h20"/>'),
  sliders: svg('<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>'),
  // lucide "monitor-play"
  screenPlay: svg('<path d="M15.033 9.44a.647.647 0 0 1 0 1.12l-4.065 2.352a.645.645 0 0 1-.968-.56V7.648a.645.645 0 0 1 .967-.56z"/><path d="M12 17v4M8 21h8"/><rect x="2" y="3" width="20" height="14" rx="2"/>'),
  devices: svg('<rect x="2" y="4" width="14" height="11" rx="2"/><rect x="17" y="8" width="5" height="12" rx="1"/><path d="M6 19h6"/>'),
  log: svg('<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h8M8 9h2"/>'),
  cpu: svg('<rect x="5" y="5" width="14" height="14" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>'),
  broadcast: svg('<circle cx="12" cy="12" r="2"/><path d="M16.2 7.8a6 6 0 0 1 0 8.4M7.8 16.2a6 6 0 0 1 0-8.4M19 5a10 10 0 0 1 0 14M5 19A10 10 0 0 1 5 5"/>'),
  history: svg('<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5M12 7v5l4 2"/>'),
  plus: svg('<path d="M12 5v14M5 12h14"/>'),
  minus: svg('<path d="M5 12h14"/>'),
  star: svg('<path d="M12 2.5l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.3l-5.9 3.3 1.3-6.6-4.9-4.6 6.6-.8z"/>', true),
  alertCircle: svg('<circle cx="12" cy="12" r="9"/><path d="M12 7.5v5.5M12 16.5h.01"/>'),
  trash: svg('<path d="M3 6h18M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/>'),
  edit: svg('<path d="M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>'),
  chevL: svg('<path d="m15 18-6-6 6-6"/>'),
  chevR: svg('<path d="m9 18 6-6-6-6"/>'),
  eye: svg('<path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8S1 12 1 12z"/><circle cx="12" cy="12" r="3"/>'),
  eyeOff: svg('<path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/><path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/><path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/><path d="m2 2 20 20"/>'),
  globe: svg('<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>'),
  link: svg('<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>'),
  drive: svg('<rect x="2" y="13" width="20" height="8" rx="2"/><path d="M5 13 7.5 4h9L19 13"/><path d="M6 17h.01M10 17h.01"/>'),
  archive: svg('<rect x="2" y="3" width="20" height="5" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8M10 12h4"/>'),
  bookmark: svg('<path d="M19 21l-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z"/>'),
  bookmarkFill: svg('<path d="M19 21l-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z" fill="currentColor"/>'),
  alertTriangle: svg('<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4M12 17h.01"/>'),
  sortAsc: svg('<path d="m3 8 4-4 4 4M7 4v16M11 12h4M11 16h7M11 20h10"/>'),
  sortDesc: svg('<path d="m3 16 4 4 4-4M7 20V4M11 4h10M11 8h7M11 12h4"/>'),
  download: svg('<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3"/>'),
  shuffle: svg('<path d="M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5"/>'),
  grip: svg('<circle cx="9" cy="6" r="1.4"/><circle cx="15" cy="6" r="1.4"/><circle cx="9" cy="12" r="1.4"/><circle cx="15" cy="12" r="1.4"/><circle cx="9" cy="18" r="1.4"/><circle cx="15" cy="18" r="1.4"/>', true),
  listPlus: svg('<path d="M3 6h12M3 12h12M3 18h7M18 14v6M15 17h6"/>'),
};
