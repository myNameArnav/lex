// Thin fetch wrapper for the JSON API.

// Optional in-memory hooks. Keep storage out of the player and API modules.
let offline;
export function observeOffline(observer) { offline = observer; }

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
 * @property {{id: number, fileId: number, position: number, time: number}} [resume]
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
export async function api(path, { method, body, signal, keepalive, timeout, resume } = {}) {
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
    if (timedOut) return Object.assign(new ApiError('lex took too long to answer', 0), { code: 'timeout' });
    if (e.name === 'AbortError') return e;
    return new ApiError('Network error: server unreachable', 0);
  };
  const disconnected = () => {
    if (resume) offline?.resume(resume);
    window.dispatchEvent(new CustomEvent('lex:unreachable'));
  };
  let res, text;
  try {
    res = await fetch(path, opts);
    text = await res.text();
  } catch (e) {
    const error = failed(e);
    if (error.status === 0) disconnected();
    throw error;
  } finally {
    if (timer) clearTimeout(timer);
  }
  let data = null;
  if (text) {
    try { data = JSON.parse(text); } catch { data = text; }
  }
  if (!res.ok) {
    if ([502, 503, 504].includes(res.status)) disconnected();
    let msg = (data && data.error) || `HTTP ${res.status}`;
    if (res.status === 401 && !path.startsWith('/api/auth/')) {
      if (msg === 'not signed in') msg = 'Your session has ended';
      window.dispatchEvent(new CustomEvent('lex:unauthorized'));
    }
    const err = new ApiError(msg, res.status);
    // Some errors carry a machine-readable code (e.g. 'no_key').
    if (data && data.code) err.code = data.code;
    throw err;
  }
  if (offline && opts.method === 'GET' && res.headers?.has('X-Lex-User')) {
    offline.browse(Number(res.headers.get('X-Lex-User')), path, data);
  }
  if (path === '/api/auth/logout') await offline?.logout();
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
