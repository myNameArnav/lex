import test from 'node:test';
import assert from 'node:assert/strict';
import { detailsBody, splitGenres } from '../static/js/details-form.js';

const item = { id: 1, kind: 'movie', title: 'home video', year: 0, overview: '', genres: [], lockedFields: [] };
const form = (o = {}) => ({ title: 'home video', sortTitle: '', year: '', overview: '', genres: '', ...o });

test('splitGenres trims, drops blanks and repeats', () => {
  assert.deepEqual(splitGenres(' Home video, ,home VIDEO,Family '), ['Home video', 'Family']);
});

test('detailsBody sends only what changed', () => {
  assert.equal(detailsBody(item, form(), []), null);
  assert.deepEqual(detailsBody(item, form({ title: " Grandma's 80th ", year: '2003', genres: 'Family' }), []),
    { title: "Grandma's 80th", year: 2003, genres: ['Family'] });
  assert.deepEqual(detailsBody({ ...item, year: 2003 }, form({ year: '' }), []), { year: 0 });
});

test('detailsBody resets locked fields only, and skips their values', () => {
  const locked = { ...item, title: 'Mine', lockedFields: ['poster', 'title'] };
  assert.deepEqual(detailsBody(locked, form({ title: 'Edited meanwhile' }), ['title', 'year', 'poster']), { reset: ['title', 'poster'] });
});

test('detailsBody: a cleared hand-set sort title follows the title again', () => {
  assert.deepEqual(detailsBody(item, form({ sortTitle: 'Birthday' }), []), { sortTitle: 'Birthday' });
  const own = { ...item, sortTitle: 'Birthday', lockedFields: ['sortTitle'] };
  assert.equal(detailsBody(own, form({ sortTitle: 'Birthday' }), []), null);
  assert.deepEqual(detailsBody(own, form({ sortTitle: ' ' }), []), { reset: ['sortTitle'] });
});
