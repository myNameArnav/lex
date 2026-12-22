// Play on TV: the server finds the TVs on its network and plays a title on
// one by itself (internal/api/screens.go). This is the picker that starts it
// and the bar that controls it, in the full app and in Pocket. Nothing here
// has to stay open for the TV to go on.

import { api } from './api.js';
import { prefs } from './prefs.js';
import { trackKey, trackPrefs } from './track-memory.js';
import { pickAudio, pickSubtitle } from './player/tracks.js';
import { h, icons, spinner, fmtTime, modal, confirmDialog, popupMenu, run, streamLabel, toast } from './ui.js';

/** @typedef {import('../../types/api.gen').Item} Item */
/** @typedef {import('../../types/api.gen').fileView} FileView */
/** @typedef {import('../../types/api.gen').screenPlayView} Play */
/** @typedef {import('../../types/api.gen').Device} Device */

const POLL = 2000;

// ---------- picking a TV ----------

/** @param {Item} it @param {FileView} file */
export function playOnTV(it, file) {
  const ud = it.userData;
  const resumeAt = ud && ud.position > 0 && !ud.played ? ud.position : 0;
  let start = resumeAt;
  const list = h('div', { class: 'tvr-list', 'aria-live': 'polite' });
  const again = h('button', { class: 'btn', type: 'button', onclick: () => search(true) }, 'Search again');
  const seg = resumeAt ? h('div', { class: 'seg tvr-start', role: 'group', 'aria-label': 'Start from' },
    [[resumeAt, `Resume at ${fmtTime(resumeAt)}`], [0, 'From the start']].map(([at, label]) => h('button', {
      type: 'button', class: 'seg-btn', 'aria-pressed': String(at === start), onclick: (e) => {
        start = +at;
        for (const b of seg.children) b.setAttribute('aria-pressed', String(b === e.currentTarget));
      },
    }, label))) : null;

  /** @param {Device} tv */
  const row = (tv) => h('button', { type: 'button', class: 'tvr-row', onclick: (e) => go(e.currentTarget, tv) },
    h('span', { html: icons.tv, 'aria-hidden': 'true' }),
    h('span', { class: 'tvr-row-text' }, h('span', null, tv.name), h('span', { class: 'tvr-row-sub' }, tv.kind === 'cast' ? 'Google Cast' : 'FCast player')));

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
    const tp = trackPrefs(trackKey(it), (k) => prefs.get(k));
    const body = {
      itemId: it.id, fileId: file.id, start, subtitle: pickSubtitle(file, pickAudio(file, tp.audioLang), tp), audioLang: tp.audioLang || '',
      voiceBoost: !!prefs.get('voiceBoost'), autoplay: !!prefs.get('autoplayNext'), hideSpoilers: !!prefs.get('hideSpoilers'), replace: false,
    };
    btn.setAttribute('aria-busy', 'true');
    btn.disabled = true;
    try {
      const send = () => api(`/api/screens/${tv.id}/play`, { method: 'POST', body });
      try {
        await send();
      } catch (err) {
        if (err.code !== 'busy') throw err;
        if (!await confirmDialog(`${err.message}. Playing this will replace it.`, 'Play', false, 'Replace what’s on the TV?')) return;
        body.replace = true;
        await send();
      }
      m.close();
      remote.refresh();
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      btn.removeAttribute('aria-busy');
      btn.disabled = false;
    }
  };

  const m = modal({ title: 'Play on TV', body: h('div', { class: 'tvr-pick' }, seg, list), actions: [again] });
  search();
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

/** @param {Play} first */
function bar(first, owner) {
  const id = first.screen.id;
  let p = first, at = performance.now(), dragging = false;
  /** Commands sent but not answered: polls sent before them are stale. */
  let sent = 0;

  const title = h('a', { class: 'tvr-title' });
  const status = h('div', { class: 'tvr-status', role: 'status' });
  const btn = (icon, label, on) => h('button', { type: 'button', class: 'btn icon ghost', title: label, 'aria-label': label, html: icons[icon], onclick: on });
  const toggle = btn('pause', 'Pause', () => control(p.state === 'paused' ? 'resume' : 'pause'));
  toggle.classList.add('tvr-toggle');
  const back = btn('back10', 'Back 10 seconds', () => seek(now() - 10));
  const fwd = btn('fwd30', 'Forward 30 seconds', () => seek(now() + 30));
  const cc = btn('cc', 'Subtitles', () => popupMenu(cc, [
    { label: 'Off', icon: p.track < 0 ? 'check' : 'blank', onClick: () => control('subtitle', -1) },
    ...p.tracks.map((t) => ({ label: streamLabel(t), icon: p.track === t.index ? 'check' : 'blank', onClick: () => control('subtitle', t.index) })),
  ]));
  const stop = btn('stop', 'Stop', () => control('stop'));
  const range = h('input', { type: 'range', class: 'tvr-range', min: 0, step: 1, 'aria-label': 'Position' });
  const cur = h('span', { class: 'tvr-time' }), left = h('span', { class: 'tvr-time' });
  const line = h('div', { class: 'tvr-line' }, cur, range, left);
  const el = h('section', { class: 'tvr-remote' },
    h('div', { class: 'tvr-info' }, title, status),
    h('div', { class: 'tvr-buttons' }, back, toggle, fwd, cc, stop), line);

  const now = () => Math.min(p.position + (p.state === 'playing' ? (performance.now() - at) / 1000 : 0), p.duration || Infinity);
  const tick = () => {
    const t = dragging ? +range.value : now();
    if (!dragging) range.value = String(Math.floor(t));
    range.style.setProperty('--at', `${p.duration ? (t / p.duration) * 100 : 0}%`);
    range.setAttribute('aria-valuetext', `${fmtTime(t)} of ${fmtTime(p.duration)}`);
    cur.textContent = fmtTime(t);
    left.textContent = fmtTime(p.duration);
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

  const control = async (action, value = 0) => {
    // Shown at once; the answer corrects it.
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
    } catch (err) {
      el.inert = false;
      if (err.status === 404) owner.refresh();
      else toast(err.message, 'error');
    }
  };

  /** @param {Play} v */
  const paint = (v) => {
    p = v;
    at = performance.now();
    const failed = p.state === 'failed', ready = !failed && p.state !== 'starting' && p.state !== 'waiting';
    title.textContent = [p.title, p.subtitle].filter(Boolean).join(' · ') || 'Starting…';
    title.href = `#${location.hash.startsWith('#/pocket') ? '/pocket' : ''}/item/${p.itemId}`;
    const on = p.screen.name;
    const say = failed ? p.error : { starting: `Starting on ${on}…`, waiting: `Waiting for ${on}. If it asks, allow Lex.`, buffering: `Buffering on ${on}`, paused: `Paused on ${on}` }[p.state] || `Playing on ${on}`;
    if (status.textContent !== say) status.textContent = say;
    el.classList.toggle('failed', failed);
    for (const b of [toggle, back, fwd, cc, range]) b.disabled = !ready;
    const paused = p.state === 'paused';
    const label = paused ? 'Play' : 'Pause';
    if (toggle.title !== label) {
      toggle.innerHTML = icons[paused ? 'play' : 'pause'];
      toggle.title = label;
      toggle.setAttribute('aria-label', label);
    }
    if (failed && stop.title !== 'Dismiss') {
      stop.innerHTML = icons.close;
      stop.title = 'Dismiss';
      stop.setAttribute('aria-label', 'Dismiss');
    }
    cc.hidden = !p.tracks.length;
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
