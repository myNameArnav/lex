// Keep only the most recent Home entry, in this tab, for quick trips to a title.
export function homeHistory() {
  let snapshot;
  const lifetime = 60000;
  async function load(idx, goingBack, ctx, fetchHome, update) {
    const saved = snapshot;
    if (goingBack && saved?.idx === idx && saved.expires > performance.now()) {
      fetchHome().then(data => {
        if (!ctx.isCurrent() || saved !== snapshot) return;
        if (JSON.stringify(saved.data) === JSON.stringify(data)) {
          saved.expires = performance.now() + lifetime;
        } else {
          update(data);
        }
      }).catch(() => {}); // Keep restored shelves on a transient failure.
      return saved.data;
    }
    const data = await fetchHome();
    if (ctx.isCurrent()) snapshot = { idx, data, expires: performance.now() + lifetime };
    return data;
  }
  return { load, clear: () => { snapshot = null; } };
}
