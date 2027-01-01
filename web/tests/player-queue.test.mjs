import test from 'node:test';
import assert from 'node:assert/strict';
import { makeQueue, queueNext, loadNext, nextLabel } from '../static/js/player/queue.js';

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

test('loadNext gets titles known by id only, and passes over those that are gone', async () => {
  const asked = [];
  const load = async (id) => {
    asked.push(id);
    if (id === 2) throw Object.assign(new Error('gone'), { status: 404 });
    if (id === 4) throw Object.assign(new Error('offline'), { status: 503 });
    return { id, kind: 'movie' };
  };
  const q = makeQueue({ queue: { items: [{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }, { id: 5 }] } });
  assert.deepEqual(await loadNext(q, load), { id: 3, kind: 'movie' });
  assert.deepEqual(q.items.map((it) => it.id), [1, 3, 4, 5]);
  // Once known, it isn't asked for again.
  assert.equal((await loadNext(q, load)).id, 3);
  assert.deepEqual(asked, [2, 3]);
  // The server being away doesn't shorten the queue.
  q.pos++;
  assert.equal(await loadNext(q, load), null);
  assert.equal(q.items.length, 4);
  q.pos = 3;
  assert.equal(await loadNext(q, load), null);
});

test('nextLabel: movies by title, episodes of another show with the show', () => {
  const fmt = (it) => `S${it.season} E${it.episode}`;
  const ep = { kind: 'episode', title: 'Pilot', season: 1, episode: 1, showTitle: 'Show A' };
  assert.equal(nextLabel({ kind: 'movie', title: 'Film', season: 0 }, ep, fmt), 'Film');
  assert.equal(nextLabel(ep, { kind: 'episode', showTitle: 'Show A' }, fmt), 'S1 E1 · Pilot');
  assert.equal(nextLabel(ep, { kind: 'movie', title: 'Film' }, fmt), 'Show A · S1 E1 · Pilot');
});

test('repeated shuffle responses start differently and Next follows the new order', () => {
  const episodes = [3, 1, 2, 4].map(id => ({ id, showId: 10, season: 1, episode: id }));
  let previous;
  for (let n = 0; n < 20; n++) {
    const q = makeQueue({ shuffle: episodes });
    assert.notEqual(q.items[0].id, previous);
    previous = q.items[0].id;
    const ids = [previous];
    while (queueNext(q)) {
      ids.push(queueNext(q).id);
      q.pos++;
    }
    assert.deepEqual(ids.slice().sort(), [1, 2, 3, 4]);
    assert.notDeepEqual(ids, [1, 2, 3, 4]);
  }
  assert.deepEqual(episodes.map(it => it.id), [3, 1, 2, 4]);
});

test('shuffle avoids normal episode order, even across a season boundary', () => {
  const episodes = [1, 2, 3].map(id => ({ id, showId: 11, season: id === 3 ? 2 : 1, episode: id === 3 ? 1 : id }));
  assert.notDeepEqual(makeQueue({ shuffle: episodes }).items, episodes);
  assert.deepEqual(makeQueue({ queue: { items: episodes } }).items, episodes);
});

test('two episodes alternate openers and a single episode still plays', () => {
  const episodes = [1, 2].map(id => ({ id, showId: 12, season: 2, episode: id }));
  const first = makeQueue({ shuffle: episodes });
  const second = makeQueue({ shuffle: episodes });
  assert.equal(first.items[0], episodes[1]);
  assert.equal(second.items[0], episodes[0]);
  assert.equal(makeQueue({ shuffle: [episodes[0]] }).items[0], episodes[0]);
});
