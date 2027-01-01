import assert from 'node:assert/strict';
import test from 'node:test';

const sent = [];
let fail = false;
globalThis.fetch = async (url, o) => {
  sent.push(JSON.parse(o.body));
  return new Response(JSON.stringify(fail ? { error: 'no' } : { ok: true }), { status: fail ? 500 : 200, headers: { 'Content-Type': 'application/json' } });
};
const { setWatched } = await import('../static/js/watched.js');

test('taking back "Mark watched" restores the resume point', async () => {
  assert.equal(await setWatched({ id: 1, userData: { position: 600, playCount: 1 } }, true), 0);
  // The page reloaded it: marking counted as a play.
  assert.equal(await setWatched({ id: 1, userData: { played: true, position: 0, playCount: 2 } }, false), 600);
  assert.deepEqual(sent, [{ played: true }, { played: false, position: 600 }]);
  // Only once.
  assert.equal(await setWatched({ id: 1, userData: { played: true, playCount: 2 } }, false), 0);
});

test('not after it was watched since, for another title, or without a resume point', async () => {
  await setWatched({ id: 2, userData: { position: 600, playCount: 0 } }, true);
  assert.equal(await setWatched({ id: 2, userData: { played: true, playCount: 2 } }, false), 0);
  await setWatched({ id: 2, userData: { position: 600, playCount: 2 } }, true);
  assert.equal(await setWatched({ id: 2, userData: { played: true, position: 90, playCount: 3 } }, false), 0);
  await setWatched({ id: 2, userData: { position: 600 } }, true);
  assert.equal(await setWatched({ id: 3, userData: { played: true } }, false), 0);
  await setWatched({ id: 4, userData: null }, true);
  assert.equal(await setWatched({ id: 4, userData: { played: true, playCount: 1 } }, false), 0);
});

test('a refused change keeps it for the next try', async () => {
  await setWatched({ id: 5, userData: { position: 30 } }, true);
  fail = true;
  await assert.rejects(setWatched({ id: 5, userData: { played: true, playCount: 1 } }, false));
  fail = false;
  assert.equal(await setWatched({ id: 5, userData: { played: true, playCount: 1 } }, false), 30);
});
