import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';

async function loadAPI(respond, storage = {}) {
  const events = [];
  const context = vm.createContext({
    ...storage,
    fetch: async (path, opts) => respond(path, opts),
    window: { dispatchEvent: (e) => events.push(e.type) },
    CustomEvent: class { constructor(type) { this.type = type; } },
    JSON, Error, AbortController, setTimeout, clearTimeout,
  });
  const source = await readFile(new URL('../static/js/api.js', import.meta.url), 'utf8');
  const module = new vm.SourceTextModule(source, { context });
  await module.link(() => { throw new Error('api.js has no imports'); });
  await module.evaluate();
  return { api: module.namespace.api, errorText: module.namespace.errorText, clearPreviousLibrary: module.namespace.clearPreviousLibrary, events };
}

const reply = (status, body) => ({ ok: status < 400, status, text: async () => JSON.stringify(body) });

test('an expired session is reported once, in plain words', async () => {
  const { api, events } = await loadAPI(() => reply(401, { error: 'not signed in' }));
  await assert.rejects(api('/api/home'), (e) => e.status === 401 && e.message === 'Your session has ended');
  assert.deepEqual(events, ['lex:unauthorized']);
});

test('a failed sign-in is not a session expiry', async () => {
  const { api, events } = await loadAPI(() => reply(401, { error: 'invalid username or password' }));
  await assert.rejects(api('/api/auth/login', { method: 'POST', body: {} }), (e) => e.message === 'Wrong username or password');
  assert.deepEqual(events, []);
});

test('server errors read as sentences, and names keep their case', async () => {
  const { errorText } = await loadAPI(() => reply(200, {}));
  assert.equal(errorText('bad id'), 'Lex couldn’t read that request. Reload the page and try again');
  assert.equal(errorText("you can't delete yourself"), "You can't delete yourself");
  for (const same of ['fileId required', 'ffmpeg could not start; see admin logs', '"/media" is listed twice', 'Playback stopped', '']) assert.equal(errorText(same), same);
  assert.equal(errorText(undefined), '');
});

test('network failures have status 0', async () => {
  const { api } = await loadAPI(() => { throw new TypeError('Failed to fetch'); });
  await assert.rejects(api('/api/home'), (e) => e.status === 0);
});

// fetch that answers only when its signal aborts (as the browser does).
const hang = (path, opts) => new Promise((_, reject) => {
  opts.signal?.addEventListener('abort', () => reject(Object.assign(new Error('aborted'), { name: 'AbortError' })));
});

test('a request past its timeout fails like a network error, with code timeout', async () => {
  const { api } = await loadAPI(hang);
  await assert.rejects(api('/api/me', { timeout: 20 }), (e) => e.status === 0 && e.code === 'timeout');
});

test('the caller cancelling a request with a timeout is still an AbortError', async () => {
  const { api } = await loadAPI(hang);
  const ac = new AbortController();
  const p = api('/api/me', { timeout: 5000, signal: ac.signal });
  ac.abort();
  await assert.rejects(p, (e) => e.name === 'AbortError');
});

test('an answer in time clears the timeout', async () => {
  const { api } = await loadAPI(() => reply(200, { ok: 1 }));
  assert.deepEqual(await api('/api/me', { timeout: 20 }), { ok: 1 });
});

test('only connectivity failures signal a reconnect check', async () => {
  for (const status of [0, 502, 503, 504, 400, 404, 500]) {
    const { api, events } = await loadAPI(() => {
      if (!status) throw new TypeError('offline');
      return reply(status, {});
    });
    await assert.rejects(api('/api/home'));
    assert.deepEqual(events, [0, 502, 503, 504].includes(status) ? ['lex:unreachable'] : []);
  }
});

test('legacy library is cleared on account switch, sign-out or expiry', async () => {
  for (const action of ['switch', 'logout', 'expiry']) {
    const removed = [];
    const { api, clearPreviousLibrary } = await loadAPI(() => reply(action === 'expiry' ? 401 : 200, {}), {
      localStorage: {
        getItem: key => key === 'lex.offline.user' ? '7' : null,
        removeItem: key => removed.push(key),
      },
      indexedDB: { deleteDatabase: name => removed.push(name) },
    });
    clearPreviousLibrary(7);
    assert.deepEqual(removed, []);
    if (action === 'switch') clearPreviousLibrary(8);
    if (action === 'logout') await api('/api/auth/logout', { method: 'POST' });
    if (action === 'expiry') await assert.rejects(api('/api/home'));
    assert.deepEqual(removed, ['lex.offline.user', 'lex-offline']);
  }
});
