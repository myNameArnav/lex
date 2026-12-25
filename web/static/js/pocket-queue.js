// Pocket's queue (a shuffle, a playlist, a collection): the player app only
// gets one file at a time, so the order lives here and each title's page
// links to the next one. It is kept for the tab's session, because phones
// drop a page that waits behind the player and load it again on return.
import { makeQueue } from './player/queue.js';

const KEY = 'lex.pocketQueue';

export const queueHref = (id) => `#/pocket/item/${id}?queue=1`;

/**
 * startQueue keeps items in their order and returns the page of the one at
 * pos, or null when there is nothing to play. name says what is playing.
 * @param {any[]} items @param {{ name: string, label: (it: any) => string, pos?: number }} opts
 */
export function startQueue(items, { name, label, pos = 0 }, store = sessionStorage) {
  if (!items.length) return null;
  store.setItem(KEY, JSON.stringify({ name, items: items.map((it) => ({ id: it.id, label: label(it) })) }));
  return queueHref(items[pos].id);
}

/** startShuffle queues a show's or a season's episodes, drawn by the server. */
export function startShuffle(episodes, label, store = sessionStorage) {
  return startQueue(makeQueue({ shuffle: episodes })?.items || [], { name: 'Shuffle', label }, store);
}

/**
 * queueAround finds a title in the kept order: its neighbors and place.
 * null when it isn't part of one, such as a link opened in another tab.
 * @param {number} id
 */
export function queueAround(id, store = sessionStorage) {
  let q;
  try { q = JSON.parse(store.getItem(KEY) || 'null'); } catch { return null; }
  const list = q?.items || [];
  const i = list.findIndex((e) => e.id === id);
  return i < 0 ? null : { prev: list[i - 1] || null, next: list[i + 1] || null, place: `${q.name} · ${i + 1} of ${list.length}` };
}
