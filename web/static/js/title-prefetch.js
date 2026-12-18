// One short-lived request shared with the next title view. Speculative
// failures stay silent; the normal API path handles errors on navigation.
export function titlePrefetch(enabled) {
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
      const result = fetch(path, { signal: controller.signal, priority: 'low' })
        .then(r => r.ok ? r.json() : null).catch(() => null);
      pending = { path, controller, result, expires: performance.now() + 3000 };
      setTimeout(() => {
        if (pending?.controller !== controller) return;
        controller.abort();
        pending = null;
      }, 3000);
    }, 150);
  }
  function take(path, signal) {
    if (pending?.path !== path || performance.now() >= pending.expires) return;
    const { result, controller } = pending;
    pending = null;
    signal?.addEventListener('abort', () => controller.abort(), { once: true });
    return result;
  }
  return { schedule, clear, take, cancel: () => clearTimeout(timer) };
}
