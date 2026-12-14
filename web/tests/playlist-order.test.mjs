import test from 'node:test';
import assert from 'node:assert/strict';
import { moveItem, shuffled, addedMessage } from '../static/js/playlist-order.js';

test('moveItem moves within bounds and leaves the input alone', () => {
  const list = ['a', 'b', 'c', 'd'];
  assert.deepEqual(moveItem(list, 0, 2), ['b', 'c', 'a', 'd']);
  assert.deepEqual(moveItem(list, 3, 0), ['d', 'a', 'b', 'c']);
  assert.deepEqual(moveItem(list, 1, 9), ['a', 'c', 'd', 'b']);
  assert.deepEqual(moveItem(list, 0, -1), list);
  assert.deepEqual(moveItem(list, 7, 0), list);
  assert.deepEqual(list, ['a', 'b', 'c', 'd']);
});

test('shuffled keeps every entry', () => {
  let n = 0;
  const out = shuffled([1, 2, 3, 4, 5], () => ((n += 0.37) % 1));
  assert.deepEqual([...out].sort(), [1, 2, 3, 4, 5]);
});

test('addedMessage', () => {
  assert.equal(addedMessage(1, 'Friday', 'movie'), 'Added to Friday');
  assert.equal(addedMessage(8, 'Friday', 'show'), 'Added 8 episodes to Friday');
  assert.equal(addedMessage(0, 'Friday', 'show'), 'Already in Friday');
});
