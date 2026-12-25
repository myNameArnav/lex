import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';
import * as links from '../static/js/play-links.js';

globalThis.document = { addEventListener() {} };
const versions = await import('../static/js/versions.js');
const { datedEpisode, fmtEpisode } = await import('../static/js/ui.js');

// Render the real Pocket pages into plain objects, on an Android phone.
class El {
  isConnected = true;
  dataset = {};
  classList = { toggle() {} };
  constructor(tag, attrs, children) {
    Object.assign(this, attrs);
    this.tag = tag;
    this.dataset = { id: attrs?.['data-id'] };
    this.children = children.flat().filter((c) => c != null);
  }
  get firstElementChild() { return this.children[0]; }
  get text() { return this.textContent ?? this.children.map((c) => (typeof c === 'string' ? c : c.text)).join(''); }
  append(...c) { this.children.push(...c); }
  replaceChildren(...c) { this.children = c; }
  replaceWith(next) { this.replacement = next; }
  setAttribute(k, v) { this[k] = v; }
  addEventListener(k, fn) { this[k] = fn; }
  focus() {}
  querySelector(sel) { return this.find((e) => e.class === sel.slice(1)); }
  find(ok) {
    for (const c of this.children) {
      if (typeof c === 'string') continue;
      const hit = ok(c) ? c : c.find(ok);
      if (hit) return hit;
    }
    return null;
  }
}

async function pocket(replies, started = []) {
  const h = (tag, attrs, ...children) => new El(tag, attrs, children);
  const source = await readFile(new URL('../static/js/views/pocket.js', import.meta.url), 'utf8');
  const context = vm.createContext({
    navigator: { userAgent: 'Android Mobile' }, URLSearchParams, document: { hidden: false },
    location: { hash: '#/pocket/item/1' }, history: { state: null, replaceState() {} }, scrollY: 0,
  });
  const mod = new vm.SourceTextModule(source + '\nexport { playView, showView, searchView, playlistView, refresh }; export function mount(v) { main = v; }', { context });
  const deps = { ...links, h, icons: {}, protectedEpisode: (e) => !!e.secret, fmtTime: (s) => `${s}s`,
    fmtEpisode, datedEpisode, orderFiles: versions.orderFiles, versionLabel: versions.versionLabel,
    queueHref: (id) => `#queue/${id}`, startQueue: (items, o) => { started.push([items.map((i) => i.id), o.pos || 0, o.name]); return '#started'; }, shuffled: (l) => [...l].reverse(),
    plural: (n, w) => `${n} ${w}`, emptyState: (o) => h('div', null, o.title), run: (_, fn) => fn(), revealButton: (_, onclick) => h('button', { class: 'reveal', onclick }),
    api: async (path) => { if (replies[path] instanceof Error) throw replies[path]; return structuredClone(replies[path] ?? {}); } };
  await mod.link((spec) => {
    const names = source.split('\n').find((l) => l.endsWith(`from '${spec}';`)).split(/[{}]/)[1].split(',').map((s) => s.trim());
    return new vm.SyntheticModule(names, function () { for (const n of names) this.setExport(n, deps[n] ?? (() => '')); }, { context });
  });
  await mod.evaluate();
  const ns = mod.namespace;
  return { ...ns, open(view) { const main = h('main', null, view); main.querySelector = () => null; ns.mount(main); return view; } };
}

test('coming back from the player offers the new resume point and keeps the version', async () => {
  const movie = (position, played = false) => ({ item: { id: 7, kind: 'movie', title: 'Demo', userData: { position, played } } });
  const replies = {};
  const p = await pocket(replies);
  const view = p.open(p.playView({ ...movie(100), files: [1, 2].map((id) => ({ id, name: 'a.mkv', subtitles: [] })) }));
  const text = (cls) => view.find((e) => e.class?.includes(cls)).text;
  const selected = () => view.find((e) => e.tag === 'option' && e.selected).value;
  assert.match(text('pk-go'), /Play from 100s/);
  view.find((e) => e.tag === 'select').onchange({ target: { value: 2 } });
  view.find((e) => e.text === 'From start' && e.tag === 'button').onclick();
  assert.doesNotMatch(text('pk-go'), /from/);

  replies['/api/items/7'] = movie(100);
  await p.refresh();
  assert.doesNotMatch(text('pk-go'), /from/, 'nothing was played, so the choice stays');

  replies['/api/items/7'] = movie(900);
  await p.refresh();
  assert.match(text('pk-go'), /Play from 900s/);
  assert.equal(selected(), 2);

  replies['/api/items/7'] = new Error('offline');
  await p.refresh();
  assert.match(text('pk-go'), /Play from 900s/, 'a failed refresh leaves the page alone');

  replies['/api/items/7'] = movie(0, true);
  await p.refresh();
  assert.doesNotMatch(text('pk-go'), /from/);
  assert.match(view.text, / Watched/);
});

test('a show continues with its next episode, and moves on after watching it', async () => {
  const show = { id: 1, kind: 'show', title: 'Harbor Lights', childCount: 3, unplayedCount: 3 };
  const season = { id: 2, kind: 'season', season: 1, childCount: 3, unplayedCount: 3 };
  const ep = (n) => ({ id: 10 + n, kind: 'episode', season: 1, episode: n, title: `Title ${n}`, secret: true });
  const detail = (unplayedCount, n) => ({ item: { ...show, unplayedCount }, children: [season], nextEpisode: ep(n) });
  const replies = { '/api/items/2/children': [ep(1), ep(2), ep(3)] };
  const p = await pocket(replies);
  const view = p.open(await p.showView(detail(3, 1), 0));
  const link = () => view.find((e) => e.class?.includes('pk-go'));
  assert.equal(link().text, ' Start S1 E1');
  assert.equal(link().href, '#/pocket/item/11');

  view.find((e) => e.class === 'reveal').onclick();
  replies['/api/items/1'] = detail(2, 2);
  await p.refresh();
  assert.equal(link().text, ' Continue S1 E2');
  assert.match(view.text, /1\. Title 1/, 'a revealed episode stays revealed');
  assert.doesNotMatch(view.text, /2\. Title 2/);

  replies['/api/items/1'] = detail(0, 1);
  await p.refresh();
  assert.equal(link().text, ' Watch again from S1 E1');
});

const button = (view, label) => view.find((e) => e.tag === 'button' && e.text.includes(label));

test('a file that can’t be read has no Play until it can', async () => {
  const p = await pocket({});
  const file = { id: 1, name: 'a.mkv', subtitles: [], unreadable: true };
  const view = p.playView({ item: { id: 7, kind: 'movie', title: 'Demo' }, files: [file] });
  assert.equal(view.find((e) => e.class?.includes('pk-go')).hidden, true);
  assert.match(view.text, /can’t be read/);
  assert.equal(button(view, 'Download'), null);
  // Another version that works is the one offered.
  const two = p.playView({ item: { id: 7, kind: 'movie', title: 'Demo' }, files: [file, { ...file, id: 2, unreadable: false }] });
  assert.equal(two.find((e) => e.class?.includes('pk-go')).hidden, false);
  assert.equal(two.find((e) => e.tag === 'option' && e.selected).value, 2);
});

test('the parts of a split film are named and in order', async () => {
  const p = await pocket({});
  const view = p.playView({ item: { id: 7, kind: 'movie', title: 'Demo' }, files: [2, 1].map((n) => ({ id: n, part: n, name: `cd${n}.mkv`, size: n, subtitles: [] })) });
  assert.match(view.find((e) => e.tag === 'option').text, /^Part 1/);
  assert.match(view.text, /Part 2/);
});

test('a file over the limit away from home says so before Play', async () => {
  const p = await pocket({ '/api/files/1/link': Object.assign(new Error('over the limit'), { status: 403 }) });
  const view = p.playView({ item: { id: 7, kind: 'movie', title: 'Demo' }, files: [{ id: 1, name: 'a.mkv', subtitles: [] }] });
  await new Promise((r) => setTimeout(r));
  assert.equal(view.find((e) => e.class === 'pk-note').text, 'over the limit');
});

test('daily and double episodes are named as in the full app', async () => {
  const show = { id: 1, kind: 'show', title: 'Daily', childCount: 2, unplayedCount: 2 };
  const daily = { id: 11, kind: 'episode', season: 2025, episode: 305, premiere: '2025-03-05', title: 'Guest' };
  const replies = { '/api/items/2/children': [daily, { id: 12, kind: 'episode', season: 2025, episode: 5, episodeEnd: 6, title: 'Double' }] };
  const p = await pocket(replies);
  const view = await p.showView({ item: show, children: [{ id: 2, kind: 'season', season: 2025, childCount: 2 }] }, 0);
  assert.doesNotMatch(view.text, /305/);
  assert.match(view.text, new RegExp(`${fmtEpisode(daily)} · Guest`));
  assert.match(view.text, /5–6\. Double/);
  const play = p.playView({ item: { ...daily, id: 10 }, next: daily, files: [{ id: 1, name: 'a.mkv', subtitles: [] }] });
  assert.doesNotMatch(play.text, /E305/);
});

test('search lists people, offers every result and keeps the expansion', async () => {
  const movie = (id) => ({ id, kind: 'movie', title: `Movie ${id}` });
  const base = { movies: [movie(1)], shows: [], episodes: [], people: [{ name: 'Ann Lee', titles: 3 }], totals: { movies: 2, shows: 0, episodes: 0 } };
  const p = await pocket({ '/api/search?q=mo': base, '/api/search?q=mo&all=movies': { ...base, movies: [movie(1), movie(2)] } });
  const first = await p.searchView(new URLSearchParams('q=mo'));
  assert.ok(button(first, 'Show all 2'));
  assert.equal(first.find((e) => e.href?.includes('person')).href, '#/pocket/person?name=Ann%20Lee');
  const all = await p.searchView(new URLSearchParams('q=mo&all=movies'));
  assert.match(all.text, /Movie 2/);
  assert.equal(button(all, 'Show all'), null);
});

test('a playlist plays in order, shuffled, or from the title tapped', async () => {
  const started = [];
  const p = await pocket({ '/api/playlists/4': { playlist: { id: 4, name: 'Friday' }, items: [1, 2, 3].map((id) => ({ id, kind: 'movie', title: `M${id}` })) } }, started);
  const view = await p.playlistView(4);
  button(view, 'Play').onclick();
  button(view, 'Shuffle').onclick();
  const second = view.find((e) => e.href === '#queue/2');
  second.click();
  assert.deepEqual(started, [[[1, 2, 3], 0, 'Friday'], [[3, 2, 1], 0, 'Friday · Shuffle'], [[1, 2, 3], 1, 'Friday']]);
});
