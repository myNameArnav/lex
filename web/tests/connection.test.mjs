import assert from 'node:assert/strict';
import test from 'node:test';

// ui.js listens for fullscreen changes when it loads.
globalThis.document = { addEventListener() {}, getElementById() { return null; } };
const { quality, downloadSpeed } = await import('../static/js/connection.js');

test('a quick local response gets all four bars and failed probes get none', () => {
  assert.deepEqual([0, 50, 51, 100, 101, 200, 201, null].map(ms => quality(ms).bars), [4, 4, 3, 3, 2, 2, 1, 0]);
  assert.equal(quality(null).label, 'Unreachable');
});

test('speed includes time spent downloading the body and reports bits per second', async t => {
  let now = 200;
  const { signal } = new AbortController();
  t.mock.method(performance, 'now', () => now);
  t.mock.method(globalThis, 'fetch', async (path, opts) => {
    assert.equal(path, '/api/connection/download');
    assert.deepEqual(opts, { method: 'POST', cache: 'no-store', signal });
    now += 100;
    return {
      ok: true, headers: new Headers({ 'Content-Type': 'application/octet-stream' }),
      async arrayBuffer() { now += 400; return { byteLength: 4 * 1024 * 1024 }; },
    };
  });
  assert.equal(await downloadSpeed(signal), 67108864);
});

test('a gateway error, login page, compressed or short body cannot produce a speed', async t => {
  const binary = { 'Content-Type': 'application/octet-stream' };
  const responses = [
    new Response('', { status: 503 }), new Response('login'),
    new Response('', { headers: { ...binary, 'Content-Encoding': 'gzip' } }),
    new Response('short', { headers: binary }),
  ];
  t.mock.method(globalThis, 'fetch', async () => responses.shift());
  for (const message of [/Invalid/, /Invalid/, /Invalid/, /Incomplete/]) {
    await assert.rejects(downloadSpeed(new AbortController().signal), message);
  }
});
