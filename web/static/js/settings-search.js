// Settings search: a static index of every settings page, section and field,
// a combobox in the Settings side column that searches it, and reveal(), which
// scrolls to a setting on the shown page, focuses it and briefly highlights it.
// The index is static so a search needn't render (or load) every page. Labels
// must match the text the page shows (field labels, toggle labels and section
// headings): reveal() finds the setting by that text. web/tests checks they do.

import { h, plural } from './ui.js';

// [id, label, icon, group]. Pages show in the side column in this order,
// under their group's heading. Everything outside "You" is admin-only.
export const GROUPS = ['You', 'Library', 'Streaming', 'Server'];
export const PAGES = [
  ['preferences', 'Playback', 'sliders', 'You'],
  ['subtitles', 'Audio & subtitles', 'cc', 'You'],
  ['interface', 'Interface', 'keyboard', 'You'],
  ['account', 'Account', 'user', 'You'],
  ['libraries', 'Libraries', 'library', 'Library'],
  ['metadata', 'Metadata', 'film', 'Library'],
  ['analysis', 'Previews & intros', 'eye', 'Library'],
  ['arr', 'Sonarr & Radarr', 'link', 'Library'],
  ['livetv', 'Live TV', 'broadcast', 'Library'],
  ['transcoding', 'Transcoding', 'cpu', 'Streaming'],
  ['network', 'Network', 'globe', 'Streaming'],
  ['cache', 'SSD cache', 'drive', 'Streaming'],
  ['server', 'General', 'gear', 'Server'],
  ['users', 'Users', 'users', 'Server'],
  ['devices', 'Devices', 'devices', 'Server'],
  ['backups', 'Backups', 'archive', 'Server'],
  ['logs', 'Tasks & logs', 'log', 'Server'],
  ['about', 'About', 'info', 'Server'],
].map(([id, label, icon, group]) => [id, label, icon, group !== 'You', group]);

// Per page: [section heading, section keywords, [[label, keywords], ...]].
// A section listed with no fields is still a result of its own. A section
// whose heading changes (Account's names the user) carries its index name in
// data-search-section.
const INDEX = {
  preferences: [
    ['Quality & method', 'device browser', [
      ['Streaming quality', 'bitrate resolution max quality original 1080p 720p'],
      ['Playback method', 'direct play direct stream remux transcode automatic stutter'],
    ]],
    ['Player', 'up next binge', [
      ['Autoplay next episode', 'up next binge continue'],
      ['Autoplay countdown', 'up next timer'],
      ['Skip intros automatically', 'intro opening skip intro'],
      ['Skip credits automatically', 'credits ending outro'],
      ['Skip back', 'rewind seek jump'],
      ['Skip forward', 'fast forward seek jump'],
      ['Show stats for nerds by default', 'debug codec bitrate dropped frames overlay info'],
    ]],
    ['Buffering', 'buffer memory', [
      ['Buffer ahead', 'preload read ahead memory'],
      ['Keep behind playhead', 'back buffer rewind memory'],
      ['Save your position every', 'resume progress update interval heartbeat'],
    ]],
    ['Technical: this browser’s codecs', 'codec support hevc h265 av1 hdr capabilities compatibility', []],
  ],
  subtitles: [
    ['Languages', 'language captions per show remembered choices forget dub', [
      ['Preferred audio language', 'dub dubbed audio track language'],
      ['Subtitles', 'captions cc forced foreign'],
      ['Subtitle language', 'captions cc'],
      ['Burn in image subtitles', 'pgs blu-ray bitmap burn transcode'],
    ]],
    ['Subtitle style', 'captions appearance look', [
      ['Subtitle size', 'captions font text large small bigger'],
      ['Subtitle position', 'captions height raise lower'],
      ['Font', 'captions typeface serif monospace'],
      ['Font weight', 'captions bold thin'],
      ['Text color', 'captions colour yellow foreground'],
      ['Text opacity', 'captions transparency'],
      ['Edge', 'captions outline shadow raised depressed border'],
      ['Edge color', 'captions outline colour'],
      ['Subtitle background box', 'captions contrast shadow'],
      ['Background color', 'captions colour box'],
      ['Background opacity', 'captions transparency box'],
    ]],
  ],
  interface: [
    ['Appearance', 'look colours colors', [
      ['Theme', 'dark light mode system appearance night day colour color scheme'],
      ['Font', 'typeface fredoka rounded system text headings'],
    ]],
    ['Shows', 'tv series episodes', [
      ['Hide spoilers', 'unwatched episode titles thumbnails descriptions reveal'],
      ['Show missing episodes', 'missing upcoming unaired gaps next airing episode guide sonarr'],
    ]],
    ['Keyboard', 'shortcuts hotkeys', [
      ['Single-key shortcuts', 'keyboard hotkeys keys speech'],
    ]],
  ],
  account: [
    ['Password', 'account sign in login', [
      ['Current password', 'change password'],
      ['New password', 'change password reset'],
      ['Confirm new password', 'change password'],
    ]],
    ['Your devices', 'sessions sign out logout devices lost phone tv everywhere', []],
  ],
  libraries: [
    ['Library scanning', 'rescan', [
      ['Rescan every (minutes)', 'scan interval periodic schedule'],
      ['New files to analyze at once', 'probe workers ffprobe parallel threads'],
      ['Scan on startup', 'boot start'],
      ['Watch folders for new files', 'inotify instant realtime detect new files copy smb automatic'],
    ]],
  ],
  metadata: [
    ['Providers', 'tmdb tvmaze api key', [
      ['TMDB API key or read access token', 'tmdb themoviedb api key token v3 v4'],
      ['Language', 'locale metadata language en-us'],
      ['Use TMDB', 'tmdb themoviedb'],
      ['Use TVmaze for shows (no key)', 'tvmaze shows'],
    ]],
    ['Local files', 'nfo artwork', [
      ['Use local artwork & hints', 'nfo poster fanart plexmatch artwork'],
      ['Generate missing thumbnails and artwork', 'stills thumbnails posters backdrops ffmpeg'],
    ]],
    ['Subtitle downloads', 'opensubtitles subtitles download', [
      ['OpenSubtitles API key', 'opensubtitles api key'],
      ['OpenSubtitles username', 'opensubtitles account login'],
      ['OpenSubtitles password', 'opensubtitles account login'],
      ['Who can download subtitles', 'opensubtitles admins only everyone users allowance quota permission'],
    ]],
    ['Actions', 'refresh metadata retry unmatched rematch', []],
  ],
  analysis: [
    ['Quiet hours', 'quiet hours schedule night idle background time window', [
      ['Only during quiet hours', 'quiet hours schedule night background'],
      ['From', 'quiet hours start time'],
      ['Until', 'quiet hours end time'],
      ['Time zone', 'quiet hours timezone'],
      ['Also run when nobody is watching', 'quiet hours idle playback'],
    ]],
    ['Seek previews', 'trickplay thumbnails scrubbing', [
      ['Generate seek previews', 'trickplay thumbnails scrubbing hover'],
      ['Interval (seconds)', 'trickplay thumbnails'],
      ['Thumbnail width (px)', 'trickplay thumbnails size'],
    ]],
    ['Intro & credits detection', 'intro credits skip chromaprint fingerprint detect now', [
      ['Detect intros', 'skip intro opening chromaprint'],
      ['Analyze the first (seconds)', 'intro'],
      ['Shortest intro (seconds)', 'intro minimum'],
      ['Longest intro (seconds)', 'intro maximum'],
      ['Detect end credits', 'credits ending outro'],
      ['Analyze the last (seconds)', 'credits'],
      ['Shortest credits (seconds)', 'credits minimum'],
    ]],
  ],
  arr: [
    ['Sonarr & Radarr', 'webhook import rescan connect arr movies metadata', [
      ['Radarr URL', 'radarr movies'],
      ['Radarr API key', 'radarr api key'],
      ['Sonarr URL', 'sonarr tv shows webhook'],
      ['Sonarr API key', 'sonarr api key'],
    ]],
  ],
  livetv: [
    ['Live TV', 'channels tv broadcast', [
      ['Enable Live TV', 'channels tv broadcast'],
    ]],
    ['Channels', 'lineup order number automatic genre library new channel add edit turn off hide', []],
  ],
  transcoding: [
    ['Playback methods', 'methods', [
      ['Direct Play', 'original untouched'],
      ['Direct Stream (remux)', 'remux repackage mp4'],
      ['Transcode', 'encode convert cpu'],
      ['Max simultaneous video transcodes', 'limit concurrent'],
      ['Max transcode resolution', '4k 1080p 720p 480p height'],
    ]],
    ['Video encoder', 'h264 x264 ffmpeg hardware', [
      ['Encoder', 'hardware h264 v4l2 libx264 software gpu'],
      ['x264 preset', 'speed ultrafast veryfast'],
      ['x264 CRF', 'quality'],
      ['Threads', 'cpu cores'],
      ['Process priority (nice)', 'cpu priority nice'],
      ['Hardware HEVC decoding (Raspberry Pi)', 'hevc h265 hardware decode pi gpu'],
      ['HDR → SDR tone mapping', 'hdr sdr tonemap zscale colour color'],
    ]],
    ['Audio', 'aac surround', [
      ['Transcoded audio channels', 'stereo 5.1 surround'],
      ['AAC bitrate (stereo, kbps)', 'audio quality'],
      ['Convert Dolby and DTS audio in the browser', 'ac3 eac3 e-ac-3 truehd dts dolby'],
    ]],
    ['Streaming', 'fragments keyframes', [
      ['Minimum fragment duration (ms)', 'fragment segment'],
      ['Keyframe interval (s)', 'gop seeking'],
      ['Remux in the browser', 'mkv webm client'],
    ]],
  ],
  network: [
    ['Server addresses', 'public address url domain android app phone', [
      ['Addresses for the Android app (comma separated)', 'public address url domain external home away remote phone tv tailscale vpn'],
    ]],
    ['Remote access', 'remote internet bandwidth', [
      ['Remote bitrate limit (kbps)', 'bandwidth internet upload speed remote'],
      ['Local networks (CIDR, comma separated)', 'lan subnet ip range local'],
    ]],
    ['Play on TV', 'chromecast google cast fcast television', [
      ['Who can play on TVs', 'chromecast google cast fcast television permission admins everyone off disable'],
    ]],
    ['Reverse proxy', 'proxy https nginx caddy traefik', [
      ['Trust reverse-proxy headers', 'proxy nginx caddy traefik x-forwarded-for https'],
      ['Trusted proxy peers (CIDR, comma separated)', 'proxy ip nginx caddy'],
    ]],
    ['Advanced', 'network buffer', [
      ['Stream write buffer (KB)', 'network buffer'],
    ]],
  ],
  cache: [
    ['SSD cache', 'ssd cache disk hard drive', [
      ['Enable SSD cache', 'ssd cache'],
      ['Cache folder', 'path directory'],
      ['Maximum size (GB)', 'size limit'],
      ['Keep free on disk (GB)', 'disk space free'],
      ['Largest file to cache (GB)', 'file size'],
      ['Copy speed limit (MB/s)', 'speed throttle'],
      ['Cache what’s being played', 'playing copy'],
      ['Prefetch upcoming episodes', 'next episodes prefetch'],
    ]],
    ['Status', 'cache usage', []],
    ['Cached files', 'clear cache remove', []],
  ],
  server: [
    ['Server preferences', '', [['Server name', 'title name branding'], ['Keep history for (days)', 'playback retention delete history stats']]],
    ['Server maintenance', '', [['Server updates', 'check for updates update server version upgrade'], ['Restart server', 'restart lex reboot']]],
  ],
  users: [
    ['Users', 'accounts admin role library access reset password delete', []],
    ['Add user', 'create account new user', [
      ['Username', 'new user name'],
      ['Password', 'new user'],
      ['Admin', 'administrator role'],
    ]],
  ],
  devices: [['Signed-in devices', 'sessions sign out logout clients', []]],
  backups: [
    ['Database backups', 'backup restore database snapshot', [
      ['Back up daily', 'schedule automatic'],
      ['Backup folder', 'path directory disk'],
      ['Backups to keep', 'retention count'],
    ]],
    ['Saved backups', 'download delete restore back up now', []],
  ],
  logs: [
    ['Background tasks', 'scan now tasks status', []],
    ['Log', 'logs errors debug server log report diagnostics bug download', []],
  ],
  about: [
    ['AI disclosure', 'llm ai', []],
    ['Lex', 'version database data folder go', []],
    ['ffmpeg', 'ffprobe encoders version', []],
    ['Caches', 'artwork subtitles clear cache images', []],
  ],
};

const PAGE_KEYWORDS = {
  libraries: 'library folders media add library scan movies tv shows path',
  interface: 'look feel ui',
  network: 'lan remote proxy internet',
};

// Each entry: { page, pageLabel, section, label, keywords, admin }. Pages and
// sections are entries too (label null for a page, section only for a section).
export const ENTRIES = PAGES.flatMap(([page, pageLabel, , admin]) => [
  { page, pageLabel, section: null, label: null, keywords: PAGE_KEYWORDS[page] || '', admin },
  ...INDEX[page].flatMap(([section, skw, fields]) => [
    { page, pageLabel, section, label: null, keywords: skw, admin },
    ...fields.map(([label, keywords]) => ({ page, pageLabel, section, label, keywords, admin })),
  ]),
]);

const norm = (s) => (s || '').toLowerCase().replace(/[’']/g, '\'');

// Lower ranks first: the entry's own name starting with / containing the
// query, then its page or section name, then its keywords. Every word of a
// query must appear somewhere ("tmdb key"). Fields rank before their section.
function rank(e, q) {
  const name = norm(e.label || e.section || e.pageLabel);
  const where = norm(`${e.pageLabel} ${e.section || ''}`);
  const all = `${name} ${where} ${norm(e.keywords)}`;
  if (!q.split(/\s+/).every((w) => all.includes(w))) return -1;
  const kind = e.label ? 0 : e.section ? 0.1 : 0.2;
  if (name.startsWith(q)) return 0 + kind;
  if (name.includes(q)) return 1 + kind;
  if (where.includes(q)) return 2 + kind;
  return 3 + kind;
}

// search returns the entries matching query, best first. Admin-only pages are
// left out for everyone else.
export function searchSettings(query, { isAdmin = false, limit = 12 } = {}) {
  const q = norm(query).trim().replace(/\s+/g, ' ');
  if (!q) return [];
  return ENTRIES
    .filter((e) => isAdmin || !e.admin)
    .map((e, i) => ({ e, r: rank(e, q), i }))
    .filter((x) => x.r >= 0)
    .sort((a, b) => a.r - b.r || a.i - b.i)
    .slice(0, limit)
    .map((x) => x.e);
}

// "Label — Page › Section" (or "Section — Page", or "Page").
export function resultText(e) {
  if (e.label) return [e.label, `${e.pageLabel} › ${e.section}`];
  if (e.section) return [e.section, e.pageLabel];
  return [e.pageLabel, ''];
}

const text = (el) => norm(el?.textContent).trim();

// find returns the element to show for entry e within a settings page's
// content: the field or toggle row, or the section, or null.
export function findSetting(root, e) {
  if (!e.section) return null;
  const sections = [...root.querySelectorAll('.form-section')];
  const sec = sections.find((s) => norm(s.dataset.searchSection) === norm(e.section) || [...s.querySelectorAll('h2')].some((h2) => text(h2) === norm(e.section)));
  if (!e.label) return sec || null;
  const label = norm(e.label);
  const rows = [...(sec || root).querySelectorAll('.field, .toggle-row')];
  return rows.find((r) => {
    const name = r.classList.contains('toggle-row') ? r.querySelector('b') : r.firstElementChild;
    return text(name) === label;
  }) || sec || null;
}

// reveal scrolls entry e's setting into view, focuses its control (or, for a
// section, its heading) and highlights it for a moment. It returns the element
// focused, or null when the page has no such setting.
export function reveal(root, e, { smooth = true } = {}) {
  const el = findSetting(root, e);
  if (!el) return null;
  let target = e.label ? [...el.querySelectorAll('input, select, textarea, button')].find((c) => !c.disabled && c.type !== 'hidden' && !c.hidden && !c.classList.contains('info-btn') && !c.classList.contains('hidden')) : null;
  if (!target) {
    // A section (or a locked setting): its heading takes focus.
    target = el.querySelector('summary') || el.querySelector('h2') || el;
    if (target.tagName !== 'SUMMARY') target.setAttribute('tabindex', '-1');
  }
  el.scrollIntoView?.({ block: 'center', behavior: smooth ? 'smooth' : 'auto' });
  target.focus({ preventScroll: true });
  el.classList.remove('setting-flash');
  void el.offsetWidth; // restart the animation when the same setting is picked again
  el.classList.add('setting-flash');
  setTimeout(() => el.classList.remove('setting-flash'), 2200);
  return target;
}

// searchBox builds the combobox. choose(entry) is called with the picked
// result; the box clears itself.
let boxId = 0;
export function searchBox({ isAdmin, choose }) {
  const id = `settings-search-${++boxId}`;
  let results = [], active = -1;
  const list = h('ul', { class: 'settings-search-list', id: `${id}-list`, role: 'listbox', 'aria-label': 'Matching settings' });
  const empty = h('p', { class: 'settings-search-empty', hidden: true });
  const pop = h('div', { class: 'settings-search-pop', hidden: true }, list, empty);
  const live = h('div', { class: 'sr-only', role: 'status', 'aria-live': 'polite' });
  const input = h('input', {
    type: 'search', id, class: 'settings-search-input', placeholder: 'Search settings', autocomplete: 'off', spellcheck: 'false',
    role: 'combobox', 'aria-autocomplete': 'list', 'aria-expanded': 'false', 'aria-controls': list.id, 'aria-label': 'Search settings',
    dataset: { pageSearch: '' },
  });
  const setActive = (i) => {
    active = i;
    [...list.children].forEach((li, j) => li.setAttribute('aria-selected', String(j === i)));
    const li = list.children[i];
    if (li) { input.setAttribute('aria-activedescendant', li.id); li.scrollIntoView?.({ block: 'nearest' }); }
    else input.removeAttribute('aria-activedescendant');
  };
  const close = () => {
    pop.hidden = true;
    input.setAttribute('aria-expanded', 'false');
    input.removeAttribute('aria-activedescendant');
    active = -1;
  };
  const update = () => {
    const q = input.value.trim();
    results = searchSettings(q, { isAdmin });
    list.replaceChildren(...results.map((e, i) => {
      const [name, where] = resultText(e);
      return h('li', { id: `${id}-opt-${i}`, role: 'option', 'aria-selected': 'false',
        // mousedown would blur the input (and close the list) before the click.
        onmousedown: (ev) => ev.preventDefault(),
        onclick: () => pick(i) },
      h('span', { class: 'name' }, name), h('span', { class: 'where' }, where));
    }));
    if (!q) { close(); live.textContent = ''; return; }
    empty.hidden = results.length > 0;
    list.hidden = !results.length;
    empty.textContent = `No settings match “${q}”`;
    pop.hidden = false;
    input.setAttribute('aria-expanded', String(results.length > 0));
    setActive(results.length ? 0 : -1);
    live.textContent = results.length ? `${plural(results.length, 'setting')} found` : empty.textContent;
  };
  const pick = (i) => {
    const e = results[i];
    if (!e) return;
    input.value = '';
    update();
    choose(e);
  };
  input.addEventListener('input', update);
  input.addEventListener('focus', () => { if (input.value.trim()) update(); });
  input.addEventListener('keydown', (ev) => {
    const n = results.length;
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
      if (!n) return;
      ev.preventDefault();
      if (pop.hidden) update();
      setActive(ev.key === 'ArrowDown' ? (active + 1) % n : (active - 1 + n) % n);
    } else if (ev.key === 'Enter') {
      ev.preventDefault();
      if (!pop.hidden) pick(active < 0 ? 0 : active);
    } else if (ev.key === 'Escape') {
      // Esc clears the box (it's also how the app's other search boxes work).
      if (input.value || !pop.hidden) { ev.preventDefault(); ev.stopPropagation(); input.value = ''; update(); }
    }
  });
  const el = h('div', { class: 'settings-search', role: 'search' }, input, pop, live);
  el.addEventListener('focusout', (ev) => { if (!el.contains(/** @type {Node | null} */ (ev.relatedTarget))) close(); });
  return { el, input };
}
