// Motion that explains where something came from or went: route changes in
// a view transition, the poster → title morph, a sliding active-item
// indicator and in-place content settling. Durations and easings come from
// the motion tokens in app.css. Under prefers-reduced-motion (motionOK() is
// false) nothing here animates: routes swap at once and the indicator jumps.

import { h, motionOK } from './ui.js';

const canVT = () => motionOK() && typeof document.startViewTransition === 'function' && !document.hidden;

// ---------- view transitions ----------

// transition runs update (a synchronous DOM change) inside a same-document
// view transition when motion is on and the browser has one; otherwise it
// just runs it. dir ('forward' | 'back' | '') lands on <html data-vt-dir>
// for the length of the transition, so CSS can pick a direction without
// view transition types (Firefox has types only from 147).
/** @param {() => void} update @param {{ dir?: string, onFinish?: () => void }} [opts] */
export function transition(update, { dir = '', onFinish } = {}) {
  if (!canVT()) { update(); onFinish?.(); return null; }
  const root = document.documentElement;
  if (dir) root.dataset.vtDir = dir; else delete root.dataset.vtDir;
  const vt = document.startViewTransition(update);
  vt.finished.catch(() => {}).then(() => { delete root.dataset.vtDir; onFinish?.(); });
  vt.ready.catch(() => {});
  vt.updateCallbackDone.catch(() => {});
  return vt;
}

// ---------- poster → hero morph ----------
// A click on a poster card remembers its artwork. If the title page it
// opens comes up while that card is still on screen, the artwork and the
// hero poster share a view-transition-name, so the poster flies into place.
// Back does the reverse: the hero poster flies into the card it came from.

/** @type {{ id: string, art: HTMLElement } | null} */
let pending = null;
document.addEventListener('click', (e) => {
  if (!motionOK() || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey) return;
  const link = /** @type {HTMLElement | null} */ (/** @type {Element} */ (e.target).closest?.('a.card-link[href^="#/item/"]'));
  const art = link?.querySelector('.art');
  pending = link && art ? { id: link.getAttribute('href').slice(7), art: /** @type {HTMLElement} */ (art) } : null;
}, true);
export const morphPending = () => !!pending && pending.art.isConnected;

const inView = (el) => {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth;
};

const MORPH = 'hero-art';
// prepareMorph names the old side of a morph (before the transition starts)
// and returns finish(main, backLink), which names the new side once the new
// view is in the page; finish returns a function that clears both names.
export function prepareMorph(fromHero) {
  let oldEl = null;
  if (fromHero) {
    const hp = /** @type {HTMLElement | null} */ (document.querySelector('#main .hero-poster'));
    if (hp && inView(hp)) oldEl = hp;
  } else if (pending?.art.isConnected && inView(pending.art)) oldEl = pending.art;
  const p = pending;
  pending = null;
  if (!oldEl) return null;
  oldEl.style.viewTransitionName = MORPH;
  // backLink: on a Back, the card link the title was opened from.
  /** @param {HTMLElement} main @param {HTMLElement | null} backLink */
  return (main, backLink) => {
    let newEl = null;
    if (fromHero && backLink) {
      newEl = backLink.querySelector('.art');
    } else if (!fromHero && p) {
      newEl = main.querySelector('.hero-poster:not(.land)');
      // The hero asks for a bigger poster than the card had. Until it
      // loads, show the card's (cached) one, so the poster lands with its
      // picture on instead of an empty box.
      const big = newEl?.querySelector('img');
      const small = /** @type {HTMLImageElement | null} */ (p.art.querySelector('img.loaded'));
      if (newEl && small && big && !big.complete) {
        // Keep the preview underneath while the full image fades in.
        const preview = h('img', { class: 'loaded motion-stand-in', src: small.currentSrc || small.src, alt: '', 'aria-hidden': 'true' });
        big.before(preview);
        big.addEventListener('load', () => {
          Promise.allSettled(big.getAnimations().map(a => a.finished)).then(() => preview.remove());
        }, { once: true });
      }
    }
    if (newEl && !inView(newEl)) newEl = null;
    if (newEl) /** @type {HTMLElement} */ (newEl).style.viewTransitionName = MORPH;
    else oldEl.style.viewTransitionName = ''; // nothing to land on: plain crossfade
    return () => { oldEl.style.viewTransitionName = ''; if (newEl) /** @type {HTMLElement} */ (newEl).style.viewTransitionName = ''; };
  };
}

// ---------- sliding indicator ----------
// ink(row, key) puts one indicator in a row of links (the top nav, a
// tab strip, the Settings side column) and moves it to the active one.
// The indicator is a single layer over the whole row, clipped to the active
// link with clip-path: inset(... round r), so it slides without stretching
// its rounded corners and without moving any layout. Where it was is kept
// per key, so a row that is rebuilt by a route (My list tabs, Settings)
// slides from the old spot too.

/** @type {Map<string, { clip: string, from: string, at: number }>} */
const lastClip = new Map();
const INK_MS = 180;
/**
 * @param {HTMLElement} row
 * @param {string} key
 * @param {{ shape?: 'pill' | 'line', active?: string }} [opts]
 */
export function ink(row, key, { shape = 'pill', active = '.active' } = {}) {
  row.classList.add('has-ink', `ink-${shape}`);
  let layer = /** @type {HTMLElement | null} */ (row.querySelector(':scope > .ink'));
  if (!layer) { layer = h('span', { class: 'ink', 'aria-hidden': 'true' }); row.prepend(layer); }
  const place = () => {
    if (!row.isConnected) return;
    const a = /** @type {HTMLElement | null} */ (row.querySelector(`:scope > ${active}`));
    const W = row.scrollWidth, H = row.scrollHeight;
    layer.style.width = `${W}px`;
    layer.style.height = `${H}px`;
    if (!a) { layer.style.opacity = '0'; lastClip.delete(key); return; }
    const rr = row.getBoundingClientRect(), ar = a.getBoundingClientRect();
    const L = ar.left - rr.left + row.scrollLeft, T = ar.top - rr.top + row.scrollTop;
    const top = shape === 'line' ? T + ar.height - 2 : T;
    const clip = `inset(${top}px ${W - L - ar.width}px ${H - T - ar.height}px ${L}px round ${shape === 'line' ? 1 : 8}px)`;
    const last = lastClip.get(key), now = performance.now();
    layer.style.opacity = '1';
    // Retarget rapid tab changes from the visible position, even mid-slide.
    const running = layer.getAnimations?.() || [];
    const current = running.length ? getComputedStyle(layer).clipPath : null;
    for (const animation of running) animation.cancel();
    layer.style.clipPath = clip;
    if (!motionOK() || !last) { lastClip.set(key, { clip, from: clip, at: now }); return; }
    if (last.clip !== clip) {
      const from = current || last.clip;
      lastClip.set(key, { clip, from, at: now });
      layer.animate([{ clipPath: from }, { clipPath: clip }], { duration: INK_MS, easing: 'cubic-bezier(.2, 0, 0, 1)' });
    } else if (now - last.at < INK_MS && last.from !== clip) {
      // The row was rebuilt mid-slide (the route's new view came in): carry on
      // from where the old row's indicator had got to.
      layer.animate([{ clipPath: last.from }, { clipPath: clip }], { duration: INK_MS, delay: -(now - last.at), easing: 'cubic-bezier(.2, 0, 0, 1)' });
    }
  };
  // A rebuilt row isn't laid out until it is in the page (a view transition
  // puts the new view in a frame or more later).
  const whenIn = (n = 0) => { if (row.isConnected) place(); else if (n < 60) requestAnimationFrame(() => whenIn(n + 1)); };
  whenIn();
  return place;
}

// withInk is ink for a row built inline in h(...): it returns the row.
/** @template {HTMLElement} T @param {T} row @param {string} key @param {{ shape?: 'pill' | 'line', active?: string }} [opts] @returns {T} */
export const withInk = (row, key, opts) => { ink(row, key, opts); return row; };

// ---------- in-place content swaps ----------
// settle fades in content that replaced other content in place (a season's
// episodes, a Settings page), rising 4px: enough to read as new, not enough
// to look like it moved.
/** @param {Element | null | undefined} node */
export function settle(node) {
  if (!node || !motionOK() || !node.animate) return;
  node.animate([{ opacity: 0, transform: 'translateY(4px)' }, { opacity: 1, transform: 'none' }],
    { duration: 180, easing: 'cubic-bezier(.2, .8, .2, 1)' });
}
