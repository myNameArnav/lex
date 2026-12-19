#!/usr/bin/env node
// Focus-ring audit: signs in to a running lex, visits every page and the
// "Find a line" dialog, focuses each focusable element with keyboard modality,
// and fails if a scrolling or clipping box cuts off its focus ring.
//
//   cd "$(mktemp -d)" && npm i playwright && npx playwright install chromium firefox
//   LEX_URL=http://127.0.0.1:8420 LEX_USER=admin LEX_PASS=... \
//     node /path/to/lex/scripts/focus-ring-audit.mjs [chromium|firefox] [width] [--local]
//
// Run it from the folder that has playwright installed. --local serves this
// checkout's web/static in place of the server's UI, so a remote lex can test
// local CSS. An admin account covers the settings pages.
import { createRequire } from 'node:module';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const { chromium, firefox } = createRequire(path.join(process.cwd(), 'x.js'))('playwright');
const args = process.argv.slice(2);
const local = args.includes('--local');
const [engine = 'chromium', width = '1440'] = args.filter((a) => !a.startsWith('--'));
const BASE = (process.env.LEX_URL || 'http://127.0.0.1:8420').replace(/\/$/, '');
const W = +width, H = W < 600 ? 844 : W < 1100 ? 1024 : 900;
const staticDir = path.join(path.dirname(fileURLToPath(import.meta.url)), '../web/static');

const browser = await (engine === 'firefox' ? firefox : chromium).launch();
const ctx = await browser.newContext({ viewport: { width: W, height: H }, serviceWorkers: 'block', colorScheme: 'dark' });
if (local) {
  await ctx.route(/\/b\/[^/]+\/[^?]+/, (route) => {
    const f = path.join(staticDir, route.request().url().match(/\/b\/[^/]+\/([^?]+)/)[1]);
    return fs.existsSync(f) ? route.fulfill({ path: f }) : route.continue();
  });
}
const r = await ctx.request.post(`${BASE}/api/auth/login`, { data: { name: process.env.LEX_USER, password: process.env.LEX_PASS } });
if (!r.ok()) throw new Error(`sign-in failed: ${r.status()}`);
const page = await ctx.newPage();

const audit = () => page.evaluate(() => {
  const out = [];
  const sel = 'a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select, textarea, [tabindex]:not([tabindex="-1"]), summary';
  const clipAnc = (el) => {
    const res = [];
    for (let p = el.parentElement; p && p !== document.documentElement; p = p.parentElement) {
      const cs = getComputedStyle(p);
      if (cs.overflowX !== 'visible' || cs.overflowY !== 'visible') res.push(p);
    }
    return res;
  };
  const name = (e) => e.tagName.toLowerCase() + (e.className && typeof e.className === 'string' ? '.' + e.className.trim().split(/\s+/).join('.') : '');
  const seen = new Set();
  for (const el of document.querySelectorAll(sel)) {
    const r0 = el.getBoundingClientRect();
    if (!r0.width || !r0.height || getComputedStyle(el).visibility === 'hidden') continue;
    if (el.closest('[inert], [aria-hidden="true"]')) continue;
    el.focus({ preventScroll: false });
    if (document.activeElement !== el || !el.matches(':focus-visible')) continue;
    // custom inner ring (e.g. .switch input + i) is out of scope; measure the element's own outline
    const cs = getComputedStyle(el);
    const ow = cs.outlineStyle === 'none' ? 0 : parseFloat(cs.outlineWidth);
    if (!ow) continue;
    const off = parseFloat(cs.outlineOffset) || 0;
    const ext = ow + off; // how far the ring extends past the border box
    if (ext <= 0) continue;
    const r = el.getBoundingClientRect();
    const ring = { l: r.left - ext, t: r.top - ext, r: r.right + ext, b: r.bottom + ext };
    for (const p of clipAnc(el)) {
      const pcs = getComputedStyle(p);
      let box;
      if (p === document.body) box = { l: 0, t: 0, r: innerWidth, b: innerHeight }; // body overflow propagates to the viewport
      else {
        const pr = p.getBoundingClientRect();
        box = { l: pr.left + p.clientLeft, t: pr.top + p.clientTop };
        box.r = box.l + p.clientWidth; box.b = box.t + p.clientHeight;
      }
      const cut = [];
      // A cut on a side the box can still scroll towards is shown by the next Tab
      // (browsers don't scroll an element that's already fully visible): skip it.
      const sc = p === document.body ? document.scrollingElement : p;
      const more = { left: sc.scrollLeft > 0, right: sc.scrollLeft + sc.clientWidth < sc.scrollWidth - 1, top: sc.scrollTop > 0, bottom: sc.scrollTop + sc.clientHeight < sc.scrollHeight - 1 };
      const scrolls = (ax) => ['auto', 'scroll'].includes(ax);
      let hit = false;
      const side = (d, ax) => { hit = true; if (!(scrolls(ax) && more[d])) cut.push(d); };
      if (pcs.overflowX !== 'visible') { if (ring.l < box.l - .5 && r.left >= box.l - .5) side('left', pcs.overflowX); if (ring.r > box.r + .5 && r.right <= box.r + .5) side('right', pcs.overflowX); }
      if (pcs.overflowY !== 'visible') { if (ring.t < box.t - .5 && r.top >= box.t - .5) side('top', pcs.overflowY); if (ring.b > box.b + .5 && r.bottom <= box.b + .5) side('bottom', pcs.overflowY); }
      if (cut.length) {
        const key = name(el) + ' in ' + name(p);
        if (!seen.has(key)) { seen.add(key); out.push(`${key}: ${cut.join('+')} (${el.textContent.trim().slice(0, 30) || el.getAttribute('aria-label') || ''})`); }
        break;
      }
      if (hit) break; // the nearest box that cuts the ring decides
    }
  }
  document.activeElement?.blur();
  window.scrollTo(0, 0);
  return out;
});

const results = {};
const visit = async (label, hash, before) => {
  await page.goto(`${BASE}/${hash}`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(800);
  if (before) await before();
  await page.keyboard.press('Shift'); // keyboard modality so programmatic focus shows :focus-visible
  results[label] = await audit();
};

await page.goto(`${BASE}/#/`, { waitUntil: 'networkidle' });
const hrefs = await page.$$eval('a[href^="#/"]', (as) => [...new Set(as.map((a) => a.getAttribute('href')))]);
const lib = hrefs.find((h) => h.startsWith('#/library/'));
const items = hrefs.filter((h) => h.startsWith('#/item/')).slice(0, 2);
const libs = hrefs.filter((h) => h.startsWith('#/library/'));
let lineItems = [];
for (const l of libs) {
  await page.goto(`${BASE}/${l}`, { waitUntil: 'networkidle' }); await page.waitForTimeout(800);
  const its = await page.$$eval('a[href^="#/item/"]', (as) => as.slice(0, 6).map((a) => a.getAttribute('href')));
  for (const it of its) {
    await page.goto(`${BASE}/${it}`, { waitUntil: 'networkidle' }); await page.waitForTimeout(800);
    if (await page.locator('button[aria-label^="Find a line"]').count()) { lineItems.push(it); break; }
  }
}
await visit('home', '#/');
if (lib) await visit('library', lib);
for (const it of items) await visit(`item ${it}`, it);
await visit('search', '#/search?q=the');
await visit('my list: watchlist', '#/watchlist');
await visit('my list: favorites', '#/favorites');
await visit('tv', '#/tv');
await page.goto(`${BASE}/#/settings`, { waitUntil: 'networkidle' }); await page.waitForTimeout(1500);
const sets = await page.$$eval('a[href^="#/settings"], a[href^="#/dashboard"]', (as) => [...new Set(as.map((a) => a.getAttribute('href')))]);
for (const s of [...new Set(['#/settings', '#/dashboard', ...sets])]) await visit(s, s);
// dialogs
for (const it of lineItems) {
  await visit(`lines dialog ${it}`, it, async () => {
    const b = page.locator('button[aria-label^="Find a line"]').first();
    if (!(await b.count())) return;
    await b.click();
    await page.waitForTimeout(500);
    // A show with no text subtitles says so and makes the box read-only.
    if (await page.locator('.lines-q').evaluate((i) => !i.readOnly)) await page.locator('.lines-q').fill('the');
    await page.waitForTimeout(2500);
  });
}
await visit('user menu', '#/', async () => {
  const b = page.locator('header button[aria-haspopup]').last();
  if (await b.count()) { await b.click(); await page.waitForTimeout(300); }
});

let total = 0;
for (const [k, v] of Object.entries(results)) { if (v.length) { console.log(`\n== ${k}`); v.forEach((x) => console.log('  ' + x)); total += v.length; } }
console.log(`\n${engine} ${W}px: ${total} clipped rings across ${Object.keys(results).length} views`);
await browser.close();
process.exitCode = total ? 1 : 0;
