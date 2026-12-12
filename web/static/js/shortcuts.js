// App-wide keyboard shortcuts and the "?" help sheet. The player handles its
// own keys while it's open; this module only adds the help sheet there.
// Single-key shortcuts can be turned off (Settings > Interface) for speech
// input and accidental presses; Ctrl/⌘ shortcuts and the player keys stay.

import { h, modal } from './ui.js';
import { isPlayerOpen, pauseForOverlay } from './player-loader.js';
import { prefs } from './prefs.js';

export const MOD = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl';

// [keys, what it does, join (see keys() in showShortcuts)]
/** @typedef {[string[], string, string?]} Shortcut */
/** @type {[string, Shortcut[]][]} */
const SECTIONS = [
  ['General', [
    [[MOD, 'K'], 'Search (in Settings: search settings; press again for the app search)', '+'],
    [['/'], 'Search (in Settings: search settings)'],
    [['?'], 'Show keyboard shortcuts'],
    [['Esc'], 'Close a dialog or menu, clear the search box'],
  ]],
  ['Go to', [
    [['g', 'h'], 'Home', 'then'],
    [['g', '1 – 9'], 'Library 1 to 9 (in menu order)', 'then'],
    [['g', 't'], 'Live TV (when it is on)', 'then'],
    [['g', 'w'], 'Watchlist', 'then'],
    [['g', 'f'], 'Favorites', 'then'],
    [['g', 's'], 'Settings', 'then'],
    [['g', 'd'], 'Dashboard (admins)', 'then'],
  ]],
  ['Titles', [
    [['p'], 'Play or resume the title you are viewing'],
    [['←', '→'], 'In a row or grid of titles: the previous / next title (Tab moves on to the next row)', 'or'],
    [['↑', '↓'], 'In a grid of titles: the row above / below', 'or'],
    [['Shift', 'F10'], 'A title’s menu (or the Menu key)', '+'],
  ]],
  ['Player', [
    [['Space', 'k'], 'Play / pause', 'or'],
    [['←', 'j'], 'Skip back', 'or'], [['→', 'l'], 'Skip forward', 'or'],
    [['↑', '↓'], 'Volume'], [['m'], 'Mute'],
    [['0 – 9'], 'Jump to 0% – 90%'], [['Home', 'End'], 'Start / near the end'],
    [['f'], 'Fullscreen'], [['c'], 'Subtitles'], [['a'], 'Audio'],
    [['g', 'h'], 'Subtitles earlier / later (0.1 s)'],
    [['n'], 'Next episode (Live TV: next channel)'], [['PgUp', 'PgDn'], 'Next / previous chapter (Live TV: channel up / down)'], [['t'], 'Live TV: channel list'],
    [['s'], 'Skip intro / credits'], [['i'], 'Stats for nerds'],
    [['Esc'], 'Close the menu, then the player'],
  ]],
];

let open = null;

export function showShortcuts() {
  if (open) { open.close(); return; }
  const inPlayer = isPlayerOpen();
  const single = prefs.get('shortcuts');
  /** @type {Shortcut} */
  const help = single ? [['?'], 'Show keyboard shortcuts'] : [[MOD, '/'], 'Show keyboard shortcuts', '+'];
  // The app's own keys don't work over the player, so it lists only its keys.
  /** @type {[string, Shortcut[]][]} */
  const sections = inPlayer ? [SECTIONS[3], ['General', [help]]] : SECTIONS;
  // join: '+' held together, 'then' pressed in turn, 'or' either key, '/' one key per half of the label.
  // Held keys sit side by side like the search box's hint; the rest get a word.
  const keys = (ks, join = '/') => h('span', { class: 'keys' }, ks.map((k, i) => [i && join !== '+' ? h('span', { class: 'join' }, join) : null, h('kbd', null, k)]));
  const body = [
    !single && !inPlayer ? h('p', { class: 'help', style: { margin: 0 } }, 'Single-key shortcuts are off (Settings › Interface), so only Ctrl/⌘ shortcuts work outside the player.') : null,
    h('div', { class: 'shortcuts' }, sections.map(([title, rows]) => h('section', null,
      h('h3', null, title),
      h('dl', null, rows.map(([ks, what, join]) => [h('dt', null, keys(ks, join)), h('dd', null, what)]))))),
  ];
  const resume = pauseForOverlay();
  const m = modal({ title: 'Keyboard shortcuts', body, wide: true, parent: document.querySelector('.player') || document.body, onClose: () => { open = null; resume(); } });
  open = m;
}

const typing = (el) => el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) && el.type !== 'range' && el.type !== 'checkbox';

// install wires the global handler. nav: { focusSearch, go(hash), libraries(), liveTv() }.
export function installShortcuts(nav) {
  let gAt = 0;
  document.addEventListener('keydown', (e) => {
    const mod = e.metaKey || e.ctrlKey;
    const single = prefs.get('shortcuts');
    // Help: "?" (Shift + /) or Ctrl/⌘ + /
    if ((e.key === '?' && single && !typing(e.target)) || (mod && e.key === '/')) { e.preventDefault(); showShortcuts(); return; }
    if (isPlayerOpen()) return; // the player owns every other key
    if (mod && !e.altKey && e.key.toLowerCase() === 'k') { e.preventDefault(); nav.focusSearch(); return; }
    if (!single || typing(e.target) || mod || e.altKey || document.querySelector('.modal-bg')) return;
    const k = e.key;
    if (k === '/') { e.preventDefault(); nav.focusSearch(); return; }
    if (Date.now() - gAt < 1200) {
      gAt = 0;
      const libs = nav.libraries();
      const target = k === 'h' ? '#/' : k === 't' && nav.liveTv?.() ? '#/tv' : k === 'w' ? '#/watchlist' : k === 'f' ? '#/favorites'
        : k === 's' ? '#/settings' : k === 'd' ? '#/dashboard'
        : /^[1-9]$/.test(k) && libs[+k - 1] ? `#/library/${libs[+k - 1].id}` : null;
      if (target) { e.preventDefault(); nav.go(target); }
      return;
    }
    if (k === 'g') { gAt = Date.now(); return; }
    if (k === 'p' && location.hash.startsWith('#/item/')) {
      // The hero's main button, whatever it says ("Resume S1 E3", "Watch again…").
      const btn = document.querySelector('main button[data-focus-key^="play-"], main button[data-focus-key^="show-play-"]');
      if (btn) { e.preventDefault(); btn.click(); }
    }
  });
}
