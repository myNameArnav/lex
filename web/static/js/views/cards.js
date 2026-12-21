import { episodeArt, protectedEpisode } from '../spoilers.js';
// Poster and landscape cards, their ⋯ menus, and the scrolling shelves
// they sit in. Shared by every page that lists titles.

import { h, icons, lazyImg, popupMenu, run, fmtEpisode, motionOK, timeLeft, plural } from '../ui.js';
import { api, img } from '../api.js';
import { focusAfterRoute, play, refreshSoft } from '../app.js';
import { addToPlaylist } from './playlists.js';

/** @typedef {import('../../../types/api.gen').Item} Item */
/** @typedef {import('../../../types/api.gen').UserData} UserData */

// List responses (/api/items, /api/home, /api/search) carry only what cards
// use: ids, kind, title, year, season/episode, counts, userData, duration,
// showTitle and updatedAt (store.cardCols). /api/items/:id/children adds
// overview and premiere for episode rows and season tabs. Anything else
// (overview, cast, genres, studios, ratings…) comes from /api/items/:id.
/** @param {Item} it */
function subtitleFor(it) {
  if (it.kind === 'show') return it.childCount ? plural(it.childCount, 'episode') : (it.year || '');
  if (it.kind === 'episode') return fmtEpisode(it);
  if (it.kind === 'season') return it.childCount ? `${it.childCount} episodes` : '';
  return it.year || '';
}

/** @param {Item} it */
export function placeholder(it) {
  return h('div', { class: 'ph', 'aria-hidden': 'true' }, protectedEpisode(it) ? fmtEpisode(it) : it.title);
}

export const progressBar = (pos, dur) => h('div', { class: 'progress', 'aria-hidden': 'true' }, h('i', { style: { width: `${Math.min(100, (pos / dur) * 100)}%` } }));

// posterCard: sub replaces the line under the title (e.g. a person's role).
/** @param {any} it @param {{ sub?: string, image?: HTMLImageElement }} [options] */
export function posterCard(it, { sub, image } = {}) {
  /** @type {Partial<UserData>} */
  const ud = it.userData || {};
  const hidden = protectedEpisode(it);
  if (hidden) it = { ...it, title: it.showTitle || fmtEpisode(it) };
  const art = h('div', { class: 'art' }, placeholder(it), hidden ? null : image ?? lazyImg(img(it, 'poster', 320), ''));
  const parent = it.kind === 'show' || it.kind === 'season';
  const watched = parent ? !it.unplayedCount && it.childCount > 0 : !!ud.played;
  if (parent && it.unplayedCount > 0) art.appendChild(h('div', { class: 'badge', 'aria-hidden': 'true', title: plural(it.unplayedCount, 'unwatched episode') }, it.unplayedCount));
  else if (watched) art.appendChild(h('div', { class: 'badge check', 'aria-hidden': 'true', title: 'Watched', html: icons.check }));
  const left = timeLeft(ud.position, it.duration);
  if (left) art.appendChild(progressBar(ud.position, it.duration));
  const line = hidden ? fmtEpisode(it) : sub ?? subtitleFor(it);
  const label = [it.title, line, parent && it.unplayedCount > 0 ? `${it.unplayedCount} unwatched` : watched ? 'watched' : '', ud.watchlist ? 'on your watchlist' : '', ud.favorite ? 'a favorite' : '', left].filter(Boolean).join(', ');
  const link = h('a', { class: 'card-link', href: `#/item/${it.id}`, 'aria-label': label, dataset: { focusKey: `card-${it.id}` } },
    art, h('div', { class: 'meta' }, h('div', { class: 't', title: it.title }, it.title), h('div', { class: 's' }, line)));
  const more = it.kind === 'movie' || it.kind === 'show' ? posterMenuButton(it) : null;
  return h('div', { class: `card poster${more ? ' has-more' : ''}` }, link, more);
}

// The per-user flags a movie or show can be toggled on and off: the
// userData field (also its API path and body key), the list's name, its
// icons off and on, its colour when on, and its focus key prefix.
export const FLAGS = {
  watchlist: { name: 'Watchlist', icon: 'bookmark', iconOn: 'bookmarkFill', color: 'var(--accent)', key: 'watchlist' },
  favorite: { name: 'Favorites', icon: 'heart', iconOn: 'heartFill', color: 'var(--bad)', key: 'fav' },
};

// putFlag sets flag (a FLAGS key) on it, on the server and then in its userData.
/** @param {Item} it @param {keyof typeof FLAGS} flag @param {boolean} on */
export async function putFlag(it, flag, on) {
  await api(`/api/items/${it.id}/${flag}`, { method: 'POST', body: { [flag]: on } });
  (it.userData ||= /** @type {UserData} */ ({}))[flag] = on;
}

// setFlag is putFlag that says so (the toast is the undo hint). Resolves to
// whether it worked.
/** @param {Item} it @param {keyof typeof FLAGS} flag @param {boolean} on */
const setFlag = (it, flag, on) => run(null, () => putFlag(it, flag, on), `${on ? 'Added to' : 'Removed from'} ${FLAGS[flag].name}`);

// The ⋯ on a movie or show poster: Watchlist, Favorites and watched
// toggles. The view re-renders in place afterwards (Watchlist and Favorites
// rows and filters change).
/** @param {Item} it */
function posterMenuButton(it) {
  /** @type {Partial<UserData>} */
  const ud = it.userData || {};
  const items = Object.entries(FLAGS).map(([flag, f]) => {
    const on = !!ud[flag];
    return { label: `${on ? 'Remove from' : 'Add to'} ${f.name}`, icon: on ? f.iconOn : f.icon, onClick: async () => { if (await setFlag(it, /** @type {keyof typeof FLAGS} */ (flag), !on)) refreshSoft(); } };
  });
  if (it.kind === 'movie') {
    items.push(ud.played
      ? { label: 'Mark unwatched', icon: 'check', onClick: async () => { if (await run(null, () => api(`/api/items/${it.id}/played`, { method: 'POST', body: { played: false } }), 'Marked unwatched')) refreshSoft(); } }
      : { label: 'Mark watched', icon: 'check', onClick: async () => { if (await run(null, () => api(`/api/items/${it.id}/played`, { method: 'POST', body: { played: true } }), 'Marked watched')) refreshSoft(); } });
  }
  items.push({ label: 'Add to playlist…', icon: 'listPlus', onClick: () => addToPlaylist(it) });
  return h('button', { class: 'btn icon ghost sm card-more', type: 'button', title: 'More', 'aria-label': `More for ${it.title}`, dataset: { focusKey: `card-more-${it.id}` }, html: icons.more, onclick: (e) => popupMenu(e.currentTarget, items) });
}

// landCard: Continue Watching / Next Up (the artwork plays) and episode
// search results (the card opens the episode).
// episodeFirst: the episode's own title on top, then the show (search
// results, where the episode title is usually what matched).
/** @param {Item} it @param {{ playOnClick?: boolean, episodeFirst?: boolean, image?: HTMLImageElement }} [options] */
export function landCard(it, { playOnClick = true, episodeFirst = false, image } = {}) {
  /** @type {Partial<UserData>} */
  const ud = it.userData || {};
  const ep = it.kind === 'episode';
  const hidden = protectedEpisode(it);
  const title = hidden ? it.showTitle || fmtEpisode(it) : ep ? (episodeFirst ? it.title : it.showTitle || it.title) : it.title;
  const sub = hidden ? [fmtEpisode(it), timeLeft(ud.position, it.duration)].filter(Boolean).join(' · ') : ep ? (episodeFirst ? [it.showTitle, fmtEpisode(it)].filter(Boolean).join(' · ') : `${fmtEpisode(it)} · ${it.title}`) : [it.year, timeLeft(ud.position, it.duration)].filter(Boolean).join(' · ');
  const kids = [hidden ? episodeArt(it, playOnClick && it.showId ? img({ id: it.showId }, 'series', 480) : '') : [placeholder(it), image ?? lazyImg(img(it, 'thumb', 480), '')], h('div', { class: 'play-hover', 'aria-hidden': 'true' }, h('span', { html: icons.play })),
    ud.position > 0 && it.duration ? progressBar(ud.position, it.duration) : null];
  // The card's own click handler covers taps beside the art, so the button
  // stops its click there to play only once.
  const art = playOnClick
    ? h('button', { type: 'button', class: 'art', 'aria-label': `${ud.position > 0 ? 'Resume' : 'Play'} ${title}, ${sub}`, dataset: { focusKey: `land-${it.id}` }, onclick: (e) => { e.stopPropagation(); play(it.id); } }, kids)
    : h('div', { class: 'art' }, kids);
  const text = h('div', null, h('a', { class: 't', href: `#/item/${it.id}`, 'aria-label': `${title}, ${sub}`, style: { display: 'block' } }, title), h('div', { class: 's' }, sub));
  const card = h('div', { class: 'card land', title: `${title} · ${sub}`, onclick: (e) => {
    if (e.target.closest('.meta a, .card-more')) return;
    if (playOnClick) play(it.id); else location.hash = `#/item/${it.id}`;
  } }, art, h('div', { class: 'meta' }, text, playOnClick ? landMenuButton(it, title, () => card) : null));
  return card;
}

// The ⋯ on a Continue Watching / Next Up card. Removing a title from
// Continue Watching clears its resume point and leaves its watched state be.
/** @param {Item} it */
function landMenuButton(it, title, card) {
  /** @type {Partial<UserData>} */
  const ud = it.userData || {};
  const act = async (req, msg) => {
    // The card goes away: keep focus in the row on its neighbour.
    const c = card(), near = c.nextElementSibling || c.previousElementSibling;
    if (!(await run(null, req, msg))) return;
    const key = near?.querySelector('[data-focus-key]')?.dataset.focusKey;
    if (key && c.contains(document.activeElement)) focusAfterRoute(key);
    refreshSoft();
  };
  const items = [{ label: 'Details', icon: 'info', onClick: () => { location.hash = `#/item/${it.id}`; } }, { label: 'Mark watched', icon: 'check', onClick: () => act(() => api(`/api/items/${it.id}/played`, { method: 'POST', body: { played: true } }), 'Marked watched') }];
  if (ud.position > 0) items.push({ label: 'Remove from Continue Watching', icon: 'close', onClick: () => act(() => api(`/api/items/${it.id}/progress`, { method: 'DELETE' }), 'Removed from Continue Watching') });
  return h('button', { class: 'btn icon ghost sm card-more', type: 'button', title: 'More', 'aria-label': `More for ${title}`, dataset: { focusKey: `land-more-${it.id}` }, html: icons.more, onclick: (e) => {
    e.stopPropagation();
    popupMenu(e.currentTarget, items);
  } });
}

// rove makes a row (a shelf) or grid of cards one Tab stop: Tab reaches
// the card last used (at first the first), the arrow keys move between cards
// (in a grid, up and down by row), Home and End to the ends, and the
// ContextMenu key or Shift+F10 opens the card's ⋯ menu. The cards stay a
// list of links and buttons, so a screen reader's reading keys still reach
// every control; only the Tab order changes. Cards added later (paging)
// join in.
const FOCUSABLE = 'a[href], button';
const primaryOf = (card) => (card.matches(FOCUSABLE) ? card : card.querySelector('.card-link, button.art, a.t, a[href], button'));
const controlsOf = (card) => (card.matches(FOCUSABLE) ? [card] : [...card.querySelectorAll(FOCUSABLE)]);
/** @param {HTMLElement} box @param {{ grid?: boolean, label?: string }} [options] */
export function rove(box, { grid = false, label } = {}) {
  box.setAttribute('role', 'list');
  if (label) box.setAttribute('aria-label', label);
  /** @type {Element | null} */
  let current = null;
  const cards = () => [...box.children].filter((c) => c.matches('.card, a.person'));
  const join = (card, on) => {
    card.setAttribute('role', 'listitem');
    const p = primaryOf(card);
    for (const el of controlsOf(card)) /** @type {HTMLElement} */ (el).tabIndex = on && el === p ? 0 : -1;
  };
  const make = (card) => {
    if (current === card) return;
    if (current) join(current, false);
    current = card;
    join(card, true);
  };
  const all = cards();
  all.forEach((c) => join(c, false));
  if (all[0]) make(all[0]);
  new MutationObserver((recs) => {
    for (const r of recs) for (const n of r.addedNodes) if (n instanceof Element && n.matches('.card, a.person')) join(n, false);
    if (!current?.isConnected) { current = null; const first = cards()[0]; if (first) make(first); }
  }).observe(box, { childList: true });
  const cardOf = (el) => { const c = el instanceof Element ? el.closest('.card, a.person') : null; return c && c.parentElement === box ? c : null; };
  box.addEventListener('focusin', (e) => { const c = cardOf(e.target); if (c) make(c); });
  box.addEventListener('keydown', (e) => {
    const card = cardOf(e.target);
    if (!card || e.altKey || e.ctrlKey || e.metaKey) return;
    if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) {
      const more = /** @type {HTMLElement | null} */ (card.querySelector('.card-more'));
      if (!more) return;
      e.preventDefault();
      more.click();
      // Escape hands focus back to the More button; send it on to where the
      // key was pressed. Any other focus move outside the menu ends this.
      const from = /** @type {HTMLElement} */ (e.target);
      const back = (/** @type {FocusEvent} */ f) => {
        const t = /** @type {Element} */ (f.target);
        if (t === more && from.isConnected) from.focus({ preventScroll: true });
        if (t === more || !t.closest?.('[role=menu]')) document.removeEventListener('focusin', back, true);
      };
      document.addEventListener('focusin', back, true);
      return;
    }
    const list = cards(), i = list.indexOf(card);
    let to = null;
    if (e.key === 'ArrowRight') to = list[i + 1];
    else if (e.key === 'ArrowLeft') to = list[i - 1];
    else if (e.key === 'Home') to = list[0];
    else if (e.key === 'End') to = list.at(-1);
    else if (grid && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      // The card in the next (previous) row nearest this one's centre.
      const r = card.getBoundingClientRect(), x = r.left + r.width / 2, down = e.key === 'ArrowDown';
      const step = down ? 1 : -1;
      let rowTop = null, best = null, bestD = Infinity;
      for (let j = i + step; j >= 0 && j < list.length; j += step) {
        const b = list[j].getBoundingClientRect();
        if (Math.abs(b.top - r.top) < 2) continue;
        rowTop ??= b.top;
        if (Math.abs(b.top - rowTop) > 2) break;
        const d = Math.abs(b.left + b.width / 2 - x);
        if (d < bestD) { bestD = d; best = list[j]; }
      }
      to = best;
    } else return;
    e.preventDefault();
    if (to) /** @type {HTMLElement} */ (primaryOf(to))?.focus();
  });
  return box;
}

// scroller wraps a horizontal track with scroll arrows for mouse users. The
// arrows aren't tab stops (focusing a card scrolls it into view) and show
// only while there is more to scroll that way; touch screens swipe instead.
export function scroller(track) {
  const go = (dir) => track.scrollBy({ left: dir * track.clientWidth * 0.85, behavior: motionOK() ? 'smooth' : 'auto' });
  const left = h('button', { class: 'shelf-arrow left', type: 'button', tabindex: '-1', hidden: true, html: icons.chevL, onclick: () => go(-1), 'aria-label': 'Scroll left' });
  const right = h('button', { class: 'shelf-arrow right', type: 'button', tabindex: '-1', hidden: true, html: icons.chevR, onclick: () => go(1), 'aria-label': 'Scroll right' });
  const sync = () => {
    left.hidden = track.scrollLeft <= 0;
    right.hidden = track.scrollLeft >= track.scrollWidth - track.clientWidth - 1;
  };
  track.addEventListener('scroll', sync, { passive: true });
  // Window resizes, the view going in (it may be built before it is
  // attached; Firefox reports that first) and the view being swapped out
  // (the observer then lets go).
  let shown = false;
  const ro = new ResizeObserver(() => {
    if (track.isConnected) { shown = true; sync(); } else if (shown) ro.disconnect();
  });
  ro.observe(track);
  requestAnimationFrame(sync);
  deferOffscreen(track);
  return h('div', { class: 'shelf-scroll' }, left, track, right);
}

// deferOffscreen holds back the images of a shelf's cards past the first
// screenful. loading=lazy only looks at the distance from the viewport, which
// on a phone takes in a whole row of cards that need a swipe to reach (the
// audit measured 456 KB offscreen against 223 KB on screen). The cards that
// can be on screen at once load as usual; each later one gets its src once
// within half a shelf width of the visible part. loading=lazy still holds
// back shelves further down the page.
/** @param {HTMLElement} track */
function deferOffscreen(track) {
  if (!('IntersectionObserver' in window)) return;
  // The track isn't laid out yet: count the narrowest card that fits.
  const css = getComputedStyle(document.documentElement);
  const narrowest = Math.min(parseFloat(css.getPropertyValue('--poster-w')) || 120, parseFloat(css.getPropertyValue('--land-w')) || 240);
  const first = Math.ceil(innerWidth / narrowest) + 1;
  const imgs = /** @type {HTMLImageElement[]} */ ([...track.children].slice(first).flatMap((c) => [...c.querySelectorAll('img[loading=lazy][src]')]));
  if (!imgs.length) return;
  const io = new IntersectionObserver((entries) => {
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      const img = /** @type {HTMLImageElement} */ (e.target);
      io.unobserve(img);
      if (img.dataset.src) { img.src = img.dataset.src; delete img.dataset.src; }
    }
  }, { root: track, rootMargin: '0px 50%' });
  for (const img of imgs) {
    // Not in the page yet, so a lazy image hasn't started loading.
    img.dataset.src = img.getAttribute('src') || '';
    img.removeAttribute('src');
    io.observe(img);
  }
}

/** @param {string} title @param {Item[]} items */
export function shelf(title, items, kind, moreHref) {
  const track = rove(h('div', { class: 'shelf-track', tabindex: '-1' }, items.map((it) => kind === 'landscape' ? landCard(it) : posterCard(it))), { label: title });
  return h('section', { class: 'shelf' },
    h('div', { class: 'shelf-head' }, h('h2', { class: 'section-title' }, title), moreHref ? h('a', { class: 'more', href: moreHref, 'aria-label': `See all: ${title}` }, 'See all') : null),
    scroller(track));
}
