import assert from 'node:assert/strict';
import test from 'node:test';
import { slotWait, isSlotLimit } from '../static/js/player/slots.js';

const slots = { free: false, used: 2, limit: 2, holders: [
  { sessionId: 'abc', user: 'bob', title: 'Some Film', subtitle: '1999' },
  { title: 'Live TV channel' },
] };

test('a viewer is told to wait, without who or what is converting', () => {
  const w = slotWait({ free: false, used: 1, limit: 1 }, false);
  assert.equal(w.title, 'Waiting for the server');
  assert.equal(w.text, 'The server is busy converting another video. Lex starts this as soon as it’s free.');
  assert.deepEqual(slotWait(slots, false).holders, []);
});

test('an admin sees the holders and the limit; only sessions can be stopped', () => {
  const w = slotWait(slots, true);
  assert.match(w.text, /busy converting other videos.*converts 2 videos at a time \(Settings › Transcoding\)/);
  assert.deepEqual(w.holders, [{ label: 'bob · Some Film · 1999', sessionId: 'abc' }, { label: 'Live TV channel', sessionId: '' }]);
  assert.match(slotWait({ used: 1, limit: 1 }, true).text, /converts one video at a time/);
});

test('isSlotLimit matches only the limit 503', () => {
  assert.ok(isSlotLimit('transcode limit reached: too many simultaneous transcodes on this server', 503));
  assert.ok(!isSlotLimit('transcode limit reached', 500));
  assert.ok(!isSlotLimit('Service Unavailable', 503));
});
