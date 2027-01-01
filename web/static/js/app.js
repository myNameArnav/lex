import { applyTheme, applyFont } from './theme.js';
import { prefs } from './prefs.js';
import { h, clear, icons, toast, spinner, popupMenu, closePopupMenu, confirmDialog, emptyState, loadStyle, debounce } from './ui.js';
import { compatRequest } from './caps.js';
import { titlePrefetch } from './title-prefetch.js';
import { api, clearPreviousLibrary } from './api.js';
import { installRecovery } from './recovery.js';
import { opensPocket } from './play-links.js';
import { connectionButton } from './connection.js';
import { openPlayer, isPlayerOpen, closePlayer, warmPlayer } from './player-loader.js';
import { installShortcuts, showShortcuts, MOD } from './shortcuts.js';
import { transition, prepareMorph, morphPending, ink } from './motion.js';
import { viewHistory } from './view-history.js';
import { homeView } from './views/home.js';
import { libraryView, earlyItemsPath } from './views/library.js';
import { myListView, collectionView, personView } from './views/lists.js';
import { playlistView } from './views/playlists.js';
import { searchView, searchPath } from './views/search.js';
import { itemView } from './views/title.js';
import { tvView } from './views/tv.js';
// admin.js imports this from here.
export { fixMatch } from './views/title.js';

/** @typedef {import('../../types/api.gen').User} User */
/** @typedef {import('../../types/api.gen').Library} Library */
/** @typedef {import('../../types/api.gen').serverCaps} ServerCaps */

// caps: the optional features this user can use, from the server (see /api/me).
// subsRemaining: OpenSubtitles downloads left today, once a search has said.
/** @type {{ me: User | null, caps: Partial<ServerCaps>, serverName: string, libraries: Library[], version: string, subsRemaining?: number | null }} */
export const state = { me: null, caps: {}, serverName: 'lex', libraries: [], version: '' };
const app = document.getElementById('app');
let mainEl = null, navEl = null, searchInput = null, myListBtn = null;
let routeToken = 0;
// A page still loading after SLOW_MS says so; after GIVE_UP_MS it stops
// waiting and offers Try again.
const SLOW_MS = 6000, GIVE_UP_MS = 20000;

// ---------- boot ----------
installShortcuts({
  // A page with its own search box (Settings) takes the shortcut first; pressed
  // again from there, it goes to the app's search.
  focusSearch: () => {
    const local = mainEl?.querySelector('[data-page-search]');
    const box = local && document.activeElement !== local ? local : searchInput;
    if (box?.isConnected) { box.focus(); box.select(); }
  },
  go: (hash) => { location.hash = hash; },
  libraries: () => state.libraries,
  liveTv: () => !!state.caps.liveTv,
});

// Session expiry (any 401): close whatever is open over the app and ask to
// sign in again; signing in returns to the same route.
window.addEventListener('lex:unauthorized', () => {
  if (!state.me) return;
  titles.clear();
  routeAbort?.abort();
  snapshots.clear();
  early.clear();
  state.me = null;
  routeToken++; // invalidates the current view, so its pollers and pending loads stop
  leaveGuard = null;
  document.querySelectorAll('dialog').forEach((d) => d.open && d.close());
  closePopupMenu();
  if (isPlayerOpen()) closePlayer();
  prefs.disconnect();
  renderAuth(false, 'Your session ended. Sign in again to continue.');
});

installRecovery(isPlayerOpen, toast);

// What boot needs comes in one round trip instead of one after another: the
// requests don't depend on each other, and on a remote link each costs as
// much as the server takes to answer all of them. `early` holds the ones a
// later step picks up (takeEarly) until the first view has asked for its own.
const early = new Map();
const titles = titlePrefetch(() => !!state.me && !isPlayerOpen(), compatRequest);
const titleLink = target => target?.closest?.('a[href^="#/item/"]');
document.addEventListener('pointerover', e => {
  if (e.pointerType !== 'mouse') return;
  const link = titleLink(e.target);
  if (link && link !== titleLink(e.relatedTarget)) titles.schedule(link);
});
document.addEventListener('pointerout', e => {
  if (titleLink(e.target) !== titleLink(e.relatedTarget)) titles.cancel();
});
document.addEventListener('focusin', e => {
  const link = titleLink(e.target);
  if (link?.matches(':focus-visible')) titles.schedule(link);
});
document.addEventListener('focusout', titles.cancel);
window.addEventListener('pagehide', titles.clear);

function fetchEarly(path) {
  const p = api(path);
  p.catch(() => {}); // whoever takes it handles the error
  early.set(path, p);
}
export function takeEarly(path, signal) {
  const p = early.get(path);
  early.delete(path);
  if (p) return p;
  return api(path, { signal });
}

export function titleRequests(id, ctx) {
  const { signal } = ctx;
  const path = '/api/items/' + id;
  const body = compatRequest();
  const hit = ctx.refreshed ? null : titles.take(path, signal, body);
  const details = () => takeEarly(path, signal);
  const verdict = () => api(path + '/compat', { method: 'POST', body, signal });
  return {
    data: ctx.load(path, () => hit ? hit.result.then(value => {
      // Recheck a cached watched flag before letting it expose details.
      // Compatibility and safe metadata can still come from the prefetch.
      if (prefs.get('hideSpoilers') && [value?.item, value?.prev, value?.next, value?.nextEpisode]
        .some(it => it?.kind === 'episode' && it.userData?.played)) return details();
      return value ?? details();
    }) : details()),
    compat: hit?.compat ? hit.compat.then(value => value ?? verdict()) : verdict(),
  };
}
// earlyViewPath is the request the view at the current hash starts with.
function earlyViewPath() {
  const { parts, query } = parseHash();
  if (!parts.length) return '/api/home';
  if (parts[0] === 'item' && /^\d+$/.test(parts[1] || '')) return `/api/items/${+parts[1]}`;
  if (parts[0] === 'library' && /^\d+$/.test(parts[1] || '')) return earlyItemsPath(+parts[1], query);
  if (parts[0] === 'search' && (query.get('q') || '').trim()) return searchPath(query.get('q') || '');
  return null;
}

function signedIn(me) {
  clearPreviousLibrary(me.user.id);
  state.me = me.user;
  state.caps = me.caps || {};
  prefs.connect(me.user.id, me.prefs,
    (userId, changes) => api('/api/me/prefs', { method: 'PATCH', body: { userId, changes }, keepalive: true, timeout: 10000 }),
    (err) => toast(err.status === 409 ? 'You’re signed in to a different account now. Reload to change settings.' : 'Couldn’t sync your preferences. Lex will try again next time.', 'error'));
  applyTheme();
  applyFont();
}

async function boot(autoRetry = true) {
  try {
    const infoReq = api('/api/public/info', { timeout: GIVE_UP_MS });
    const meReq = api('/api/me', { timeout: GIVE_UP_MS });
    meReq.catch(() => {});
    fetchEarly('/api/libraries');
    const viewPath = earlyViewPath();
    if (viewPath) fetchEarly(viewPath);
    const info = await infoReq;
    state.serverName = info.serverName;
    state.version = info.version;
    document.title = info.serverName;
    if (info.setupRequired) { early.clear(); return renderAuth(true); }
    const me = await meReq;
    signedIn(me);
    await startApp();
  } catch (e) {
    early.clear();
    if (e.status === 401) return renderAuth(false);
    const down = e.status === 0 || e.status >= 502;
    if (down && autoRetry) window.addEventListener('lex:reconnected', () => {
      if (app.querySelector('[data-boot-retry]')) boot(false);
    }, { once: true });
    clear(app).appendChild(h('main', { id: 'main' }, emptyState({
      title: down ? 'Can’t reach Lex' : 'Couldn’t start Lex', text: down ? 'It may be restarting. Try again in a moment.' : e.message, alert: true,
      actions: [h('button', { class: 'btn primary', dataset: { bootRetry: '1' }, onclick: () => { clear(app).appendChild(spinner()); boot(); } }, 'Try again')],
    })));
  }
}

// renderAuth shows the sign-in card, or the first-run admin form when setup
// is set. notice says why the user is here (e.g. their session ended).
function renderAuth(setup, notice = '') {
  clear(app);
  document.title = state.serverName;
  const describe = (...ids) => [notice ? 'auth-notice' : null, ...ids].filter(Boolean).join(' ');
  const name = h('input', { id: 'auth-name', name: 'username', type: 'text', autocomplete: 'username', autocapitalize: 'none', autocorrect: 'off', spellcheck: 'false', required: true, autofocus: true, 'aria-describedby': describe('auth-error') });
  const pass = h('input', { id: 'auth-password', name: 'password', type: 'password', autocomplete: setup ? 'new-password' : 'current-password', required: true, minlength: setup ? 12 : null, maxlength: setup ? 72 : null, 'aria-describedby': setup ? 'auth-password-help auth-error' : 'auth-error' });
  const pass2 = setup ? h('input', { id: 'auth-confirm', name: 'confirm-password', type: 'password', autocomplete: 'new-password', required: true, maxlength: 72, 'aria-describedby': 'auth-error' }) : null;
  const err = h('div', { class: 'err', id: 'auth-error', role: 'alert', 'aria-atomic': 'true' });
  // aria-label: the plain label is the name. Chrome would read the label's
  // CSS uppercase and the help (already the description) into it.
  const field = (label, input, help) => {
    input.setAttribute('aria-label', label);
    return h('label', { class: 'field', for: input.id }, h('span', null, label), input, help ? h('div', { class: 'help', id: 'auth-password-help' }, help) : null);
  };
  const invalid = (inputs) => inputs.forEach((input) => input.setAttribute('aria-invalid', 'true'));
  for (const input of [name, pass, pass2].filter(Boolean)) input.addEventListener('input', () => input.removeAttribute('aria-invalid'));
  const btn = h('button', { class: 'btn primary lg', type: 'submit' }, setup ? 'Create admin account' : 'Sign in');
  const form = h('form', { class: 'auth-card', onsubmit: async (e) => {
    e.preventDefault();
    err.textContent = '';
    [name, pass, pass2].filter(Boolean).forEach((input) => input.removeAttribute('aria-invalid'));
    if (setup && pass.value !== pass2.value) { err.textContent = 'Passwords don’t match.'; invalid([pass, pass2]); pass2.focus(); return; }
    btn.disabled = true;
    try {
      const r = await api(setup ? '/api/setup' : '/api/auth/login', { method: 'POST', body: { name: name.value, password: pass.value } });
      signedIn(r);
      await startApp();
      if (setup) location.hash = '#/settings/libraries';
    } catch (ex) {
      // Setup was finished elsewhere (another tab or device).
      if (setup && ex.status === 409) return renderAuth(false, 'Setup is already done. Sign in.');
      err.textContent = `${ex.message.replace(/\.$/, '')}.`;
      if (ex.status === 401) invalid([name, pass]);
      else if (setup && ex.status === 400) invalid([pass]);
      btn.disabled = false;
      pass.focus();
    }
  } },
  h('div', { class: 'logo' }, h('img', { src: '/favicon.svg', alt: '', width: 28, height: 28 }), h('span', null, state.serverName)),
  h('h1', null, setup ? 'Create the admin account' : 'Sign in'),
  notice ? h('p', { class: 'muted', id: 'auth-notice', role: 'status', style: { margin: 0 } }, notice) : null,
  setup ? h('p', { class: 'muted', style: { margin: 0 } }, 'This account manages libraries, users and settings.') : null,
  field('Username', name), field('Password', pass, setup ? 'At least 12 characters.' : null), pass2 ? field('Confirm password', pass2) : null, err, btn);
  app.appendChild(h('main', { class: 'auth' }, form));
  name.focus();
}

// Pocket: the phone view that hands playback to a player app. It owns the
// page while the hash is under #/pocket; leaving it reloads into the full app.
const POCKET = '#/pocket';
async function startPocket() {
  const [m] = await Promise.all([import('./views/pocket.js'), loadStyle('pocket')]);
  m.start(app, state);
}

async function startApp() {
  history.scrollRestoration = 'manual';
  // Phones open Pocket instead of the home page, unless they chose the full
  // app; anything else opens it only after choosing it from the user menu.
  let stored = null;
  try { stored = localStorage.getItem('lex.pocket'); } catch {}
  const pocket = opensPocket(stored, navigator.userAgent);
  if (pocket && (location.hash === '' || location.hash === '#/')) history.replaceState(history.state, '', POCKET);
  if (state.caps?.playOnTv) import('./tv-remote.js').then((m) => m.mountRemote());
  if (location.hash.startsWith(POCKET)) return startPocket();
  // Reloaded with the player open: its entry is now a plain page entry.
  if (history.state?.lexPlayer) try { history.replaceState({ ...history.state, lexPlayer: false }, ''); } catch {}
  await loadLibraries();
  renderShell();
  // The URL being left, for the leave guard to put back (it may differ from
  // the routed hash after in-page replaceState, e.g. the season tabs).
  window.onhashchange = (e) => {
    // The leave guard stepping back to the page it kept: that view is still shown.
    if (reverting != null) {
      const done = location.hash === reverting;
      reverting = null;
      if (done) { lastHash = location.hash; renderNav(); return; }
    }
    if (!guarding) lastHash = new URL(e.oldURL).hash;
    route();
  };
  settled = false;
  const first = route();
  // The first view has made its request by now; later ones fetch afresh.
  early.clear();
  warmPlayerLater(first);
}

// warmPlayerLater fetches the player in the background once what's on screen
// has loaded (the page's load event and the first view, then that view's
// visible images), so it doesn't compete with the posters on a slow link.
// Pointing at or focusing a play button starts it at once.
/** @param {Promise<unknown>} firstView */
function warmPlayerLater(firstView) {
  let started = false;
  const warm = () => {
    if (started) return;
    started = true;
    document.removeEventListener('pointerover', onIntent);
    document.removeEventListener('focusin', onIntent);
    warmPlayer().catch(() => {});
  };
  /** @param {Event} e */
  const onIntent = (e) => {
    if (e.target instanceof Element && e.target.closest('.btn.primary, .art')) warm();
  };
  document.addEventListener('pointerover', onIntent, { passive: true });
  document.addEventListener('focusin', onIntent);
  const visibleImagesDone = () => [...document.querySelectorAll('#main img')].every((/** @type {HTMLImageElement} */ i) => {
    if (i.complete) return true;
    const r = i.getBoundingClientRect();
    return r.bottom <= 0 || r.top >= innerHeight || r.right <= 0 || r.left >= innerWidth;
  });
  const idle = () => ('requestIdleCallback' in window ? requestIdleCallback(warm, { timeout: 3000 }) : setTimeout(warm, 500));
  const loaded = document.readyState === 'complete' ? Promise.resolve() : new Promise((r) => window.addEventListener('load', r, { once: true }));
  Promise.allSettled([loaded, firstView]).then(() => {
    // Images still loading: look again until the visible ones are in (or 8 s
    // have passed).
    const until = Date.now() + 8000;
    const check = () => {
      if (started) return;
      if (!visibleImagesDone() && Date.now() < until) { setTimeout(check, 250); return; }
      idle();
    };
    check();
  });
}

export async function loadLibraries() {
  try { state.libraries = await takeEarly('/api/libraries'); } catch { state.libraries = []; }
  renderNav();
}

// ---------- shell ----------
// Shows q in the header's search box (the search page keeps the two in step).
export function setSearchBox(q) { if (searchInput && searchInput.value.trim() !== q) searchInput.value = q; }
function renderShell() {
  clear(app);
  navLinks = new Map();
  // tabindex -1: Firefox makes an overflowing scroller a Tab stop of its
  // own, hidden under the fade; its links already are.
  navEl = h('nav', { class: 'nav', 'aria-label': 'Libraries', tabindex: '-1', onscroll: navFade, onfocusin: navReveal });
  const typed = debounce((e) => {
    const q = e.target.value.trim();
    if (q) goSearch(q);
    else if (onSearch()) leaveSearch();
  }, 300);
  searchInput = h('input', { type: 'search', placeholder: 'Search', 'aria-label': 'Search movies & shows', 'aria-keyshortcuts': 'Control+K Meta+K /', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false', enterkeyhint: 'search', oninput: typed, onkeydown: (e) => {
    if (e.key === 'Escape') {
      typed.cancel();
      e.target.value = '';
      e.target.blur();
      if (onSearch()) leaveSearch();
    }
    if (e.key === 'Enter' && e.target.value.trim()) {
      typed.cancel();
      goSearch(e.target.value.trim());
      // Drop the phone keyboard so the results are visible.
      if (matchMedia('(pointer: coarse)').matches) e.target.blur();
    }
  } });
  myListBtn = h('a', { class: 'btn icon ghost mylist-btn', href: '#/mylist', title: 'My list', 'aria-label': 'My list', html: icons.bookmark });
  const avatarBtn = h('button', { class: 'avatar', title: state.me.name, 'aria-label': `Account menu (${state.me.name})`, 'aria-haspopup': 'menu', 'aria-expanded': 'false', onclick: (e) => userMenu(e.currentTarget) }, state.me.name.slice(0, 1).toUpperCase());
  const top = h('header', { class: 'topbar' },
    h('a', { class: 'logo', href: '#/', 'aria-label': `${state.serverName} home` }, h('img', { src: '/favicon.svg', alt: '', width: 28, height: 28 }), h('span', null, state.serverName)),
    navEl,
    h('div', { class: 'spacer' }),
    // Taps beside the input (its touch hit area is taller than it) focus it.
    h('div', { class: 'search-box', role: 'search', onclick: (e) => { if (e.target === e.currentTarget) searchInput.focus(); } }, h('span', { html: icons.search }), searchInput, h('kbd', { class: 'search-kbd hide-mobile', title: 'Keyboard shortcuts: press ?' }, `${MOD} K`)),
    connectionButton(),
    state.me.isAdmin ? h('a', { class: 'btn icon ghost hide-mobile', href: '#/dashboard', title: 'Dashboard', html: icons.stats }) : null,
    myListBtn,
    avatarBtn);
  mainEl = h('main', { id: 'main' });
  // The router owns the hash, so the skip link moves focus itself.
  const skip = h('a', { class: 'skip', href: '#main', onclick: (e) => { e.preventDefault(); focusMain(); } }, 'Skip to content');
  app.append(skip, top, mainEl);
  renderNav();
}

// Nav links are built once per library list (and Live TV setting) and
// updated in place, so focus and the nav's own scroll position survive
// navigation. Settings calls it when Live TV is turned on or off.
let navLinks = new Map(), navSig = '';
export function renderNav() {
  if (!navEl) return;
  const sig = [state.caps.liveTv ? 'tv' : '', ...state.libraries.map((l) => `${l.id}\t${l.name}`)].join('\n');
  if (!navLinks.size || sig !== navSig) {
    navSig = sig;
    navLinks = new Map(/** @type {[string, HTMLAnchorElement][]} */ ([['home', h('a', { href: '#/' }, 'Home')], ...(state.caps.liveTv ? [['tv', h('a', { href: '#/tv' }, 'Live TV')]] : []), ...state.libraries.map((l) => [l.id, h('a', { href: `#/library/${l.id}` }, l.name)]),
      // Phones have no room for it in the row: the bookmark beside the avatar stands in.
      ['mylist', h('a', { href: '#/mylist', class: 'nav-mylist' }, 'My list')]]));
    navEl.replaceChildren(...navLinks.values());
  }
  const cur = location.hash;
  const onMyList = /^#\/(mylist|watchlist|favorites|playlists|playlist\/\d+)(\?|$)/.test(cur);
  let active = null;
  for (const [id, a] of navLinks) {
    const on = id === 'home' ? cur === '' || cur === '#/' || cur.startsWith('#/?') : id === 'tv' ? cur === '#/tv' : id === 'mylist' ? onMyList : cur === `#/library/${id}` || cur.startsWith(`#/library/${id}?`);
    a.classList.toggle('active', on);
    if (on) { a.setAttribute('aria-current', 'page'); active = a; } else a.removeAttribute('aria-current');
  }
  if (myListBtn) {
    myListBtn.classList.toggle('active', onMyList);
    if (onMyList) myListBtn.setAttribute('aria-current', 'page'); else myListBtn.removeAttribute('aria-current');
  }
  if (active) centreNavLink(active, 0);
  ink(navEl, 'topnav'); // the active pill slides
  navFade();
}

// Centre a link the overflowing row hides, or (margin) leaves under a fade
// edge. scrollIntoView could also scroll the page.
function centreNavLink(a, margin) {
  const x = a.offsetLeft - navEl.offsetLeft;
  if (x < navEl.scrollLeft + margin || x + a.offsetWidth > navEl.scrollLeft + navEl.clientWidth - margin) navEl.scrollLeft = x - (navEl.clientWidth - a.offsetWidth) / 2;
}

// A link tabbed to partly in view still counts as visible to the browser,
// so it doesn't scroll: bring it clear of the 32px fades.
function navReveal(e) {
  const a = e.target.closest('a');
  if (a && navEl.scrollWidth > navEl.clientWidth + 1) centreNavLink(a, 32);
}

// Fade whichever edge of the nav row hides more links.
function navFade() {
  if (!navEl) return;
  const { scrollLeft: x, scrollWidth: sw, clientWidth: cw } = navEl;
  navEl.classList.toggle('fade-l', sw > cw + 1 && x > 4);
  navEl.classList.toggle('fade-r', sw > cw + 1 && x + cw < sw - 4);
}
window.addEventListener('resize', debounce(navFade, 100));

// ---------- search box ----------
// A search adds one history entry: the first query pushes it (marked, so
// clearing the box can step back to the page the search started from) and
// later queries replace it. Results re-render in place while typing.
const onSearch = () => location.hash.startsWith('#/search');
function goSearch(q) {
  const url = `#/search?q=${encodeURIComponent(q)}`;
  if (!onSearch()) {
    location.hash = url;
    try { history.replaceState({ fromPage: true }, ''); } catch {}
  } else if (parseHash().query.get('q') !== q) {
    history.replaceState(history.state, '', url);
    route();
  }
}
let leavingSearch = false;
function leaveSearch() {
  if (searchInput) searchInput.value = '';
  if (leavingSearch) return;
  leavingSearch = true;
  if (history.state?.fromPage) history.back();
  else location.hash = '#/';
}

// Browsers that can install lex as an app say so (beforeinstallprompt); the
// account menu then offers "Install app" in place of the browser's own banner.
let installPrompt = null;
window.addEventListener('beforeinstallprompt', (e) => { e.preventDefault(); installPrompt = e; });
window.addEventListener('appinstalled', () => { installPrompt = null; });

function userMenu(anchor) {
  /** @type {(import('./ui.js').PopupItem | import('./ui.js').SwitchItem)[]} */
  const items = [
    { label: 'Watchlist', icon: 'bookmark', onClick: () => { location.hash = '#/watchlist'; } },
    { label: 'Favorites', icon: 'heart', onClick: () => { location.hash = '#/favorites'; } },
    { label: 'Playlists', icon: 'listPlus', onClick: () => { location.hash = '#/playlists'; } },
    '-',
    { label: 'Hide spoilers', icon: 'eyeOff', on: prefs.get('hideSpoilers'), onToggle: (on) => {
      prefs.set('hideSpoilers', on);
      // Not over a form with unsaved edits: a refresh would drop them.
      if (!leaveGuard?.()) refreshSoft();
    } },
    { label: 'Settings', icon: 'gear', onClick: () => { location.hash = '#/settings'; } },
  ];
  if (state.me.isAdmin) items.push({ label: 'Dashboard', icon: 'stats', onClick: () => { location.hash = '#/dashboard'; } });
  if (installPrompt) items.push({ label: 'Install app', icon: 'download', onClick: async () => { const p = installPrompt; installPrompt = null; await p.prompt(); } });
  items.push({ label: 'Phone view', icon: 'devices', onClick: () => { location.hash = POCKET; location.reload(); } });
  // Phones have no keyboard; iPads with one (or a trackpad) keep the entry.
  if (matchMedia('(any-pointer: fine)').matches) items.push({ label: 'Keyboard shortcuts', icon: 'keyboard', onClick: showShortcuts });
  items.push('-', { label: 'Sign out', icon: 'logout', onClick: signOut });
  if (state.version) items.push('-', { note: `lex ${state.version}` });
  popupMenu(anchor, items);
}

// The session cookie is HttpOnly, so only the server can end it: if the
// request fails, say so rather than reload into the same signed-in state.
async function signOut() {
  if (leaveGuard?.() && !(await confirmDiscard())) return;
  try {
    await api('/api/auth/logout', { method: 'POST' });
  } catch {
    toast('Couldn’t sign out because Lex can’t be reached. Try again.', 'error');
    return;
  }
  leaveGuard = null;
  location.hash = '';
  location.reload();
}

// ---------- router ----------
function parseHash() {
  const raw = location.hash.replace(/^#/, '') || '/';
  const [path, qs] = raw.split('?');
  return { parts: path.split('/').filter(Boolean), query: new URLSearchParams(qs || '') };
}

// Leave guard: a view with unsaved edits registers (while rendering) a
// function returning true while it is dirty; navigating away, or reloading,
// asks first. Every route clears it, so a view re-registers on each render.
let leaveGuard = null;
export function setLeaveGuard(fn) { leaveGuard = fn; }
window.addEventListener('beforeunload', (e) => { if (leaveGuard?.()) { e.preventDefault(); e.returnValue = true; } });
// Forward onto the entry of a player that has since closed (Escape pops it,
// leaving it ahead): step back over it, so the next Play replaces it and a
// later Back can't land on it.
window.addEventListener('popstate', () => { if (history.state?.lexPlayer && !isPlayerOpen()) history.back(); });
const confirmDiscard = () => confirmDialog({ title: 'Discard changes?', message: 'You have unsaved changes. Leave this page and discard them?', okLabel: 'Discard changes', danger: true });

// focusAfterRoute(key): after the next route, focus the element with
// data-focus-key=key (e.g. the library sort select that changed the hash)
// instead of the page heading.
let pendingFocusKey = null;
export function focusAfterRoute(key) { pendingFocusKey = key; }

let routeAbort = null;
let lastHash = '', shownHash = null, shownSection = null, lastSection, settled = false, guarding = false, reverting = null;
// leaveShown runs the cleanups of the view on screen.
let leaveShown = () => {};
// Every routed history entry carries its position (state.idx), so a
// cancelled leave guard can return to the entry it left instead of
// rewriting the one it moved to.
let histIdx = -1;
const snapshots = viewHistory();

// replaceHash records in-page state in the address (e.g. the season tabs)
// without routing. Use it instead of history.replaceState, so the entry
// keeps its saved scroll and the shown view stays tied to it.
export function replaceHash(hash) {
  const shown = location.hash === shownHash;
  history.replaceState(history.state, '', hash);
  if (shown) shownHash = location.hash;
}

// route renders the view for location.hash. A normal navigation keeps the
// old view for up to 200 ms before showing a spinner, then restores the
// scroll saved in the history entry (Back/Forward) or starts at the top, and
// moves focus to the new page's h1. soft re-renders in place: no spinner,
// same scroll and shelf positions, focus back on the same data-focus-key.
// ctx.load opts a JSON request into Back/Forward restoration. ctx.onLeave
// registers a cleanup (timers, listeners) run once the view is replaced or
// abandoned. ctx.soft: the page redraws itself, nobody just opened it.
// restore is the saved { y, shelves, loaded } (or null) so a view can load enough to reach it.
export async function route({ soft = false, refreshed = null } = {}) {
  if (!state.me) return;
  // A refresh in place leaves the top bar and its menu alone.
  closePopupMenu(soft ? mainEl : null);
  if (!soft && leaveGuard?.()) {
    if (guarding) return;
    const back = lastHash;
    guarding = true;
    const ok = await confirmDiscard();
    guarding = false;
    if (!ok) {
      const idx = history.state?.idx;
      if (location.hash !== back) {
        reverting = back;
        // Back/Forward: return to the entry that was left. A link or a typed
        // URL pushed a new entry (no idx yet): drop it.
        if (typeof idx !== 'number') history.back();
        else if (idx !== histIdx) history.go(histIdx - idx);
        else { reverting = null; history.replaceState(history.state, '', back || location.pathname); }
        // history.go can't move if the entry indexes aren't contiguous (e.g.
        // entries from an earlier visit): rewrite the address instead.
        if (reverting != null) {
          const want = reverting;
          setTimeout(() => {
            if (reverting !== want || location.hash === want) return;
            reverting = null;
            history.replaceState(history.state, '', want || location.pathname);
          }, 500);
        }
      }
      // Typing in the search box started this navigation: the page stays.
      if (!(back || '').startsWith('#/search') && searchInput) searchInput.value = '';
      renderNav();
      return;
    }
  }
  leaveGuard = null;
  const restoring = !soft && typeof history.state?.idx === 'number' && history.state.idx !== histIdx;
  if (!soft) {
    const st = history.state;
    if (typeof st?.idx === 'number') histIdx = st.idx;
    else try { history.replaceState({ ...st, idx: ++histIdx }, ''); } catch {}
  }
  const token = ++routeToken;
  // The view this replaces stops loading; this one stops at GIVE_UP_MS.
  routeAbort?.abort();
  const ac = routeAbort = new AbortController();
  leavingSearch = false;
  const { parts, query } = parseHash();
  const [section, id] = parts;
  if (lastSection === 'search' && section !== 'item') titles.clear();
  // Refining a search keeps the old results up until the new ones arrive.
  soft ||= section === 'search' && lastSection === 'search' && shownHash !== null;
  lastHash = location.hash;
  lastSection = section;
  renderNav();
  if (section !== 'search' && searchInput) searchInput.value = '';
  const restore = soft ? captureScroll() : history.state?.scroll || null;
  const active = /** @type {HTMLElement | null} */ (document.activeElement);
  // Back/Forward: the card or link that left this page (see saveFocusKey).
  // (A new entry has no state, so this is only ever Back/Forward or reload.)
  const back = !soft ? history.state?.focus : null;
  const focusKey = pendingFocusKey || (soft ? active?.dataset?.focusKey : back?.key);
  const focusWasInMain = mainEl.contains(active) && active !== mainEl;
  pendingFocusKey = null;
  /** @type {(() => void)[]} */
  const cleanups = [];
  const lifecycle = { signal: ac.signal, isCurrent: () => token === routeToken };
  const visit = snapshots.visit(histIdx, restoring, lifecycle, fresh => {
    refreshLater(ctx, 350, undefined, () => {
      // Don't overwrite a new query during the input debounce.
      if (section === 'search' && searchInput.value.trim() !== query.get('q')) return;
      return route({ soft: true, refreshed: fresh });
    });
  });
  const ctx = {
    ...lifecycle, token, query, restore, soft, refreshed: !!refreshed,
    hasSnapshot: path => refreshed?.has(path) || visit.has(path),
    load(path, request = () => takeEarly(path, ac.signal)) {
      // Keep expanded groups on Back, but recheck watch state before showing spoilers.
      if (!refreshed?.has(path)) return visit.load(path, request, { freshOnly: prefs.get('hideSpoilers') });
      const data = refreshed.get(path);
      refreshed.delete(path);
      return visit.load(path, async () => data);
    },
    onLeave: (/** @type {() => void} */ fn) => { cleanups.push(fn); },
  };
  const leave = () => { for (const fn of cleanups.splice(0)) try { fn(); } catch {} };
  // A view can stay up while the next one loads (Settings keeps its side
  // column and dims its page) instead of being swapped for a spinner.
  const shown = mainEl.firstElementChild;
  const kept = !soft && typeof shown?.pendingRoute === 'function' && shown.pendingRoute(section, id);
  let loading = null;
  // A poster about to fly into its title page holds the old view a
  // little longer before giving up on it for the spinner.
  const spin = soft || kept ? 0 : setTimeout(() => { if (ctx.isCurrent()) clear(mainEl).appendChild(loading = spinner()); }, morphPending() ? 450 : 200);
  const slow = setTimeout(() => { if (ctx.isCurrent()) loading?.slow(); }, SLOW_MS);
  let giveUp = 0;
  const timedOut = new Promise((_, reject) => {
    giveUp = setTimeout(() => { ac.abort(); reject(Object.assign(new Error('Lex took too long to answer'), { status: 0, code: 'timeout' })); }, GIVE_UP_MS);
  });
  let view;
  try {
    view = await Promise.race([render(), timedOut]);
  } catch (e) {
    // A soft refresh that times out keeps the page it would have refreshed.
    if (soft && e.code === 'timeout' && ctx.isCurrent()) return;
    view = errorView(e, section);
  } finally {
    clearTimeout(slow);
    clearTimeout(giveUp);
  }
  async function render() {
    switch (section) {
      case undefined: return homeView(ctx, await ctx.load('/api/home'));
      case 'library': return libraryView(ctx, +id);
      case 'item': return itemView(ctx, +id);
      case 'search': return searchView(ctx, query.get('q') || '');
      case 'mylist': return myListView(ctx);
      case 'watchlist': case 'favorites': case 'playlists': return myListView(ctx, section);
      case 'playlist': return playlistView(ctx, +id);
      case 'collection': return collectionView(ctx, +id);
      case 'person': return personView(ctx, query.get('name') || '');
      case 'tv': return tvView(ctx);
      case 'settings': { const m = await loadAdmin(); return m.settingsView(ctx, id || 'preferences'); }
      case 'dashboard': { const m = await loadAdmin(); return m.dashboardView(ctx, id || 'live'); }
      default: return notFound();
    }
  }
  if (!ctx.isCurrent()) { leave(); return; }
  clearTimeout(spin);
  // A real navigation with the old view still up swaps inside a view
  // transition; a soft refresh, first load, or anything over the page (the
  // player, a dialog) swaps at once.
  const animate = !soft && settled && !loading && !isPlayerOpen() && !document.querySelector('dialog[open]');
  const fromHero = animate && !!back?.key?.startsWith('card-') && !!mainEl.querySelector('.hero-poster');
  const morph = animate ? prepareMorph(fromHero) : null;
  let unname = null;
  const show = () => {
    leaveShown();
    leaveShown = leave;
    mainEl.replaceChildren(view);
    shownHash = location.hash;
    shownSection = section;
    const h1 = mainEl.querySelector('h1');
    document.title = section && h1 ? `${h1.textContent.trim()} · ${state.serverName}` : state.serverName;
    if (restore) restoreScroll(restore);
    else window.scrollTo(0, 0);
    const keyed = focusKey && [...mainEl.querySelectorAll('[data-focus-key]')].filter((el) => el.dataset.focusKey === focusKey)[focusKey === back?.key ? back.n : 0];
    const busy = isPlayerOpen() || document.querySelector('dialog[open]');
    if (keyed) keyed.focus({ preventScroll: true });
    // Announce the new page by focusing its heading, except after typing in the
    // search box, on first load and on soft refreshes that didn't lose focus.
    else if (!busy && settled && !searchInput?.contains(document.activeElement) && (!soft || (focusWasInMain && !mainEl.contains(document.activeElement)))) {
      if (h1) { h1.setAttribute('tabindex', '-1'); h1.focus({ preventScroll: true }); }
      else focusMain();
    }
    if (morph) unname = morph(mainEl, fromHero && keyed ? keyed : null);
    settled = true;
  };
  // Tabs of one page (Settings pages, My list, Dashboard): the title, tabs and
  // side column stay put and only the content changes.
  const group = (s) => (s === 'watchlist' || s === 'favorites' || s === 'playlists' ? 'mylist' : s);
  const same = shownSection && ['settings', 'dashboard', 'mylist'].includes(group(section)) && group(section) === group(shownSection);
  if (animate) transition(show, { dir: same ? 'same' : '', onFinish: () => unname?.() });
  else show();
}

// main is focusable only while focused: with a permanent tabindex every click
// on plain content would focus it.
function focusMain() {
  mainEl.setAttribute('tabindex', '-1');
  mainEl.addEventListener('blur', () => mainEl.removeAttribute('tabindex'), { once: true });
  mainEl.focus({ preventScroll: true });
}

// admin.js and its stylesheet are loaded on first use. A failed fetch
// (server down) reads as a network error so the route offers "Try again";
// browsers remember a failed module URL, so the retry asks for a fresh one.
let adminModule = null, adminFails = 0;
function loadAdmin() {
  adminModule ||= Promise.all([
    import(adminFails ? `./admin.js?retry=${adminFails}` : './admin.js'),
    loadStyle('admin'),
  ]).then(([m]) => m).catch((e) => {
    adminModule = null;
    adminFails++;
    throw e instanceof TypeError ? Object.assign(new Error('Can’t reach Lex. Check your connection'), { status: 0 }) : e;
  });
  return adminModule;
}

export function notFound() {
  return emptyState({ title: 'Not found', text: 'This page doesn’t exist.', actions: [h('a', { class: 'btn primary', href: '#/' }, 'Go home')] });
}

function errorView(e, section) {
  if (e.status === 404) return emptyState({ title: 'Not found', text: section === 'item' ? 'This title isn’t in your library anymore.' : 'This page doesn’t exist.', actions: [h('a', { class: 'btn primary', href: '#/' }, 'Go home')] });
  const actions = [h('button', { class: 'btn primary', onclick: () => route() }, 'Try again'), section ? h('a', { class: 'btn', href: '#/' }, 'Go home') : null].filter(Boolean);
  if (e.code === 'timeout') return emptyState({ title: 'Lex is taking too long', text: 'It may be busy scanning or restarting. Try again in a moment.', alert: true, actions });
  // 0: no response; 502–504: a proxy in front of Lex while it restarts.
  if (e.status === 0 || e.status >= 502) return emptyState({ title: 'Can’t reach Lex', text: 'It may be restarting. Try again in a moment.', alert: true, actions });
  return emptyState({ title: 'Couldn’t load this page', text: e.message, alert: true, actions });
}

// ---------- scroll restoration ----------
// Each history entry keeps its page scroll, shelf positions and how many grid
// cards were loaded (saved shortly after scrolling stops), so Back returns to
// the same place.
function captureScroll() {
  return {
    y: Math.round(scrollY),
    shelves: [...mainEl.querySelectorAll('.shelf-track')].map((t) => Math.round(t.scrollLeft)),
    loaded: mainEl.querySelectorAll('.grid > .card').length,
  };
}
function restoreScroll({ y = 0, shelves = [] }) {
  mainEl.querySelectorAll('.shelf-track').forEach((t, i) => { if (shelves[i]) t.scrollLeft = shelves[i]; });
  window.scrollTo(0, y);
}
let scrollTimer = 0;
function saveScroll() {
  clearTimeout(scrollTimer);
  scrollTimer = 0;
  // Only while the shown view belongs to this entry (not mid-navigation).
  if (!state.me || !mainEl?.isConnected || location.hash !== shownHash) return;
  try { history.replaceState({ ...history.state, scroll: captureScroll() }, ''); } catch {} // Safari rate-limits replaceState
}
document.addEventListener('scroll', () => { clearTimeout(scrollTimer); scrollTimer = setTimeout(saveScroll, 200); }, { capture: true, passive: true });
// A click can navigate before the debounce fires: save first. The control
// clicked is saved too, so Back focuses it again (the same card, not the
// page heading): its data-focus-key, and which one of those it is (a title
// can be on two shelves).
document.addEventListener('click', (e) => {
  if (scrollTimer) saveScroll();
  saveFocusKey(/** @type {Element} */ (e.target));
}, true);
function saveFocusKey(target) {
  const el = /** @type {HTMLElement | null} */ (target?.closest?.('[data-focus-key]'));
  if (!state.me || !el || !mainEl?.contains(el) || location.hash !== shownHash) return;
  const key = el.dataset.focusKey;
  const n = [...mainEl.querySelectorAll('[data-focus-key]')].filter((x) => x.dataset.focusKey === key).indexOf(el);
  try { history.replaceState({ ...history.state, focus: { key, n } }, ''); } catch {}
}

// order: the ids to play from itemId on, instead of a show's next episodes.
/** @param {number} itemId @param {number | null} [start] @param {number[] | null} [order] */
export function play(itemId, start = null, order = null) {
  openPlayer({ itemId, start, queue: order && { items: order.map((id) => ({ id })) }, onClose: () => { if (!isPlayerOpen()) refreshSoft(); } });
}

// refreshSoft re-renders the current view in place (after playback or an
// in-page action): no spinner, scroll and shelf positions kept, and focus
// returns to the control with the same data-focus-key.
export function refreshSoft() { return route({ soft: true }); }

// refreshLater soft-refreshes the view after ms (a background re-check), but
// only once nothing is open over it: a re-render closes the open menu and
// leaves a dialog's opener detached. onRefresh runs just before.
// It waits while the tab is hidden, and is dropped with the view.
export function refreshLater(ctx, ms, onRefresh, refresh = refreshSoft) {
  let timer = 0;
  const tick = () => {
    if (!ctx.isCurrent()) return;
    if (document.hidden) { document.addEventListener('visibilitychange', tick, { once: true }); return; }
    if (isPlayerOpen() || document.querySelector('dialog[open], .menu.popup')) { timer = setTimeout(tick, 1000); return; }
    onRefresh?.();
    refresh();
  };
  timer = setTimeout(tick, ms);
  ctx.onLeave?.(() => { clearTimeout(timer); document.removeEventListener('visibilitychange', tick); });
}

boot();
