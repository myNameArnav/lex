// Native image requests keep format negotiation and browser caching. Don't
// assign src until a result is close to visible and has a free slot.
export function searchImages(signal) {
  const waiting = new Map();
  const visible = new Set();
  const active = new Set();
  const observer = typeof IntersectionObserver === 'undefined' ? null : new IntersectionObserver(entries => {
    for (const { target, isIntersecting } of entries) {
      if (!waiting.has(target)) continue;
      if (isIntersecting) visible.add(target);
      else visible.delete(target);
    }
    pump();
  }, { rootMargin: '100px' });

  function pump() {
    for (const image of visible) {
      if (signal.aborted || active.size >= 3) break;
      visible.delete(image);
      observer?.unobserve(image);
      const url = waiting.get(image);
      waiting.delete(image);
      active.add(image);
      image.src = url(image.clientWidth);
    }
  }

  signal.addEventListener('abort', () => {
    observer?.disconnect();
    waiting.clear();
    visible.clear();
    // Leave finished images in place during the outgoing view transition.
    for (const image of active) image.removeAttribute('src');
    active.clear();
  }, { once: true });

  return function thumbnail(url, onFail = undefined) {
    const image = document.createElement('img');
    image.alt = '';
    image.decoding = 'async';
    image.fetchPriority = 'low';
    if (signal.aborted) return image;
    const finish = event => {
      if (!active.delete(image)) return;
      if (event.type === 'load') image.classList.add('loaded');
      else { image.remove(); onFail?.(); }
      pump();
    };
    image.addEventListener('load', finish, { once: true });
    image.addEventListener('error', finish, { once: true });
    waiting.set(image, url);
    if (observer) observer.observe(image);
    else { visible.add(image); pump(); }
    return image;
  };
}

// Match the server's width buckets. A hidden or not-yet-laid-out card
// falls back to the old width, never the smallest rendition.
export function thumbnailWidth(width, max, density = window.devicePixelRatio || 1) {
  if (!width) return max;
  const pixels = width * density;
  return Math.min(max, [160, 240, 320, 480].find(w => w >= pixels) || max);
}
