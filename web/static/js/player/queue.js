// The player's queue: titles to play in a set order instead of a show's own
// next episode. A shuffled show, a playlist and a collection's Play all
// all use it. Free of the DOM so it can be tested on its own.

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
  if (shuffle?.length) return { items: shuffle, pos: 0, label: 'Shuffle' };
  return null;
}

/** queueNext is the title after the current one, or null at the end. */
export const queueNext = (q) => q?.items[q.pos + 1] || null;

/**
 * nextLabel names what plays next on the Up next card. An episode of
 * another show (in a playlist) says which show.
 * @param {any} next @param {any} current @param {(it: any) => string} fmtEpisode
 */
export function nextLabel(next, current, fmtEpisode) {
  if (next.kind !== 'episode') return next.title;
  const ep = `${fmtEpisode(next)} · ${next.title}`;
  return next.showTitle && next.showTitle !== current?.showTitle ? `${next.showTitle} · ${ep}` : ep;
}
