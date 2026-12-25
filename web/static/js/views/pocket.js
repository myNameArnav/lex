import { episodeArt, protectedEpisode, revealButton, episodeLabel, streamName } from '../spoilers.js';
// Pocket: a phone view that only picks what to play. Playing hands a signed
// link for the original file to a media player app (mpv, VLC, ...), which
// decodes everything itself: no transcoding, remuxing or browser player.
// Routes live under #/pocket; app.js hands the whole page over to start().

import { prefs } from '../prefs.js';
import { h, clear, icons, toast, spinner, emptyState, popupMenu, fmtTime, fmtBytes, resLabel, langName, fmtEpisode, datedEpisode, fmtAirDate, timeLeft, toggle, plural, debounce, run } from '../ui.js';
import { connectionButton } from '../connection.js';
import { libraryPage, pageSize } from '../pocket-library.js';
import { startShuffle, shuffleAround, shuffleHref } from '../pocket-shuffle.js';
import { transition } from '../motion.js';
import { api, img } from '../api.js';
import { downloadFile } from '../download.js';
import { detectPlatform, playIntent, linkNote } from '../play-links.js';

/** @typedef {import('../../../types/api.gen').Item} Item */
/** @typedef {import('../../../types/api.gen').fileView} FileView */
/** @typedef {import('../../../types/api.gen').Stream} Stream */

const MODE_KEY = 'lex.pocket';

const platform = detectPlatform(navigator.userAgent, navigator.maxTouchPoints);

// Pocket mode is remembered per browser: app.js opens it at #/.
function setPreferred(on) { try { localStorage.setItem(MODE_KEY, on ? '1' : '0'); } catch {} }

let root, main, ctxToken = 0;
let tv = false; // this viewer may play on the TVs of the server's network
// Each Pocket history entry keeps its position (state.pk: 0 for the page
// Pocket opened on, the one before plus one for the rest), so Back steps back
// only to a Pocket page and never out of lex.
const depth = () => (typeof history.state?.pk === 'number' ? history.state.pk : 0);
let lastDepth = 0;
// Positions are indexed by history entry so two visits to the same title
// can return to different rows. New branches discard forward positions.
const positions = new Map();
function rememberPosition() {
  positions.set(lastDepth, scrollY);
}
function discardForward() {
  for (const key of positions.keys()) if (key > lastDepth) positions.delete(key);
}
function markDepth() {
  if (typeof history.state?.pk !== 'number') {
    discardForward();
    try { history.replaceState({ ...history.state, pk: lastDepth + 1 }, ''); } catch {}
  }
  lastDepth = depth();
}

/** @param {HTMLElement} app @param {{ serverName: string, caps?: { playOnTv?: boolean } }} state */
export function start(app, state) {
  tv = !!state.caps?.playOnTv;
  setPreferred(true);
  lastDepth = 0;
  positions.clear();
  document.documentElement.classList.add('pocket-mode');
  root = clear(app);
  const search = h('input', { type: 'search', placeholder: 'Search', 'aria-label': 'Search movies & shows', enterkeyhint: 'search', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' });
  const searchChanged = debounce(() => {
    const q = search.value.trim();
    const url = q ? `#/pocket/search?q=${encodeURIComponent(q)}` : '#/pocket';
    if (location.hash.startsWith('#/pocket/search')) {
      history.replaceState(history.state, '', url);
      positions.delete(lastDepth);
    } else {
      rememberPosition();
      discardForward();
      history.pushState({ pk: depth() + 1 }, '', url);
      lastDepth = depth();
    }
    render();
  }, 300);
  search.addEventListener('input', searchChanged);
  search.addEventListener('keydown', (e) => { if (e.key === 'Enter') search.blur(); });
  const full = h('button', { class: 'pk-full', type: 'button', onclick: leave }, 'Full app');
  const top = h('header', { class: 'pk-top' },
    h('a', { class: 'pk-logo', href: '#/pocket', 'aria-label': `${state.serverName} home` }, h('img', { src: '/favicon.svg', alt: '', width: 26, height: 26 })),
    h('div', { class: 'pk-search', role: 'search' }, h('span', { html: icons.search }), search),
    connectionButton(), full);
  main = h('main', { id: 'main', class: 'pk-main' });
  root.append(top, main);
  window.onhashchange = (event) => {
    if (!location.hash.startsWith('#/pocket')) { location.reload(); return; }
    searchChanged.cancel();
    rememberPosition();
    const from = lastDepth;
    markDepth();
    search.value = parse().query.get('q') || '';
    const samePage = new URL(event.oldURL).hash.split('?')[0] === location.hash.split('?')[0];
    render(samePage ? '' : lastDepth > from ? 'forward' : lastDepth < from ? 'back' : '');
  };
  window.onpopstate = null;
  document.addEventListener('visibilitychange', refresh);
  try { history.replaceState({ ...history.state, pk: 0 }, ''); } catch {}
  const q = new URLSearchParams(location.hash.split('?')[1] || '').get('q');
  if (q) search.value = q;
  render();
}

function leave() {
  setPreferred(false);
  location.hash = '#/';
  location.reload();
}

function parse() {
  const raw = location.hash.replace(/^#\/pocket\/?/, '');
  const [path, qs] = raw.split('?');
  return { parts: path.split('/').filter(Boolean), query: new URLSearchParams(qs || '') };
}

function loadView(token) {
  const { parts, query } = parse();
  if (parts[0] === 'item') return itemView(+parts[1], token, query);
  if (parts[0] === 'lib') return libView(+parts[1], query);
  if (parts[0] === 'search') return searchView(query.get('q') || '');
  return homeView();
}

// Pages that update themselves, keeping what the viewer chose on them (the
// version, revealed episodes). The others are loaded again and swapped in.
/** @type {WeakMap<Element, (current: () => boolean) => Promise<void>>} */
const refreshers = new WeakMap();

// Coming back from the player app: resume points and watched marks moved on.
async function refresh() {
  const view = main.firstElementChild, token = ctxToken;
  if (document.hidden || !view) return;
  const current = () => token === ctxToken && main.firstElementChild === view;
  try {
    const own = refreshers.get(view);
    if (own) { await own(current); return; }
    const next = await loadView(token);
    if (!current() || next.isEqualNode(view)) return;
    const y = scrollY;
    main.replaceChildren(next);
    centerTab();
    window.scrollTo(0, y);
  } catch {} // Keep the page as it was: the connection may still be waking up.
}

// A show with many seasons opens on one whose tab may be out of sight.
function centerTab() {
  const tab = /** @type {HTMLElement | null} */ (main.querySelector('.pk-seg[aria-selected=true]'));
  const bar = tab?.parentElement;
  if (bar) bar.scrollLeft = tab.offsetLeft - bar.offsetLeft - (bar.clientWidth - tab.offsetWidth) / 2;
}

// Only history navigation supplies a direction. Initial load, search
// refinements and retries replace the content in place.
async function render(dir = '') {
  const token = ++ctxToken;
  const restoreY = positions.get(lastDepth) || 0;
  const spin = setTimeout(() => { if (token === ctxToken) clear(main).appendChild(spinner()); }, 150);
  let view;
  try {
    view = await loadView(token);
  } catch (e) {
    view = emptyState({ title: 'Couldn’t load this', text: e.message, alert: true, actions: [h('button', { class: 'btn primary', onclick: () => render() }, 'Try again')] });
  }
  clearTimeout(spin);
  if (token !== ctxToken) return;
  const swap = () => {
    if (token !== ctxToken) return;
    main.replaceChildren(view);
    centerTab();
    window.scrollTo(0, restoreY);
  };
  if (dir) transition(swap, { dir });
  else swap();
}

// ---------- lists ----------

/** One title as a tappable row: thumbnail, title, a line of detail, progress. */
function row(/** @type {Item} */ it, { wide = false, revealed = false } = {}) {
  const ud = it.userData;
  const dur = it.duration || (it.runtime || 0) * 60;
  const pct = ud && ud.position > 0 && dur ? Math.min(100, (ud.position / dur) * 100) : 0;
  const hidden = !revealed && protectedEpisode(it);
  const episodeTitle = datedEpisode(it) ? fmtEpisode(it) : `Episode ${it.episode}${it.episodeEnd ? '–' + it.episodeEnd : ''}`;
  const title = it.kind === 'episode' && it.showTitle ? it.showTitle : hidden ? episodeTitle : it.title;
  const sub = hidden && !it.showTitle ? [datedEpisode(it) ? '' : fmtAirDate(it.premiere), dur ? Math.round(dur / 60) + ' min' : ''].filter(Boolean).join(' · ')
    : it.kind === 'episode' ? episodeLabel(it)
    : it.kind === 'show' ? [it.year, it.childCount ? plural(it.childCount, 'episode') : ''].filter(Boolean).join(' · ')
    : [it.year, it.runtime ? `${it.runtime} min` : ''].filter(Boolean).join(' · ');
  const left = pct ? timeLeft(ud.position, dur) : '';
  const thumb = hidden ? episodeArt(it, wide && it.showId ? img({ id: it.showId }, 'series', 240) : '') : h('img', { class: wide ? 'pk-thumb wide' : 'pk-thumb', src: img(it, wide ? 'thumb' : 'poster', wide ? 240 : 120), alt: '', loading: 'lazy', onerror: (e) => { e.target.style.visibility = 'hidden'; } });
  return h('a', { class: 'pk-row', href: `#/pocket/item/${it.id}` },
    h('div', { class: 'pk-thumb-wrap' + (wide ? ' wide' : '') }, thumb, pct ? h('div', { class: 'pk-bar' }, h('i', { style: { width: pct + '%' } })) : null),
    h('div', { class: 'pk-row-text' },
      h('div', { class: 'pk-row-title' }, title),
      sub ? h('div', { class: 'pk-row-sub' }, sub) : null,
      left || ud?.played ? h('div', { class: 'pk-row-meta' }, ud?.played ? h('span', { class: 'pk-watched', html: icons.check }) : null, ud?.played ? 'Watched' : left) : null),
    h('span', { class: 'pk-chev', html: icons.chevR }));
}

function section(title, items, opts) {
  if (!items?.length) return null;
  return h('section', { class: 'pk-section' }, h('h2', null, title), h('div', { class: 'pk-list' }, ...items.map((it) => row(it, opts))));
}

async function homeView() {
  const [home, libs] = await Promise.all([api('/api/home'), api('/api/libraries')]);
  const byId = new Map(home.rows.map((r) => [r.id, r]));
  const out = h('div', null);
  out.append(h('h1', { class: 'sr-only' }, 'Home'), h('nav', { class: 'pk-chips', 'aria-label': 'Libraries' }, ...libs.map((l) => h('a', { class: 'pk-chip', href: `#/pocket/lib/${l.id}` }, l.name))));
  const cont = [...(byId.get('continue')?.items || []), ...(byId.get('nextup')?.items || [])].filter(Boolean);
  out.append(...[
    section('Continue watching', cont.slice(0, 12), { wide: true }),
    section('Watchlist', (byId.get('watchlist')?.items || []).filter(Boolean).slice(0, 10)),
    ...home.rows.filter((r) => r.id.startsWith('lib-')).map((r) => section(r.title.replace('Recently Added in ', 'New in '), r.items.filter(Boolean).slice(0, 8))),
  ].filter(Boolean));
  if (out.childElementCount === 2) out.append(emptyState({ level: 'h2', title: 'Nothing here yet', text: 'Add a library in the full app.' }));
  else out.append(h('label', { class: 'pk-setting' },
    h('span', null, 'Hide spoilers', h('span', { class: 'muted small' }, 'Unwatched episodes of every show')),
    toggle(prefs.get('hideSpoilers'), (on) => { prefs.set('hideSpoilers', on); rememberPosition(); render(); }, 'Hide spoilers')));
  return out;
}

async function libView(id, query) {
  const { page, sort, path, href, offset } = libraryPage(id, query);
  const [libs, r] = await Promise.all([api('/api/libraries'), api(path)]);
  const lib = libs.find((l) => l.id === id);
  const pages = Math.ceil(r.total / pageSize);
  const pager = () => pages > 1 || page > 1 ? h('nav', { class: 'pk-pager', 'aria-label': 'Library pages' },
    page > 1 ? h('a', { class: 'btn', href: href(Math.max(1, Math.min(page - 1, pages))) }, 'Previous') : h('span'),
    h('span', { class: 'muted small' }, page > pages ? 'Page unavailable' : `${offset + 1}–${offset + r.items.length} of ${r.total}`),
    page < pages ? h('a', { class: 'btn', href: href(page + 1) }, 'Next') : h('span')) : null;
  const tab = (s, label) => h('a', { class: 'pk-seg' + (s === sort ? ' on' : ''), href: `#/pocket/lib/${id}?sort=${s}`, 'aria-current': s === sort ? 'true' : null }, label);
  return h('div', null,
    h('div', { class: 'pk-head' }, backLink('#/pocket'), h('h1', null, lib?.name || 'Library')),
    h('div', { class: 'pk-segs' }, tab('added', 'Newest'), tab('title', 'A–Z')),
    pager(),
    h('div', { class: 'pk-list' }, ...r.items.filter(Boolean).map((it) => row(it))),
    r.items.length > 8 ? pager() : null);
}

async function searchView(q) {
  if (!q) return homeView();
  const r = await api(`/api/search?q=${encodeURIComponent(q)}`);
  const out = h('div', null, h('h1', { class: 'pk-sr' }, `Results for ${q}`),
    ...[section('Movies', r.movies.filter(Boolean)), section('Shows', r.shows.filter(Boolean)), section('Episodes', r.episodes.filter(Boolean), { wide: true })].filter(Boolean));
  if (out.childElementCount === 1) out.append(emptyState({ title: 'No matches', text: `Nothing matches “${q}”.` }));
  return out;
}

function backLink(href) {
  return h('a', { class: 'pk-back', href, 'aria-label': 'Back', onclick: (e) => {
    if (depth() > 0) { e.preventDefault(); history.back(); }
  }, html: icons.back });
}

// ---------- a show or season ----------

async function itemView(id, token, query) {
  const d = await api(`/api/items/${id}`);
  const it = d.item;
  if (it.kind === 'show' || it.kind === 'season') return showView(d, token);
  return playView(d, query.has('shuffle') ? shuffleAround(it.id) : null);
}

// Draws a random order and opens its first episode, ready to play.
/** @param {Item} it a show or a season */
function shuffleButton(it, label) {
  return h('button', { class: 'btn', type: 'button', onclick: async (e) => {
    const token = ctxToken;
    await run(e.currentTarget, async () => {
      const first = startShuffle(await api(`/api/items/${it.id}/shuffle`), fmtEpisode);
      if (token !== ctxToken) return;
      if (first) location.hash = first;
      else toast('Nothing to shuffle yet');
    });
  } }, h('span', { html: icons.shuffle }), ` ${label}`);
}

async function showView(d, token) {
  const it = d.item;
  const detail = it.kind === 'season' && d.show ? await api(`/api/items/${d.show.id}`) : d;
  const show = detail.item;
  const list = ((show.kind === 'show' && detail.children) || []).filter(Boolean);
  const want = it.kind === 'season' ? it.id : +(new URLSearchParams(location.hash.split('?')[1] || '').get('season') || 0);
  // The season with the next unwatched episode, else the first.
  let cur = list.find((s) => s.id === want) || list.find((s) => (s.unplayedCount || 0) > 0 && s.season > 0) || list[0];
  const eps = h('div', { class: 'pk-list' });
  const tabs = h('div', { class: 'pk-segs scroll', role: 'tablist' });
  const seasonName = (s) => (s.season === 0 ? 'Specials' : `Season ${s.season}`);
  const shuffles = h('div', { class: 'pk-shuffle' });
  let currentEpisodes = [];
  const revealed = new Set();
  const redraw = () => eps.replaceChildren(...currentEpisodes.map(e => seasonRow(e)));
  const resume = h('div', { class: 'pk-continue' });
  const setResume = (d) => resume.replaceChildren(...[continueLink(d)].filter(Boolean));
  setResume(detail);
  const load = async (s) => {
    if (token !== ctxToken) return;
    cur = s;
    /** @type {HTMLElement[]} */ ([...tabs.children]).forEach((b) => { b.classList.toggle('on', +b.dataset.id === s.id); b.setAttribute('aria-selected', String(+b.dataset.id === s.id)); });
    history.replaceState(history.state, '', `#/pocket/item/${show.id}?season=${s.id}`);
    shuffles.replaceChildren(...[
      show.childCount > 1 ? shuffleButton(show, list.length > 1 ? 'Shuffle all' : 'Shuffle') : null,
      list.length > 1 && s.childCount > 1 ? shuffleButton(s, `Shuffle ${seasonName(s)}`) : null,
    ].filter(Boolean));
    currentEpisodes = [];
    revealed.clear();
    eps.replaceChildren(spinner());
    let children;
    try { children = (await api(`/api/items/${s.id}/children`)).filter(Boolean); }
    catch (err) {
      if (cur === s && token === ctxToken) eps.replaceChildren(emptyState({
        title: 'Couldn’t load episodes', text: err.message, alert: true,
        actions: [h('button', { class: 'btn', onclick: () => load(s) }, 'Try again')],
      }));
      return;
    }
    if (cur !== s || token !== ctxToken) return;
    currentEpisodes = children;
    redraw();
  };
  function seasonRow(e) {
    if (protectedEpisode(e) && !revealed.has(e.id)) {
      const box = h('div', { class: 'pk-protected' }, row({ ...e, showTitle: '' }, { wide: true }),
        revealButton(fmtEpisode(e), () => {
          revealed.add(e.id);
          const next = seasonRow(e);
          box.replaceWith(next);
          next.focus({ preventScroll: true });
        }));
      return box;
    }
    const r = row({ ...e, showTitle: '' }, { wide: true, revealed: revealed.has(e.id) });
    r.querySelector('.pk-row-title').textContent = `${e.episode}. ${e.title}`;
    r.querySelector('.pk-row-sub')?.remove();
    return r;
  }
  for (const s of list) tabs.append(h('button', { class: 'pk-seg', role: 'tab', type: 'button', 'data-id': s.id, onclick: () => load(s) }, seasonName(s)));
  // The list must have its full height before Back restores scroll.
  if (cur) await load(cur);
  const view = h('div', null,
    h('div', { class: 'pk-head' }, backLink('#/pocket'), h('h1', null, show.title)),
    show.overview ? h('p', { class: 'pk-overview' }, show.overview) : null,
    resume, list.length > 1 ? tabs : null, shuffles, eps);
  refreshers.set(view, async (current) => {
    const s = cur;
    const [fresh, children] = await Promise.all([api(`/api/items/${show.id}`), s ? api(`/api/items/${s.id}/children`) : []]);
    if (!current()) return;
    setResume(fresh);
    if (cur !== s) return; // another season was opened meanwhile
    currentEpisodes = children.filter(Boolean);
    redraw();
  });
  return view;
}

// The way back into a show: the page of the episode the viewer is on.
function continueLink({ item: show, nextEpisode: next }) {
  if (!next) return null;
  const left = show.unplayedCount || 0;
  const started = left < show.childCount || next.userData?.position > 0;
  const label = !left && show.childCount > 0 ? 'Watch again from' : started ? 'Continue' : 'Start';
  return h('a', { class: 'btn primary lg pk-go', href: `#/pocket/item/${next.id}` }, h('span', { html: icons.play }), ` ${label} ${fmtEpisode(next)}`);
}

// ---------- play ----------

/** @param {FileView} f */
function fileSummary(f) {
  const v = f.info?.streams.find((s) => s.type === 'video');
  return [
    v ? `${(v.codec || '').toUpperCase()} ${resLabel(v.width, v.height)}${v.hdr ? ' ' + v.hdr : ''}` : '',
    fmtBytes(f.size),
  ].filter(Boolean).join(' · ');
}

/** @param {Stream} s */
function subLabel(s) {
  return [s.language ? langName(s.language) : '', s.title, s.forced ? 'Forced' : ''].filter(Boolean).join(' · ') || `Subtitle ${s.index}`;
}

// Text subtitles in their own files (next to the video, or downloaded): the
// player sees the tracks inside the video, but not these.
const sidecarSubs = (f) => f.subtitles.filter((s) => (s.external || s.downloaded) && !/pgs|dvd_sub|dvb_sub|vobsub/i.test(s.codec || ''));

// shuffle: the episode's neighbors in a shuffled order, instead of the show's.
function playView(d, shuffle = null) {
  const it = d.item;
  const files = (d.files || []).filter(Boolean);
  const back = it.kind === 'episode' && d.show ? `#/pocket/item/${d.show.id}?season=${it.parentId}` : '#/pocket';
  const head = h('div', { class: 'pk-hero' });
  const details = h('div');
  // Redraw metadata alone so Reveal keeps the selected file and resume point.
  let revealed = false;
  function metadata() {
    const hidden = !revealed && protectedEpisode(it);
    const title = it.kind === 'episode' && d.show ? d.show.title : hidden ? fmtEpisode(it) : it.title;
    const sub = hidden ? fmtEpisode(it) : it.kind === 'episode' ? `${fmtEpisode(it)} · ${it.title}` : [it.year, it.runtime ? `${it.runtime} min` : ''].filter(Boolean).join(' · ');
    head.replaceChildren();
    if (!hidden) head.append(h('img', { class: 'pk-hero-img', src: img(it, it.kind === 'episode' ? 'thumb' : 'backdrop', 640), alt: '', onerror: e => e.target.remove() }));
    head.append(h('div', { class: 'pk-hero-text' }, backLink(back), h('h1', null, title), sub ? h('div', { class: 'pk-row-sub' }, sub) : null));
    details.replaceChildren();
    if (hidden) details.append(revealButton(fmtEpisode(it), () => { revealed = true; metadata(); }, 'btn'));
    else if (it.overview) details.append(h('p', { class: 'pk-overview' }, it.overview));
  }
  metadata();
  if (!files.length) return h('div', null, head, details, emptyState({ title: 'No file', text: 'This title has no playable file.', level: 'h2' }));

  let file = files[0];
  const resumePoint = () => (it.userData?.position > 30 ? it.userData.position : 0);
  let resumeAt = resumePoint();
  // Only Android's Play can start the player at a time (playIntent); a
  // shared or copied link starts at 0:00, so elsewhere the note says where
  // the viewer stopped instead of offering Resume.
  const canResume = () => platform === 'android' && resumeAt > 0;
  let fromStart = !canResume();
  // Share a prefetch with taps on the same version. A completed request
  // must leave the pending map so expiry and failed requests can retry.
  const links = new Map(), pending = new Map();
  const getLink = (id) => {
    const cached = links.get(id);
    if (cached && cached.expires * 1000 > Date.now() + 60_000) return cached;
    if (!pending.has(id)) {
      const request = api(`/api/files/${id}/link`, { method: 'POST' })
        .then((result) => { links.set(id, result); return result; })
        .finally(() => pending.delete(id));
      pending.set(id, request);
    }
    return pending.get(id);
  };

  const ready = async () => {
    const selected = file;
    try {
      const { query } = await getLink(selected.id);
      if (file !== selected || !playBtn.isConnected) return null;
      const base = `${location.origin}/api/files/${selected.id}`;
      const video = `${base}/direct/${encodeURIComponent(streamName(it, selected.name))}?${query}`;
      const subtitle = (s) => `${base}/subs/${s.index}${/ass|ssa/i.test(s.codec) ? '.ass' : '.vtt'}?${query}`;
      return { video, subtitle };
    } catch (err) {
      if (file === selected && playBtn.isConnected) toast(err.message, 'error');
      return null;
    }
  };

  const copy = async (text, what) => {
    try { await navigator.clipboard.writeText(text); toast(`${what} copied`); }
    catch { window.prompt(`Copy the ${what.toLowerCase()}:`, text); }
  };

  // One button: Android offers the file to the player apps; iPhone and iPad
  // share it (to VLC, Infuse, ...); a computer copies the link.
  const playBtn = h('button', { class: 'btn primary lg pk-go', type: 'button' });
  playBtn.addEventListener('click', async () => {
    const link = await ready();
    if (!link) return;
    const fullTitle = it.kind === 'episode' ? [d.show?.title, episodeLabel(it)].filter(Boolean).join(' – ') : it.title;
    if (platform === 'android') { location.href = playIntent({ video: link.video, title: fullTitle, start: fromStart ? 0 : resumeAt }); return; }
    if (platform === 'ios' && navigator.share) {
      try { await navigator.share({ title: fullTitle, url: link.video }); } catch (err) { if (err.name !== 'AbortError') toast(err.message, 'error'); }
      return;
    }
    copy(link.video, 'Video link');
  });

  const fields = h('div', { class: 'pk-fields' });
  const note = h('p', { class: 'pk-note' });
  const actions = h('div', { class: 'pk-actions' });
  const build = () => {
    const out = [];
    if (files.length > 1) {
      const sel = h('select', { id: 'pk-file', onchange: (e) => { file = files.find((f) => f.id === +e.target.value) || files[0]; build(); } },
        ...files.map((f) => h('option', { value: f.id, selected: f.id === file.id }, [f.edition, resLabel(f.width, f.height), fmtBytes(f.size)].filter(Boolean).join(' · '))));
      out.push(field('Version', sel, 'pk-file'));
    }
    out.push(h('div', { class: 'pk-file' }, fileSummary(file)));
    if (canResume()) {
      const opt = (v, label) => h('button', { type: 'button', class: 'pk-seg' + (fromStart === v ? ' on' : ''), 'aria-pressed': String(fromStart === v), onclick: () => { fromStart = v; build(); } }, label);
      out.push(h('div', { class: 'pk-segs' }, opt(false, `Resume ${fmtTime(resumeAt)}`), opt(true, 'From start')));
    }
    fields.replaceChildren(...out);
    const from = !fromStart ? ` from ${fmtTime(resumeAt)}` : '';
    playBtn.replaceChildren(h('span', { html: icons.play }), platform === 'other' ? ' Copy video link' : platform === 'ios' ? ' Share' : ` Play${from}`);
    note.textContent = linkNote(platform, resumeAt ? fmtTime(resumeAt) : '');
    const sidecars = sidecarSubs(file);
    const subBtn = sidecars.length ? h('button', { class: 'btn', type: 'button', onclick: async (e) => {
      const btn = e.currentTarget;
      const link = await ready();
      if (!link) return;
      if (sidecars.length === 1) { copy(link.subtitle(sidecars[0]), 'Subtitle link'); return; }
      popupMenu(btn, sidecars.map((s) => ({ label: subLabel(s), onClick: () => copy(link.subtitle(s), 'Subtitle link') })));
    } }, h('span', { html: icons.cc }), ' Subtitle file') : null;
    actions.replaceChildren(...[tvBtn, platform === 'other' ? null : copyBtn, downloadBtn, subBtn, watchedBtn].filter(Boolean));
    Promise.resolve(getLink(file.id)).catch(() => {});
  };

  let played = !!it.userData?.played;
  const watchedBtn = h('button', { class: 'btn', type: 'button' });
  const setWatchedLabel = () => watchedBtn.replaceChildren(h('span', { html: icons.check }), played ? ' Watched' : ' Mark watched');
  setWatchedLabel();
  watchedBtn.onclick = async () => {
    try {
      await api(`/api/items/${it.id}/played`, { method: 'POST', body: { played: !played } });
      played = !played;
      it.userData = { ...it.userData, played };
      setWatchedLabel();
      if (it.kind === 'episode') metadata();
      toast(played ? 'Marked watched' : 'Marked unwatched');
    } catch (err) { toast(err.message, 'error'); }
  };
  const tvBtn = tv ? h('button', { class: 'btn pk-tv', type: 'button', 'aria-haspopup': 'dialog', onclick: async () => (await import('../tv-remote.js')).playOnTV(it, file) }, h('span', { html: icons.tv }), ' Play on TV') : null;
  // For later without a connection: other players open the saved file.
  const downloadBtn = h('button', { class: 'btn', type: 'button', onclick: () => downloadFile(it, file) }, h('span', { html: icons.download }), ' Download');
  const copyBtn = h('button', { class: 'btn', type: 'button', onclick: async () => { const link = await ready(); if (link) copy(link.video, 'Video link'); } }, h('span', { html: icons.link }), ' Copy link');
  build();

  const nav = shuffle ? h('nav', { class: 'pk-prevnext', 'aria-label': 'Shuffled episodes' },
    shuffle.prev ? h('a', { class: 'btn ghost', href: shuffleHref(shuffle.prev.id) }, h('span', { html: icons.chevL }), ` ${shuffle.prev.label}`) : h('span'),
    h('span', { class: 'muted small' }, `Shuffle · ${shuffle.place}`),
    shuffle.next ? h('a', { class: 'btn ghost', href: shuffleHref(shuffle.next.id) }, `${shuffle.next.label} `, h('span', { html: icons.chevR })) : h('span'))
    : it.kind === 'episode' ? h('div', { class: 'pk-prevnext' },
    d.prev ? h('a', { class: 'btn ghost', href: `#/pocket/item/${d.prev.id}` }, h('span', { html: icons.chevL }), ` E${d.prev.episode}`) : h('span'),
    d.next ? h('a', { class: 'btn ghost', href: `#/pocket/item/${d.next.id}` }, `E${d.next.episode} `, h('span', { html: icons.chevR })) : h('span')) : null;
  const body = h('div', { class: 'pk-play' }, fields, playBtn, note, actions, nav, details);
  const view = h('div', null, head, body);
  refreshers.set(view, async (current) => {
    const { userData } = (await api(`/api/items/${it.id}`)).item;
    if (!current()) return;
    it.userData = userData;
    if (played !== !!userData?.played) {
      played = !played;
      setWatchedLabel();
      if (it.kind === 'episode') metadata();
    }
    if (resumeAt === resumePoint()) return;
    // Offer the new point even if the last play was from the start.
    resumeAt = resumePoint();
    fromStart = !canResume();
    build();
  });
  return view;
}

function field(label, control, id) {
  return h('div', { class: 'pk-field' }, h('label', { class: 'pk-label', for: id }, label), control);
}
