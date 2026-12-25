import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';
import * as links from '../static/js/play-links.js';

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
  setAttribute() {}
  addEventListener() {}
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

async function pocket(replies) {
  const h = (tag, attrs, ...children) => new El(tag, attrs, children);
  const source = await readFile(new URL('../static/js/views/pocket.js', import.meta.url), 'utf8');
  const context = vm.createContext({
    navigator: { userAgent: 'Android Mobile' }, URLSearchParams, document: { hidden: false },
    location: { hash: '#/pocket/item/1' }, history: { state: null, replaceState() {} }, scrollY: 0,
  });
  const mod = new vm.SourceTextModule(source + '\nexport { playView, showView, refresh }; export function mount(v) { main = v; }', { context });
  const deps = { ...links, h, icons: {}, protectedEpisode: (e) => !!e.secret, fmtTime: (s) => `${s}s`,
    fmtEpisode: (e) => `S${e.season} E${e.episode}`, revealButton: (_, onclick) => h('button', { class: 'reveal', onclick }),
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
