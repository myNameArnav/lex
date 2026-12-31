// Account settings: changing your password, and your signed-in devices.

import { h, confirmDialog, fmtDate, fmtDateShort, timeAgo, run } from '../ui.js';
import { api } from '../api.js';
import { state, refreshSoft, setLeaveGuard, focusAfterRoute } from '../app.js';
import { field, formActions, formErrors, submitInline, actionsTh } from './forms.js';

export const PW_RULE = { minlength: 12, maxlength: 72 };

export const PW_MSG = 'Use 12 to 72 characters. Accented letters and emoji count as more than one.';

export const pwLength = (v) => { const n = new TextEncoder().encode(v).length; return n >= 12 && n <= 72; };

export async function accountSection() {
  const devs = await api('/api/me/devices');
  const cur = h('input', { type: 'password', name: 'current-password', autocomplete: 'current-password', required: true });
  const n1 = h('input', { type: 'password', name: 'new-password', autocomplete: 'new-password', required: true, ...PW_RULE });
  const n2 = h('input', { type: 'password', name: 'confirm-password', autocomplete: 'new-password', required: true, ...PW_RULE });
  const errors = formErrors('account-pw-err', [cur, n1, n2]);
  const btn = h('button', { class: 'btn primary', type: 'submit' }, 'Change password');
  // Wrong or empty tries count toward the sign-in limit, so nothing is sent
  // until the form is complete.
  const onsubmit = async (e) => {
    e.preventDefault();
    errors.reset();
    const empty = [cur, n1, n2].filter((i) => !i.value);
    if (empty.length) return errors.fail(empty[0] === cur ? 'Enter your current password' : 'Enter the new password twice', ...empty);
    if (!pwLength(n1.value)) return errors.fail(PW_MSG, n1);
    if (n1.value !== n2.value) return errors.fail('The new passwords don’t match', n2);
    if (await submitInline(btn, errors, () => api('/api/me/password', { method: 'PUT', body: { current: cur.value, new: n1.value } }), 'Password changed. Your other devices were signed out',
      (m) => (/current/i.test(m) ? [cur] : /password must/i.test(m) ? [n1] : []))) cur.value = n1.value = n2.value = '';
  };
  return h('div', { class: 'form' }, h('form', { class: 'form-section', dataset: { searchSection: 'Password' }, novalidate: true, onsubmit },
    h('h2', null, `Signed in as ${state.me.name}`),
    h('p', { class: 'muted', style: { margin: 0 } }, state.me.isAdmin ? 'Admin' : 'User'),
    // Lets password managers file the new password under this account.
    h('input', { type: 'text', name: 'username', autocomplete: 'username', value: state.me.name, hidden: true, readonly: true, tabindex: -1 }),
    field('Current password', cur), field('New password', n1, 'At least 12 characters.'), field('Confirm new password', n2),
    formActions(btn, errors.err)), myDevices(devs));
}

// Long device lists show the most recent few, and the rest on request. The
// choice survives the soft refresh after a sign-out, so the list doesn't
// fold up under the user.
const SHOWN = 10;
const expanded = new Set();

// deviceRows lays out a devices table body: the first SHOWN rows (the
// current device always among them), then a "Show all N" button.
function deviceRows(id, devs, row) {
  const cur = devs.filter((d) => d.current);
  const ordered = [...cur, ...devs.filter((d) => !d.current)];
  if (ordered.length <= SHOWN + 2 || expanded.has(id)) return { rows: ordered.map(row), more: null };
  const rows = ordered.slice(0, SHOWN).map(row);
  const rest = ordered.slice(SHOWN);
  const more = h('div', { class: 'row devices-more' }, h('button', { type: 'button', class: 'btn sm', dataset: { focusKey: `${id}-more` }, onclick: (e) => {
    expanded.add(id);
    const table = /** @type {HTMLElement} */ (e.currentTarget).closest('.form-section').querySelector('table');
    const added = rest.map(row);
    table.append(...added);
    more.remove();
    // Focus moves to the first row that appeared, not to <body>.
    /** @type {HTMLElement | null} */ (added[0]?.querySelector('button'))?.focus();
  } }, `Show all ${ordered.length}`));
  return { rows, more };
}


/**
 * devicesTable is a signed-in devices table, most recently used first, each
 * with Sign out (this device signs out here; another asks first). who(d)
 * names a device in the confirm, toast and label; again ends the confirm.
 * user adds a User column (everyone's devices).
 * @param {string} id which list (remembers whether it's expanded)
 * @param {any[]} devs
 * @param {{ path: string, focus: string, who: (d: any) => string, again: string, user?: boolean }} o
 */
export function devicesTable(id, devs, { path, focus, who, again, user = false }) {
  const signOut = async (e, d) => {
    const btn = e.currentTarget;
    if (d.current) {
      // Same as the account menu's Sign out.
      if (await run(btn, () => api('/api/auth/logout', { method: 'POST' }))) { setLeaveGuard(null); location.hash = ''; location.reload(); }
      return;
    }
    if (!(await confirmDialog(`Sign out ${who(d)} (${d.ip})? ${again}`, 'Sign out', true, 'Sign out device?'))) return;
    if (!(await run(btn, () => api(`${path}/${d.prefix}`, { method: 'DELETE' }), `Signed out ${who(d)}`))) return;
    // The row goes away: keep focus in the list, on the next row's button.
    const i = devs.indexOf(d), next = devs[i + 1] || devs[i - 1];
    if (next) focusAfterRoute(`${focus}-${next.prefix}`);
    refreshSoft();
  };
  const { rows, more } = deviceRows(id, devs, (d) => h('tr', null, user ? h('td', null, h('b', null, d.userName)) : null,
    h('td', { class: 'nowrap' }, user ? d.client : h('b', null, d.client), d.current ? [' ', h('span', { class: 'chip this-device' }, 'This device')] : null),
    h('td', { class: 'mono' }, d.ip), h('td', { class: 'nowrap', 'data-label': 'Signed in', title: fmtDate(d.created) }, fmtDateShort(d.created)), h('td', { class: 'nowrap', 'data-label': 'Last seen' }, timeAgo(d.lastSeen)),
    // One device at a time is routine, so it isn't red (Account's Sign out
    // everywhere else is).
    h('td', null, h('div', { class: 'row wrap tbl-actions' }, h('button', { class: 'btn sm', dataset: { focusKey: `${focus}-${d.prefix}` },
      'aria-label': d.current ? 'Sign out here (this device)' : `Sign out ${who(d)} (${d.ip})`, onclick: (e) => signOut(e, d) }, d.current ? 'Sign out here' : 'Sign out')))));
  return [h('div', { class: 'table-wrap' }, h('table', { class: 'tbl stack' },
    h('tr', null, user ? h('th', null, 'User') : null, h('th', null, 'Client'), h('th', null, 'IP'), h('th', null, 'Signed in'), h('th', null, 'Last seen'), actionsTh()), rows)), more];
}

// "Your devices" on the Account page: the user's own sessions, each with Sign
// out, plus Sign out everywhere else. Admins also see everyone's on Devices.
function myDevices(devs) {
  const others = devs.filter((d) => !d.current).length;
  const signOutOthers = async (e) => {
    if (!(await confirmDialog(`Sign out ${others === 1 ? 'your other device' : `your ${others} other devices`}? You stay signed in here.`, 'Sign out', true, 'Sign out everywhere else?'))) return;
    if (await run(e.currentTarget, () => api('/api/me/devices', { method: 'DELETE' }), 'Signed out everywhere else')) refreshSoft();
  };
  return h('div', { class: 'form-section' },
    h('div', { class: 'row wrap section-head' }, h('h2', { class: 'grow' }, 'Your devices', h('span', { class: 'muted section-count' }, ` · ${devs.length}`)),
      others ? h('button', { class: 'btn sm danger', type: 'button', dataset: { focusKey: 'sign-out-others' }, onclick: signOutOthers }, 'Sign out everywhere else') : null),
    h('p', { class: 'muted', style: { margin: 0 } }, 'A device is signed out after 90 days without use, or after 30 if it was only used on the day it signed in. Changing your password also signs out every other device.'),
    devicesTable('my-devices', devs, { path: '/api/me/devices', focus: 'my-device', who: (d) => d.client, again: 'It will need to sign in again.' }));
}
