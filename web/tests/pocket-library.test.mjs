import assert from 'node:assert/strict';
import test from 'node:test';
import { libraryPage, pageSize } from '../static/js/pocket-library.js';

test('a large Pocket library can open the third page directly in either order', () => {
  for (const sort of ['added', 'title']) {
    const first = libraryPage(7, new URLSearchParams({ sort }));
    const page = libraryPage(7, new URLSearchParams(first.href(3).split('?')[1]));
    assert.equal(page.page, 3);
    assert.equal(page.sort, sort);
    const params = new URL(page.path, 'https://lex.test').searchParams;
    assert.equal(params.get('library'), '7');
    assert.equal(params.get('desc'), sort === 'added' ? '1' : null);
    assert.equal(Number(params.get('offset')), pageSize * 2);
    assert.equal(Number(params.get('limit')), pageSize);
  }
});

test('invalid pages start at the beginning', () => {
  for (const page of ['0', '-2', '1.5', 'NaN', '1e99', '']) {
    assert.equal(libraryPage(7, new URLSearchParams({ page })).offset, 0);
  }
});
