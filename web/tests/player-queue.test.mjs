import test from 'node:test';
import assert from 'node:assert/strict';
import { makeQueue, queueNext, nextLabel } from '../static/js/player/queue.js';

test('makeQueue: a playlist starts where asked, a shuffle from the top', () => {
  const items = [{ id: 1 }, { id: 2 }, { id: 3 }];
  assert.deepEqual(makeQueue({ queue: { items, pos: 1, label: 'Friday' } }), { items, pos: 1, label: 'Friday' });
  assert.equal(makeQueue({ queue: { items, pos: 9 } }).pos, 2);
  assert.deepEqual(makeQueue({ shuffle: items }), { items, pos: 0, label: 'Shuffle' });
  assert.equal(makeQueue({ queue: { items: [] } }), null);
  assert.equal(makeQueue({}), null);
});

test('queueNext walks the order and ends', () => {
  const q = makeQueue({ queue: { items: [{ id: 1 }, { id: 2 }] } });
  assert.equal(queueNext(q).id, 2);
  q.pos++;
  assert.equal(queueNext(q), null);
  assert.equal(queueNext(null), null);
});

test('nextLabel: movies by title, episodes of another show with the show', () => {
  const fmt = (it) => `S${it.season} E${it.episode}`;
  const ep = { kind: 'episode', title: 'Pilot', season: 1, episode: 1, showTitle: 'Show A' };
  assert.equal(nextLabel({ kind: 'movie', title: 'Film', season: 0 }, ep, fmt), 'Film');
  assert.equal(nextLabel(ep, { kind: 'episode', showTitle: 'Show A' }, fmt), 'S1 E1 · Pilot');
  assert.equal(nextLabel(ep, { kind: 'movie', title: 'Film' }, fmt), 'Show A · S1 E1 · Pilot');
});
