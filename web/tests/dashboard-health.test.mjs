import assert from 'node:assert/strict';
import test from 'node:test';
import { healthLine } from '../static/js/admin/health.js';

const drive = { kind: 'disk', drive: 'sdb1', path: '/mnt/media', text: 'Drive sdb1 is busy (92% of the time, 180 ms per request).' };

test('a busy drive is a warning only when plays wait for it', () => {
  assert.deepEqual(healthLine([]), { warn: false, text: 'Running normally' });
  const idle = healthLine([drive], 0, 0);
  assert.equal(idle.warn, false);
  assert.match(idle.text, /^\/mnt\/media: Drive sdb1 is busy/);
  assert.match(healthLine([drive], 0, 1).text, /Playback isn’t waiting for it\.$/);
  const waits = healthLine([drive], 2, 2);
  assert.equal(waits.warn, true);
  assert.match(waits.text, /2 streams waiting for it\.$/);
});

test('an overloaded server is always a warning', () => {
  assert.deepEqual(healthLine([{ kind: 'cpu', text: 'Server CPU at 99%.' }], 0, 1), { warn: true, text: 'Server CPU at 99%.' });
});
