// Smoke-test a running release with a disposable test account, from a
// directory containing Playwright. Set LEX_URL, LEX_USER and LEX_PASS as
// for focus-ring-audit.mjs. The episode fixtures never reach the server.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';

const { chromium, firefox } = createRequire(resolve('package.json'))('playwright');
const { LEX_URL: base, LEX_USER: name, LEX_PASS: password } = process.env;
assert.ok(base && name && password, 'Set LEX_URL, LEX_USER and LEX_PASS');

const show = { id: 10, kind: 'show', title: 'Harbor Lights', metaStatus: 1, childCount: 3, unplayedCount: 2 };
const season = { id: 11, kind: 'season', title: 'Season 1', season: 1, childCount: 3, unplayedCount: 2 };
const episodes = ['The pilot', 'The surprise', 'The finale'].map((title, i) => ({
  id: 12 + i, kind: 'episode', title, episode: i + 1, season: 1, parentId: season.id, showTitle: show.title,
  duration: 1800, userData: { played: i === 0, position: i === 1 ? 45 : 0 },
}));

async function check(engine, width) {
  const browser = await engine.launch({ args: engine === chromium ? ['--mute-audio'] : [] });
  try {
    const ctx = await browser.newContext({ viewport: { width, height: 844 }, serviceWorkers: 'block', reducedMotion: 'reduce' });
    const login = await ctx.request.post(base + '/api/auth/login', { data: { name, password } });
    assert.ok(login.ok(), 'Login failed: ' + login.status());
    const page = await ctx.newPage();
    page.setDefaultTimeout(12000);
    const errors = [];
    page.on('pageerror', e => { console.error(e); errors.push(e.message); });
    const assets = new Set();
    page.on('response', r => {
      const path = new URL(r.url()).pathname;
      if (!path.startsWith('/b/')) return;
      if (r.ok() || r.status() === 304) assets.add(path);
      else errors.push(r.status() + ' ' + r.url());
    });
    const home = await page.goto(base + '/#/');
    await page.locator('#main h1').first().waitFor({ state: 'attached' });
    const entry = await page.locator('script[type=module]').getAttribute('src');
    assert.match(entry, /^\/b\/[0-9a-f]+\/js\/app\.js$/);
    const prefix = entry.slice(0, -'/js/app.js'.length);
    // Inspect the response before warmPlayer() adds its own links. Bun can
    // name shared chunks after any entry. Check what the browser loaded.
    const preloads = await page.evaluate(html => {
      const doc = new DOMParser().parseFromString(html, 'text/html');
      return [...doc.querySelectorAll('link[rel=modulepreload]')].map(l => l.getAttribute('href'));
    }, await home.text());
    assert.ok(preloads.some(p => p.startsWith(prefix + '/js/') && p !== prefix + '/js/offline.js'),
      'Missing shared module preloads: ' + preloads);
    for (const path of preloads) {
      assert.ok(path.startsWith(prefix + '/') && assets.has(path), 'Missing versioned preload: ' + path);
      assert.ok(!['app.js', 'admin.js', 'player.js', 'views/pocket.js', 'audio-worker.js', 'remux-worker.js']
        .some(file => path === prefix + '/js/' + file), 'Unexpected startup preload: ' + path);
    }
    // Resolve the actual player and the two media workers, including their
    // separate Wasm downloads. A favicon must fail at the media reader.
    await page.evaluate(async prefix => {
      const player = await import(prefix + '/js/player.js');
      if (typeof player.openPlayer !== 'function') throw Error('Missing player export');
      await document.fonts.load('600 16px Fredoka');
      await import(prefix + '/vendor/jassub/jassub.js');
      async function open(file, message) {
        const worker = new Worker(prefix + '/js/' + file, { type: 'module' });
        try {
          return await new Promise((resolve, reject) => {
            const timer = setTimeout(() => reject(Error('Timeout opening ' + file)), 10000);
            worker.onmessage = e => { clearTimeout(timer); resolve(e.data); };
            worker.onerror = e => { clearTimeout(timer); reject(Error(file + ': ' + e.message)); };
            worker.postMessage({ id: 1, op: 'open', ...message });
          });
        } finally { worker.terminate(); }
      }
      const audio = await open('audio-worker.js', { codec: 'ac3', timescale: 48000, channels: 2, bitrate: 192 });
      if (audio.error) throw Error(audio.error);
      const remux = await open('remux-worker.js', { stream: 1, url: location.origin + '/favicon.svg' });
      if (!/ignored a range|Opening the file/.test(remux.error)) throw Error('Unexpected remux response ' + JSON.stringify(remux));
    }, prefix);
    await page.goto(base + '/#/settings/preferences');
    await page.locator('.settings-content').waitFor();
    await page.locator('link[href$="/css/admin.css"]').waitFor({ state: 'attached' });
    await page.route('**/api/me', async r => {
      const response = await r.fetch();
      const me = await response.json();
      await r.fulfill({ json: { ...me, prefs: { ...me.prefs, hideSpoilers: true } } });
    });
    await page.route('**/api/items/**', r => {
      const path = new URL(r.request().url()).pathname;
      if (path === '/api/items/10') return r.fulfill({ json: { item: show, children: [season] } });
      if (path === '/api/items/11/children') return r.fulfill({ json: episodes });
      if (path.includes('/image/')) return r.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2"/>' });
      return r.fulfill({ json: {} });
    });
    await page.route('**/api/search?*', r => r.fulfill({ json: { movies: [], shows: [], episodes, people: [], totals: { episodes: 3, movies: 0, shows: 0 } } }));
    await page.goto(base + '/?fixture=search#/search?q=harbor');
    await page.locator('.search-group .card').first().waitFor();
    assert.doesNotMatch(await page.locator('#main').innerHTML(), /The surprise|The finale|items\/1[34]\/image/);
    // Enter each view on a fresh navigation. Pocket selects its router at boot.
    for (const view of ['full', 'pocket']) {
      const route = view === 'pocket' ? '#/pocket/item/10' : '#/item/10';
      await page.goto(base + '/?fixture=' + view + route);
      if (view === 'pocket') await page.locator('.pk-protected').first().waitFor();
      const reveal = page.locator('.reveal-details');
      await reveal.first().waitFor();
      assert.equal(await reveal.count(), 2);
      assert.match(await page.locator('body').innerText(), /The pilot/);
      assert.doesNotMatch(await page.locator('body').innerHTML(), /The surprise|The finale/);
      await reveal.first().click();
      assert.match(await page.locator('body').innerText(), /The surprise/);
      assert.doesNotMatch(await page.locator('body').innerText(), /The finale/);
      assert.equal(await reveal.count(), 1);
    }
    await page.route('**/api/public/info', r => r.fulfill({ status: 503, body: '' }));
    await page.goto(base + '/offline.html');
    await page.getByText(/Trying again/).waitFor();
    assert.deepEqual(errors, []);
    console.log(engine.name(), width, 'passed startup, player, workers, Settings, search, spoilers, Pocket and reconnect');
  } finally {
    await browser.close();
  }
}

for (const engine of [chromium, firefox]) {
  for (const width of [375, 1440]) {
    try { await check(engine, width); }
    catch (err) { console.error(engine.name(), width, err); process.exitCode = 1; }
  }
}
