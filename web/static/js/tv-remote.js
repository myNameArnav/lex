// Play on TV: the server finds the TVs on its network and plays a title on
// one by itself (internal/api/screens.go). This is the picker that starts it
// and the bar that controls it, in the full app and in Pocket. Nothing here
// has to stay open for the TV to go on.

import { api } from './api.js';
import { play, state } from './app.js';
import { prefs } from './prefs.js';
import { rememberTracks, trackKey, trackPrefs } from './track-memory.js';
import { skipNow } from './tv-skip.js';
import { pickAudio, pickSubtitle } from './player/tracks.js';
import { h, icons, loadStyle, spinner, fmtTime, modal, confirmDialog, linkPopover, popupMenu, run, streamLabel, toast } from './ui.js';

/** @typedef {import('../../types/api.gen').Item} Item */
/** @typedef {import('../../types/api.gen').fileView} FileView */
/** @typedef {import('../../types/api.gen').screenPlayView} Play */
/** @typedef {import('../../types/api.gen').Device} Device */

const POLL = 2000;

// ---------- picking a TV ----------

let opening = false;

/** @param {Item} it @param {FileView} file */
export async function playOnTV(it, file) {
  if (opening) return;
  opening = true;
  // The page may have been open since before the last play, here or on a TV.
  const ud = await api(`/api/items/${it.id}`).then((d) => d.item.userData, () => it.userData);
  opening = false;
  // Watched titles too: finishing one clears its position, so this is from
  // watching it again.
  const resumeAt = ud?.position > 0 ? ud.position : 0;
  let start = resumeAt;
  const seg = resumeAt ? h('div', { class: 'seg tvr-start', role: 'group', 'aria-label': 'Start from' },
    [[resumeAt, `Resume at ${fmtTime(resumeAt)}`], [0, 'From the start']].map(([at, label]) => h('button', {
      type: 'button', class: 'seg-btn', 'aria-pressed': String(at === start), onclick: (e) => {
        start = +at;
        for (const b of seg.children) b.setAttribute('aria-pressed', String(b === e.currentTarget));
      },
    }, label))) : null;
  pickTV({ head: seg, onPick: async (tv) => {
    const tp = trackPrefs(trackKey(it), (k) => prefs.get(k));
    if (!await sendToTV(tv, { itemId: it.id, fileId: file.id, start, subtitle: pickSubtitle(file, pickAudio(file, tp.audioLang), tp), audioLang: tp.audioLang || '', autoplay: !!prefs.get('autoplayNext') })) return false;
    prefs.set('lastTv', { id: tv.id, name: tv.name });
    remote.refresh();
  } });
}

/**
 * sendToTV starts a title on a TV, asking first if that replaces something.
 * false: the answer was no. body: what to play (screenReq); the preferences
 * that aren't about this title are added.
 * @param {{ id: string }} tv @param {Record<string, any>} body
 * @param {{ parent?: HTMLElement }} [options]
 */
export async function sendToTV(tv, body, { parent } = {}) {
  const send = (replace) => api(`/api/screens/${tv.id}/play`, { method: 'POST', body: {
    voiceBoost: !!prefs.get('voiceBoost'), hideSpoilers: !!prefs.get('hideSpoilers'), autoSkipIntro: !!prefs.get('autoSkipIntro'), autoSkipCredits: !!prefs.get('autoSkipCredits'),
    ...body, replace,
  } });
  try {
    await send(false);
  } catch (err) {
    if (err.code !== 'busy') throw err;
    if (!await confirmDialog(`${err.message}. Playing this will replace it.`, 'Play', false, 'Replace what’s on the TV?', parent)) return false;
    await send(true);
  }
  return true;
}

/**
 * pickTV lists the TVs on the server's network. onPick gets the one chosen;
 * if it resolves to false or fails, the list stays open. Over the player
 * (parent) the list closes at once: the player shows how it goes.
 * @param {{ onPick: (tv: Device) => any, head?: HTMLElement | null, parent?: HTMLElement }} options
 */
export function pickTV({ onPick, head = null, parent }) {
  const list = h('div', { class: 'tvr-list', 'aria-live': 'polite' });
  const again = h('button', { class: 'btn', type: 'button', onclick: () => search(true) }, 'Search again');

  /** @param {Device} tv */
  const row = (tv) => h('div', { class: 'tvr-item' },
    h('button', { type: 'button', class: 'tvr-row', onclick: (e) => go(e.currentTarget, tv) },
      h('span', { html: icons.tv, 'aria-hidden': 'true' }),
      h('span', { class: 'tvr-row-text' }, h('span', null, tv.name), h('span', { class: 'tvr-row-sub' }, tv.kind === 'cast' ? 'Google Cast' : tv.added ? 'FCast player, added by address' : 'FCast player'))),
    tv.added && state.me?.isAdmin ? h('button', { type: 'button', class: 'btn icon ghost', title: `Remove ${tv.name}`, 'aria-label': `Remove ${tv.name}`, html: icons.trash, onclick: (e) => remove(e.currentTarget, tv) }) : null);

  /** @param {HTMLButtonElement} btn @param {Device} tv */
  const remove = async (btn, tv) => {
    if (!await confirmDialog(`Everyone on this server stops seeing ${tv.name} here, unless it is found on the network. You can add it again.`, 'Remove', true, `Remove ${tv.name}?`, parent)) return;
    if (!await run(btn, () => api(`/api/admin/screens/${tv.id}`, { method: 'DELETE' }), `Removed ${tv.name}`)) return;
    await search();
    // The question gives the focus back to the button, now gone, as it closes.
    const asking = document.querySelector('dialog.leaving');
    if (asking) await new Promise((r) => asking.addEventListener('close', r, { once: true }));
    again.focus();
  };

  const search = async (fresh = false) => {
    again.disabled = true;
    list.replaceChildren(h('div', { class: 'tvr-wait' }, spinner(), 'Looking for TVs…'));
    try {
      const { screens } = await api(`/api/screens${fresh ? '?fresh=1' : ''}`);
      list.replaceChildren(...(screens.length ? screens.map(row)
        : [h('p', { class: 'tvr-none' }, 'No TVs found. The TV has to be on, on the same network as the server, and have Google Cast or an FCast player.')]));
    } catch (err) {
      list.replaceChildren(h('p', { class: 'tvr-none', role: 'alert' }, err.message));
    } finally {
      again.disabled = false;
    }
  };

  /** @param {HTMLButtonElement} btn @param {Device} tv */
  const go = async (btn, tv) => {
    if (parent) { m.close(); onPick(tv); return; }
    btn.setAttribute('aria-busy', 'true');
    btn.disabled = true;
    try {
      if (await onPick(tv) !== false) m.close();
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      btn.removeAttribute('aria-busy');
      btn.disabled = false;
    }
  };

  const m = modal({ title: 'Play on TV', parent, body: h('div', { class: 'tvr-pick' }, head, list), actions: [
    state.me?.isAdmin ? h('button', { class: 'btn', type: 'button', onclick: (e) => run(e.currentTarget, () => addTV(() => search(), parent)) }, 'Add by address') : null, again] });
  search();
}

// addTV is for a player the search can't reach. Only admins can do it.
/** @param {() => void} added @param {HTMLElement} [parent] */
async function addTV(added, parent) {
  const [{ field, formErrors, submitInline }] = await Promise.all([import('./admin/forms.js'), loadStyle('admin')]);
  const input = h('input', { type: 'text', name: 'tv-address', autocomplete: 'off', autocapitalize: 'off', spellcheck: 'false', maxlength: 15 });
  const errors = formErrors('tv-address-err', [input]);
  const add = h('button', { class: 'btn primary', type: 'submit', form: 'tv-address-form' }, 'Add');
  const onsubmit = async (e) => {
    e.preventDefault();
    errors.reset();
    let name = '';
    if (!await submitInline(add, errors, async () => { ({ name } = await api('/api/admin/screens', { method: 'POST', body: { address: input.value.trim() } })); }, () => `Added ${name}`, () => [input])) return;
    m.close();
    added();
  };
  const m = modal({ title: 'Add a TV by address', parent, body: h('form', { id: 'tv-address-form', class: 'tvr-add', novalidate: true, onsubmit },
    field('IP address of the TV', input, 'For a TV that the search doesn’t find, such as one on another part of your network. It needs a player that speaks FCast version 4, and has to be on. The player or the TV’s network settings show the address.'), errors.err),
  actions: [h('button', { class: 'btn', type: 'button', onclick: () => m.close() }, 'Cancel'), add] });
  input.focus();
}

// ---------- the remote ----------

// One bar per TV that plays something of this user's, at the bottom of the
// page. It asks the server while something plays, and otherwise only when
// the page is opened or looked at again.
const remote = {
  /** @type {Map<string, ReturnType<typeof bar>>} */
  bars: new Map(),
  /** @type {HTMLElement | null} */
  box: null,
  timer: 0,
  asking: false,

  mount() {
    if (this.box) return;
    this.box = h('div', { class: 'tvr-remotes', role: 'region', 'aria-label': 'Playing on TV' });
    document.body.append(this.box);
    new ResizeObserver(() => {
      document.documentElement.style.setProperty('--remote-h', `${this.box.offsetHeight}px`);
    }).observe(this.box);
    document.addEventListener('visibilitychange', () => { if (!document.hidden) this.refresh(); });
    this.refresh();
  },

  async refresh() {
    clearTimeout(this.timer);
    if (this.asking || !this.box) return;
    this.asking = true;
    try {
      const { playing } = await api('/api/screens/playing');
      this.show(playing);
    } catch {
      // The connection notice speaks for a server that's away.
    } finally {
      this.asking = false;
    }
    if (this.bars.size && !document.hidden) this.timer = setTimeout(() => this.refresh(), POLL);
  },

  /** @param {Play[]} playing */
  show(playing) {
    const ids = new Set(playing.map((p) => p.screen.id));
    for (const [id, b] of this.bars) if (!ids.has(id)) this.drop(id, b);
    for (const p of playing) {
      let b = this.bars.get(p.screen.id);
      if (!b) {
        b = bar(p, this);
        this.bars.set(p.screen.id, b);
        this.box.append(b.el);
      }
      b.update(p);
    }
  },

  drop(id, b = this.bars.get(id)) {
    if (!b) return;
    b.end();
    this.bars.delete(id);
  },
};

export const mountRemote = () => remote.mount();
export const refreshRemote = () => remote.refresh();

/** @param {Play} first */
function bar(first, owner) {
  const id = first.screen.id;
  let p = first, at = performance.now(), dragging = false;
  // The button that gets the focus back once the TV has started something.
  /** @type {HTMLElement | null} */
  let held = null;
  /** Commands sent but not answered: polls sent before them are stale. */
  let sent = 0;

  const title = h('a', { class: 'tvr-title' });
  const status = h('div', { class: 'tvr-status', role: 'status' });
  const btn = (icon, label, on) => h('button', { type: 'button', class: 'btn icon ghost', title: label, 'aria-label': label, html: icons[icon], onclick: on });
  const toggle = btn('pause', 'Pause', () => control(p.state === 'paused' ? 'resume' : 'pause'));
  toggle.classList.add('tvr-toggle');
  const back = btn('back10', 'Back 10 seconds', () => seek(now() - 10));
  const fwd = btn('fwd30', 'Forward 30 seconds', () => seek(now() + 30));
  const next = btn('next', 'Next', () => control('next'));
  // One menu for both kinds of track: a phone has no room for two buttons.
  const tracks = btn('cc', '', () => popupMenu(tracks, trackItems()));
  const trackItems = () => {
    /** @type {import('./ui.js').PopupItem[]} */
    const items = [];
    if (p.audio.length > 1) {
      items.push({ note: 'Audio' }, ...p.audio.map((t) => ({ label: streamLabel(t), checked: p.audioTrack === t.index, onClick: () => chooseAudio(t) })));
      // Such a player gets the original file, and another track as a stream.
      if (p.screen.kind === 'fcast' && !p.tracks.length) items.push({ note: 'Only the default track comes with the file’s subtitles' });
    }
    if (p.tracks.length) {
      if (items.length) items.push('-');
      items.push({ note: 'Subtitles' }, { label: 'Off', checked: p.track < 0, onClick: () => control('subtitle', -1) },
        ...p.tracks.map((t) => ({ label: streamLabel(t), checked: p.track === t.index, onClick: () => control('subtitle', t.index),
          disabled: p.unavailable.includes(t.index) ? 'These subtitles are images. Lex can only show them on this TV by converting the video, and transcoding is turned off.' : '' })));
    }
    return items;
  };
  /** @param {import('../../types/api.gen').Stream} t */
  const chooseAudio = (t) => {
    if (t.index === p.audioTrack) return;
    // As in the player: the show goes on in this language, here and there.
    if (t.language) rememberTracks(trackKey({ id: p.itemId, showId: p.showId }), { audioLang: t.language });
    return control('audio', t.index);
  };
  const vol = volume(btn, async (action, value) => { await control(action, value); });
  const stop = btn('stop', 'Stop', () => control('stop'));
  const range = h('input', { type: 'range', class: 'tvr-range', min: 0, step: 1, 'aria-label': 'Position' });
  const cur = h('span', { class: 'tvr-time' }), left = h('span', { class: 'tvr-time' });
  const line = h('div', { class: 'tvr-line' }, cur, range, left);
  // Skip intro, Skip credits, or on to the next title, while it applies.
  const skipLabel = h('span');
  const skip = h('button', { type: 'button', class: 'btn tvr-skip', hidden: true, onclick: () => {
    const s = offered();
    if (s?.next) control('next');
    else if (s) seek(s.to);
  } }, skipLabel, h('span', { html: icons.next }));
  // Back to this page, from where the TV is. Pocket hands titles to other
  // apps, so there is no player to move it to.
  const here = btn('screenPlay', 'Watch here', async () => {
    const t = now(), { itemId, queue } = p;
    // A shuffle or playlist goes on here in the order it had.
    if (await control('stop')) play(itemId, t, queue && [itemId, ...queue]);
  });
  here.classList.add('tvr-here');
  const el = h('section', { class: 'tvr-remote' },
    h('div', { class: 'tvr-info' }, h('div', { class: 'tvr-text' }, title, status), skip, here),
    h('div', { class: 'tvr-buttons' }, back, toggle, fwd, next, tracks, vol.btn, stop), line, vol.pop);

  const now = () => Math.min(p.position + (p.state === 'playing' ? (performance.now() - at) / 1000 : 0), p.duration || Infinity);
  const tick = () => {
    const t = dragging ? +range.value : now();
    if (!dragging) range.value = String(Math.floor(t));
    range.style.setProperty('--at', `${p.duration ? (t / p.duration) * 100 : 0}%`);
    range.setAttribute('aria-valuetext', `${fmtTime(t)} of ${fmtTime(p.duration)}`);
    cur.textContent = fmtTime(t);
    left.textContent = fmtTime(p.duration);
    const s = offered();
    if (s) skipLabel.textContent = s.label;
    if (skip.hidden === !s) return;
    // It goes away once used: the keyboard stays on the remote.
    const had = document.activeElement === skip;
    skip.hidden = !s;
    if (!had || !skip.hidden) return;
    if (!toggle.disabled) return toggle.focus({ preventScroll: true });
    // Firefox leaves the focus on a hidden button.
    skip.blur();
    held = toggle;
  };
  const timer = setInterval(tick, 500);

  range.addEventListener('input', () => { dragging = true; tick(); });
  range.addEventListener('change', () => { dragging = false; seek(+range.value); });

  const seek = (t) => {
    t = Math.max(0, Math.min(t, (p.duration || t + 1) - 1));
    p = { ...p, position: t };
    at = performance.now();
    tick();
    control('seek', t);
  };

  const ready = () => !['failed', 'starting', 'waiting', 'asking'].includes(p.state);
  // What the button beside the title does now. After several titles in a row
  // the TV waits for someone to press it.
  const offered = () => (p.state === 'asking' ? { label: `Play ${p.next}`, to: 0, next: true } : ready() ? skipNow(p, now()) : null);

  const control = async (action, value = 0) => {
    // Shown at once; the answer corrects it.
    if (action === 'next' || action === 'audio') paint({ ...p, position: now(), state: 'starting' });
    if (action === 'pause' || action === 'resume') {
      const t = now();
      paint({ ...p, position: t, state: action === 'pause' ? 'paused' : 'playing' });
    }
    if (action === 'stop') el.inert = true;
    const n = ++sent;
    try {
      const v = await api(`/api/screens/${id}/control`, { method: 'POST', body: { action, value } });
      if (action === 'stop') owner.drop(id);
      else if (n === sent) paint(v);
      return true;
    } catch (err) {
      el.inert = false;
      if (err.status === 404 || action === 'next' || action === 'audio') owner.refresh();
      if (err.status !== 404) toast(err.message, 'error');
      return false;
    }
  };

  /** @param {Play} v */
  const paint = (v) => {
    p = v;
    at = performance.now();
    const failed = p.state === 'failed', on = ready();
    title.textContent = [p.title, p.subtitle].filter(Boolean).join(' · ') || 'Starting…';
    title.href = `#${location.hash.startsWith('#/pocket') ? '/pocket' : ''}/item/${p.itemId}`;
    const tv = p.screen.name;
    const say = failed ? p.error : { starting: `Starting on ${tv}…`, waiting: `Waiting for ${tv}. If it asks, allow Lex.`, buffering: `Buffering on ${tv}`, asking: 'Still watching?', paused: `Paused on ${tv}` }[p.state] || `Playing on ${tv}`;
    if (status.textContent !== say) status.textContent = say;
    el.classList.toggle('failed', failed);
    if (!on && el.contains(document.activeElement)) held = /** @type {HTMLElement} */ (document.activeElement);
    for (const b of [toggle, back, fwd, tracks, vol.btn, range]) b.disabled = !on;
    next.disabled = !on || !p.next;
    if (on && held) {
      if (document.activeElement === document.body || document.activeElement === held) (held === next && next.disabled ? toggle : held).focus({ preventScroll: true });
      held = null;
    }
    here.hidden = failed || location.hash.startsWith('#/pocket');
    here.disabled = !on;
    const paused = p.state === 'paused';
    const label = paused ? 'Play' : 'Pause';
    if (toggle.title !== label) {
      toggle.innerHTML = icons[paused ? 'play' : 'pause'];
      toggle.title = label;
      toggle.setAttribute('aria-label', label);
    }
    // The bar stays for the next title on this TV, so it has to change back.
    const end = failed ? 'Dismiss' : 'Stop';
    if (stop.title !== end) {
      stop.innerHTML = icons[failed ? 'close' : 'stop'];
      stop.title = end;
      stop.setAttribute('aria-label', end);
    }
    // Kept for the last episode, so nothing moves on arriving there.
    next.hidden = !p.showId && !p.next;
    const subs = p.tracks.length > 0, auds = p.audio.length > 1;
    const what = subs && auds ? 'Audio and subtitles' : auds ? 'Audio' : 'Subtitles';
    tracks.hidden = !subs && !auds;
    if (tracks.title !== what) {
      tracks.innerHTML = icons[subs ? 'cc' : 'audio'];
      tracks.title = what;
      tracks.setAttribute('aria-label', what);
    }
    vol.paint(p.volume);
    range.max = String(Math.floor(p.duration || 0));
    tick();
  };
  toggle.title = '';
  paint(first);

  let before = sent;
  return {
    el,
    /** @param {Play} v */
    update(v) {
      // A poll that crossed a command shows the state before it.
      if (before === sent) paint(v);
      before = sent;
    },
    end() { clearInterval(timer); el.remove(); },
  };
}

/**
 * volume is the Volume button and its popover, a mute button and a slider.
 * @param {(icon: string, label: string, on?: () => void) => HTMLButtonElement} button
 * @param {(action: string, value: number) => Promise<void>} control
 */
function volume(button, control) {
  /** @type {import('../../types/api.gen').Volume} */
  let v = { level: 0, muted: false, known: false };
  // Moves of the slider while a command is under way: only the last counts.
  /** @type {number | null} */
  let wanted = null;
  let sending = false, moving = false, silent = false;

  const btn = button('volume', 'Volume');
  const mute = button('volume', 'Mute', async () => {
    show({ ...v, muted: !v.muted });
    await control('mute', v.muted ? 1 : 0);
  });
  const range = h('input', { type: 'range', class: 'tvr-range', min: 0, max: 100, step: 5, 'aria-label': 'Volume', autofocus: true });
  const out = h('span', { class: 'tvr-time' });
  const pop = h('div', { class: 'info-text tvr-volume', popover: 'auto', role: 'group', 'aria-label': 'Volume' }, mute, range, out);
  linkPopover(btn, pop);

  const show = (to) => {
    v = to;
    const quiet = v.muted || (v.known && v.level === 0);
    const text = !v.known ? '' : v.muted ? 'Muted' : `${Math.round(v.level * 100)}%`;
    if (quiet !== silent) btn.innerHTML = mute.innerHTML = icons[quiet ? 'mute' : 'volume'];
    silent = quiet;
    mute.title = v.muted ? 'Unmute' : 'Mute';
    mute.setAttribute('aria-label', mute.title);
    mute.disabled = !v.known;
    const at = Math.round((v.muted ? 0 : v.level) * 100);
    if (!moving) range.value = String(at);
    range.style.setProperty('--at', `${moving ? range.value : at}%`);
    range.setAttribute('aria-valuetext', text || 'Not known yet');
    out.textContent = text;
  };

  range.addEventListener('input', async () => {
    moving = true;
    wanted = +range.value / 100;
    show({ level: wanted, muted: false, known: true });
    if (sending) return;
    sending = true;
    while (wanted != null) {
      const level = wanted;
      wanted = null;
      await control('volume', level);
    }
    sending = false;
  });
  range.addEventListener('change', () => { moving = false; });

  return {
    btn, pop,
    /** @param {Play['volume']} to */
    paint(to) {
      btn.hidden = !to;
      if (!to || btn.disabled) pop.hidePopover?.();
      if (to && !moving && wanted == null) show(to);
    },
  };
}
