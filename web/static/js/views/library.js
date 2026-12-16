// A library's page: the title grid with its sorting, filters, letter rail and paging.

import { h, clear, icons, RAIL_LETTERS, letterOffsets, toast, run, emptyState, modal, plural } from '../ui.js';
import { api } from '../api.js';
import { state, loadLibraries, focusAfterRoute, replaceHash, takeEarly } from '../app.js';
import { posterCard, rove } from './cards.js';
import { WATCHLIST_HINT, FAVORITES_HINT } from './lists.js';

// The grid loads this many titles at a time.
const PAGE = 120;

// What the direction button reads for each sort (ascending, descending);
// Random has no direction. Picking one of DESC_FIRST starts descending.
const DIR_LABELS = { title: ['A–Z', 'Z–A'], year: ['Oldest', 'Newest'], added: ['Oldest', 'Newest'], latest: ['Oldest', 'Newest'], rating: ['Lowest', 'Highest'], played: ['Least recent', 'Most recent'] };
const DESC_FIRST = ['added', 'latest', 'rating', 'played', 'year'];
const STATUSES = [['', 'Any status'], ['unplayed', 'Unwatched'], ['played', 'Watched'], ['inprogress', 'In progress'], ['favorite', 'Favorites'], ['watchlist', 'Watchlist']];
const KINDS = [['', 'All'], ['movie', 'Movies'], ['show', 'Shows']];
// Phones show sort and filters behind one button (see filtersSheet).
const phone = () => matchMedia('(max-width: 520px)').matches;

// itemsPath is the /api/items request for one page of the grid.
/** @param {number} id @param {{ sort: string, desc: boolean, filter: string, genre: string, kind: string, seed: number }} opts */
export function itemsPath(id, opts, offset = 0) {
  const p = new URLSearchParams({ library: String(id), sort: opts.sort, limit: String(PAGE), offset: String(offset) });
  if (opts.filter) p.set('filter', opts.filter);
  if (opts.genre) p.set('genre', opts.genre);
  if (opts.kind) p.set('kind', opts.kind);
  if (opts.desc) p.set('desc', '1');
  if (opts.sort === 'random') p.set('seed', String(opts.seed));
  return `/api/items?${p}`;
}

// earlyItemsPath is the first page a library address opens on, when that is
// known before the library list is (boot fetches it alongside /api/me): not
// for a letter (its offset needs the counts), a kind filter or a sort the
// view may change for the library's kind, nor an unseeded shuffle.
/** @param {number} id @param {URLSearchParams} q */
export function earlyItemsPath(id, q) {
  const sort = q.get('sort') || 'title';
  if (q.get('letter') || q.get('kind') || !['title', 'year', 'rating', 'played'].includes(sort)) return null;
  return itemsPath(id, { sort, desc: q.get('desc') === '1', filter: q.get('filter') || '', genre: q.get('genre') || '', kind: '', seed: 0 });
}

// skipOffscreen lets the grid's cards out of view skip rendering (.grid.cv
// in app.css), so a long grid costs about what one screenful does. Card
// height follows the column width, which CSS can't estimate, so --card-h is
// measured from a card in view whenever the grid resizes. Call the function
// it returns when the view is ready: skipping starts two frames later, after
// the router has shown the view and restored its scroll, so every card the
// view loaded (all of them when Back restores a scrolled grid) has been laid
// out once and its real size remembered, and the restored scroll stays where
// it was. A new width (a rotated phone) makes every remembered size wrong,
// so skipping pauses for two frames while the cards are laid out again.
function skipOffscreen(ctx, grid) {
  let lastH = 0, lastW = 0, on = false, timer = 0;
  const skipSoon = () => {
    cancelAnimationFrame(timer);
    timer = requestAnimationFrame(() => { timer = requestAnimationFrame(() => { if (ctx.isCurrent() && on) grid.classList.add('cv'); }); });
  };
  const measure = (/** @type {ResizeObserverEntry[]} */ entries) => {
    const w = Math.round(entries[0].contentRect.width);
    if (w !== lastW) {
      if (lastW && on) { grid.classList.remove('cv'); skipSoon(); }
      lastW = w;
    }
    const cards = grid.children;
    if (!cards.length) return;
    // The first card whose bottom is in view (rows go down the page).
    let lo = 0, hi = cards.length - 1;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (cards[mid].getBoundingClientRect().bottom < 0) lo = mid + 1; else hi = mid;
    }
    const hgt = Math.round(cards[lo].getBoundingClientRect().height);
    if (hgt && hgt !== lastH) grid.style.setProperty('--card-h', `${(lastH = hgt)}px`);
  };
  const ro = new ResizeObserver(measure);
  ro.observe(grid);
  ctx.onLeave(() => { ro.disconnect(); cancelAnimationFrame(timer); });
  return () => { on = true; skipSoon(); };
}

export async function libraryView(ctx, id) {
  const lib = state.libraries.find((l) => l.id === id) || (await loadLibraries(), state.libraries.find((l) => l.id === id));
  if (!lib) return emptyState({ title: 'Library not found', text: 'It may have been removed.', actions: [h('a', { class: 'btn primary', href: '#/' }, 'Go home')] });
  const q = ctx.query;
  const mixed = lib.kind === 'mixed';
  const opts = { sort: q.get('sort') || 'title', desc: q.get('desc') === '1', filter: q.get('filter') || '', genre: q.get('genre') || '',
    kind: mixed && ['movie', 'show'].includes(q.get('kind')) ? q.get('kind') : '', letter: q.get('letter') || '', seed: 0 };
  // A seed the server can't read as an integer is replaced below.
  if (Number.isSafeInteger(+q.get('seed'))) opts.seed = +q.get('seed');
  // Movies have no episodes and shows sort by their newest episode, so each
  // offers the one "newest" order that means something for it (a Mixed
  // library filtered to one kind too).
  const onlyMovies = lib.kind === 'movies' || opts.kind === 'movie', onlyShows = lib.kind === 'shows' || opts.kind === 'show';
  const sorts = [['title', 'Title'], ['year', 'Year'],
    ...(!onlyShows ? [['added', 'Date added']] : []), ...(!onlyMovies ? [['latest', 'Latest episode']] : []),
    ['rating', 'Rating'], ['played', 'Recently watched'], ['random', 'Random']];
  let fixSort = false;
  if (onlyMovies && opts.sort === 'latest') { opts.sort = 'added'; fixSort = true; }
  if (onlyShows && opts.sort === 'added') { opts.sort = 'latest'; fixSort = true; }
  // The A–Z rail is for title order; a letter elsewhere is dropped.
  const rail = opts.sort === 'title';
  if (opts.letter && (!rail || !RAIL_LETTERS.includes(opts.letter))) { opts.letter = ''; fixSort = true; }
  const dirLabel = DIR_LABELS[opts.sort];
  // Random order is seeded (and the seed kept in the address), so paging and
  // Back show the same shuffle.
  const newSeed = () => 1 + Math.floor(Math.random() * 1e9);
  const hashFor = (n) => {
    const p = new URLSearchParams();
    if (n.sort !== 'title') p.set('sort', n.sort);
    if (n.desc && n.sort !== 'random') p.set('desc', '1');
    if (n.filter) p.set('filter', n.filter);
    if (n.genre) p.set('genre', n.genre);
    if (n.kind) p.set('kind', n.kind);
    if (n.sort === 'random' && n.seed) p.set('seed', n.seed);
    if (n.sort === 'title' && n.letter) p.set('letter', n.letter);
    return `#/library/${id}${p.toString() ? '?' + p : ''}`;
  };
  if (opts.sort === 'random' && !opts.seed) {
    opts.seed = newSeed();
    fixSort = true;
  }
  if (fixSort && ctx.isCurrent()) replaceHash(hashFor(opts));
  // key: the control to focus once the re-rendered view is in.
  const setQ = (patch, key) => {
    focusAfterRoute(key);
    location.hash = hashFor({ ...opts, ...patch });
  };
  // The filters the grid, Random and the letter counts all go by.
  const filterParams = (p, { filter, genre, kind } = opts) => {
    if (filter) p.set('filter', filter);
    if (genre) p.set('genre', genre);
    if (kind) p.set('kind', kind);
    return p;
  };
  // Without a letter the grid starts at the top, so its first page needn't
  // wait for the counts: all three requests go out together (boot may have
  // sent it already).
  let firstPage = opts.letter ? null : takeEarly(itemsPath(id, opts));
  firstPage?.catch(() => {}); // load() below handles its error
  // Letter counts come with the view, so the rail is complete when it
  // first shows; without them it is left out rather than shown wrong.
  const [genres, counts] = await Promise.all([
    api(`/api/genres?library=${id}`).catch(() => []),
    rail ? api(`/api/letters?${filterParams(new URLSearchParams({ library: id }))}`).catch(() => null) : null,
  ]);
  const offsets = counts && letterOffsets(counts, opts.desc);
  // Where the grid starts: the chosen letter's first title, or the next one.
  // With none at or after it (the filters changed), from the top.
  let start = (opts.letter && offsets?.[opts.letter]) || 0;
  if (start && start >= Object.values(counts).reduce((a, b) => a + b, 0)) {
    start = 0;
    opts.letter = '';
    if (ctx.isCurrent()) replaceHash(hashFor(opts));
  }
  const sel = (label, key, value, options, on) => h('select', { class: `${key} tb-full`, 'aria-label': label, dataset: { focusKey: key }, onchange: (e) => on(e.target.value) }, options.map(([v, l]) => h('option', { value: v, selected: v === value }, l)));
  const count = h('span', { class: 'count' });
  const grid = rove(h('div', { class: 'grid' }), { grid: true, label: lib.name });
  const startSkipping = skipOffscreen(ctx, grid);
  const sentinel = h('div', { style: { height: '40px' } });
  const random = h('button', { class: 'btn sm', title: 'Open a random title', disabled: true, onclick: async (e) => {
    await run(e.currentTarget, async () => {
      const p = filterParams(new URLSearchParams({ library: id, sort: 'random', limit: '1' }));
      const r = await api(`/api/items?${p}`);
      if (r.items[0]) location.hash = `#/item/${r.items[0].id}`;
      else toast('No titles match these filters');
    });
    // run() re-enables the button.
    random.disabled = total === 0;
  } }, h('span', { html: icons.shuffle }), 'Random');
  // Mixed libraries: All / Movies / Shows, as pressed buttons so all three
  // are always in view.
  const kindSeg = mixed ? h('div', { class: 'seg tb-full', role: 'group', 'aria-label': 'Movies or shows' },
    KINDS.map(([v, l]) => h('button', { type: 'button', class: 'seg-btn', 'aria-pressed': String(opts.kind === v),
      dataset: { focusKey: `kind-${v || 'all'}` }, onclick: () => { if (opts.kind !== v) setQ({ kind: v }, `kind-${v || 'all'}`); } }, l))) : null;
  // The A–Z rail: links, so each letter is an address Back returns to.
  // Letters with no titles under the current filters are dimmed.
  // Under RAIL_MIN titles the whole list is a short scroll: no rail.
  const RAIL_MIN = 40;
  const azRail = offsets && Object.values(counts).reduce((a, b) => a + b, 0) >= RAIL_MIN ? h('nav', { class: 'az-rail', 'aria-label': 'Jump to letter' },
    RAIL_LETTERS.map((L) => {
      const label = L === '#' ? '#' : L.toUpperCase();
      if (!counts[L]) return h('span', { class: 'az off', 'aria-hidden': 'true' }, label);
      return h('a', { class: 'az', href: hashFor({ ...opts, letter: L }), 'aria-label': L === '#' ? 'Numbers and symbols' : label,
        'aria-current': opts.letter === L ? 'true' : null, dataset: { focusKey: `az-${L}` },
        onclick: (e) => {
          // The letter shown already: back to its first title.
          if (opts.letter === L) { e.preventDefault(); window.scrollTo(0, 0); } else focusAfterRoute(`az-${L}`);
        } }, label);
    })) : null;
  // Phones: sort, direction and filters in one sheet, so the toolbar is a
  // single row and the first posters show without scrolling. Changes apply
  // together (each one would otherwise reload the page under the sheet).
  const active = [opts.filter, opts.genre, opts.kind].filter(Boolean).length;
  const filtersSheet = () => {
    const next = { ...opts, letter: '' };
    const pressed = (seg, on) => seg.querySelectorAll('button').forEach((b, i) => b.setAttribute('aria-pressed', String(on(i))));
    const dirBtns = [false, true].map((d) => h('button', { type: 'button', class: 'seg-btn', onclick: () => { next.desc = d; drawDir(); } }));
    const dirSeg = h('div', { class: 'seg', role: 'group', 'aria-label': 'Direction' }, dirBtns);
    const drawDir = () => {
      const l = DIR_LABELS[next.sort];
      dirSeg.hidden = !l;
      if (l) dirBtns.forEach((b, i) => { b.textContent = l[i]; });
      pressed(dirSeg, (i) => next.desc === !!i);
    };
    drawDir();
    const pick = (label, value, options, on) => h('label', { class: 'field' }, h('span', null, label),
      h('select', { onchange: (e) => on(e.target.value) }, options.map(([v, l]) => h('option', { value: v, selected: v === value }, l))));
    const kindPick = mixed ? h('div', { class: 'seg', role: 'group', 'aria-label': 'Movies or shows' },
      KINDS.map(([v, l]) => h('button', { type: 'button', class: 'seg-btn', 'aria-pressed': String(next.kind === v), onclick: () => { next.kind = v; recount(); pressed(kindPick, (i) => KINDS[i][0] === v); } }, l))) : null;
    const apply = (patch = {}) => {
      const n = { ...next, ...patch };
      m.close();
      setQ({ ...n, desc: n.sort === 'random' ? false : n.desc, seed: n.sort !== 'random' ? 0 : opts.sort === 'random' ? opts.seed : newSeed() }, 'filters-btn');
    };
    const show = h('button', { class: 'btn primary filter-apply', 'aria-live': 'polite', onclick: () => apply() });
    const reset = h('button', { class: 'btn', onclick: () => apply({ filter: '', genre: '', kind: '' }) }, 'Reset filters');
    const display = (n) => {
      show.disabled = n === 0;
      show.textContent = n === 0 ? 'No titles match' : `Show ${plural(n, 'title')}`;
    };
    display(total);
    reset.disabled = !active;
    let timer = 0, request = new AbortController();
    const cancel = () => { clearTimeout(timer); request.abort(); };
    const recount = () => {
      cancel();
      reset.disabled = !(active || next.filter || next.genre || next.kind);
      show.disabled = false;
      show.textContent = 'Show titles';
      // The smallest page includes the full total. Sorting doesn't affect it.
      request = new AbortController();
      const { signal } = request;
      timer = setTimeout(async () => {
        const p = filterParams(new URLSearchParams({ library: String(id), limit: '1' }), next);
        try {
          const result = await api(`/api/items?${p}`, { signal });
          if (!signal.aborted) display(result.total);
        } catch { /* Keep the ordinary apply action available offline. */ }
      }, 250);
    };
    const m = modal({ title: 'Sort & filter', sheet: true, onClose: cancel,
      body: h('div', { class: 'filters-sheet' },
        h('div', { class: 'field' }, h('span', null, 'Sort by'),
          h('div', { class: 'sort-pick' },
            h('select', { 'aria-label': 'Sort by', onchange: (e) => { next.sort = e.target.value; next.desc = DESC_FIRST.includes(next.sort); drawDir(); } },
              sorts.map(([v, l]) => h('option', { value: v, selected: v === next.sort }, l))),
            dirSeg)),
        kindPick ? h('div', { class: 'field' }, h('span', null, 'Show'), kindPick) : null,
        pick('Status', next.filter, STATUSES, (v) => { next.filter = v; recount(); }),
        genres.length ? pick('Genre', next.genre, [['', 'All genres'], ...genres.map((g) => [g, g])], (v) => { next.genre = v; recount(); }) : null),
      actions: [reset, show] });
  };
  const filtersBtn = h('button', { type: 'button', class: 'btn sm filters-btn', 'aria-haspopup': 'dialog', dataset: { focusKey: 'filters-btn' },
    'aria-label': `Sort and filter: ${sorts.find(([v]) => v === opts.sort)?.[1] || ''}${dirLabel ? ` ${dirLabel[+opts.desc]}` : ''}${active ? `, ${plural(active, 'filter')} on` : ''}`,
    onclick: filtersSheet },
  h('span', { 'aria-hidden': 'true', html: icons.sliders }), h('span', { class: 'ellipsis' }, 'Sort & filter'),
  active ? h('span', { class: 'filter-count', 'aria-hidden': 'true' }, String(active)) : null);
  const page = h('div', { class: 'page' },
    h('div', { class: 'row' }, h('h1', { class: 'page-title' }, lib.name), count),
    h('div', { class: 'toolbar' },
      filtersBtn,
      sel('Sort titles', 'sort-select', opts.sort, sorts, (v) => setQ({ sort: v, desc: DESC_FIRST.includes(v), seed: v === 'random' ? newSeed() : 0 }, 'sort-select')),
      dirLabel ? h('button', { class: 'btn sm tb-full', title: 'Reverse order', 'aria-label': `Sort direction: ${dirLabel[+opts.desc]}`, dataset: { focusKey: 'sort-dir' }, onclick: () => setQ({ desc: !opts.desc }, 'sort-dir') }, h('span', { 'aria-hidden': 'true', html: opts.desc ? icons.sortDesc : icons.sortAsc }), dirLabel[+opts.desc]) : null,
      sel('Filter titles', 'filter-select', opts.filter, STATUSES, (v) => setQ({ filter: v }, 'filter-select')),
      genres.length ? sel('Filter by genre', 'genre-select', opts.genre, [['', 'All genres'], ...genres.map((g) => [g, g])], (v) => setQ({ genre: v }, 'genre-select')) : null,
      kindSeg,
      h('div', { class: 'spacer' }),
      random),
    azRail, grid, sentinel);
  let offset = start, total = Infinity, loading = false;
  const load = async () => {
    if (loading || offset >= total || !ctx.isCurrent()) return;
    loading = true;
    try {
      // The first page from the top was requested above.
      const pending = offset === 0 && start === 0 ? firstPage : null;
      firstPage = null;
      const r = await (pending || api(itemsPath(id, opts, offset)));
      if (!ctx.isCurrent()) return;
      total = r.total;
      random.disabled = total === 0;
      count.textContent = plural(total, 'item');
      r.items.forEach((it) => grid.appendChild(posterCard(it)));
      offset += r.items.length;
      if (!r.items.length) total = offset;
      if (total === 0) {
        const favs = opts.filter === 'favorite' && !opts.genre && !opts.kind, wl = opts.filter === 'watchlist' && !opts.genre && !opts.kind, filtered = opts.filter || opts.genre || opts.kind;
        azRail?.remove();
        // The list loaded at startup may predate the first scan finishing.
        let scanned = lib.lastScan;
        if (!filtered && !scanned) { await loadLibraries(); scanned = state.libraries.find((l) => l.id === id)?.lastScan; }
        grid.replaceWith(emptyState({ level: 'h2',
          title: favs ? 'No favorites yet' : wl ? 'Your Watchlist is empty' : filtered ? 'Nothing here' : scanned ? 'No titles found' : 'Still scanning',
          text: favs ? FAVORITES_HINT : wl ? WATCHLIST_HINT : filtered ? 'No titles match these filters.' : scanned ? 'No titles found in this library.' : 'This library is still being scanned.',
          actions: filtered ? [h('button', { class: 'btn', onclick: () => setQ({ filter: '', genre: '', kind: '' }, phone() ? 'filters-btn' : 'filter-select') }, 'Clear filters')] : [] }));
      }
    } finally {
      loading = false;
    }
  };
  // The first page fails the whole view (the router shows the error); later
  // pages leave a retry button, since the observer won't fire again while
  // the sentinel stays in view.
  await load();
  // Back to a scrolled grid: load as many pages as were showing. A failure
  // here just stops early; scrolling down retries through the sentinel.
  try {
    while (ctx.restore && offset - start < ctx.restore.loaded && offset < total && ctx.isCurrent()) await load();
  } catch {}
  const more = async () => {
    if (loading) return;
    clear(sentinel);
    try { await load(); } catch (e) {
      if (!ctx.isCurrent()) return;
      toast(e.message, 'error');
      sentinel.appendChild(h('div', { class: 'row', style: { justifyContent: 'center' } },
        h('button', { class: 'btn sm', onclick: more }, 'Load more')));
    }
  };
  const io = new IntersectionObserver((ents) => { if (ents[0].isIntersecting) more(); }, { rootMargin: '800px' });
  io.observe(sentinel);
  // A horizontal rail (phones) may have the chosen letter out of view:
  // centre it once the view is in.
  const cur = azRail?.querySelector('[aria-current]');
  if (cur) requestAnimationFrame(() => {
    if (azRail.scrollWidth <= azRail.clientWidth) return;
    const r = azRail.getBoundingClientRect(), c = cur.getBoundingClientRect();
    azRail.scrollLeft += c.left + c.width / 2 - (r.left + r.width / 2);
  });
  startSkipping();
  return page;
}
