import { test } from 'node:test';
import assert from 'node:assert/strict';
import { localDay, aired, missingLabel, mergeSeason, absentSeasons, missingSummary, seasonNote } from '../static/js/missing.js';

const today = '2026-12-14';
const m = (season, episode, airDate, title = '') => ({ season, episode, title, ...(airDate && { airDate }) });

test('localDay is the local calendar date', () => {
  assert.equal(localDay(new Date(2026, 0, 5, 23, 59)), '2026-01-05');
});

test('aired: before today; today and undated have not', () => {
  assert.equal(aired(m(1, 1, '2026-12-13'), today), true);
  assert.equal(aired(m(1, 1, '2026-12-14'), today), false);
  assert.equal(aired(m(1, 1, '2026-12-15'), today), false);
  assert.equal(aired(m(1, 1, ''), today), false);
});

test('missingLabel words each state, with no day shift west of UTC', () => {
  assert.equal(missingLabel(m(1, 1, ''), today), 'Air date not announced');
  assert.equal(missingLabel(m(1, 1, today), today), 'Airs today');
  assert.match(missingLabel(m(1, 1, '2024-03-05'), today), /^Aired .*5.*2024/);
  const next = missingLabel(m(1, 1, '2026-12-22'), today);
  assert.match(next, /^Airs .*22/);
  assert.doesNotMatch(next, /2026/); // this year's dates leave the year out
  assert.match(missingLabel(m(1, 1, '2027-01-04'), today), /2027/);
});

test('mergeSeason slots missing episodes in by number', () => {
  const eps = [{ id: 1, episode: 1 }, { id: 2, episode: 2 }, { id: 4, episode: 4 }];
  const missing = [m(1, 6), m(2, 1), m(1, 3), m(1, 5)];
  const rows = mergeSeason(eps, missing, 1).map((r) => ('e' in r ? `e${r.e.episode}` : `m${r.m.episode}`));
  assert.deepEqual(rows, ['e1', 'e2', 'm3', 'e4', 'm5', 'm6']);
  assert.deepEqual(mergeSeason([], missing, 2).map((r) => 'm' in r && r.m.episode), [1]);
  assert.deepEqual(mergeSeason(eps, [], 1).length, 3);
});

test('absentSeasons lists guide seasons the library lacks', () => {
  assert.deepEqual(absentSeasons([m(4, 1), m(2, 3), m(3, 1), m(3, 2)], [0, 1, 2]), [3, 4]);
});

test('missingSummary counts aired ones and names the next airing', () => {
  const missing = [m(1, 2, '2024-01-01'), m(1, 3, '2024-01-08'), m(2, 1, '2026-12-22'), m(2, 2, '2026-12-29'), m(2, 3, '')];
  assert.match(missingSummary(missing, today), /^2 missing episodes · Next: S2 E1 airs .*22$/);
  assert.equal(missingSummary([m(1, 1, '2024-01-01')], today), '1 missing episode');
  assert.equal(missingSummary([m(2, 1, '')], today), '');
});

test('seasonNote prefers the missing count', () => {
  const missing = [m(3, 1, '2024-01-01'), m(3, 2, '2027-01-01'), m(4, 1, '')];
  assert.equal(seasonNote(missing, 3, today), '1 missing');
  assert.equal(seasonNote(missing, 4, today), '1 upcoming');
  assert.equal(seasonNote(missing, 5, today), '');
});
