// Pocket: a phone view that only picks what to play. Playing hands a signed
// link for the original file to a media player app (mpv, VLC, ...), which
// decodes everything itself: no transcoding, remuxing or browser player.
// Routes live under #/pocket; app.js hands the whole page over to start().

import { h, clear, icons, toast, spinner, emptyState, popupMenu, fmtTime, fmtBytes, resLabel, langName, fmtEpisode, timeLeft, plural, debounce } from '../ui.js';
import { transition } from '../motion.js';
import { api, img } from '../api.js';
import { detectPlatform, playIntent, linkNote } from '../play-links.js';

/** @typedef {import('../../../types/api.gen').Item} Item */
/** @typedef {import('../../../types/api.gen').fileView} FileView */
/** @typedef {import('../../../types/api.gen').Stream} Stream */

const MODE_KEY = 'lex.pocket';

const platform = detectPlatform(navigator.userAgent, navigator.maxTouchPoints);

// Pocket mode is remembered per browser: app.js opens it at #/.
function setPreferred(on) { try { localStorage.setItem(MODE_KEY, on ? '1' : '0'); } catch {} }

let root, main, ctxToken = 0;
// Each Pocket history entry keeps its position (state.pk: 0 for the page
// Pocket opened on, the one before plus one for the rest), so Back steps back
// only to a Pocket page and never out of lex.
const depth = () => (typeof history.state?.pk === 'number' ? history.state.pk : 0);
let lastDepth = 0;
function markDepth() {
  if (typeof history.state?.pk !== 'number') try { history.replaceState({ ...history.state, pk: lastDepth + 1 }, ''); } catch {}
  lastDepth = depth();
}

/** @param {HTMLElement} app @param {{ serverName: string }} state */
export function start(app, state) {
  setPreferred(true);
  document.documentElement.classList.add('pocket-mode');
  root = clear(app);
  const search = h('input', { type: 'search', placeholder: 'Search', 'aria-label': 'Search movies & shows', enterkeyhint: 'search', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' });
  search.addEventListener('input', debounce(() => {
    const q = search.value.trim();
    const url = q ? `#/pocket/search?q=${encodeURIComponent(q)}` : '#/pocket';
    if (location.hash.startsWith('#/pocket/search')) history.replaceState(history.state, '', url); else { history.pushState({ pk: depth() + 1 }, '', url); lastDepth = depth(); }
    render();
  }, 300));
  search.addEventListener('keydown', (e) => { if (e.key === 'Enter') search.blur(); });
  const full = h('button', { class: 'pk-full', type: 'button', onclick: leave }, 'Full app');
  const top = h('header', { class: 'pk-top' },
    h('a', { class: 'pk-logo', href: '#/pocket', 'aria-label': `${state.serverName} home` }, h('img', { src: '/favicon.svg', alt: '', width: 26, height: 26 })),
    h('div', { class: 'pk-search', role: 'search' }, h('span', { html: icons.search }), search),
    full);
  main = h('main', { id: 'main', class: 'pk-main' });
  root.append(top, main);
  window.onhashchange = (event) => {
    if (!location.hash.startsWith('#/pocket')) { location.reload(); return; }
    const from = lastDepth;
    markDepth();
    if (!location.hash.startsWith('#/pocket/search')) search.value = '';
    const samePage = event.oldURL.split('?')[0] === event.newURL.split('?')[0];
    render(samePage ? '' : lastDepth > from ? 'forward' : lastDepth < from ? 'back' : '');
  };
  window.onpopstate = null;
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

// Only history navigation supplies a direction. Initial load, search
// refinements and retries replace the content in place.
async function render(dir = '') {
  const token = ++ctxToken;
  const { parts, query } = parse();
  const spin = setTimeout(() => { if (token === ctxToken) clear(main).appendChild(spinner()); }, 150);
  let view;
  try {
    if (parts[0] === 'item') view = await itemView(+parts[1]);
    else if (parts[0] === 'lib') view = await libView(+parts[1]);
    else if (parts[0] === 'search') view = await searchView(query.get('q') || '');
    else view = await homeView();
  } catch (e) {
    view = emptyState({ title: 'Couldn’t load this', text: e.message, alert: true, actions: [h('button', { class: 'btn primary', onclick: () => render() }, 'Try again')] });
  }
  clearTimeout(spin);
  if (token !== ctxToken) return;
  const swap = () => {
    if (token !== ctxToken) return;
    main.replaceChildren(view);
    window.scrollTo(0, 0);
  };
  if (dir) transition(swap, { dir });
  else swap();
}

// ---------- lists ----------

/** One title as a tappable row: thumbnail, title, a line of detail, progress. */
function row(/** @type {Item} */ it, { wide = false } = {}) {
  const ud = it.userData;
  const dur = it.duration || (it.runtime || 0) * 60;
  const pct = ud && ud.position > 0 && dur ? Math.min(100, (ud.position / dur) * 100) : 0;
  const title = it.kind === 'episode' && it.showTitle ? it.showTitle : it.title;
  const sub = it.kind === 'episode'
    ? `${fmtEpisode(it)} · ${it.title}`
    : it.kind === 'show' ? [it.year, it.childCount ? plural(it.childCount, 'episode') : ''].filter(Boolean).join(' · ')
    : [it.year, it.runtime ? `${it.runtime} min` : ''].filter(Boolean).join(' · ');
  const left = pct ? timeLeft(ud.position, dur) : '';
  const thumb = h('img', { class: wide ? 'pk-thumb wide' : 'pk-thumb', src: img(it, wide ? 'thumb' : 'poster', wide ? 240 : 120), alt: '', loading: 'lazy', onerror: (e) => { e.target.style.visibility = 'hidden'; } });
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
  return out;
}

async function libView(id) {
  const libs = await api('/api/libraries');
  const lib = libs.find((l) => l.id === id);
  const sort = new URLSearchParams(location.hash.split('?')[1] || '').get('sort') === 'title' ? 'title' : 'added';
  const r = await api(`/api/items?library=${id}&sort=${sort}${sort === 'added' ? '&desc=1' : ''}&limit=200`);
  const tab = (s, label) => h('a', { class: 'pk-seg' + (s === sort ? ' on' : ''), href: `#/pocket/lib/${id}?sort=${s}`, 'aria-current': s === sort ? 'true' : null }, label);
  return h('div', null,
    h('div', { class: 'pk-head' }, backLink('#/pocket'), h('h1', null, lib?.name || 'Library')),
    h('div', { class: 'pk-segs' }, tab('added', 'Newest'), tab('title', 'A–Z')),
    h('div', { class: 'pk-list' }, ...r.items.filter(Boolean).map((it) => row(it))),
    r.total > r.items.length ? h('p', { class: 'pk-note' }, `Showing ${r.items.length} of ${r.total}. Search to find the rest.`) : null);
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

async function itemView(id) {
  const d = await api(`/api/items/${id}`);
  const it = d.item;
  if (it.kind === 'show' || it.kind === 'season') return showView(d);
  return playView(d);
}

async function showView(d) {
  const it = d.item;
  const show = it.kind === 'show' ? it : d.show || it;
  const seasons = (it.kind === 'show' ? d.children : null) || (d.show ? (await api(`/api/items/${d.show.id}`)).children : []) || [];
  const list = seasons.filter(Boolean);
  const want = it.kind === 'season' ? it.id : +(new URLSearchParams(location.hash.split('?')[1] || '').get('season') || 0);
  // The season with the next unwatched episode, else the first.
  let cur = list.find((s) => s.id === want) || list.find((s) => (s.unplayedCount || 0) > 0 && s.season > 0) || list[0];
  const eps = h('div', { class: 'pk-list' });
  const tabs = h('div', { class: 'pk-segs scroll', role: 'tablist' });
  const load = async (s) => {
    cur = s;
    /** @type {HTMLElement[]} */ ([...tabs.children]).forEach((b) => { b.classList.toggle('on', +b.dataset.id === s.id); b.setAttribute('aria-selected', String(+b.dataset.id === s.id)); });
    history.replaceState(history.state, '', `#/pocket/item/${show.id}?season=${s.id}`);
    eps.replaceChildren(spinner());
    const children = (await api(`/api/items/${s.id}/children`)).filter(Boolean);
    eps.replaceChildren(...children.map((e) => {
      const r = row({ ...e, showTitle: '' }, { wide: true });
      r.querySelector('.pk-row-title').textContent = `${e.episode}. ${e.title}`;
      r.querySelector('.pk-row-sub')?.remove();
      return r;
    }));
  };
  for (const s of list) tabs.append(h('button', { class: 'pk-seg', role: 'tab', type: 'button', 'data-id': s.id, onclick: () => load(s) }, s.season === 0 ? 'Specials' : `Season ${s.season}`));
  if (cur) load(cur);
  return h('div', null,
    h('div', { class: 'pk-head' }, backLink('#/pocket'), h('h1', null, show.title)),
    show.overview ? h('p', { class: 'pk-overview' }, show.overview) : null,
    list.length > 1 ? tabs : null, eps);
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

async function playView(d) {
  const it = d.item;
  const files = (d.files || []).filter(Boolean);
  const title = it.kind === 'episode' && d.show ? d.show.title : it.title;
  const sub = it.kind === 'episode' ? `${fmtEpisode(it)} · ${it.title}` : [it.year, it.runtime ? `${it.runtime} min` : ''].filter(Boolean).join(' · ');
  const back = it.kind === 'episode' && d.show ? `#/pocket/item/${d.show.id}?season=${it.parentId}` : '#/pocket';
  const head = h('div', { class: 'pk-hero' },
    h('img', { class: 'pk-hero-img', src: img(it, it.kind === 'episode' ? 'thumb' : 'backdrop', 640), alt: '', onerror: (e) => { e.target.remove(); } }),
    h('div', { class: 'pk-hero-text' }, backLink(back), h('h1', null, title), sub ? h('div', { class: 'pk-row-sub' }, sub) : null));
  if (!files.length) return h('div', null, head, emptyState({ title: 'No file', text: 'This title has no playable file.', level: 'h2' }));

  let file = files[0];
  const ud = it.userData;
  const resumeAt = ud && ud.position > 30 && !ud.played ? ud.position : 0;
  // Only Android's Play can start the player at a time (playIntent); a
  // shared or copied link starts at 0:00, so elsewhere the note says where
  // the viewer stopped instead of offering Resume.
  const canResume = platform === 'android' && resumeAt > 0;
  let fromStart = !canResume;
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
      const video = `${base}/direct/${encodeURIComponent(selected.name || 'video.mkv')}?${query}`;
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
    const fullTitle = it.kind === 'episode' ? `${title} – ${sub}` : title;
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
    if (canResume) {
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
    actions.replaceChildren(...[platform === 'other' ? null : copyBtn, subBtn, watchedBtn].filter(Boolean));
    Promise.resolve(getLink(file.id)).catch(() => {});
  };

  let played = !!ud?.played;
  const watchedBtn = h('button', { class: 'btn', type: 'button' });
  const setWatchedLabel = () => watchedBtn.replaceChildren(h('span', { html: icons.check }), played ? ' Watched' : ' Mark watched');
  setWatchedLabel();
  watchedBtn.onclick = async () => {
    try { await api(`/api/items/${it.id}/played`, { method: 'POST', body: { played: !played } }); played = !played; setWatchedLabel(); toast(played ? 'Marked watched' : 'Marked unwatched'); }
    catch (err) { toast(err.message, 'error'); }
  };
  const copyBtn = h('button', { class: 'btn', type: 'button', onclick: async () => { const link = await ready(); if (link) copy(link.video, 'Video link'); } }, h('span', { html: icons.link }), ' Copy link');
  build();

  const nav = it.kind === 'episode' ? h('div', { class: 'pk-prevnext' },
    d.prev ? h('a', { class: 'btn ghost', href: `#/pocket/item/${d.prev.id}` }, h('span', { html: icons.chevL }), ` E${d.prev.episode}`) : h('span'),
    d.next ? h('a', { class: 'btn ghost', href: `#/pocket/item/${d.next.id}` }, `E${d.next.episode} `, h('span', { html: icons.chevR })) : h('span')) : null;
  const body = h('div', { class: 'pk-play' }, ...[fields, playBtn, note, actions, nav,
    it.overview ? h('p', { class: 'pk-overview' }, it.overview) : null].filter(Boolean));
  return h('div', null, head, body);
}

function field(label, control, id) {
  return h('div', { class: 'pk-field' }, h('label', { class: 'pk-label', for: id }, label), control);
}
