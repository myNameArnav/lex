import test from 'node:test';
import assert from 'node:assert/strict';
import { viewHistory } from '../static/js/view-history.js';

function session() {
  const cache = viewHistory();
  const changes = [];
  const ac = new AbortController();
  const ctx = { isCurrent: () => true, signal: ac.signal };
  return { cache, changes, ac, ctx, visit: (idx, restore = false) => cache.visit(idx, restore, ctx, map => changes.push(map)) };
}
const tick = () => new Promise(setImmediate);

test('Back and Forward restore Home, searches, expanded groups and titles before the network', async () => {
  const { visit, changes } = session();
  const paths = ['/api/home', '/api/search?q=ice', '/api/search?q=ice&all=episodes', '/api/items/3'];
  const ids = [0, 1, 1, 2];
  const pages = [visit(0), visit(1), visit(2)];
  for (const [i, path] of paths.entries()) await pages[ids[i]].load(path, async () => ({ i }));
  for (const i of [1, 2, 0, 1, 3]) {
    const pending = Promise.withResolvers();
    const entry = visit(ids[i], true);
    const path = paths[i];
    assert.ok(entry.has(path));
    const restored = await entry.load(path, () => pending.promise);
    assert.deepEqual(restored, { i });
    restored.i = -1;
    pending.resolve({ i });
    await tick();
  }
  assert.deepEqual(changes, []);
});

test('spoiler protection restores expanded groups but waits for current watched flags', async () => {
  const { visit, changes } = session();
  const path = '/api/search?q=ice&all=episodes';
  await visit(1).load(path, async () => ({ played: true }));
  const back = visit(1, true);
  assert.ok(back.has(path));
  const data = await back.load(path, async () => ({ played: false }), { freshOnly: true });
  assert.equal(data.played, false);
  assert.deepEqual(changes, []);
});

test('changed details and season data feed a single refresh with fresh responses', async () => {
  const { visit, changes } = session();
  const paths = ['/api/items/1', '/api/items/2/children', '/api/items/1/missing'];
  const original = visit(1);
  for (const path of paths) await original.load(path, async () => [1]);
  const back = visit(1, true);
  for (const path of paths) assert.deepEqual(await back.load(path, async () => [2]), [1]);
  await tick();
  assert.equal(changes.length, 1);
  for (const path of paths) assert.deepEqual(changes[0].get(path), [2]);
});

test('only the same entry and query can restore, never a soft refresh or expired session', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  const { cache, visit } = session();
  const path = '/api/search?q=a';
  await visit(1).load(path, async () => 'A');
  assert.ok(!visit(1, true).has('/api/search?q=ab'));
  assert.ok(!visit(2, true).has(path));
  assert.equal(await visit(1).load(path, async () => 'B'), 'B');
  now = 60001;
  assert.equal(await visit(1, true).load(path, async () => 'C'), 'C');
  cache.clear();
  assert.ok(!visit(1, true).has(path));
});

test('aborted or superseded visits cannot save data or refresh the new view', async () => {
  const { visit, ac, changes, ctx } = session();
  await visit(1).load('a', async () => 1);
  const pending = Promise.withResolvers();
  await visit(1, true).load('a', () => pending.promise);
  ctx.isCurrent = () => false;
  pending.resolve(2);
  await tick();
  assert.equal(changes.length, 0);
  ctx.isCurrent = () => true;
  ac.abort();
  await visit(2).load('b', async () => 2);
  assert.ok(!visit(2, true).has('b'));
});

test('transient failures keep snapshots, access loss evicts them, and memory is bounded', async () => {
  const { visit, changes } = session();
  for (let i = 0; i < 17; i++) await visit(i).load('a', async () => i);
  assert.ok(!visit(0, true).has('a'));
  for (const status of [503, 403]) {
    const entry = visit(16, true);
    assert.equal(await entry.load('a', async () => { throw { status }; }), 16);
    await tick();
    assert.equal(visit(16, true).has('a'), status === 503);
  }
  assert.equal(changes.length, 1);
});

test('branching or editing the search drops old expansions without evicting Home', async () => {
  const { visit } = session();
  await visit(0).load('home', async () => []);
  const search = visit(1);
  await search.load('a', async () => []);
  await search.load('a&all=movies', async () => []);
  for (let i = 0; i < 20; i++) await visit(1).load('query' + i, async () => []);
  assert.ok(visit(0, true).has('home'));
  assert.ok(!visit(1, true).has('a&all=movies'));
});
