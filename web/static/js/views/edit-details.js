// Edit details: an admin sets a movie's or show's title, year, overview,
// genres and artwork by hand, for titles no provider knows or gets wrong.
// Edited fields are locked: metadata refreshes and Fix match keep them
// until they're reset here.

import { h, toast, modal, run, icons } from '../ui.js';
import { api, errorText, img } from '../api.js';
import { field } from '../admin/forms.js';
import { refreshSoft } from '../app.js';
import { DETAIL_LABELS, detailsBody } from '../details-form.js';

/** @typedef {import('../../../types/api.gen').Item} Item */

const ART_TYPES = 'image/jpeg,image/png,image/webp';

// editDetails opens the dialog for item id. onDone runs with the saved item
// after a change; by default the page redraws.
/** @param {number} id @param {{ onDone?: (it: Item) => any }} [options] */
export async function editDetails(id, { onDone = refreshSoft } = {}) {
  /** @type {Item} */
  let it;
  try {
    it = (await api(`/api/items/${id}`)).item;
  } catch (ex) {
    toast(ex.message, 'error');
    return;
  }
  const locked = new Set(it.lockedFields || []);
  const reset = new Set();
  // An upload changes the title at once; closing the dialog any way
  // afterwards redraws the page.
  let changed = false, notified = false;

  // resetNote is a locked field's note: edited by hand, with Reset (which
  // takes effect on Save) and Undo.
  const resetNote = (f, controls) => {
    if (!locked.has(f)) return null;
    const text = h('span', null, 'Edited by hand. ');
    const btn = h('button', { type: 'button', class: 'btn sm ghost', 'aria-pressed': 'false', onclick: () => {
      const on = !reset.has(f);
      if (on) reset.add(f); else reset.delete(f);
      btn.setAttribute('aria-pressed', String(on));
      btn.textContent = on ? 'Undo' : 'Reset';
      text.textContent = on ? 'Goes back to the metadata when you save. ' : 'Edited by hand. ';
      for (const c of controls) c.disabled = on;
    } }, 'Reset');
    return h('div', { class: 'small muted edit-note' }, text, btn);
  };

  const inputs = {
    title: h('input', { type: 'text', value: it.title, maxlength: 300, required: true, autocomplete: 'off' }),
    sortTitle: h('input', { type: 'text', value: it.sortTitle || '', maxlength: 300, placeholder: 'Same as the title', autocomplete: 'off' }),
    year: h('input', { type: 'number', value: it.year || '', min: 1850, max: 2200, placeholder: 'Unknown' }),
    overview: /** @type {HTMLTextAreaElement} */ (h('textarea', { rows: 5, maxlength: 10000 })),
    genres: h('input', { type: 'text', value: (it.genres || []).join(', '), placeholder: 'Comma-separated, e.g. Family, Home video', autocomplete: 'off' }),
  };
  inputs.overview.value = it.overview || '';
  const textField = (f) => field(DETAIL_LABELS[f], inputs[f], resetNote(f, [inputs[f]]));

  // An artwork tile shows the current image, uploads a new one at once and
  // can be reset like the other fields.
  const artTile = (kind) => {
    const w = kind === 'poster' ? 160 : 320;
    const pic = h('img', { src: img(it, kind, w), alt: '', onerror: (e) => { e.target.style.visibility = 'hidden'; } });
    const note = h('div');
    const file = /** @type {HTMLInputElement} */ (h('input', { type: 'file', accept: ART_TYPES, hidden: true, onchange: async () => {
      const f = file.files?.[0];
      file.value = '';
      if (!f) return;
      await run(up, async () => {
        const res = await fetch(`/api/items/${it.id}/image/${kind}`, { method: 'PUT', body: f, credentials: 'same-origin', headers: { 'Content-Type': f.type || 'application/octet-stream' } });
        const r = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(errorText(r.error) || `Upload failed (${res.status})`);
        it = r;
        changed = true;
        pic.style.visibility = '';
        pic.src = img(it, kind, w);
        if (!locked.has(kind)) {
          locked.add(kind);
          note.replaceChildren(resetNote(kind, [up]));
        }
      }, `${DETAIL_LABELS[kind]} uploaded`, { busyLabel: 'Uploading…' });
    } }));
    const up = h('button', { type: 'button', class: 'btn sm', 'aria-label': `Upload ${DETAIL_LABELS[kind].toLowerCase()}`, onclick: () => file.click() }, h('span', { html: icons.plus }), 'Upload…');
    const n = resetNote(kind, [up]);
    if (n) note.append(n);
    return h('div', { class: `edit-art-tile ${kind}`, role: 'group', 'aria-label': DETAIL_LABELS[kind] },
      h('span', { class: 'edit-art-label' }, DETAIL_LABELS[kind]), h('div', { class: 'edit-art-pic' }, pic), up, file, note);
  };

  const err = h('p', { class: 'bad small', role: 'alert' });
  const save = async () => {
    err.textContent = '';
    if (!reset.has('title') && !inputs.title.value.trim()) {
      err.textContent = 'Enter a title';
      inputs.title.focus();
      return;
    }
    const body = detailsBody(it, {
      title: inputs.title.value, sortTitle: inputs.sortTitle.value, year: inputs.year.value,
      overview: inputs.overview.value, genres: inputs.genres.value,
    }, reset);
    if (!body) {
      m.close();
      return;
    }
    const ok = await run(saveBtn, async () => {
      it = await api(`/api/items/${it.id}/details`, { method: 'PUT', body });
      changed = true;
    }, 'Details saved', { busyLabel: 'Saving…' });
    if (ok) m.close();
  };
  const saveBtn = h('button', { class: 'btn primary', type: 'button', onclick: save }, 'Save');
  const m = modal({ title: `Edit details: ${it.title}`, wide: true, dismissible: false, onClose: () => {
    if (changed && !notified) { notified = true; onDone(it); }
  }, body: [
    h('p', { class: 'help', style: { marginTop: 0 } }, 'Fill in or correct what the metadata provider is missing or gets wrong. Your changes are kept through metadata refreshes and Fix match until you reset them.'),
    h('form', { class: 'edit-details', novalidate: true, onsubmit: (e) => { e.preventDefault(); save(); } },
      textField('title'),
      h('div', { class: 'edit-pair' }, textField('sortTitle'), textField('year')),
      textField('overview'),
      textField('genres'),
      h('div', { class: 'edit-art' }, artTile('poster'), artTile('backdrop')),
      err),
  ], actions: [
    h('button', { class: 'btn', type: 'button', onclick: () => m.close() }, 'Cancel'),
    saveBtn] });
  inputs.title.focus();
}
