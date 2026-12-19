// Playback preferences for the signed-in account and this browser.

const KEY = 'lex.prefs.v1';

// Browser language codes (ISO 639-1, with region) to the ISO 639-2 codes
// media files tag their tracks with.
export const LANG1 = { en: 'eng', es: 'spa', fr: 'fre', de: 'ger', it: 'ita', pt: 'por', 'pt-pt': 'por', 'pt-br': 'por', hi: 'hin', ja: 'jpn', ko: 'kor', zh: 'chi', 'zh-cn': 'chi', 'zh-tw': 'chi', ar: 'ara', ru: 'rus', nl: 'dut', sv: 'swe', no: 'nor', nb: 'nor', nn: 'nor', da: 'dan', fi: 'fin', pl: 'pol', tr: 'tur', ta: 'tam', te: 'tel', uk: 'ukr', he: 'heb', el: 'gre', cs: 'cze', hu: 'hun', ro: 'rum', th: 'tha', vi: 'vie', id: 'ind', ms: 'may' };
export const lang1to3 = (l) => { const k = (l || '').toLowerCase(); return LANG1[k] || LANG1[k.split('-')[0]] || l; };

// The browser's language, for the default subtitle language; English when
// it isn't one the settings list.
function browserLang() {
  try { return LANG1[(navigator.language || '').toLowerCase()] || LANG1[(navigator.language || '').toLowerCase().split('-')[0]] || 'eng'; }
  catch { return 'eng'; }
}

export const DEFAULTS = {
  quality: 0,          // max kbps, 0 = original
  mode: 'auto',        // auto | direct | remux | transcode
  bufferAhead: 0,      // seconds to buffer ahead (remux/transcode); 0 = as much as the browser allows
  backBuffer: 30,      // seconds kept behind the playhead
  audioLang: '',       // preferred audio language (ISO 639-2), '' = file default
  subLang: browserLang(), // preferred subtitle language: the browser's, else English
  subMode: 'auto',     // off | auto (forced / foreign audio) | always
  // Subtitle appearance; the choices are in substyle.js.
  subSize: 'medium',   // xsmall | small | medium | large | xlarge | huge
  subPos: 10,          // % above the bottom edge (older 'low' | 'normal' | 'high' still read)
  subFont: 'sans',
  subWeight: 'bold',   // normal | bold
  subColor: 'white',
  subOpacity: 1,
  subBg: false,        // background box behind each line (off: outlined text, as most players do)
  subBgColor: 'black',
  subBgOpacity: 0.6,
  subEdge: 'auto',     // auto | none | outline | shadow | raised | depressed
  subEdgeColor: 'black',
  burnImageSubs: false, // burn PGS in on the server instead of drawing it (pgs.js)
  hideSpoilers: false,
  autoSkipIntro: false,
  autoSkipCredits: false,
  autoplayNext: true,
  countdown: 10,
  showStats: false,
  statsCompact: false, // stats panel collapsed to its summary and graph
  statsOpen: [],       // stats panel sections shown in full (by title)
  statsPos: null,      // where the stats panel was dragged to ({x, y} as fractions of the room), or null for its corner
  volume: 1,
  muted: false,
  nightMode: false,    // compress loud and quiet parts (audio-fx.js)
  voiceBoost: false,   // lift dialogue
  timeLeft: false,     // the player's clock shows time left (−32:17) instead of the duration
  skipBack: 10,
  skipFwd: 30,
  heartbeat: 10,
  showMissing: true,   // show pages list missing and upcoming episodes (missing.js)
  shortcuts: true,     // single-key app shortcuts (p, /, ?, g then a key)
  theme: 'system',     // system | dark | light (theme.js)
  font: 'headings',    // headings (Fredoka) | all (Fredoka) | system (theme.js)
};

// Only these playback choices travel between devices. Keep bandwidth,
// decoding, volume and interface choices local to this account and browser.
const shared = new Set([
  'audioLang', 'subLang', 'subMode', 'subSize', 'subPos', 'subFont', 'subWeight',
  'subColor', 'subOpacity', 'subBg', 'subBgColor', 'subBgOpacity', 'subEdge',
  'subEdgeColor', 'autoSkipIntro', 'autoSkipCredits', 'autoplayNext', 'countdown',
  'skipBack', 'skipFwd', 'hideSpoilers',
]);

function read(key) {
  try { return JSON.parse(localStorage.getItem(key) || '{}') || {}; } catch { return {}; }
}

// Read the latest browser copy before each edit. An open player may be
// saving its volume while another tab changes quality or queues a sync.
function persist(session, edit) {
  try {
    const { device = {}, pending = {} } = read(session.key);
    edit(device, pending);
    localStorage.setItem(session.key, JSON.stringify({ device, pending }));
    return true;
  } catch { return false; }
}

function personal(values) {
  const result = {};
  for (const k of shared) {
    const v = values?.[k];
    if (typeof v === typeof DEFAULTS[k] || (k === 'subPos' && ['low', 'normal', 'high'].includes(v))) result[k] = v;
  }
  return result;
}

let cache = { ...DEFAULTS };
let current = null;
export const deviceKey = (key) => current ? `${key}.${current.id}` : key;

// Batch synchronous changes (e.g. resetting the subtitle style) and send
// one patch at a time. A failed patch stays local for the next edit or boot.
function flush(session) {
  if (session.saving) return session.saving;
  session.saving = Promise.resolve().then(async () => {
    while (session === current && Object.keys(session.pending).length) {
      const changes = { ...session.pending };
      try { await session.save(session.id, changes); }
      catch (err) {
        if (session === current) session.failed(err);
        return false;
      }
      if (session !== current) return false;
      for (const [k, v] of Object.entries(changes)) {
        if (session.pending[k] === v) delete session.pending[k];
      }
      persist(session, (_, pending) => {
        for (const [k, v] of Object.entries(changes)) {
          if (pending[k] === v) delete pending[k];
        }
      });
    }
    return session === current;
  }).finally(() => { session.saving = null; });
  return session.saving;
}

// The offline shell starts without /api/me or the app bundle.
function syncOfflinePreference() {
  try { localStorage.setItem(deviceKey('lex.hideSpoilers'), String(cache.hideSpoilers)); } catch {}
}

export const prefs = {
  // Called on both sign-in and reload. The first account to use an old
  // browser inherits its local settings. Existing account choices win.
  connect(id, remote, save, failed) {
    const key = `${KEY}.${id}`;
    const saved = read(key);
    const legacy = read(KEY);
    const device = saved.device || {};
    const account = personal(remote);
    const imported = personal(legacy);
    const pending = personal(saved.pending);
    for (const [k, v] of Object.entries(legacy)) {
      if (!(k in DEFAULTS) || k in device || k in account || k in pending) continue;
      if (!shared.has(k)) device[k] = v;
      else if (v !== DEFAULTS[k] && k in imported) pending[k] = v;
    }
    current = { id, key, pending, save, failed, saving: null };
    cache = { ...DEFAULTS, ...device, ...account, ...pending };
    syncOfflinePreference();
    if (Object.keys(legacy).length && persist(current, (local, queued) => {
      Object.assign(local, device);
      Object.assign(queued, pending);
    })) {
      try { localStorage.removeItem(KEY); } catch {}
    }
    for (const old of ['lex.tracks', 'lex.versions']) {
      try {
        const data = localStorage.getItem(old);
        if (data && !localStorage.getItem(deviceKey(old))) {
          localStorage.setItem(deviceKey(old), data);
          localStorage.removeItem(old);
        }
      } catch {}
    }
    return flush(current);
  },
  disconnect() { current = null; cache = { ...DEFAULTS }; },
  get(k) { return cache[k]; },
  all() { return { ...cache }; },
  shared(k) { return shared.has(k); },
  set(k, v) {
    cache[k] = v;
    if (!current) return Promise.resolve(false);
    if (k === 'hideSpoilers') syncOfflinePreference();
    if (shared.has(k)) {
      current.pending[k] = v;
      persist(current, (_, pending) => { pending[k] = v; });
      return flush(current);
    }
    return Promise.resolve(persist(current, (device) => { device[k] = v; }));
  },
  reset() {
    cache = { ...DEFAULTS };
    if (!current) return Promise.resolve(false);
    syncOfflinePreference();
    current.pending = personal(DEFAULTS);
    persist(current, (device, pending) => {
      for (const k of Object.keys(device)) delete device[k];
      Object.assign(pending, current.pending);
    });
    return flush(current);
  },
};

// Max-bitrate choices. The labels name only the bitrate: the resolution a
// transcode comes out at depends on the server and the file, so
// qualityOptions() adds it.
/** @type {[number, string][]} [kbps (0: the original), label] */
export const QUALITIES = [
  [0, 'Original'],
  [40000, '40 Mbps'],
  [20000, '20 Mbps'],
  [12000, '12 Mbps'],
  [8000, '8 Mbps'],
  [4000, '4 Mbps'],
  [3000, '3 Mbps'],
  [1500, '1.5 Mbps'],
  [720, '720 kbps'],
];

// The height the server picks for a transcode at this bitrate; mirrors
// heightForBitrate in internal/stream/decide.go.
export function heightForBitrate(kbps) {
  if (kbps >= 8000) return 1080;
  if (kbps >= 3000) return 720;
  if (kbps >= 1500) return 480;
  return 360;
}

// The height a transcode at kbps is delivered at: the bitrate's height,
// capped by the server's Max transcode height and by the source, rounded
// down to even as the server does. 0 maxHeight / srcHeight means unknown.
export function transcodeHeight(kbps, maxHeight = 0, srcHeight = 0) {
  let h = heightForBitrate(kbps);
  if (maxHeight > 0) h = Math.min(h, maxHeight);
  if (srcHeight > 0) h = Math.min(h, srcHeight);
  return h - (h % 2);
}

// The quality menu: QUALITIES labelled with the resolution each one will
// actually be delivered at. maxHeight is the server's Max transcode height
// (caps.maxTranscodeHeight from /api/me); in the player srcHeight and
// srcKbps describe the file. A limit at or above the source's bitrate
// leaves the video untouched when the browser can play it, so it names no
// resolution. Entries that share a resolution stay separate: they still
// differ in bitrate, which is what the choice limits.
/** @returns {[number, string][]} */
export function qualityOptions({ maxHeight = 0, srcHeight = 0, srcKbps = 0 } = {}) {
  return QUALITIES.map(([k, base]) => [k,
    !k || (srcKbps > 0 && k >= srcKbps) ? base : `${base} · ${transcodeHeight(k, maxHeight, srcHeight)}p`]);
}
