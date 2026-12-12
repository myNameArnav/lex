// Search results: people, titles and episodes.

import { h, emptyState, lazyImg } from '../ui.js';
import { api, castImg } from '../api.js';
import { setSearchBox, takeEarly } from '../app.js';
import { posterCard, landCard, scroller, rove } from './cards.js';

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** @param {string} q */
export const searchPath = (q) => `/api/search?q=${encodeURIComponent(q)}`;

export async function searchView(ctx, q) {
  // Leave the box alone while it holds this query (e.g. with a trailing space being typed).
  setSearchBox(q);
  if (!q.trim()) {
    return h('div', { class: 'page' }, h('h1', { class: 'page-title' }, 'Search'),
      emptyState({ level: 'h2', title: 'Search your movies and shows', text: 'Type a title, an episode or a name in the search box above.' }));
  }
  const r = await takeEarly(searchPath(q), ctx.signal);
  const t = r.totals;
  const total = t.movies + t.shows + t.episodes;
  const counts = [t.shows && plural(t.shows, 'show'), t.movies && plural(t.movies, 'movie'), t.episodes && plural(t.episodes, 'episode'), r.people.length && plural(r.people.length, 'person', 'people')].filter(Boolean);
  // Filled a moment after the page is in, so screen readers announce it.
  const status = h('p', { class: 'sr-only', role: 'status' });
  setTimeout(() => { status.textContent = counts.length ? counts.join(', ') : 'No matches'; }, 150);
  const page = h('div', { class: 'page' },
    h('div', { class: 'row search-head' }, h('h1', { class: 'page-title' }, `Results for “${q}”`), counts.length ? h('span', { class: 'count', 'aria-hidden': 'true' }, counts.join(' · ')) : null),
    status);
  if (!total && !r.people.length) page.appendChild(h('div', { class: 'empty' }, h('h2', null, 'No matches'), h('p', null, 'Try a different title or name.')));
  if (r.people.length) page.append(peopleRow(r.people));
  // Each kind shows its first 40; Show more brings the rest (up to 500).
  const group = (kind, title, items, n, card, cls) => {
    const grid = rove(h('div', { class: cls }, items.map(card)), { grid: true, label: title });
    const more = n > items.length ? h('button', { class: 'btn search-more', type: 'button', dataset: { focusKey: `more-${kind}` }, onclick: async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      btn.textContent = 'Loading…';
      try {
        const all = await api(`/api/search?q=${encodeURIComponent(q)}&all=${kind}`, { signal: ctx.signal });
        const list = all[kind];
        const first = grid.children.length;
        grid.append(...list.slice(first).map(card));
        btn.parentElement.replaceChildren(list.length < n ? h('p', { class: 'dim small' }, `Showing ${list.length} of ${n}. Type more to narrow the results.`) : '');
        // Keep the keyboard where the new results start.
        /** @type {HTMLElement} */ (grid.children[first]?.querySelector('a, button'))?.focus();
      } catch (ex) {
        if (ex.name === 'AbortError') return;
        btn.disabled = false;
        btn.textContent = `Show all ${n}`;
      }
    } }, `Show all ${n}`) : null;
    page.append(h('section', { class: 'search-group', 'aria-label': title },
      h('h2', { class: 'section-title', style: { margin: '24px 0 14px' } }, title, h('span', { class: 'count', style: { marginLeft: '10px' } }, n)), grid,
      more ? h('div', { class: 'search-more-row' }, more) : null));
  };
  if (r.shows.length) group('shows', 'Shows', r.shows, t.shows, (it) => posterCard(it), 'grid');
  if (r.movies.length) group('movies', 'Movies', r.movies, t.movies, (it) => posterCard(it), 'grid');
  if (r.episodes.length) group('episodes', 'Episodes', r.episodes, t.episodes, (e) => landCard(e, { playOnClick: false, episodeFirst: true }), 'grid land');
  return page;
}

// peopleRow: cast and crew whose names match, each opening their page.
function peopleRow(people) {
  return h('section', { class: 'shelf search-people' },
    h('div', { class: 'shelf-head' }, h('h2', { class: 'section-title' }, 'People')),
    scroller(rove(h('div', { class: 'people', tabindex: '-1' }, people.map((p) => {
      const portrait = h('div', { class: 'ph' }, p.name.slice(0, 1));
      if (p.image) portrait.replaceChildren(lazyImg(castImg({ id: p.image.itemId, updatedAt: p.image.updatedAt }, p.image.index), '', () => { portrait.textContent = p.name.slice(0, 1); }));
      const n = plural(p.titles, 'title');
      return h('a', { class: 'person', href: `#/person?name=${encodeURIComponent(p.name)}`, 'aria-label': `${p.name}, ${n}`, dataset: { focusKey: `person-${p.name}` } },
        portrait, h('div', { class: 'n' }, p.name), h('div', { class: 'r' }, n));
    })), { label: 'People' })));
}
