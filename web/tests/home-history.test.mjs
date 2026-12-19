import test from 'node:test';
import assert from 'node:assert/strict';
import { homeHistory } from '../static/js/home-history.js';

test('Back restores Home before the network and only updates changed shelves', async () => {
  const home = homeHistory();
  const ctx = { isCurrent: () => true };
  const updates = [];
  const load = (back, fetch) => home.load(1, back, ctx, fetch, data => updates.push(data));
  await load(false, async () => [1]);
  const pending = Promise.withResolvers();
  assert.deepEqual(await load(true, () => pending.promise), [1]);
  pending.resolve([2]);
  await pending.promise;
  assert.deepEqual(updates, [[2]]);
  await load(true, async () => [1]);
  assert.equal(updates.length, 1);
  home.clear();
  assert.deepEqual(await load(true, async () => [3]), [3]);
});

test('Home snapshots expire and cannot cross entries or replace a newer route', async t => {
  let now = 0;
  t.mock.method(performance, 'now', () => now);
  const home = homeHistory();
  const ctx = { isCurrent: () => true };
  const load = (idx, data) => home.load(idx, true, ctx, async () => data, assert.fail);
  await load(1, 'first');
  assert.equal(await load(2, 'second'), 'second');
  now = 60001;
  assert.equal(await load(2, 'fresh'), 'fresh');
  ctx.isCurrent = () => false;
  await load(3, 'abandoned');
  ctx.isCurrent = () => true;
  assert.equal(await home.load(2, true, ctx, async () => { throw new Error('offline'); }, assert.fail), 'fresh');
});
