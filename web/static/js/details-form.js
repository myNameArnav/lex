// Edit details (views/edit-details.js): turning the form into a request.
// Kept free of the DOM so it can be tested on its own.

/** @typedef {import('../../types/api.gen').Item} Item */
/** @typedef {import('../../types/api.gen').detailsReq} detailsReq */

// The fields the form edits, with their labels. Poster and backdrop are
// uploaded on their own; they can be reset here too.
export const DETAIL_LABELS = { title: 'Title', sortTitle: 'Sort title', year: 'Year', overview: 'Overview', genres: 'Genres', poster: 'Poster', backdrop: 'Backdrop' };

// splitGenres reads the comma-separated genres box.
/** @param {string} s */
export function splitGenres(s) {
  const seen = new Set();
  return s.split(',').map((g) => g.trim()).filter((g) => g && !seen.has(g.toLowerCase()) && seen.add(g.toLowerCase()));
}

/**
 * detailsBody is the PUT /api/items/{id}/details body for the form: the
 * fields that changed, and the locked ones being reset. null when nothing
 * changed. A cleared hand-set sort title goes back to following the title.
 * @param {Item} it
 * @param {{ title: string, sortTitle: string, year: string, overview: string, genres: string }} v
 * @param {Iterable<string>} reset
 * @returns {detailsReq | null}
 */
export function detailsBody(it, v, reset) {
  const locked = new Set(it.lockedFields || []);
  const resets = [...reset].filter((f) => locked.has(f));
  const skip = new Set(resets);
  /** @type {detailsReq} */
  const body = {};
  const title = v.title.trim();
  if (!skip.has('title') && title !== it.title) body.title = title;
  const sort = v.sortTitle.trim();
  if (!skip.has('sortTitle')) {
    if (!locked.has('sortTitle')) {
      if (sort) body.sortTitle = sort;
    } else if (!sort) {
      resets.push('sortTitle');
    } else if (sort !== it.sortTitle) {
      body.sortTitle = sort;
    }
  }
  const year = v.year.trim() === '' ? 0 : Math.trunc(Number(v.year));
  if (!skip.has('year') && Number.isFinite(year) && year !== (it.year || 0)) body.year = year;
  const overview = v.overview.trim();
  if (!skip.has('overview') && overview !== (it.overview || '')) body.overview = overview;
  const genres = splitGenres(v.genres);
  if (!skip.has('genres') && genres.join('\n') !== (it.genres || []).join('\n')) body.genres = genres;
  if (resets.length) body.reset = resets;
  return Object.keys(body).length ? body : null;
}
