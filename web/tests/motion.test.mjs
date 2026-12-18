import assert from 'node:assert/strict';
import test from 'node:test';
import { estimateHz, motionAdvice, watchRefresh } from '../static/js/player/motion.js';

test('rounded browser timestamps and a missed callback still give a useful estimate', () => {
  for (const hz of [59.94, 60, 90, 120, 144, 165, 240]) {
    const times = Array.from({ length: 73 }, (_, i) => Math.round((i + (i > 30 ? 1 : 0)) * 1000 / hz));
    assert.ok(Math.abs(estimateHz(times) / hz - 1) < 0.005, String(hz));
  }
});

test('incomplete or changing timing gives no advice', () => {
  assert.equal(estimateHz([1, 2]), null);
  const times = Array.from({ length: 73 }, (_, i) => (i + Math.max(i - 32, 0)) * 1000 / 120);
  assert.equal(estimateHz(times), null);
  assert.equal(motionAdvice(24, null), null);
  assert.equal(motionAdvice(undefined, 60), null);
});

test('film cadence and laptop display recommendations', () => {
  for (const fps of [24, 24000 / 1001]) {
    const film = motionAdvice(fps, 60);
    assert.equal(film.cadence, '3:2 pulldown');
    assert.equal(film.risk, 'Possible');
    assert.match(film.tip, /120.*144/);
    assert.equal(motionAdvice(fps, 120).risk, 'Low');
    assert.match(motionAdvice(fps, 144).cadence, /6×/);
    assert.match(motionAdvice(fps, 165).cadence, /6 or 7/);
  }
  assert.match(motionAdvice(25, 60).tip, /50.*100/);
  assert.equal(motionAdvice(60, 48).risk, 'High');
  assert.equal(motionAdvice(24 * 1.25, 60).risk, 'Low');
});

test('sampling pauses when hidden and stops on cleanup', () => {
  const doc = new EventTarget();
  const frames = new Map();
  let id = 0;
  globalThis.document = doc;
  globalThis.requestAnimationFrame = fn => frames.set(++id, fn) && id;
  globalThis.cancelAnimationFrame = key => frames.delete(key);
  const stop = watchRefresh(() => assert.fail('finished early'));
  try {
    assert.equal(frames.size, 1);
    doc.hidden = true;
    doc.dispatchEvent(new Event('visibilitychange'));
    assert.equal(frames.size, 0);
    doc.hidden = false;
    doc.dispatchEvent(new Event('visibilitychange'));
    assert.equal(frames.size, 1);
    stop();
    doc.dispatchEvent(new Event('visibilitychange'));
    assert.equal(frames.size, 0);
  } finally {
    stop();
    delete globalThis.document;
    delete globalThis.requestAnimationFrame;
    delete globalThis.cancelAnimationFrame;
  }
});
