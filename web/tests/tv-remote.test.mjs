import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';

// Just enough of a page for the remote to draw itself.
class El {
  constructor(attrs) {
    Object.assign(this, { title: '', textContent: '', disabled: false, hidden: false, parts: [], attrs: {}, innerHTML: attrs?.html });
    for (const [k, v] of Object.entries(attrs || {})) this.setAttribute(k, v);
    this.title = attrs?.title || '';
    this.onclick = attrs?.onclick;
    this.classes = new Set();
    this.classList = { add: (c) => this.classes.add(c), toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)) };
    this.style = { setProperty() {} };
  }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  append(...parts) { this.parts.push(...parts); }
  addEventListener() {}
  contains() { return false; }
  remove() {}
  /** Every element below this one. */
  all() { return this.parts.flatMap((p) => (p instanceof El ? [p, ...p.all()] : [])); }
}

// The remote, with the server saying that `playing()` is on TVs. refresh asks it again.
async function remote(playing) {
  const body = new El();
  const context = vm.createContext({
    document: { body, documentElement: new El(), activeElement: body, hidden: false, addEventListener() {} },
    location: { hash: '#/' }, performance, ResizeObserver: class { observe() {} },
    setTimeout: () => 0, clearTimeout() {}, setInterval: () => 0, clearInterval() {},
  });
  const stubs = {
    './api.js': { api: async () => ({ playing: playing() }) },
    './app.js': { play() {}, state: {} },
    './prefs.js': { prefs: {} },
    './track-memory.js': { rememberTracks() {}, trackKey() {}, trackPrefs() {} },
    './tv-skip.js': { skipNow: () => null },
    './player/tracks.js': { pickAudio() {}, pickSubtitle() {} },
    './ui.js': {
      h: (tag, attrs, ...parts) => { const el = new El(attrs); el.append(...parts); return el; },
      icons: new Proxy({}, { get: (_, name) => `icon:${String(name)}` }),
      ...Object.fromEntries(['loadStyle', 'spinner', 'fmtTime', 'modal', 'confirmDialog', 'linkPopover', 'popupMenu', 'run', 'streamLabel', 'toast'].map((k) => [k, () => ''])),
    },
  };
  const module = new vm.SourceTextModule(await readFile(new URL('../static/js/tv-remote.js', import.meta.url), 'utf8'), { context });
  await module.link((name) => new vm.SyntheticModule(Object.keys(stubs[name]), function () {
    for (const [k, v] of Object.entries(stubs[name])) this.setExport(k, v);
  }, { context }));
  await module.evaluate();
  const settled = () => new Promise((r) => setImmediate(r));
  module.namespace.mountRemote();
  await settled();
  return { body, refresh: async () => { module.namespace.refreshRemote(); await settled(); } };
}

const play = (state, more) => ({ screen: { id: 'tv', name: 'TV', kind: 'fcast' }, itemId: 1, title: 'Film', subtitle: '', state,
  position: 0, duration: 100, tracks: [], track: -1, audio: [], audioTrack: -1, skips: [], next: '', volume: null, ...more });

test('the stop button only says Dismiss while the play has failed', async () => {
  let now = play('failed', { error: 'The TV couldn’t play it' });
  const { body, refresh } = await remote(() => [now]);
  const [stop] = body.all().filter((e) => e.title === 'Dismiss');
  const looks = () => [stop.title, stop.attrs['aria-label'], stop.innerHTML];
  assert.deepEqual(looks(), ['Dismiss', 'Dismiss', 'icon:close']);
  // Another title on the same TV goes on in the same bar.
  for (const state of ['starting', 'playing']) {
    now = play(state, { itemId: 2 });
    await refresh();
    assert.deepEqual(looks(), ['Stop', 'Stop', 'icon:stop'], state);
  }
  now = play('failed', { error: 'The TV couldn’t play it' });
  await refresh();
  assert.deepEqual(looks(), ['Dismiss', 'Dismiss', 'icon:close']);
});
