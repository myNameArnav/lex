import { api, observeOffline } from './api.js';
import { h, modal, run, toast } from './ui.js';
import { owner, enable, forget, library, titles, remember, enqueue, watchChange } from './offline-library.js';

let account = 0, syncing = false, retryTimer;
let artworkIDs = new Set();
const active = () => account && account === owner();
const storageError = () => toast('Couldn’t save offline data. Check browser storage.', 'error');

export function offlineAccount(uid) {
  account = uid;
  if (active()) library(uid).then(updateArtworkIDs).catch(storageError);
  if (owner() && owner() !== uid) forget().catch(storageError);
  if (active()) sync();
}

function updateArtworkIDs(saved) {
  if (saved && saved.uid === owner()) artworkIDs = new Set(saved.titles.slice(0, 40).map(it => it.id));
}

function logout() {
  account = 0;
  artworkIDs.clear();
  return forget().catch(storageError);
}
window.addEventListener('lex:unauthorized', logout);
observeOffline({ logout, browse, resume });
function browse(uid, path, data) {
  if (!uid || uid !== owner()) return;
  let fresh;
  try { fresh = titles(path, data); } catch { return; }
  if (fresh.length || path === '/api/watchlist') {
    artworkIDs = new Set([...fresh.map(it => it.id), ...artworkIDs].slice(0, 40));
    library(uid, saved => remember(saved, fresh, path === '/api/watchlist')).then(updateArtworkIDs).catch(storageError);
  }
}

// Take small thumbnails from images already shown. No extra server requests.
function capture(img) {
  if (!active() || !(img instanceof HTMLImageElement) || !img.naturalWidth) return;
  const url = new URL(img.src);
  const match = /^\/api\/items\/(\d+)\/image\/(poster|thumb)$/.exec(url.pathname);
  if (!match || url.origin !== location.origin) return;
  const uid = account, id = Number(match[1]);
  if (!artworkIDs.has(id)) return;
  const canvas = document.createElement('canvas');
  canvas.width = 120;
  canvas.height = 180;
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  const scale = Math.max(120 / img.naturalWidth, 180 / img.naturalHeight);
  const w = img.naturalWidth * scale, h = img.naturalHeight * scale;
  ctx.drawImage(img, (120 - w) / 2, (180 - h) / 2, w, h);
  canvas.toBlob(blob => {
    if (!blob || blob.size > 65536 || uid !== owner()) return;
    library(uid, saved => {
      const ids = saved.titles.slice(0, 40).map(it => it.id);
      if (!ids.includes(id)) return;
      for (const key of Object.keys(saved.art)) if (!ids.includes(+key)) delete saved.art[key];
      saved.art[id] = blob;
    }).catch(storageError);
  }, 'image/jpeg', 0.78);
}
document.addEventListener('load', e => capture(e.target), true);

function retry() {
  clearTimeout(retryTimer);
  retryTimer = setTimeout(sync, 30000);
}

function resume({ id, time, position, fileId }) {
  if (!active()) return;
  const change = { id, field: 'position', time, body: { fileId, position, recordedAt: Math.floor(time / 1000) } };
  library(account, saved => enqueue(saved, change)).then(retry).catch(storageError);
}

export async function setWatchlist(id, on) {
  const uid = account;
  const change = watchChange(id, on);
  try {
    await api(`/api/items/${id}/watchlist`, { method: 'POST', body: { Watchlist: on } });
  } catch (e) {
    if (!active() || uid !== account || ![0, 502, 503, 504].includes(e.status)) throw e;
    if (!await library(uid, saved => enqueue(saved, change))) throw e;
    toast('Watchlist change saved on this device.');
    retry();
    return;
  }
  if (active()) await library(uid, saved => {
    const it = saved.titles.find(t => t.id === id);
    if (it) it.watchlist = on;
    saved.pending = saved.pending.filter(c => c.id !== id || c.field !== 'watchlist' || c.time > change.time);
  }).catch(storageError);
}

async function sync() {
  if (!active() || syncing || document.hidden) return;
  const uid = account;
  syncing = true;
  try {
    let saved = await library(uid);
    while (saved?.pending.length && active() && account === uid) {
      const change = saved.pending[0];
      try {
        await api(`/api/items/${change.id}/offline`, { method: 'POST', body: { userId: uid, ...change.body }, timeout: 10000 });
      } catch (e) {
        if (e.status === 401) return;
        if (e.status === 409) { await forget(uid); return; }
        if (![400, 403, 404].includes(e.status)) { retry(); return; }
        toast('An offline change expired or is no longer available.', 'error');
      }
      saved = await library(uid, current => {
        // An edit made during the request must survive its acknowledgement.
        current.pending = current.pending.filter(c => c.id !== change.id || c.field !== change.field || c.time !== change.time);
      });
    }
  } catch { storageError(); }
  finally { syncing = false; }
}
window.addEventListener('lex:reconnected', sync);
window.addEventListener('online', sync);
document.addEventListener('visibilitychange', sync);

export async function offlineSettings() {
  const uid = account;
  try {
    const saved = active() && await library(uid);
    const button = h('button', { class: saved ? 'btn danger' : 'btn primary', type: 'button',
      onclick: () => run(button, async () => {
        if (uid !== account) return;
        if (saved) await forget(uid);
        else {
          if (!navigator.serviceWorker?.controller) throw Error('Offline startup needs HTTPS and an active service worker. Reload and try again.');
          await enable(uid);
          try {
            await Promise.all([api('/api/home'), api('/api/watchlist')]);
            updateArtworkIDs(await library(uid));
          } catch (e) {
            await forget(uid);
            throw e;
          }
          for (const img of document.images) capture(img);
        }
        dialog.close();
        toast(saved ? 'Offline data removed.' : 'Offline browsing enabled.');
      }) }, saved ? 'Turn off and clear' : 'Enable on this device');
    const dialog = modal({ title: 'Offline browsing', body: h('div', null,
      h('p', null, saved ? `${saved.titles.length} titles · ${Object.keys(saved.art).length} pictures · ${saved.pending.length} changes waiting to sync` :
        'Save up to 200 recent titles and 40 pictures. Browse and edit your watchlist offline. Playback still needs your server.'),
      h('p', null, saved ? 'Turning off or signing out removes saved titles and unsynced changes.' :
        'Only enable this on a trusted device. Anyone using this browser can see saved titles offline. Watchlist changes and resume points sync when Lex reconnects.')),
      actions: [button] });
  } catch { storageError(); }
}
