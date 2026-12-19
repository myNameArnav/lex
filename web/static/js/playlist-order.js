// Playlist order helpers (views/playlists.js), free of the DOM for tests.

/** moveItem returns list with the entry at from moved to index to. */
export function moveItem(list, from, to) {
  const out = list.slice();
  if (from < 0 || from >= out.length) return out;
  to = Math.max(0, Math.min(out.length - 1, to));
  const [x] = out.splice(from, 1);
  out.splice(to, 0, x);
  return out;
}

/** shuffled returns a copy of list in random order (Fisher–Yates). */
export function shuffled(list, rand = Math.random) {
  const out = list.slice();
  for (let i = out.length - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [out[i], out[j]] = [out[j], out[i]];
  }
  return out;
}

/** addedMessage is the toast after adding a title to a playlist. */
export function addedMessage(added, name, kind) {
  if (!added) return `Already in ${name}`;
  if (kind === 'show' || kind === 'season') return `Added ${added} episode${added === 1 ? '' : 's'} to ${name}`;
  return `Added to ${name}`;
}
