import { episodeArt, protectedEpisode } from '../spoilers.js';
// Playlists: each user's own lists of movies and episodes, played in order.
// The Playlists tab of My list, a playlist's page, and the Add to playlist
// dialog. Playback goes through the player's queue (player/queue.js).

import { h, clear, icons, toast, modal, spinner, lazyImg, run, confirmDialog, emptyState, fmtEpisode, fmtDuration } from '../ui.js';
import { api, img } from '../api.js';
import { openPlayer, isPlayerOpen } from '../player-loader.js';
import { notFound, refreshSoft } from '../app.js';
import { rove } from './cards.js';
import { moveItem, shuffled, addedMessage } from '../playlist-order.js';

/** @typedef {import('../../../types/api.gen').Playlist} Playlist */
/** @typedef {import('../../../types/api.gen').Item} Item */

export const PLAYLISTS_HINT = 'Use “Add to playlist” in a title’s More menu to line up a marathon, or mix episodes from different shows.';

const countLabel = (n) => `${n} title${n === 1 ? '' : 's'}`;

// playlistCard is a playlist in the Playlists tab: its first title's
// poster, name and size.
/** @param {Playlist} p */
function playlistCard(p) {
  const art = h('div', { class: 'art' }, h('div', { class: 'ph', 'aria-hidden': 'true' }, p.name),
    p.coverId ? lazyImg(img({ id: p.coverId, updatedAt: p.updatedAt }, 'poster', 320), '') : null);
  return h('div', { class: 'card poster' }, h('a', { class: 'card-link', href: `#/playlist/${p.id}`, 'aria-label': `${p.name}, ${countLabel(p.count)}`, dataset: { focusKey: `playlist-${p.id}` } },
    art, h('div', { class: 'meta' }, h('div', { class: 't', title: p.name }, p.name), h('div', { class: 's' }, countLabel(p.count)))));
}

// newPlaylistDialog asks for a name and creates the playlist (with a
// first title when itemId is set). Resolves to the response, or null.
/** @param {{ itemId?: number, title?: string }} [options] */
export function newPlaylistDialog({ itemId, title = 'New playlist' } = {}) {
  return new Promise((resolve) => {
    let result = null;
    const name = h('input', { type: 'text', maxlength: 100, placeholder: 'Friday movie night', 'aria-label': 'Playlist name', autocomplete: 'off' });
    const create = async () => {
      if (!name.value.trim()) { name.focus(); return; }
      if (await run(btn, async () => { result = await api('/api/playlists', { method: 'POST', body: { name: name.value, itemId } }); })) m.close();
    };
    const btn = h('button', { class: 'btn primary', type: 'button', onclick: create }, 'Create');
    const m = modal({ title, body: h('form', { onsubmit: (e) => { e.preventDefault(); create(); } }, name),
      actions: [h('button', { class: 'btn', type: 'button', onclick: () => m.close() }, 'Cancel'), btn],
      onClose: () => resolve(result) });
    name.focus();
  });
}

// playlistsPanel is the Playlists tab: a grid of playlists, and New playlist.
/** @param {Playlist[]} list */
export function playlistsPanel(list) {
  const create = async () => {
    const r = await newPlaylistDialog();
    if (r) location.hash = `#/playlist/${r.playlist.id}`;
  };
  const newBtn = h('button', { class: 'btn', type: 'button', onclick: create }, h('span', { html: icons.plus }), 'New playlist');
  if (!list.length) return emptyState({ level: 'h2', title: 'No playlists yet', text: PLAYLISTS_HINT, actions: [newBtn] });
  return h('div', null, h('div', { class: 'row', style: { margin: '4px 0 14px' } }, newBtn),
    rove(h('div', { class: 'grid' }, list.map(playlistCard)), { grid: true, label: 'Playlists' }));
}

// addToPlaylist picks one of the user's playlists (or a new one) for it: a
// movie or episode, or a show's or season's episodes.
/** @param {{ id: number, kind: string, title: string }} it */
export async function addToPlaylist(it) {
  const list = h('div', { class: 'pl-pick' }, spinner());
  const m = modal({ title: `Add to playlist: ${displayTitle(it)}`, body: [list],
    actions: [h('button', { class: 'btn', type: 'button', onclick: () => m.close() }, 'Cancel'),
      h('button', { class: 'btn primary', type: 'button', onclick: async () => {
        m.close();
        const r = await newPlaylistDialog({ itemId: it.id, title: 'New playlist' });
        if (r) toast(addedMessage(r.added, r.playlist.name, it.kind), 'ok');
      } }, h('span', { html: icons.plus }), 'New playlist')] });
  let ps;
  try {
    ps = (await api('/api/playlists')).playlists;
  } catch (ex) {
    clear(list).append(h('p', { class: 'bad', role: 'alert' }, ex.message));
    return;
  }
  clear(list);
  if (!ps.length) list.append(h('p', { class: 'muted' }, 'You have no playlists yet. Make one with New playlist.'));
  for (const p of ps) {
    const b = h('button', { type: 'button', class: 'pl-pick-row', onclick: async () => {
      let r;
      if (await run(b, async () => { r = await api(`/api/playlists/${p.id}/items`, { method: 'POST', body: { itemId: it.id } }); })) {
        m.close();
        toast(addedMessage(r.added, p.name, it.kind), 'ok');
      }
    } }, h('span', { class: 'pl-pick-name' }, p.name), h('span', { class: 'small muted' }, countLabel(p.count)));
    list.append(b);
  }
  list.querySelector('button')?.focus();
}

const displayTitle = it => protectedEpisode(it) ? fmtEpisode(it) : it.title;

// rowSub is the line under a playlist row's title.
/** @param {Item} it */
function rowSub(it) {
  if (protectedEpisode(it)) return it.showTitle || '';
  if (it.kind === 'episode') return [it.showTitle, fmtEpisode(it)].filter(Boolean).join(' · ');
  return it.year ? String(it.year) : '';
}

// playlistView is a playlist's page: Play, Shuffle, Rename, Delete, and the
// titles in order, which can be dragged (or moved with the arrows) and
// removed. Changes save at once.
/** @param {any} ctx @param {number} id */
export async function playlistView(ctx, id) {
  let r;
  try {
    r = await api(`/api/playlists/${id}`, { signal: ctx.signal });
  } catch (ex) {
    if (ex.status === 404) return notFound();
    throw ex;
  }
  const p = r.playlist;
  /** @type {Item[]} */
  let items = r.items;
  const onClose = () => { if (!isPlayerOpen()) refreshSoft(); };
  const play = (from = 0) => openPlayer({ queue: { items, pos: from, label: p.name }, onClose });

  const count = h('span', { class: 'count' });
  const playBtn = h('button', { class: 'btn primary lg', type: 'button', onclick: () => play(0) }, h('span', { html: icons.play }), 'Play');
  const shuffleBtn = h('button', { class: 'btn lg', type: 'button', onclick: () => openPlayer({ queue: { items: shuffled(items), label: `${p.name} · Shuffle` }, onClose }) }, h('span', { html: icons.shuffle }), 'Shuffle');
  const renameBtn = h('button', { class: 'btn lg', type: 'button', onclick: () => rename() }, h('span', { html: icons.edit }), 'Rename');
  const deleteBtn = h('button', { class: 'btn lg', type: 'button', onclick: async () => {
    if (!(await confirmDialog(`Delete “${p.name}”? The titles in it stay in your library.`, 'Delete', true, 'Delete playlist?'))) return;
    if (await run(deleteBtn, () => api(`/api/playlists/${p.id}`, { method: 'DELETE' }), 'Playlist deleted')) location.hash = '#/playlists';
  } }, h('span', { html: icons.trash }), 'Delete');
  const title = h('h1', { class: 'page-title' }, p.name);
  const list = h('ol', { class: 'pl-list', 'aria-label': p.name });
  const live = h('div', { class: 'sr-only', 'aria-live': 'polite' });

  const rename = async () => {
    const name = h('input', { type: 'text', value: p.name, maxlength: 100, 'aria-label': 'Playlist name', autocomplete: 'off' });
    const save = async () => {
      if (!name.value.trim()) { name.focus(); return; }
      let res;
      if (await run(ok, async () => { res = await api(`/api/playlists/${p.id}`, { method: 'PUT', body: { name: name.value } }); })) {
        p.name = res.playlist.name;
        title.textContent = p.name;
        list.setAttribute('aria-label', p.name);
        document.title = document.title.replace(/^[^·]*·/, `${p.name} ·`);
        m.close();
      }
    };
    const ok = h('button', { class: 'btn primary', type: 'button', onclick: save }, 'Save');
    const m = modal({ title: 'Rename playlist', body: h('form', { onsubmit: (e) => { e.preventDefault(); save(); } }, name),
      actions: [h('button', { class: 'btn', type: 'button', onclick: () => m.close() }, 'Cancel'), ok] });
    name.select();
  };

  // save sends the new order; on failure the page reloads what's stored.
  const save = async (next, message) => {
    const before = items;
    items = next;
    render();
    live.textContent = message;
    try {
      await api(`/api/playlists/${p.id}`, { method: 'PUT', body: { itemIds: items.map((it) => it.id) } });
    } catch (ex) {
      toast(ex.message, 'error');
      items = before;
      render();
    }
  };
  // move keeps focus on the button that moved the row, in its new place.
  const move = (from, to, which) => {
    if (to < 0 || to >= items.length) return;
    save(moveItem(items, from, to), `${displayTitle(items[from])} moved to position ${to + 1} of ${items.length}`)
      .then(() => list.children[to]?.querySelector(`[data-move="${which}"]`)?.focus());
  };
  let dragFrom = -1;
  const render = () => {
    const n = items.length;
    count.textContent = ['Playlist', countLabel(n), n ? fmtDuration(Math.max(60, items.reduce((s, it) => s + (it.duration || 0), 0))) : ''].filter(Boolean).join(' · ');
    playBtn.disabled = shuffleBtn.disabled = !n;
    clear(list);
    if (!n) list.append(h('li', { class: 'muted pl-empty' }, 'This playlist is empty. ' + PLAYLISTS_HINT));
    items.forEach((it, i) => {
      const row = h('li', { class: 'pl-row', draggable: 'true',
        ondragstart: (e) => { dragFrom = i; row.classList.add('dragging'); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', String(it.id)); },
        ondragend: () => { row.classList.remove('dragging'); dragFrom = -1; },
        ondragover: (e) => { if (dragFrom >= 0) { e.preventDefault(); row.classList.add('drop'); } },
        ondragleave: () => row.classList.remove('drop'),
        ondrop: (e) => { e.preventDefault(); row.classList.remove('drop'); if (dragFrom >= 0 && dragFrom !== i) save(moveItem(items, dragFrom, i), `${displayTitle(items[dragFrom])} moved to position ${i + 1} of ${n}`); },
      },
      h('span', { class: 'pl-grip', 'aria-hidden': 'true', html: icons.grip }),
      h('span', { class: 'pl-pos', 'aria-hidden': 'true' }, String(i + 1)),
      h('button', { type: 'button', class: 'pl-thumb', 'aria-label': `Play from ${displayTitle(it)}`, onclick: () => play(i) },
        protectedEpisode(it) ? episodeArt(it) : lazyImg(img(it, 'thumb', 240), ''), h('span', { class: 'pl-play', html: icons.play })),
      h('div', { class: 'pl-text' },
        h('a', { class: 'plain-link ellipsis', href: `#/item/${it.id}` }, displayTitle(it)),
        h('div', { class: 'small muted ellipsis' }, [rowSub(it), it.duration >= 60 ? fmtDuration(it.duration) : '', it.userData?.played ? 'Watched' : ''].filter(Boolean).join(' · '))),
      h('div', { class: 'pl-actions' },
        h('button', { type: 'button', class: 'btn icon ghost sm', dataset: { move: 'up' }, disabled: i === 0, 'aria-label': `Move ${displayTitle(it)} up`, html: icons.up, onclick: () => move(i, i - 1, i - 1 === 0 ? 'down' : 'up') }),
        h('button', { type: 'button', class: 'btn icon ghost sm down', dataset: { move: 'down' }, disabled: i === n - 1, 'aria-label': `Move ${displayTitle(it)} down`, html: icons.up, onclick: () => move(i, i + 1, i + 1 === n - 1 ? 'up' : 'down') }),
        h('button', { type: 'button', class: 'btn icon ghost sm', 'aria-label': `Remove ${displayTitle(it)} from the playlist`, html: icons.close, onclick: () => {
          save(items.filter((_, j) => j !== i), `${displayTitle(it)} removed`).then(() => (list.children[Math.min(i, items.length - 1)]?.querySelector('.pl-thumb') || playBtn).focus());
        } })));
      list.append(row);
    });
  };
  render();
  return h('div', { class: 'page' },
    h('div', { class: 'browse-head' }, h('div', { style: { minWidth: 0 } }, title, count)),
    h('div', { class: 'row wrap pl-buttons' }, playBtn, shuffleBtn, renameBtn, deleteBtn),
    items.length ? list : emptyState({ level: 'h2', title: 'This playlist is empty', text: PLAYLISTS_HINT, actions: [h('a', { class: 'btn primary', href: '#/' }, 'Browse titles')] }),
    live);
}
