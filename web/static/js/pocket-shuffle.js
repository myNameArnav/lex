// Pocket's shuffle: the player app only gets one file at a time, so the
// order lives here and each episode's page links to the next one. It is kept
// for the tab's session, because phones drop a page that waits behind the
// player and load it again on return.
import { makeQueue } from './player/queue.js';

const KEY = 'lex.pocketShuffle';

export const shuffleHref = (id) => `#/pocket/item/${id}?shuffle=1`;

/**
 * startShuffle keeps a new order and returns its first episode's page, or
 * null when there is nothing to play.
 * @param {any[]} episodes @param {(it: any) => string} label
 */
export function startShuffle(episodes, label, store = sessionStorage) {
  const q = makeQueue({ shuffle: episodes });
  if (!q) return null;
  store.setItem(KEY, JSON.stringify(q.items.map((e) => ({ id: e.id, label: label(e) }))));
  return shuffleHref(q.items[0].id);
}

/**
 * shuffleAround finds an episode in the kept order: its neighbors and place.
 * null when it isn't part of one, such as a link opened in another tab.
 * @param {number} id
 */
export function shuffleAround(id, store = sessionStorage) {
  let list;
  try { list = JSON.parse(store.getItem(KEY) || '[]'); } catch { return null; }
  const i = list.findIndex((e) => e.id === id);
  return i < 0 ? null : { prev: list[i - 1] || null, next: list[i + 1] || null, place: `${i + 1} of ${list.length}` };
}
