import assert from 'node:assert/strict';
import test from 'node:test';
import { qualityOptions, transcodeHeight, prefs, DEFAULTS, deviceKey } from '../static/js/prefs.js';

const labels = (opts) => Object.fromEntries(qualityOptions(opts));

test('quality labels follow the server cap on transcode height', () => {
  // A Raspberry Pi caps transcodes at 720p: no option may promise 1080p.
  const pi = labels({ maxHeight: 720 });
  assert.equal(pi[0], 'Original');
  assert.equal(pi[40000], '40 Mbps · 720p');
  assert.equal(pi[8000], '8 Mbps · 720p');
  assert.equal(pi[4000], '4 Mbps · 720p');
  assert.equal(pi[1500], '1.5 Mbps · 480p');
  assert.equal(pi[720], '720 kbps · 360p');
  // A 1080p server: 40 Mbps transcodes to at most 1080p too.
  const pc = labels({ maxHeight: 1080 });
  assert.equal(pc[40000], '40 Mbps · 1080p');
  assert.equal(pc[8000], '8 Mbps · 1080p');
  assert.equal(pc[3000], '3 Mbps · 720p');
  // An older server that doesn't report its cap.
  assert.equal(labels({})[20000], '20 Mbps · 1080p');
});

test('quality labels in the player follow the source', () => {
  // A 480p source never comes out larger.
  const sd = labels({ maxHeight: 1080, srcHeight: 480, srcKbps: 2500 });
  assert.equal(sd[1500], '1.5 Mbps · 480p');
  assert.equal(sd[720], '720 kbps · 360p');
  // At or above the source bitrate the video can play untouched, so the
  // label names no resolution it might not deliver.
  assert.equal(sd[3000], '3 Mbps');
  // A 4K source at 30 Mbps on a 720p server.
  const uhd = labels({ maxHeight: 720, srcHeight: 2160, srcKbps: 30000 });
  assert.equal(uhd[40000], '40 Mbps');
  assert.equal(uhd[20000], '20 Mbps · 720p');
});

test('transcode height is even, like the server rounds it', () => {
  assert.equal(transcodeHeight(8000, 1080, 803), 802);
  assert.equal(transcodeHeight(8000, 0, 0), 1080);
});

function browser() {
  const entries = new Map();
  globalThis.localStorage = {
    getItem: (k) => entries.get(k) ?? null,
    setItem: (k, v) => entries.set(k, String(v)),
    removeItem: (k) => entries.delete(k),
  };
  return entries;
}

test('first sign-in imports legacy preferences once and respects account values', async () => {
  const entries = browser();
  entries.set('lex.prefs.v1', JSON.stringify({ ...DEFAULTS, audioLang: 'jpn', quality: 8000, skipBack: 15 }));
  entries.set('lex.tracks', '{"3":{"audioLang":"fre"}}');
  const writes = [];
  await prefs.connect(7, { audioLang: 'ita', quality: 480 }, (id, changes) => writes.push([id, changes]), assert.fail);
  assert.equal(prefs.get('audioLang'), 'ita');
  assert.equal(prefs.get('quality'), 8000);
  assert.deepEqual(writes, [[7, { skipBack: 15 }]]);
  assert.ok(entries.has(deviceKey('lex.tracks')));
  await prefs.connect(8, {}, assert.fail, assert.fail);
  assert.equal(prefs.get('quality'), DEFAULTS.quality);
  assert.equal(prefs.get('audioLang'), DEFAULTS.audioLang);
  assert.equal(entries.has(deviceKey('lex.tracks')), false);
  await prefs.set('quality', 1500);
  await prefs.connect(7, { skipBack: 15 }, assert.fail, assert.fail);
  assert.equal(prefs.get('quality'), 8000);
});

test('in-flight changes are ordered and device settings never reach the server', async () => {
  browser();
  let release;
  const wait = new Promise((resolve) => { release = resolve; });
  const writes = [];
  await prefs.connect(1, {}, async (id, patch) => { writes.push(patch); await wait; }, assert.fail);
  const done = prefs.set('subSize', 'large');
  await Promise.resolve();
  prefs.set('subSize', 'small');
  prefs.set('muted', true);
  prefs.set('autoplayNext', false);
  release();
  await done;
  assert.deepEqual(writes, [{ subSize: 'large' }, { subSize: 'small', autoplayNext: false }]);
  await prefs.reset();
  assert.equal(writes[2].subSize, DEFAULTS.subSize);
  assert.ok(!('quality' in writes[2]));
});

test('offline edits survive reload for the same account and are retried', async () => {
  browser();
  let failures = 0;
  await prefs.connect(1, {}, () => { throw Error('offline'); }, () => failures++);
  assert.equal(await prefs.set('subMode', 'off'), false);
  assert.equal(failures, 1);
  prefs.disconnect();
  await prefs.connect(2, {}, assert.fail, assert.fail);
  assert.equal(prefs.get('subMode'), 'auto');
  const writes = [];
  await prefs.connect(1, { subMode: 'always' }, (id, patch) => writes.push(patch), assert.fail);
  assert.deepEqual(writes, [{ subMode: 'off' }]);
  assert.equal(prefs.get('subMode'), 'off');
});

test('switching accounts cancels queued writes from the old session', async () => {
  browser();
  let writes = 0;
  await prefs.connect(1, {}, () => writes++, assert.fail);
  const saved = prefs.set('skipFwd', 60);
  await prefs.connect(2, {}, assert.fail, assert.fail);
  assert.equal(await saved, false);
  assert.equal(writes, 0);
  assert.equal(prefs.get('skipFwd'), DEFAULTS.skipFwd);
});

test('an older tab changing volume cannot erase another tab’s quality or offline edits', async () => {
  browser();
  const { prefs: other } = await import('../static/js/prefs.js?second-tab');
  await prefs.connect(7, {}, assert.fail, assert.fail);
  await other.connect(7, {}, () => { throw Error('offline'); }, () => {});
  await other.set('quality', 4000);
  await other.set('audioLang', 'jpn');
  await prefs.set('volume', 0.25);
  const sent = [];
  await prefs.connect(7, {}, (id, patch) => sent.push(patch), assert.fail);
  assert.equal(prefs.get('volume'), 0.25);
  assert.equal(prefs.get('quality'), 4000);
  assert.deepEqual(sent, [{ audioLang: 'jpn' }]);
});

test('a late save acknowledgement preserves a newer offline choice in another tab', async () => {
  browser();
  const { prefs: other } = await import('../static/js/prefs.js?newer-tab');
  let release;
  const waiting = new Promise(resolve => { release = resolve; });
  await prefs.connect(7, {}, () => waiting, assert.fail);
  await other.connect(7, {}, () => { throw Error('offline'); }, () => {});
  const save = prefs.set('subMode', 'off');
  await other.set('subMode', 'always');
  release();
  await save;
  const sent = [];
  await prefs.connect(7, { subMode: 'off' }, (id, patch) => sent.push(patch), assert.fail);
  assert.deepEqual(sent, [{ subMode: 'always' }]);
});
