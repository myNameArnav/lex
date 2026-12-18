// One short-lived request shared with the next title view. Speculative
// failures stay silent; the normal API path handles errors on navigation.
export function titlePrefetch(enabled, compatibility) {
  let pending, timer;
  function clear() {
    clearTimeout(timer);
    pending?.controller.abort();
    pending = null;
  }
  function schedule(link) {
    clearTimeout(timer);
    const id = link?.getAttribute('href')?.match(/^#\/item\/(\d+)(?:\?|$)/)?.[1];
    if (!id) return;
    const path = '/api/items/' + id;
    timer = setTimeout(() => {
      const network = /** @type {Navigator & {connection?: {saveData?: boolean, effectiveType?: string}}} */ (navigator).connection;
      if (!enabled() || !link.isConnected || document.hidden || !navigator.onLine ||
          network?.saveData || network?.effectiveType?.includes('2g') || pending?.path === path) return;
      clear();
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
        controller.abort();
        pending = null;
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
  return { schedule, clear, take, cancel: () => clearTimeout(timer) };
}
