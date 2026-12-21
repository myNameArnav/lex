import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';
import { prefs } from '../static/js/prefs.js';

// Inspect the first render, including tooltips, accessible names and image URLs.
class Element {
  children = [];
  dataset = {};
  style = {};
  classList = { toggle() {}, contains() { return false; } };
  constructor(tag) { this.tag = tag; }
  appendChild(node) { this.children.push(node); }
  setAttribute(k, v) { this[k] = v; }
  addEventListener(k, fn) { this[k] = fn; }
  replaceWith(node) { this.replacement = node; }
  querySelector() { return null; }
  remove() {}
}
globalThis.Node = Element;
globalThis.document = { addEventListener() {}, createElement: tag => new Element(tag), createTextNode: s => s };
const ui = await import('../static/js/ui.js');
const spoilers = await import('../static/js/spoilers.js');
const { upNext } = await import('../static/js/player/up-next.js');
const episode = { id: 42, kind: 'episode', season: 2, episode: 5, episodeEnd: 6, showTitle: 'Harbor Lights',
  title: 'The return', overview: 'A surprise guest', userData: { position: 45, played: false } };
const leaks = /The return|surprise guest|items\/42\/image/;

test('only an explicit watched flag lifts protection for this account', async () => {
  const writes = [];
  await prefs.connect(1, {}, (id, patch) => writes.push([id, patch]), assert.fail);
  assert.match(spoilers.episodeLabel(episode), leaks);
  await prefs.set('hideSpoilers', true);
  assert.deepEqual(writes, [[1, { hideSpoilers: true }]]);
  assert.equal(spoilers.episodeLabel(episode), 'S2 E5–6');
  assert.equal(spoilers.streamName(episode, 'The return.mp4'), 'episode.mp4');
  assert.equal(spoilers.protectedEpisode({ ...episode, userData: null }), true);
  assert.equal(spoilers.protectedEpisode({ ...episode, kind: 'movie' }), false);
  assert.match(spoilers.episodeLabel({ ...episode, userData: { played: true } }), leaks);
  const daily = { ...episode, premiere: '2025-03-05', season: 2025, episode: 305 };
  assert.equal(spoilers.episodeLabel(daily), ui.fmtAirDate(daily.premiere));
  await prefs.connect(2, {}, assert.fail, assert.fail);
  assert.match(spoilers.episodeLabel(episode), leaks);
});

// Load real renderers without booting the router or starting playback.
async function view(name, extra = '') {
  const source = await readFile(new URL('../static/js/views/' + name + '.js', import.meta.url), 'utf8');
  const mod = new vm.SourceTextModule(source + extra, { context: vm.createContext({ navigator: {} }) });
  await mod.link(spec => {
    const deps = { ...ui, ...spoilers, prefs, img: (it, kind) => '/items/' + it.id + '/image/' + kind, api: async () => {} };
    const names = source.split('\n').find(line => line.endsWith("from '" + spec + "';")).split(/[{}]/)[1].split(',').map(s => s.trim());
    return new vm.SyntheticModule(names, function () {
      for (const key of names) this.setExport(key, deps[key] ?? (() => null));
    }, { context: mod.context });
  });
  await mod.evaluate();
  return mod.namespace;
}

test('cards, Pocket and season rows hide details until a local reveal', async () => {
  await prefs.connect(1, { hideSpoilers: true }, assert.fail, assert.fail);
  const { landCard } = await view('cards');
  const { row } = await view('pocket', '\nexport { row };');
  const { episodeRow } = await view('show', '\nexport { episodeRow };');
  const entry = episodeRow(structuredClone(episode), null, '/items/10/image/backdrop');
  assert.match(JSON.stringify(entry), /items\/10\/image\/backdrop/);
  const shelfEpisode = { ...episode, showId: 10 };
  for (const card of [landCard(shelfEpisode), row(shelfEpisode, { wide: true })]) {
    assert.match(JSON.stringify(card), /items\/10\/image\/series/);
    assert.doesNotMatch(JSON.stringify(card), leaks);
  }
  const neighbor = episodeRow(episode);
  for (const node of [landCard(episode), landCard(episode, { episodeFirst: true, image: { src: '/items/42/image' } }), row(episode), entry]) {
    assert.doesNotMatch(JSON.stringify(node), leaks);
    assert.match(JSON.stringify(node), /S2 E5–6/);
  }
  entry.children[1].children[1].click({ stopPropagation() {} });
  assert.match(JSON.stringify(entry.replacement), /surprise guest/);
  assert.doesNotMatch(JSON.stringify(neighbor), leaks);
  assert.doesNotMatch(JSON.stringify(episodeRow(episode)), leaks);
  const toggle = node => node.children[2].children[0].click({ stopPropagation() {} });
  await toggle(neighbor);
  assert.match(JSON.stringify(neighbor.replacement), leaks);
  await toggle(neighbor.replacement);
  assert.doesNotMatch(JSON.stringify(neighbor.replacement.replacement), leaks);
});

test('Up next uses the same safe name in its announcement and visible card', async () => {
  await prefs.connect(1, { hideSpoilers: true, autoplayNext: false }, assert.fail, assert.fail);
  const player = { detail: { next: episode }, curTime: () => 98, isPaused: () => false, duration: () => 100,
    credits: () => null, prepareNext() {}, closeMenu() {}, root: new Element('div') };
  upNext.checkUpNext.call(player);
  await new Promise(resolve => setTimeout(resolve, 120));
  assert.doesNotMatch(JSON.stringify(player.root), leaks);
  assert.match(JSON.stringify(player.root), /Up next: Harbor Lights · S2 E5–6/);
});
