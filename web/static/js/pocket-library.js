// Keep Pocket's DOM and request size bounded even in large libraries.
// A page URL can be reopened directly, including after visiting a title.
export const pageSize = 100;

export function libraryPage(id, query) {
  const n = Number(query.get('page'));
  const page = Number.isSafeInteger(n * pageSize) && Number.isInteger(n) && n > 0 ? n : 1;
  const sort = query.get('sort') === 'title' ? 'title' : 'added';
  const offset = (page - 1) * pageSize;
  const path = `/api/items?library=${id}&sort=${sort}${sort === 'added' ? '&desc=1' : ''}&limit=${pageSize}&offset=${offset}`;
  const href = (p) => `#/pocket/lib/${id}?sort=${sort}&page=${p}`;
  return { page, sort, offset, path, href };
}
