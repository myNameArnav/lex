import test from 'node:test';
import assert from 'node:assert/strict';
import { skipNow } from '../static/js/tv-skip.js';

const intro = { kind: 'intro', start: 30, end: 90 }, credits = { kind: 'credits', start: 900, end: 950 };
const at = (t, p = {}) => skipNow({ skips: [intro, credits], next: '', duration: 1000, ...p }, t);

test('nothing to skip without segments, or outside them', () => {
  assert.equal(at(40, { skips: [] }), null);
  for (const t of [0, 29, 89, 500, 949, 999]) assert.equal(at(t), null, String(t));
});

test('the intro, whatever follows', () => {
  for (const next of ['', 'S01E02']) assert.deepEqual(at(30, { next }), { label: 'Skip intro', to: 90, next: false });
});

test('credits lead to the next episode, or past themselves', () => {
  assert.deepEqual(at(910, { next: 'S02E01' }), { label: 'Play S02E01', to: 0, next: true });
  assert.deepEqual(at(910), { label: 'Skip credits', to: 950, next: false });
  assert.equal(at(910, { skips: [{ ...credits, end: 997 }] }).to, 1000);
});
