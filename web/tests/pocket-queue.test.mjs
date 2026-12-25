import assert from 'node:assert/strict';
import test from 'node:test';
import { startQueue, startShuffle, queueAround, queueHref } from '../static/js/pocket-queue.js';

function memory() {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v) };
}
const label = (e) => `S1 E${e.episode}`;

test('Next walks the whole Pocket shuffle once, and Previous goes back', () => {
  const store = memory();
  const episodes = [1, 2, 3, 4, 5].map((n) => ({ id: n * 10, showId: 1, season: 1, episode: n }));
  const first = startShuffle(episodes, label, store);
  let at = episodes.find((e) => queueHref(e.id) === first).id;
  const seen = [at];
  assert.equal(queueAround(at, store).prev, null);
  for (let a = queueAround(at, store); a.next; a = queueAround(at, store)) {
    assert.equal(a.next.label, `S1 E${a.next.id / 10}`);
    assert.equal(queueAround(a.next.id, store).prev.id, at);
    seen.push(at = a.next.id);
  }
  assert.deepEqual(seen.toSorted((a, b) => a - b), [10, 20, 30, 40, 50]);
  assert.equal(queueAround(at, store).place, 'Shuffle · 5 of 5');
});

test('without a kept order the page falls back to the show’s own episodes', () => {
  const store = memory();
  assert.equal(queueAround(10, store), null);
  assert.equal(startShuffle([], label, store), null);
  startShuffle([{ id: 10, showId: 2, season: 1, episode: 1 }], label, store);
  assert.equal(queueAround(99, store), null);
  store.setItem('lex.pocketQueue', '{broken');
  assert.equal(queueAround(10, store), null);
});

test('a playlist keeps its order and can start partway in', () => {
  const store = memory();
  const items = [{ id: 1, title: 'A' }, { id: 2, title: 'B' }, { id: 3, title: 'C' }];
  assert.equal(startQueue(items, { name: 'Friday', label: (it) => it.title, pos: 1 }, store), queueHref(2));
  assert.deepEqual(queueAround(2, store), { prev: { id: 1, label: 'A' }, next: { id: 3, label: 'C' }, place: 'Friday · 2 of 3' });
});
