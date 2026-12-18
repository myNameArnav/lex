import assert from 'node:assert/strict';
import test from 'node:test';
import { titles, remember, watchChange, enqueue } from '../static/js/offline-library.js';

const item = id => ({ id, title: 'Demo ' + id, kind: 'movie', path: '/private', files: [{ token: 'secret' }] });
const saved = () => ({ titles: [], pending: [], art: {} });

test('only display fields from supported browse routes are retained', () => {
  const data = { item: item(1), children: [null, { ...item(2), kind: 'episode', episode: 3 }], token: 'secret' };
  const items = titles('/api/items/1', data);
  assert.deepEqual(items.map(it => it.id), [1, 2]);
  assert.equal(items[1].episode, 3);
  assert.doesNotMatch(JSON.stringify(items), /secret|private|files/);
  for (const path of ['/api/me', '/api/admin', '/api/files/1/link', '/api/items/1/image/poster']) {
    assert.deepEqual(titles(path, data), []);
  }
});

test('keep recent titles, discard orphaned art, preserve queued changes across refresh', () => {
  const data = saved();
  remember(data, titles('/api/items?limit=200', { items: Array.from({length: 200}, (_, i) => item(i+1)) }));
  data.art[200] = 'poster';
  enqueue(data, watchChange(2, true));
  remember(data, titles('/api/home', { rows: [{ items: [item(201), item(2)] }] }));
  assert.equal(data.titles.length, 200);
  assert.deepEqual(data.titles.slice(0, 3).map(it => it.id), [201, 2, 1]);
  assert.equal(data.titles[1].watchlist, true);
  assert.deepEqual(data.art, {});
});

test('latest edit per field wins even if a failed request arrives late', () => {
  const data = saved();
  remember(data, [item(1)]);
  enqueue(data, { ...watchChange(1, true), time: 2 });
  enqueue(data, { ...watchChange(1, false), time: 3 });
  enqueue(data, { ...watchChange(1, true), time: 1 });
  enqueue(data, { id: 1, field: 'position', time: 4, body: { position: 96 } });
  assert.equal(data.pending.length, 2);
  assert.equal(data.titles[0].watchlist, false);
  assert.equal(data.titles[0].position, 96);
});
