// Marking one title watched or unwatched. Marking it watched clears its
// resume point on the server; this page remembers it, so that taking it back
// with the same toggle puts it there again.

import { api } from './api.js';

/** @typedef {import('../../types/api.gen').UserData} UserData */

/** @type {Map<number, { position: number, plays: number }>} */
const cleared = new Map();

/**
 * @param {{ id: number, userData?: Partial<UserData> | null }} it as it was before
 * @param {boolean} played
 * @returns {Promise<number>} the resume point it has now
 */
export async function setWatched(it, played) {
  const ud = it.userData || {}, was = cleared.get(it.id), plays = ud.playCount || 0;
  // Marking counted as a play. One more, or a new resume point, means it was
  // watched since.
  const position = !played && was && !ud.position && plays <= was.plays + 1 ? was.position : 0;
  await api(`/api/items/${it.id}/played`, { method: 'POST', body: position ? { played, position } : { played } });
  cleared.delete(it.id);
  if (played && ud.position > 0) cleared.set(it.id, { position: ud.position, plays });
  return position;
}
