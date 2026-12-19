// Lex service worker: keeps the installed app from opening on a browser
// error page when the server can't be reached.
//
// - Page loads go to the network. One that fails or hangs shows
//   /offline.html ("Can't reach your Lex server"). (No navigation preload:
//   it gains nothing measurable here, and in Firefox a failed preload shows
//   the browser's error page instead of ours.)
// - Only the offline page and the files it loads are cached. It asks for
//   them with a ?offline query, so the app's own requests for the same
//   stylesheet never reach the worker.
// - Everything else bypasses the worker: the app's /b/<build>/ files (the
//   server marks them immutable, so the browser's HTTP cache serves them),
//   /api/, media, the wasm bundles, cross-origin requests and non-GETs.
'use strict';

// The server replaces the null below with { version, shell } for this build
// (internal/api/server.go): shell is /offline.html and the files it loads.
// The fallback keeps the file valid on its own.
// @ts-expect-error: TypeScript sees only the null, which is always falsy.
const BUILD = /*LEX_BUILD*/null || { version: 'dev', shell: ['/offline.html', '/css/app.css', '/favicon.svg', '/js/offline-library.js', '/js/offline.js'] };
const CACHE_PREFIX = 'lex-shell-';
const CACHE = CACHE_PREFIX + BUILD.version;
const OFFLINE = '/offline.html';
const PRECACHE = [...new Set([OFFLINE, ...BUILD.shell])];
// The query the offline page puts on the files it loads.
const OFFLINE_QUERY = '?offline';
// A navigation that hangs this long counts as unreachable.
const NAV_TIMEOUT_MS = 10000;
const MEDIA_DESTINATIONS = new Set(['audio', 'video', 'track']);

// route decides how the worker handles a request: 'bypass' (don't call
// respondWith, so the browser fetches it as if there were no worker),
// 'navigate' (page load: network, else the offline page) or 'offline' (a
// file of the offline page: the cached copy, else the network).
function route(req, origin, shell = PRECACHE) {
  if (req.method !== 'GET') return 'bypass';
  const url = new URL(req.url);
  if (url.origin !== origin) return 'bypass';
  const p = url.pathname;
  if (p.startsWith('/api/') || p.startsWith('/vendor/') || p === '/sw.js') return 'bypass';
  if (req.headers.has('range') || MEDIA_DESTINATIONS.has(req.destination)) return 'bypass';
  if (req.mode === 'navigate') return 'navigate';
  if (url.search === OFFLINE_QUERY && shell.includes(p)) return 'offline';
  return 'bypass';
}

// timeout rejects after ms; clear() stops it.
function timeout(ms) {
  let timer;
  /** @type {Promise<never>} */
  const p = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('timeout')), ms); });
  return { p, clear: () => clearTimeout(timer) };
}

async function offlinePage() {
  return (await caches.match(OFFLINE, { cacheName: CACHE })) ||
    new Response('<!doctype html><meta charset="utf-8"><title>Lex</title><p>Can’t reach your Lex server.</p>',
      { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8' } });
}

async function navigate(event) {
  const ctrl = new AbortController();
  const t = timeout(NAV_TIMEOUT_MS);
  try {
    const response = await Promise.race([fetch(event.request, { signal: ctrl.signal }), t.p]);
    // A reverse proxy may still be up while Lex is restarting.
    if ([502, 503, 504].includes(response.status)) return offlinePage();
    return response;
  } catch {
    ctrl.abort();
    return offlinePage();
  } finally {
    t.clear();
  }
}

async function offlineAsset(event, pathname) {
  const hit = await caches.match(pathname, { cacheName: CACHE });
  return hit || fetch(event.request);
}

// TypeScript's worker globals type self as a plain worker.
const sw = /** @type {ServiceWorkerGlobalScope} */ (/** @type {unknown} */ (self));

sw.addEventListener('install', (event) => {
  // A new worker can take over at once: it serves nothing but the offline page.
  sw.skipWaiting();
  // The default cache mode: the stylesheet is this build's immutable copy,
  // usually already in the HTTP cache from the page that registered us.
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(PRECACHE)));
});

sw.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith(CACHE_PREFIX) && key !== CACHE) await caches.delete(key);
    }
    await sw.clients.claim();
  })());
});

sw.addEventListener('fetch', (event) => {
  const kind = route(event.request, sw.location.origin);
  if (kind === 'navigate') event.respondWith(navigate(event));
  else if (kind === 'offline') event.respondWith(offlineAsset(event, new URL(event.request.url).pathname));
});
