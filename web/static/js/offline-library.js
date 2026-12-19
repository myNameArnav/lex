// This module also runs directly from the worker's precache. No dependencies.
// One trusted account per browser. Transactions serialize edits across tabs.
const KEY = 'lex.offline.user';
export function owner() {
  try { return Number(localStorage.getItem(KEY)) || 0; } catch { return 0; }
}

function database() {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open('lex-offline', 1);
    open.onupgradeneeded = () => open.result.createObjectStore('library');
    open.onerror = () => reject(open.error);
    open.onsuccess = () => resolve(open.result);
  });
}

async function transaction(fn) {
  const db = await database();
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction('library', 'readwrite');
      const store = tx.objectStore('library');
      const read = store.get('saved');
      let result;
      read.onsuccess = () => {
        try { result = fn(store, read.result); }
        catch (e) { tx.abort(); reject(e); }
      };
      tx.oncomplete = () => resolve(result);
      tx.onabort = () => reject(tx.error || Error('Storage unavailable'));
    });
  } finally { db.close(); }
}

export async function enable(uid) {
  await transaction(store => {
    store.put({ uid, titles: [], pending: [], art: {} }, 'saved');
  });
  localStorage.setItem(KEY, String(uid));
}

export async function forget(uid = owner()) {
  if (!uid || uid !== owner()) return;
  localStorage.removeItem(KEY);
  await transaction((store, data) => { if (data?.uid === uid) store.clear(); });
}

export function library(uid, change = null) {
  return transaction((store, data) => {
    if (!uid || owner() !== uid || data?.uid !== uid) return null;
    if (change) {
      change(data);
      store.put(data, 'saved');
    }
    return data;
  });
}

// Project just display fields. Never persist a response, file, link or token.
export function titles(path, data) {
  const route = path.split('?')[0];
  let items;
  if (route === '/api/home') items = data.rows.flatMap(row => row.items || []);
  else if (['/api/items', '/api/watchlist', '/api/favorites'].includes(route)) items = data.items;
  else if (route === '/api/search') items = [...data.movies, ...data.shows, ...data.episodes];
  else if (/^\/api\/items\/\d+$/.test(route)) items = [data.item, ...(data.children || [])];
  else if (/^\/api\/items\/\d+\/children$/.test(route)) items = data;
  else return [];
  return items.filter(it => it && Number.isSafeInteger(it.id) && ['movie', 'show', 'season', 'episode'].includes(it.kind))
    .slice(0, 200).map(it => ({
      id: it.id, title: it.title.slice(0, 250), kind: it.kind, year: it.year,
      show: it.showTitle?.slice(0, 250), season: it.season, episode: it.episode,
      premiere: it.premiere, episodeEnd: it.episodeEnd,
      overview: it.overview?.slice(0, 800), position: it.userData?.position || 0,
      watchlist: route === '/api/watchlist' || !!it.userData?.watchlist,
    }));
}

export function remember(data, fresh, fullWatchlist = false) {
  if (fullWatchlist) for (const it of data.titles) it.watchlist = false;
  const byId = new Map([...data.titles].reverse().map(it => [it.id, it]));
  for (const it of [...fresh].reverse()) {
    byId.delete(it.id);
    byId.set(it.id, it);
  }
  data.titles = [...byId.values()].reverse().slice(0, 200);
  for (const change of data.pending) apply(data, change);
  for (const id of Object.keys(data.art)) if (!data.titles.some(it => it.id === +id)) delete data.art[id];
}

function apply(data, change) {
  const it = data.titles.find(it => it.id === change.id);
  if (it) it[change.field] = change.body[change.field];
}

export function enqueue(data, change) {
  const index = data.pending.findIndex(c => c.id === change.id && c.field === change.field);
  if (index >= 0) {
    if (data.pending[index].time > change.time) return;
    data.pending.splice(index, 1);
  }
  if (data.pending.length >= 200) throw Error('Offline queue is full');
  data.pending.push(change);
  apply(data, change);
}

export function watchChange(id, watchlist) {
  return { id, field: 'watchlist', time: Date.now(), body: { watchlist } };
}

// Saved entries can predate a change on another device. Treat their
// watch state as unknown until we're back online, including older entries.
export function savedPresentation(it, hide) {
  if (!hide || it.kind !== 'episode') return it;
  const date = /^(\d{4})-(\d{2})-(\d{2})$/.exec(it.premiere || '');
  const daily = date && +date[1] === it.season && +date[2] * 100 + +date[3] === it.episode;
  const title = daily ? it.premiere : 'S' + it.season + ' E' + it.episode + (it.episodeEnd ? '–' + it.episodeEnd : '');
  return { ...it, title, overview: '', protected: true };
}

async function browse(root, uid) {
  let data = await library(uid);
  if (!data || uid !== owner()) return;
  const intro = document.querySelector('.empty.offline');
  intro.classList.add('compact');
  root.hidden = false;
  const search = /** @type {HTMLInputElement} */ (document.getElementById('saved-search'));
  const filter = document.getElementById('saved-filter');
  const status = document.getElementById('saved-count');
  const list = document.getElementById('saved-list');
  const urls = new Map();
  let onlyWatchlist = false;
  const revealed = new Set();
  const el = (tag, text) => {
    const node = document.createElement(tag);
    node.textContent = text;
    return node;
  };
  function render() {
    const query = search.value.trim().toLowerCase();
    list.replaceChildren();
    const hide = localStorage.getItem('lex.hideSpoilers.' + uid) === 'true';
    const matches = data.titles.map(it => savedPresentation(it, hide && !revealed.has(it.id))).filter(it => (!onlyWatchlist || it.watchlist) &&
      [it.title, it.show, it.year].join(' ').toLowerCase().includes(query));
    status.textContent = matches.length + ' of ' + data.titles.length + ' saved · ' +
      (data.pending.length ? data.pending.length + ' waiting to sync' : 'Playback needs a connection');
    for (const it of matches) {
      const card = document.createElement('article');
      const art = data.art[it.id];
      if (art && !it.protected) {
        if (!urls.has(it.id)) urls.set(it.id, URL.createObjectURL(art));
        const img = new Image();
        img.alt = '';
        img.src = urls.get(it.id);
        card.append(img);
      }
      const info = document.createElement('div');
      const label = [it.show, it.protected ? '' : it.kind === 'episode' ? 'S' + it.season + ' E' + it.episode : it.year,
        it.position >= 30 ? Math.floor(it.position / 60) + ' min in' : ''].filter(Boolean).join(' · ');
      info.append(el('h3', it.title), el('small', label));
      if (it.protected) {
        const reveal = document.createElement('button');
        reveal.className = 'btn sm';
        reveal.textContent = 'Reveal details';
        reveal.onclick = () => { revealed.add(it.id); render(); };
        info.append(reveal);
      }
      if (it.overview) {
        const details = document.createElement('details');
        details.append(el('summary', 'Overview'), el('p', it.overview));
        info.append(details);
      }
      if (it.kind === 'movie' || it.kind === 'show') {
        const button = document.createElement('button');
        button.className = 'btn sm';
        button.textContent = it.watchlist ? '✓ Watchlist' : '+ Watchlist';
        button.setAttribute('aria-pressed', String(it.watchlist));
        button.setAttribute('aria-label', 'Watchlist for ' + it.title);
        button.onclick = async () => {
          button.disabled = true;
          try {
            data = await library(uid, d => enqueue(d, watchChange(it.id, !it.watchlist)));
            if (data) render();
          } catch { status.textContent = 'Could not save this change.'; button.disabled = false; }
        };
        info.append(button);
      }
      card.append(info);
      list.append(card);
    }
    if (!matches.length) list.append(el('p', data.titles.length ? 'No matching titles.' : 'Browse titles online to save them here.'));
  }
  search.oninput = render;
  filter.onclick = () => {
    onlyWatchlist = !onlyWatchlist;
    filter.setAttribute('aria-pressed', String(onlyWatchlist));
    render();
  };
  document.getElementById('saved-clear').onclick = async () => {
    if (!confirm('Remove saved titles and unsynced changes from this browser?')) return;
    await forget(uid);
    location.reload();
  };
  render();
}

if (typeof document !== 'undefined' && document.getElementById('saved-library') && owner()) {
  const uid = owner();
  const check = () => { if (owner() !== uid) location.reload(); };
  window.addEventListener('storage', e => {
    if (e.key === 'lex.hideSpoilers.' + uid) location.reload();
    else check();
  });
  window.addEventListener('pageshow', check);
  browse(document.getElementById('saved-library'), uid).catch(() => {});
}
