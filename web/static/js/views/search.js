// Search results: people, titles and episodes.

import { h, emptyState, plural } from '../ui.js';
import { castImg, img } from '../api.js';
import { protectedEpisode } from '../spoilers.js';
import { searchImages, thumbnailWidth } from '../search-images.js';
import { setSearchBox } from '../app.js';
import { posterCard, landCard, scroller, rove } from './cards.js';

/** @param {string} q */
export const searchPath = (q) => `/api/search?q=${encodeURIComponent(q)}`;

export async function searchView(ctx, q) {
  // Leave the box alone while it holds this query (e.g. with a trailing space being typed).
  setSearchBox(q);
  if (!q.trim()) {
    return h('div', { class: 'page' }, h('h1', { class: 'page-title' }, 'Search'),
      emptyState({ level: 'h2', title: 'Search your movies and shows', text: 'Type a title, an episode or a name in the search box above.' }));
  }
  const path = searchPath(q);
  const r = await ctx.load(path);
  // Restore expanded groups before the router restores scroll and focus.
  const expanded = new Set();
  for (const kind of ['shows', 'movies', 'episodes']) {
    const all = path + '&all=' + kind;
    if (ctx.hasSnapshot(all)) {
      r[kind] = (await ctx.load(all))[kind];
      expanded.add(kind);
    }
  }
  const thumbnail = searchImages(ctx.signal);
  const poster = it => posterCard(it, {
    image: thumbnail(width => img(it, 'poster', thumbnailWidth(width, 320))),
  });
  const episode = it => landCard(it, {
    playOnClick: false, episodeFirst: true,
    image: protectedEpisode(it) ? undefined : thumbnail(width => img(it, 'thumb', thumbnailWidth(width, 480))),
  });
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
  if (r.people.length) page.append(peopleRow(r.people, thumbnail));
  // Each kind shows its first 40; Show more brings the rest (up to 500).
  const group = (kind, title, items, n, card, cls) => {
    const grid = rove(h('div', { class: cls }, items.map(card)), { grid: true, label: title });
    const limitNote = count => count < n ? h('p', { class: 'dim small' }, `Showing ${count} of ${n}. Type more to narrow the results.`) : null;
    const more = expanded.has(kind) ? limitNote(items.length) : n > items.length ? h('button', { class: 'btn search-more', type: 'button', dataset: { focusKey: `more-${kind}` }, onclick: async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      btn.textContent = 'Loading…';
      try {
        const all = await ctx.load(path + '&all=' + kind);
        if (!ctx.isCurrent()) return;
        const list = all[kind];
        const first = grid.children.length;
        grid.append(...list.slice(first).map(card));
        btn.parentElement.replaceChildren(limitNote(list.length) || '');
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
  if (r.shows.length) group('shows', 'Shows', r.shows, t.shows, poster, 'grid');
  if (r.movies.length) group('movies', 'Movies', r.movies, t.movies, poster, 'grid');
  if (r.episodes.length) group('episodes', 'Episodes', r.episodes, t.episodes, episode, 'grid land');
  return page;
}

// peopleRow: cast and crew whose names match, each opening their page.
function peopleRow(people, thumbnail) {
  return h('section', { class: 'shelf search-people' },
    h('div', { class: 'shelf-head' }, h('h2', { class: 'section-title' }, 'People')),
    scroller(rove(h('div', { class: 'people', tabindex: '-1' }, people.map((p) => {
      const portrait = h('div', { class: 'ph' }, p.name.slice(0, 1));
      if (p.image) portrait.replaceChildren(thumbnail(() => castImg({ id: p.image.itemId, updatedAt: p.image.updatedAt }, p.image.index), () => { portrait.textContent = p.name.slice(0, 1); }));
      const n = plural(p.titles, 'title');
      return h('a', { class: 'person', href: `#/person?name=${encodeURIComponent(p.name)}`, 'aria-label': `${p.name}, ${n}`, dataset: { focusKey: `person-${p.name}` } },
        portrait, h('div', { class: 'n' }, p.name), h('div', { class: 'r' }, n));
    })), { label: 'People' })));
}
