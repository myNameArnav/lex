// Thin fetch wrapper for the JSON API.

// Older builds saved a private library on trusted devices. Keep the
// sign-out and account-switch cleanup without opening or reading it.
export function clearPreviousLibrary(currentUser = 0) {
  try {
    const key = 'lex.offline.user';
    const owner = localStorage.getItem(key);
    if (!owner || owner === String(currentUser)) return;
    localStorage.removeItem(key);
    indexedDB.deleteDatabase('lex-offline');
  } catch { /* Browser storage may be disabled. */ }
}

// Server errors that need more than a capital letter to read well. The
// player matches some raw messages (player/errors.js), so those stay as sent.
const ERROR_TEXT = {
  'not signed in': 'Your session has ended',
  'invalid username or password': 'Wrong username or password',
  'password must be between 12 and 72 bytes': 'Use 12 to 72 characters for the password. Accented letters and emoji count as more than one',
  'name must be between 1 and 64 bytes': 'Use 1 to 64 characters for the name',
  'too many failed attempts; try again in a few minutes': 'Too many failed attempts. Try again in a few minutes',
  'bad request': 'Lex couldn’t read that request. Reload the page and try again',
  'bad id': 'Lex couldn’t read that request. Reload the page and try again',
  'internal error': 'Something went wrong on the server. Its log has the details',
  'admin only': 'Only admins can do this',
  'file missing on disk': 'The file is missing on the server',
  'this file is over the remote streaming limit': 'This file is over the limit for streaming away from home',
};

/**
 * errorText turns a server's error message into UI copy. The API writes its
 * errors in lowercase, Go style; people read them in toasts and dialogs.
 * @param {string} [msg]
 */
export function errorText(msg) {
  if (!msg) return '';
  if (Object.hasOwn(ERROR_TEXT, msg)) return ERROR_TEXT[msg];
  // Only a plain first word: "fileId", "ffmpeg" and quoted names keep their case.
  return /^(?!ff(mpeg|probe)\b)[a-z]+(?=[\s,'’]|$)/.test(msg) ? msg[0].toUpperCase() + msg.slice(1) : msg;
}

export class ApiError extends Error {
  /** Machine-readable error code some responses carry (e.g. 'no_key'). @type {string | undefined} */
  code;
  /** @param {string} message @param {number} status */
  constructor(message, status) { super(message); this.status = status; }
}

/**
 * @typedef {object} ApiOptions
 * @property {string} [method] defaults to GET
 * @property {unknown} [body] sent as JSON
 * @property {AbortSignal} [signal]
 * @property {boolean} [keepalive]
 * @property {number} [timeout] ms to wait for the whole response; past it the
 *   request is cancelled and fails like a network error (status 0), with
 *   code 'timeout'
 */

/**
 * api calls the JSON API. Its response (and the body it takes) are typed from
 * the route table generated from the Go handlers (web/types/api.gen.d.ts).
 * @template {string} P
 * @template {string} [M='GET']
 * @param {P} path
 * @param {ApiOptions & { method?: M, body?: import('../../types/api').ApiBody<M, P> }} [options]
 * @returns {Promise<import('../../types/api').ApiResponse<M, P>>}
 */
export async function api(path, { method, body, signal, keepalive, timeout } = {}) {
  /** @type {RequestInit & { headers: Record<string, string> }} */
  const opts = { method: method ?? 'GET', signal, keepalive, credentials: 'same-origin', headers: {} };
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  // A timeout cancels the request through its own controller, which the
  // caller's signal also cancels.
  let timer, timedOut = false;
  if (timeout) {
    const ac = new AbortController();
    if (signal?.aborted) ac.abort();
    signal?.addEventListener('abort', () => ac.abort(), { once: true });
    timer = setTimeout(() => { timedOut = true; ac.abort(); }, timeout);
    opts.signal = ac.signal;
  }
  const failed = (e) => {
    if (timedOut) return Object.assign(new ApiError('Lex took too long to answer', 0), { code: 'timeout' });
    if (e.name === 'AbortError') return e;
    return new ApiError('Can’t reach Lex. Check your connection', 0);
  };
  let res, text;
  try {
    res = await fetch(path, opts);
    text = await res.text();
  } catch (e) {
    const error = failed(e);
    if (error.status === 0) window.dispatchEvent(new CustomEvent('lex:unreachable'));
    throw error;
  } finally {
    if (timer) clearTimeout(timer);
  }
  let data = null;
  if (text) {
    try { data = JSON.parse(text); } catch { data = text; }
  }
  if (!res.ok) {
    if ([502, 503, 504].includes(res.status)) window.dispatchEvent(new CustomEvent('lex:unreachable'));
    const msg = errorText(data && data.error) || `The server answered with an error (HTTP ${res.status})`;
    if (res.status === 401 && !path.startsWith('/api/auth/')) {
      clearPreviousLibrary();
      window.dispatchEvent(new CustomEvent('lex:unauthorized'));
    }
    const err = new ApiError(msg, res.status);
    // Some errors carry a machine-readable code (e.g. 'no_key').
    if (data && data.code) err.code = data.code;
    throw err;
  }
  if (path === '/api/auth/logout') clearPreviousLibrary();
  return data;
}

// Image URL for an item. w is a width hint; v busts caches after metadata changes.
/** @param {{ id: number, updatedAt?: number }} item */
export function img(item, kind = 'poster', w = 320) {
  if (!item) return '';
  return `/api/items/${item.id}/image/${kind}?w=${w}&v=${item.updatedAt || 0}`;
}

// Use the same URL for speculative and visible hero art. Limit high-DPI
// phones to 1.5x for this full-bleed background.
export function backdropURL(item) {
  const pixels = window.innerWidth * Math.min(window.devicePixelRatio || 1, 1.5);
  return img(item, 'backdrop', pixels <= 640 ? 640 : pixels <= 960 ? 960 : 1280);
}

// Cast indices refer to the stored, unfiltered cast list; no remote URL is sent by the browser.
/** @param {{ id: number, updatedAt?: number }} item */
export function castImg(item, index, w = 160) {
  return `/api/items/${item.id}/cast/${index}/image?w=${w}&v=${item.updatedAt || 0}`;
}
