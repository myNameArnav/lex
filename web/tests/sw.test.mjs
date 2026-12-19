import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';

const ORIGIN = 'https://lex.example.com';
const source = await readFile(new URL('../static/sw.js', import.meta.url), 'utf8');

// Load sw.js the way the server stamps it, against a stub worker global with
// an in-memory Cache Storage and a scriptable fetch.
function fixture({ build = { version: 'v1', shell: ['/offline.html', '/css/app.css', '/js/offline.js'] }, network, timers = { setTimeout, clearTimeout } } = {}) {
  const listeners = {};
  const stores = new Map(); // cache name -> Map(path -> Response)
  const added = []; // what install asked addAll for
  const keyOf = (r) => new URL(typeof r === 'string' ? r : r.url, ORIGIN).pathname;
  const open = async (name) => {
    if (!stores.has(name)) stores.set(name, new Map());
    const m = stores.get(name);
    return {
      put: async (k, res) => { m.set(keyOf(k), res); },
      addAll: async (reqs) => { added.push(...reqs); for (const r of reqs) m.set(keyOf(r), new Response(`cached ${keyOf(r)}`, { headers: { 'content-type': 'text/html' } })); },
    };
  };
  const caches = {
    open,
    keys: async () => [...stores.keys()],
    delete: async (k) => stores.delete(k),
    match: async (k, { cacheName } = {}) => stores.get(cacheName)?.get(keyOf(k))?.clone(),
  };
  const fetches = [];
  const self = {
    location: new URL(`${ORIGIN}/sw.js`),
    addEventListener: (type, fn) => { listeners[type] = fn; },
    skipWaiting: () => {},
    clients: { claim: async () => {} },
  };
  const fetch = async (req, opts) => {
    fetches.push(keyOf(req));
    if (!network) throw new TypeError('Failed to fetch');
    return network(req, opts);
  };
  // Relative URLs resolve against the worker's origin, as in a browser.
  const WorkerRequest = class extends Request { constructor(input, init) { super(typeof input === 'string' ? new URL(input, ORIGIN) : input, init); } };
  const ctx = vm.createContext({ self, caches, fetch, Request: WorkerRequest, Response, Headers, URL, AbortController, ...timers, Set, Promise });
  vm.runInContext(source.replace('/*LEX_BUILD*/null', JSON.stringify(build)) + '\n;globalThis.__route = route; globalThis.__CACHE = CACHE;', ctx);

  // dispatch runs a fetch event: undefined when the worker let it through.
  const dispatch = async (path, init = {}, mode = 'cors', destination = '') => {
    const request = new Request(new URL(path, ORIGIN), init);
    Object.defineProperty(request, 'mode', { value: mode });
    Object.defineProperty(request, 'destination', { value: destination });
    let responded, waits = [];
    listeners.fetch({ request, respondWith: (p) => { responded = p; }, waitUntil: (p) => waits.push(p) });
    const res = responded && await responded;
    await Promise.all(waits);
    return res;
  };
  const lifecycle = async (type) => {
    let wait;
    listeners[type]({ waitUntil: (p) => { wait = p; } });
    await wait;
  };
  return { ctx, self, stores, caches, fetches, added, dispatch, lifecycle };
}

const req = (path, init = {}, mode = 'cors', destination = '') => {
  const r = new Request(new URL(path, ORIGIN), init);
  Object.defineProperty(r, 'mode', { value: mode });
  Object.defineProperty(r, 'destination', { value: destination });
  return r;
};

test('route sends only page loads and the offline page files through the worker', () => {
  const { ctx } = fixture();
  const route = (r) => ctx.__route(r, ORIGIN);
  assert.equal(route(req('/', {}, 'navigate', 'document')), 'navigate');
  assert.equal(route(req('/settings/users', {}, 'navigate', 'document')), 'navigate');
  // The offline page marks its files; the app's own requests for the same
  // immutable files go straight to the browser's HTTP cache.
  assert.equal(route(req('/css/app.css?offline')), 'offline');
  assert.equal(route(req('/js/offline.js?offline')), 'offline');
  assert.equal(route(req('/css/app.css')), 'bypass');
  assert.equal(route(req('/js/app.js')), 'bypass');
  assert.equal(route(req('/js/app.js?offline')), 'bypass', 'not a file of the offline page');
  assert.equal(route(req('/css/app.css?offline', { method: 'HEAD' })), 'bypass');
  assert.equal(route(req('/sw.js')), 'bypass');
  assert.equal(route(req('/vendor/lexremux/remux.wasm')), 'bypass');
  assert.equal(route(req('https://cdn.example.org/css/app.css?offline')), 'bypass');
});

test('route never touches API, media, HLS or range requests', () => {
  const { ctx } = fixture();
  const route = (r) => ctx.__route(r, ORIGIN);
  assert.equal(route(req('/api/me')), 'bypass');
  assert.equal(route(req('/api/auth/login', { method: 'POST', body: '{}' })), 'bypass');
  assert.equal(route(req('/api/items/3/image/poster')), 'bypass');
  assert.equal(route(req('/api/hls/abc/index.m3u8')), 'bypass');
  assert.equal(route(req('/api/files/7')), 'bypass');
  // Even a page load of an API URL, and any ranged or media request.
  assert.equal(route(req('/api/files/7', {}, 'navigate', 'document')), 'bypass');
  assert.equal(route(req('/css/app.css?offline', { headers: { Range: 'bytes=0-99' } })), 'bypass');
  assert.equal(route(req('/', {}, 'no-cors', 'video')), 'bypass');
  assert.equal(route(req('/', {}, 'no-cors', 'audio')), 'bypass');
  assert.equal(route(req('/', {}, 'no-cors', 'track')), 'bypass');
});

test('install precaches only the offline page, with the default cache mode; activate drops older builds', async () => {
  const f = fixture();
  await f.caches.open('lex-shell-old');
  await f.caches.open('other-app');
  await f.lifecycle('install');
  assert.deepEqual([...f.stores.get('lex-shell-v1').keys()].sort(), ['/css/app.css', '/js/offline.js', '/offline.html']);
  // Plain URLs: no cache: 'reload', so the immutable stylesheet comes from the HTTP cache.
  assert.ok(f.added.every((r) => typeof r === 'string'), 'addAll gets plain URLs');
  await f.lifecycle('activate');
  assert.deepEqual([...f.stores.keys()].sort(), ['lex-shell-v1', 'other-app']);
});

test('offline: page loads get the offline page, its files the cached copy', async () => {
  const f = fixture();
  await f.lifecycle('install');
  const page = await f.dispatch('/settings', {}, 'navigate', 'document');
  assert.equal(await page.text(), 'cached /offline.html');
  const css = await f.dispatch('/css/app.css?offline');
  assert.equal(await css.text(), 'cached /css/app.css');
  assert.equal(await f.dispatch('/css/app.css'), undefined, 'the app’s own stylesheet request is left to the browser');
  assert.equal(await f.dispatch('/api/me'), undefined, 'API calls are left to the browser');
});

test('offline before install: a built-in message instead of a browser error', async () => {
  const f = fixture();
  const page = await f.dispatch('/', {}, 'navigate', 'document');
  assert.equal(page.status, 503);
  assert.match(await page.text(), /Can’t reach your Lex server/);
});

test('a page load that hangs shows the offline page', async () => {
  // The timeout fires at once; the network never answers.
  const f = fixture({ network: () => new Promise(() => {}), timers: { setTimeout: (fn) => setTimeout(fn, 0), clearTimeout } });
  await f.lifecycle('install');
  const page = await f.dispatch('/library/2', {}, 'navigate', 'document');
  assert.equal(await page.text(), 'cached /offline.html');
});

test('online: page loads come from the network, and nothing is stored', async () => {
  const f = fixture({ network: (r) => new Response(`fresh ${new URL(r.url).pathname}`, { headers: { 'content-type': 'text/html' } }) });
  await f.lifecycle('install');
  await f.lifecycle('activate');
  const before = [...f.stores.get('lex-shell-v1').keys()].sort();
  const page = await f.dispatch('/library/2', {}, 'navigate', 'document');
  assert.equal(await page.text(), 'fresh /library/2');
  assert.deepEqual([...f.stores.get('lex-shell-v1').keys()].sort(), before, 'page loads are not cached');
  // The offline page's files come from the cache even online: they are immutable.
  const css = await f.dispatch('/css/app.css?offline');
  assert.equal(await css.text(), 'cached /css/app.css');
  // Nothing else reaches the worker's fetch.
  const n = f.fetches.length;
  assert.equal(await f.dispatch('/css/app.css'), undefined);
  assert.equal(await f.dispatch('/api/items/1'), undefined);
  assert.equal(f.fetches.length, n);
});

test('gateway failures show recovery, while auth, 404 and application errors stay intact', async () => {
  for (const status of [502, 503, 504, 401, 403, 404, 500]) {
    const f = fixture({ network: () => new Response('upstream', { status }) });
    await f.lifecycle('install');
    const page = await f.dispatch('/', {}, 'navigate', 'document');
    assert.equal(await page.text(), [502, 503, 504].includes(status) ? 'cached /offline.html' : 'upstream');
  }
});
