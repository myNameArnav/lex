// Pages that are a plain grid of titles: My list (Watchlist and Favorites), a collection, a person.

import { h, lazyImg, emptyState, icons } from '../ui.js';
import { api, castImg } from '../api.js';
import { notFound, focusAfterRoute, refreshSoft } from '../app.js';
import { openPlayer, isPlayerOpen } from '../player-loader.js';
import { posterCard, rove } from './cards.js';
import { playlistsPanel } from './playlists.js';
import { withInk } from '../motion.js';

export const WATCHLIST_HINT = 'Open a movie or show and select the bookmark, or use the More menu beside a poster’s title, to save it for later.';

export const FAVORITES_HINT = 'Open a movie or show and select the heart, or use the More menu beside a poster’s title, to add it to your Favorites.';

// titlesPage: a heading block over a grid of posters (or an empty state).
// kind names what the page is ("Collection") in the count line under the title.
// actions go in a row under the heading.
/** @param {{ kind?: string, title: string, count?: boolean, head?: HTMLElement, actions?: HTMLElement[], items: any[], sub?: (it: any) => string, empty: object }} page */
function titlesPage({ kind, title, count, head, actions, items, sub, empty }) {
  const n = items.length;
  const text = h('div', { style: { minWidth: 0 } },
    h('h1', { class: 'page-title' }, title),
    count !== false ? h('span', { class: 'count' }, [kind, `${n} title${n === 1 ? '' : 's'}`].filter(Boolean).join(' · ')) : null);
  return h('div', { class: 'page' },
    h('div', { class: 'browse-head' }, head || null, text),
    n && actions?.length ? h('div', { class: 'row wrap pl-buttons' }, actions) : null,
    n ? rove(h('div', { class: 'grid' }, items.map((it) => posterCard(it, { sub: sub?.(it) }))), { grid: true, label: title }) : emptyState({ level: 'h2', ...empty }));
}

// My list: the titles you saved for later (Watchlist), your Favorites and
// your Playlists, as tabs. #/watchlist, #/favorites and #/playlists open a
// tab; #/mylist opens the one used last on this device. The lists load
// together so each tab can show its count.
const TAB_KEY = 'lex.mylistTab';
const LISTS = [
  { id: 'watchlist', label: 'Watchlist', path: '/api/watchlist', empty: { title: 'Your Watchlist is empty', text: WATCHLIST_HINT } },
  { id: 'favorites', label: 'Favorites', path: '/api/favorites', empty: { title: 'No favorites yet', text: FAVORITES_HINT } },
  { id: 'playlists', label: 'Playlists', path: '/api/playlists' },
];

/** @param {any} ctx @param {string} [tab] watchlist | favorites | playlists; none for the last one used */
export async function myListView(ctx, tab) {
  if (!LISTS.some((l) => l.id === tab)) {
    try { tab = localStorage.getItem(TAB_KEY) || ''; } catch { tab = ''; }
    if (!LISTS.some((l) => l.id === tab)) tab = 'watchlist';
  } else {
    try { localStorage.setItem(TAB_KEY, tab); } catch { /* private mode: not remembered */ }
  }
  const [wl, fav, pls] = await Promise.all(LISTS.map((l) => api(l.path, { signal: ctx?.signal })));
  const items = { watchlist: wl.items, favorites: fav.items, playlists: pls.playlists };
  const cur = LISTS.find((l) => l.id === tab);
  const list = items[tab];
  return h('div', { class: 'page' },
    h('h1', { class: 'page-title' }, 'My list'),
    // Links, so back and forward step through the tabs; focus stays on the tab.
    // The underline slides from the tab that was open.
    withInk(h('nav', { class: 'tabs', 'aria-label': 'My list', style: { marginTop: '14px' } }, LISTS.map((l) => h('a', {
      href: `#/${l.id}`, class: l.id === tab ? 'active' : null, 'aria-current': l.id === tab ? 'page' : null,
      dataset: { focusKey: `mylist-tab-${l.id}` },
      onclick: (e) => { if (l.id !== tab && !e.ctrlKey && !e.metaKey && !e.shiftKey) focusAfterRoute(`mylist-tab-${l.id}`); },
    }, l.label, h('span', { class: 'tab-count' }, String(items[l.id].length))))), 'mylist', { shape: 'line' }),
    tab === 'playlists' ? playlistsPanel(list)
      : list.length
      ? rove(h('div', { class: 'grid' }, list.map((it) => posterCard(it))), { grid: true, label: cur.label })
      : emptyState({ level: 'h2', ...cur.empty, actions: [h('a', { class: 'btn primary', href: '#/' }, 'Browse titles')] }));
}

export async function collectionView(ctx, id) {
  const r = await api(`/api/collections/${id}`, { signal: ctx.signal });
  // Play all: the movies in the collection's order.
  const playAll = h('button', { class: 'btn primary lg', type: 'button', onclick: () => openPlayer({
    queue: { items: r.items, label: r.collection.name }, onClose: () => { if (!isPlayerOpen()) refreshSoft(); } }) }, h('span', { html: icons.play }), 'Play all');
  return titlesPage({ kind: 'Collection', title: r.collection.name, items: r.items, actions: r.items.length > 1 ? [playAll] : [],
    empty: { title: 'Nothing here', text: 'None of this collection’s movies are in your library any more.' } });
}

export async function personView(ctx, name) {
  if (!name.trim()) return notFound();
  const r = await api(`/api/person?name=${encodeURIComponent(name)}`, { signal: ctx.signal });
  const portrait = h('div', { class: 'ph', 'aria-hidden': 'true' }, r.name.slice(0, 1));
  if (r.image) portrait.replaceChildren(lazyImg(castImg({ id: r.image.itemId, updatedAt: r.image.updatedAt }, r.image.index, 240), '', () => { portrait.textContent = r.name.slice(0, 1); }));
  return titlesPage({ title: r.name, items: r.items, head: h('div', { class: 'person-portrait' }, portrait),
    sub: (it) => [r.roles[it.id], it.year].filter(Boolean).join(' · '),
    empty: { title: 'No titles found', text: `Nothing in your library lists ${r.name}.` } });
}
