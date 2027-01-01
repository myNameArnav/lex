// The player's queue: titles to play in a set order instead of a show's own
// next episode. A shuffled show, a playlist and a collection's Play all
// use it. Free of the DOM so it can be tested on its own.
import { shuffled } from '../playlist-order.js';

/**
 * makeQueue builds the queue from the player's options: queue (a playlist
 * or a collection, possibly starting partway in) or shuffle (episodes in
 * random order). null when there's nothing to queue.
 * @param {{ queue?: { items: any[], pos?: number, label?: string } | null, shuffle?: any[] | null }} opts
 */
export function makeQueue({ queue = null, shuffle = null } = {}) {
  if (queue?.items?.length) {
    const pos = Math.min(Math.max(0, queue.pos || 0), queue.items.length - 1);
    return { items: queue.items, pos, label: queue.label || '' };
  }
  if (shuffle?.length) return { items: episodeOrder(shuffle), pos: 0, label: 'Shuffle' };
  return null;
}

// The API shuffles independently on each click. Keep only the last opener
// per show in memory so a repeat draw (even the exact same response) still
// starts somewhere else. Season shuffles share the show's history.
const lastOpener = new Map();
function episodeOrder(episodes) {
  const show = episodes[0].showId;
  if (!show || episodes.length < 2) return episodes;
  const previous = lastOpener.get(show);
  // Redraw the entire queue on a repeat, then enforce the constraints
  // without a retry loop (there might only be two possible orders).
  const items = episodes[0].id === previous || chronological(episodes) ? shuffled(episodes) : episodes;
  if (items[0].id === previous) {
    const other = 1 + Math.floor(Math.random() * (items.length - 1));
    [items[0], items[other]] = [items[other], items[0]];
  }
  // Avoid an ordinary start-to-finish run. With only two episodes the
  // only way to change the opener on every click is to alternate orders.
  if (chronological(items) && (items.length > 2 || previous == null)) {
    const i = items[1].id === previous ? 1 : 0;
    [items[i], items[i + 1]] = [items[i + 1], items[i]];
  }
  lastOpener.set(show, items[0].id);
  return items;
}

function chronological(items) {
  return items.every((it, i) => !i || it.season > items[i - 1].season ||
    (it.season === items[i - 1].season && it.episode >= items[i - 1].episode));
}

/** queueNext is the title after the current one, or null at the end. */
export const queueNext = (q) => q?.items[q.pos + 1] || null;

/**
 * loadNext is queueNext for a queue that may only have ids, as one handed
 * back by a TV has: load gets the title. One that is gone is passed over.
 * @param {{ items: any[], pos: number }} q @param {(id: number) => Promise<any>} load
 */
export async function loadNext(q, load) {
  for (let next; (next = queueNext(q)) && !next.kind;) {
    try {
      return q.items[q.pos + 1] = await load(next.id);
    } catch (e) {
      if (e.status !== 404) return null;
      q.items.splice(q.pos + 1, 1);
    }
  }
  return queueNext(q);
}

/**
 * nextLabel names what plays next on the Up next card. An episode of
 * another show (in a playlist) says which show.
 * @param {any} next @param {any} current @param {(it: any) => string} fmtEpisode
 */
export function nextLabel(next, current, fmtEpisode, hidden = false) {
  if (next.kind !== 'episode') return next.title;
  const ep = hidden ? fmtEpisode(next) : `${fmtEpisode(next)} · ${next.title}`;
  return next.showTitle && next.showTitle !== current?.showTitle ? `${next.showTitle} · ${ep}` : ep;
}
