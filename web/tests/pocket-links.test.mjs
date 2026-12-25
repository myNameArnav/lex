import assert from 'node:assert/strict';
import test from 'node:test';
import vm from 'node:vm';
import { readFile } from 'node:fs/promises';
import * as links from '../static/js/play-links.js';

globalThis.document = { addEventListener() {} };
const versions = await import('../static/js/versions.js');

// Drive the actual version picker and Copy action with controlled replies.
async function fixture() {
  const requests = [], copied = [], errors = [];
  let now = 0, select, play;
  const h = (tag, attrs) => {
    const el = { ...attrs, isConnected: true, append() {}, replaceChildren() {}, addEventListener(k, cb) { this[k] = cb; } };
    if (tag === 'select') select = el;
    if (attrs?.class?.includes('pk-go')) play = el;
    return el;
  };
  const api = path => new Promise((resolve, reject) => {
    requests.push({ path, resolve: (query) => resolve({ query, expires: now / 1000 + 86400 }), reject });
  });
  const context = vm.createContext({
    Date: { now: () => now }, location: { origin: 'https://lex.example' },
    navigator: { userAgent: 'desktop', clipboard: { writeText: (value) => copied.push(value) } },
  });
  const source = await readFile(new URL('../static/js/views/pocket.js', import.meta.url), 'utf8');
  const mod = new vm.SourceTextModule(source + '\nexport { playView };', { context });
  await mod.link(async spec => {
    const dep = spec.endsWith('/spoilers.js') ? { streamName: (_, name) => name } : spec.endsWith('/versions.js') ? versions : spec.endsWith('/play-links.js') ? links : { h, api, icons: {}, toast: (msg) => errors.push(msg) };
    const names = source.match(/import \{[^}]+\} from '[^']+';/g).find(line => line.includes("'" + spec + "'")).split(/[{}]/)[1].split(',').map(s => s.trim());
    return new vm.SyntheticModule(names, function () {
      for (const name of names) this.setExport(name, dep[name] ?? (() => ''));
    }, { context });
  });
  await mod.evaluate();
  const files = [1, 2].map(id => ({ id, name: 'demo.mkv', subtitles: [] }));
  await mod.namespace.playView({ item: { id: 7, title: 'Demo' }, files });
  return { requests, copied, errors, select: id => select.onchange({ target: { value: id } }),
    copy: () => play.click(), expire: () => { now += 86400000; } };
}

test('a slow first version cannot supply the signature for the selected version', async () => {
  const f = await fixture();
  f.select(2);
  f.requests[1].resolve('version=2');
  await f.copy();
  f.requests[0].resolve('version=1');
  await new Promise(setImmediate);
  await f.copy();
  assert.deepEqual(f.copied, Array(2).fill('https://lex.example/api/files/2/direct/demo.mkv?version=2'));
});

test('a title left open overnight refreshes an expired prefetched link once', async () => {
  const f = await fixture();
  f.requests[0].resolve('old');
  await new Promise(setImmediate);
  f.expire();
  const click = f.copy();
  assert.equal(f.requests.length, 2);
  f.requests[1].resolve('fresh');
  await click;
  assert.match(f.copied[0], /\?fresh$/);
});

test('a pending copy is cancelled when the viewer switches version', async () => {
  const f = await fixture();
  const click = f.copy();
  f.select(2);
  f.requests[0].resolve('version=1');
  await click;
  assert.deepEqual(f.copied, []);
});

test('a failed prefetch can retry and concurrent taps share a request', async () => {
  const f = await fixture();
  f.requests[0].reject(Error('offline'));
  await new Promise(setImmediate);
  const first = f.copy(), second = f.copy();
  assert.equal(f.requests.length, 2);
  f.requests[1].resolve('recovered');
  await Promise.all([first, second]);
  assert.deepEqual(f.copied, Array(2).fill('https://lex.example/api/files/1/direct/demo.mkv?recovered'));
});

test('a late failure for a previously selected file leaves the current request alone', async () => {
  const f = await fixture();
  const first = f.copy();
  f.select(2);
  f.requests[0].reject(Error('stale failure'));
  await first;
  assert.deepEqual(f.errors, []);
  const second = f.copy();
  assert.equal(f.requests.length, 2);
  f.requests[1].resolve('selected');
  await second;
  assert.match(f.copied[0], /files\/2\/direct\/demo.mkv\?selected$/);
});
