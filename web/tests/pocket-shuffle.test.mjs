import assert from 'node:assert/strict';
import test from 'node:test';
import { startShuffle, shuffleAround, shuffleHref } from '../static/js/pocket-shuffle.js';

function memory() {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v) };
}
const label = (e) => `S1 E${e.episode}`;

test('Next walks the whole Pocket shuffle once, and Previous goes back', () => {
  const store = memory();
  const episodes = [1, 2, 3, 4, 5].map((n) => ({ id: n * 10, showId: 1, season: 1, episode: n }));
  const first = startShuffle(episodes, label, store);
  let at = episodes.find((e) => shuffleHref(e.id) === first).id;
  const seen = [at];
  assert.equal(shuffleAround(at, store).prev, null);
  for (let a = shuffleAround(at, store); a.next; a = shuffleAround(at, store)) {
    assert.equal(a.next.label, `S1 E${a.next.id / 10}`);
    assert.equal(shuffleAround(a.next.id, store).prev.id, at);
    seen.push(at = a.next.id);
  }
  assert.deepEqual(seen.toSorted((a, b) => a - b), [10, 20, 30, 40, 50]);
  assert.equal(shuffleAround(at, store).place, '5 of 5');
});

test('without a kept order the page falls back to the show’s own episodes', () => {
  const store = memory();
  assert.equal(shuffleAround(10, store), null);
  assert.equal(startShuffle([], label, store), null);
  startShuffle([{ id: 10, showId: 2, season: 1, episode: 1 }], label, store);
  assert.equal(shuffleAround(99, store), null);
  store.setItem('lex.pocketShuffle', '{broken');
  assert.equal(shuffleAround(10, store), null);
});
