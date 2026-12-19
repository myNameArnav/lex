import { prefs } from '../prefs.js';
// "Find a line": search what's said in a movie, an episode or a whole show
// (its subtitles) and jump straight to that moment.

import { h, clear, icons, fmtTime, modal, langName, plural, debounce, latest } from '../ui.js';
import { api } from '../api.js';
import { prefs } from '../prefs.js';
import { trackKey, trackPrefs } from '../track-memory.js';
import { play } from '../app.js';

/** @typedef {import('../../../types/api.gen').Item} Item */
/** @typedef {import('../../../types/api.gen').fileView} fileView */

// Starting a moment early catches the start of the line.
const LEAD_IN = 1.5;

// linesButton opens the search. Movies and episodes need a text subtitle to
// search; a show's episodes are checked by the server.
/** @param {Item} it @param {fileView} [file] */
export function linesButton(it, file) {
  if (it.kind !== 'show' && !file?.subtitles?.some((s) => s.textSub)) return null;
  const label = it.kind === 'show' ? 'Find a line in any episode' : 'Find a line';
  return h('button', { class: 'btn lg icon', title: label, 'aria-label': label, 'aria-haspopup': 'dialog', dataset: { focusKey: `lines-${it.id}` }, html: icons.textSearch, onclick: () => linesDialog(it, file) });
}

/** @param {Item} it @param {fileView} [file] */
export function linesDialog(it, file) {
  const show = it.kind === 'show';
  const lang = trackPrefs(trackKey(it), prefs.get).subLang || '';
  const input = h('input', { type: 'search', class: 'lines-q', placeholder: show ? 'Something said in any episode' : 'Something said in it', 'aria-label': 'Line to find', autocomplete: 'off', spellcheck: false, enterkeyhint: 'search' });
  const status = h('p', { class: 'muted small lines-status', role: 'status', 'aria-live': 'polite' }, ' ');
  const list = h('div', { class: 'lines-list', role: 'list', 'aria-label': 'Matching lines' });
  let poll = 0, closed = false;
  const next = latest();
  // What the status line says with nothing typed: for a show, how many
  // episodes can be searched, known as soon as the dialog opens.
  let idle = ' ';

  const search = async () => {
    clearTimeout(poll);
    const q = input.value.trim();
    const signal = next();
    if (!q) {
      clear(list);
      status.textContent = idle;
      return;
    }
    list.setAttribute('aria-busy', 'true');
    let r;
    try {
      r = await api(`/api/items/${it.id}/lines?${new URLSearchParams({ q, lang, ...(file && !show ? { file: String(file.id) } : {}) })}`, { signal });
    } catch (ex) {
      if (signal.aborted) return;
      list.removeAttribute('aria-busy');
      clear(list);
      status.textContent = ex.message;
      return;
    }
    if (signal.aborted || closed) return;
    list.removeAttribute('aria-busy');
    clear(list).append(...r.hits.map((x) => hitRow(x, show, m)));
    status.textContent = summary(r, show);
    // Subtitles still being read out of the file: look again shortly.
    if (r.pending) poll = setTimeout(search, show ? 5000 : 2500);
  };

  const typed = debounce(search, 220);
  input.addEventListener('input', typed);
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); typed.cancel(); /** @type {HTMLElement} */ (list.querySelector('button'))?.click(); }
    if (e.key === 'ArrowDown') { e.preventDefault(); /** @type {HTMLElement} */ (list.querySelector('button'))?.focus(); }
  });
  list.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const btns = [...list.querySelectorAll('button')];
    const i = btns.indexOf(/** @type {HTMLButtonElement} */ (document.activeElement));
    if (i < 0) return;
    e.preventDefault();
    if (e.key === 'ArrowUp' && i === 0) input.focus();
    else btns[Math.max(0, Math.min(btns.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))].focus();
  });

  const m = modal({ title: show ? `Find a line in ${it.title}` : 'Find a line', wide: true, body: [input, status, list],
    onClose: () => { closed = true; typed.cancel(); clearTimeout(poll); } });
  input.focus();
  if (show) {
    api(`/api/items/${it.id}/lines?${new URLSearchParams({ check: '1', lang })}`).then((r) => {
      if (closed || !r.titles) return;
      if (r.noSubs >= r.titles) {
        idle = `No episode of ${it.title} has text subtitles to search`;
        input.readOnly = true;
        input.placeholder = 'Nothing to search';
      } else if (r.noSubs) {
        idle = `${r.titles - r.noSubs} of ${r.titles} episodes have text subtitles to search`;
      }
      if (!input.value.trim()) status.textContent = idle;
    }).catch(() => {});
  }
}

function summary(r, show) {
  const bits = [];
  if (!r.total) bits.push('No lines match');
  else if (r.total > r.hits.length) bits.push(`First ${r.hits.length} of ${r.total} lines`);
  else bits.push(plural(r.total, 'line'));
  if (!show && r.lang) bits.push(`${langName(r.lang)} subtitles`);
  const searched = r.titles - r.noSubs - r.pending;
  if (show && r.pending) bits.push(`still reading ${plural(r.pending, 'episode')} (${searched} of ${r.titles} searched)`);
  else if (!show && r.pending) bits.push('still reading the subtitles');
  if (show && r.noSubs) bits.push(`${r.noSubs} episode${r.noSubs === 1 ? ' has' : 's have'} no text subtitles`);
  if (!show && r.noSubs) return 'This title has no text subtitles to search';
  return bits.join(' · ');
}

function hitRow(x, show, m) {
  const chars = [...x.text];
  const [a, b] = x.match;
  const text = h('span', { class: 'lines-text' }, chars.slice(0, a).join(''), h('mark', null, chars.slice(a, b).join('')), chars.slice(b).join(''));
  const where = show ? `S${x.season} E${x.episode}` : '';
  const at = fmtTime(x.start);
  return h('div', { role: 'listitem' }, h('button', { type: 'button', class: 'lines-hit', 'aria-label': `${where ? `${where}, ` : ''}${at}: ${x.text}`,
    onclick: () => { m.close(); play(x.itemId, Math.max(0, x.start - LEAD_IN)); } },
  h('span', { class: 'lines-at' }, where ? h('span', { class: 'lines-ep' }, where) : null, h('span', { class: 'mono' }, at)),
  h('span', { class: 'lines-main' }, text, show && !prefs.get('hideSpoilers') && x.title ? h('span', { class: 'lines-sub' }, x.title) : null),
  h('span', { class: 'lines-play', 'aria-hidden': 'true', html: icons.play })));
}
