import test from 'node:test';
import assert from 'node:assert/strict';
import { titlePrefetch } from '../static/js/title-prefetch.js';

test('title intent skips flybys and hands off details and matching compatibility once', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  globalThis.document = { hidden: false };
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { onLine: true } });
  const fetch = t.mock.method(globalThis, 'fetch', async () => ({ ok: true, json: () => ({ id: 42 }) }));
  const body = { mode: 'auto', caps: { hevc: true } };
  const titles = titlePrefetch(() => true, () => body);
  const link = { isConnected: true, getAttribute: () => '#/item/42?season=5' };
  titles.schedule(link);
  t.mock.timers.tick(80);
  titles.cancel();
  t.mock.timers.tick(200);
  assert.equal(fetch.mock.callCount(), 0);
  titles.schedule(link);
  t.mock.timers.tick(160);
  titles.schedule(link);
  t.mock.timers.tick(160);
  assert.equal(fetch.mock.callCount(), 2);
  assert.equal(fetch.mock.calls[0].arguments[0], '/api/items/42');
  const [path, opts] = fetch.mock.calls[1].arguments;
  assert.equal(path, '/api/items/42/compat');
  assert.equal(opts.method, 'POST');
  assert.deepEqual(JSON.parse(opts.body), body);
  t.mock.timers.tick(9500);
  const hit = titles.take('/api/items/42', undefined, { ...body });
  assert.deepEqual(await hit.result, { id: 42 });
  assert.deepEqual(await hit.compat, { id: 42 });
  assert.equal(titles.take('/api/items/42'), undefined);
  titles.schedule(link);
  t.mock.timers.tick(160);
  t.mock.timers.tick(10000);
  assert.equal(fetch.mock.calls[2].arguments[1].signal.aborted, true);
  assert.equal(titles.take('/api/items/42'), undefined);
  assert.equal(fetch.mock.calls[3].arguments[1].signal.aborted, true);

  titles.schedule(link);
  t.mock.timers.tick(160);
  const changed = titles.take('/api/items/42', undefined, { ...body, mode: 'direct' });
  assert.equal(changed.compat, undefined);
  assert.deepEqual(await changed.result, { id: 42 });
  titles.schedule(link);
  t.mock.timers.tick(160);
  titles.clear();
  assert.equal(titles.take('/api/items/42', undefined, body), undefined);
});

test('only sustained intent warms the same responsive show backdrop as an episode', async t => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  globalThis.document = { hidden: false };
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { onLine: true } });
  globalThis.window = { innerWidth: 390, devicePixelRatio: 3 };
  const images = [];
  globalThis.Image = class {
    constructor() { images.push(this); }
    removeAttribute() { this.src = ''; }
  };
  t.mock.method(globalThis, 'fetch', async () => ({
    ok: true, json: () => ({ item: { id: 42, kind: 'episode' }, show: { id: 7, updatedAt: 123 } }),
  }));
  const titles = titlePrefetch(() => true, () => ({}));
  const link = { isConnected: true, getAttribute: () => '#/item/42' };
  titles.schedule(link);
  t.mock.timers.tick(400);
  titles.cancel();
  t.mock.timers.tick(200);
  await new Promise(setImmediate);
  assert.equal(images.length, 0);
  for (const [width, expected] of [[390, 640], [600, 960], [1200, 1280]]) {
    window.innerWidth = width;
    titles.schedule(link);
    t.mock.timers.tick(500);
    await new Promise(setImmediate);
    assert.equal(images.at(-1).src, '/api/items/7/image/backdrop?w=' + expected + '&v=123');
    assert.equal(images.at(-1).fetchPriority, 'low');
    titles.clear();
    assert.equal(images.at(-1).src, '');
  }
});
