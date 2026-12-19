// The player and its helpers (MSE engine, audio effects, PGS…) load on
// demand, so a page load doesn't wait for them (#66). warmPlayer() starts
// the download once the first view is up, so pressing Play rarely waits.
// The sync checks answer for a player that isn't loaded yet: none is open.

import { toast, loadStyle } from './ui.js';

let mod = null;
let loading = null;

// The server lists the player's modules (this build's URLs) in a meta tag;
// preloading them all fetches the graph in one round trip, not one per
// import level.
function preloadGraph() {
  const meta = document.querySelector('meta[name="lex-player-modules"]');
  for (const href of (meta?.getAttribute('content') || '').split(' ')) {
    if (href) document.head.append(Object.assign(document.createElement('link'), { rel: 'modulepreload', href }));
  }
}

export function warmPlayer() {
  if (!loading) preloadGraph();
  // The player's stylesheet (#245) loads alongside it, and opening waits for both.
  loading ||= Promise.all([import('./player.js'), loadStyle('player')]).then(([m]) => (mod = m), (e) => { loading = null; throw e; });
  return loading;
}

export async function openPlayer(opts) {
  const origin = performance.now();
  try {
    return (await warmPlayer()).openPlayer({ ...opts, origin });
  } catch (e) {
    toast(`Couldn’t load the player: ${e.message}`, 'error');
    return null;
  }
}
export const isPlayerOpen = () => !!mod && mod.isPlayerOpen();
export const playerKind = () => (mod ? mod.playerKind() : null);
export const closePlayer = () => mod?.closePlayer();
export const pauseForOverlay = () => (mod ? mod.pauseForOverlay() : () => {});
