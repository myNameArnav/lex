import assert from 'node:assert/strict';
import test from 'node:test';
import { searchImages, thumbnailWidth } from '../static/js/search-images.js';

function fixture(t, observe = true) {
  const ac = new AbortController();
  const observed = new Set();
  let notify;
  class Image extends EventTarget {
    clientWidth = 280;
    classList = { add: name => { this.loaded = name === 'loaded'; } };
    removeAttribute(name) { delete this[name]; }
    remove() { this.removed = true; }
  }
  globalThis.document = { createElement: () => new Image() };
  if (observe) globalThis.IntersectionObserver = class {
    constructor(fn) { notify = fn; }
    observe(img) { observed.add(img); }
    unobserve(img) { observed.delete(img); }
    disconnect() { observed.clear(); }
  };
  t.after(() => { ac.abort(); delete globalThis.document; delete globalThis.IntersectionObserver; });
  const create = searchImages(ac.signal);
  const images = Array.from({ length: 12 }, (_, i) => create(width => i + '/' + width));
  const show = (targets, isIntersecting = true) => notify(targets.map(target => ({ target, isIntersecting })));
  return { ac, images, show, observed, create };
}

test('only three nearby search images start, and completions skip cards scrolled away', t => {
  const { images, show } = fixture(t);
  const started = () => images.flatMap(img => img.src || []);
  assert.deepEqual(started(), []);
  show(images.slice(3, 10));
  assert.deepEqual(started(), ['3/280', '4/280', '5/280']);
  show([images[6]], false);
  images[3].dispatchEvent(new Event('load'));
  assert.equal(images[3].loaded, true);
  images[4].dispatchEvent(new Event('error'));
  assert.equal(images[4].removed, true);
  assert.deepEqual(started(), ['3/280', '4/280', '5/280', '7/280', '8/280']);
});

test('replacing a query cancels active and queued images but preserves loaded art', t => {
  const { ac, images, show, observed, create } = fixture(t);
  show(images);
  images[0].dispatchEvent(new Event('load'));
  ac.abort();
  assert.equal(observed.size, 0);
  images[1].dispatchEvent(new Event('error'));
  show(images);
  assert.deepEqual(images.filter(i => i.src), [images[0]]);
  assert.equal(create(() => 'late').src, undefined);
});

test('without intersection observation the same limit and portrait fallback apply', t => {
  const { images, create } = fixture(t, false);
  assert.equal(images.filter(i => i.src).length, 3);
  let failed = false;
  const portrait = create(() => 'portrait', () => { failed = true; });
  images.forEach(img => img.dispatchEvent(new Event('load')));
  portrait.dispatchEvent(new Event('error'));
  assert.equal(failed, true);
});

test('width tracks laid-out size and pixel density within the original cap', () => {
  assert.equal(thumbnailWidth(155, 320, 1), 160);
  assert.equal(thumbnailWidth(210, 320, 1), 240);
  assert.equal(thumbnailWidth(280, 480, 1), 320);
  assert.equal(thumbnailWidth(280, 480, 2), 480);
  assert.equal(thumbnailWidth(180, 320, 3), 320);
  assert.equal(thumbnailWidth(0, 480, 1), 480);
});
