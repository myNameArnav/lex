import { backdropURL } from './api.js';

// One short-lived request shared with the next title view. Speculative
// failures stay silent; the normal API path handles errors on navigation.
export function titlePrefetch(enabled, compatibility) {
  let pending, timer, artTimer, target;
  function cancel() {
    clearTimeout(timer);
    clearTimeout(artTimer);
    target = null;
  }
  function discard() {
    if (pending?.image) pending.image.removeAttribute('src');
    pending?.controller.abort();
    pending = null;
  }
  function clear() { cancel(); discard(); }
  function schedule(link) {
    cancel();
    const id = link?.getAttribute('href')?.match(/^#\/item\/(\d+)(?:\?|$)/)?.[1];
    if (!id) return;
    const path = '/api/items/' + id;
    target = link;
    // Wait longer for the much larger image than for JSON. Image sends the
    // same Accept header as the hero, so the browser can reuse the response.
    artTimer = setTimeout(async () => {
      const entry = pending;
      if (entry?.path !== path || entry.image) return;
      const data = await entry.result;
      if (!data?.item || entry !== pending || target !== link || !allowed()) return;
      const item = data.item.kind === 'episode' && data.show ? data.show : data.item;
      const image = entry.image = new Image();
      image.fetchPriority = 'low';
      image.src = backdropURL(item);
    }, 500);
    function allowed() {
      const network = /** @type {Navigator & {connection?: {saveData?: boolean, effectiveType?: string}}} */ (navigator).connection;
      return enabled() && link.isConnected && !document.hidden && navigator.onLine &&
        !network?.saveData && !network?.effectiveType?.includes('2g');
    }
    timer = setTimeout(() => {
      if (!allowed() || pending?.path === path) return;
      discard();
      const controller = new AbortController();
      const body = JSON.stringify(compatibility());
      const request = (url, options = {}) => fetch(url, { ...options, signal: controller.signal, priority: 'low' })
        .then(r => r.ok ? r.json() : null).catch(() => null);
      const result = request(path);
      const compat = request(path + '/compat', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body,
      });
      pending = { path, controller, result, compat, body, expires: performance.now() + 10000 };
      setTimeout(() => {
        if (pending?.controller !== controller) return;
        discard();
      }, 10000);
    }, 150);
  }
  // Claim both responses together. Playback preferences can change after hover.
  function take(path, signal, body) {
    if (pending?.path !== path || performance.now() >= pending.expires) return;
    const { result, controller, compat } = pending;
    const matches = pending.body === JSON.stringify(body);
    pending = null;
    signal?.addEventListener('abort', () => controller.abort(), { once: true });
    return { result, compat: matches ? compat : undefined };
  }
  return { schedule, clear, take, cancel };
}
