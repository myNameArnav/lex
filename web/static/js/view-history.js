// History entries can be reused after Back followed by a new navigation.
// Match the exact request too (including search text and season), and keep
// snapshots out of the browser's persistent history and mutable view models.
export function viewHistory() {
  const entries = new Map();
  const lifetime = 60000;
  const limit = 16;

  function remember(key, json) {
    entries.delete(key);
    entries.set(key, { json, expires: performance.now() + lifetime });
    if (entries.size > limit) entries.delete(entries.keys().next().value);
  }

  function visit(idx, restoring, ctx, onChange) {
    // Replacing a query or branching after Back invalidates everything
    // associated with that index, including a previous "Show all" result.
    const prefix = idx + ':';
    for (const [key, entry] of entries) {
      if (entry.expires <= performance.now() || (!restoring && key.startsWith(prefix))) entries.delete(key);
    }
    const fresh = new Map();
    let scheduled = false;
    const current = () => ctx.isCurrent() && !ctx.signal.aborted;
    const keyOf = path => prefix + path;
    const used = new Set();
    function saved(path) {
      const entry = entries.get(keyOf(path));
      return restoring && !used.has(path) && entry?.expires > performance.now() ? entry : null;
    }
    function changed() {
      if (scheduled) return;
      scheduled = true;
      onChange(fresh);
    }
    async function load(path, request, { freshOnly = false } = {}) {
      const key = keyOf(path);
      const previous = saved(path);
      used.add(path);
      if (!previous || freshOnly) {
        const data = await request();
        if (current()) remember(key, JSON.stringify(data));
        return data;
      }

      // Revalidate in parallel. A show can have multiple changing resources;
      // pass their responses together to one guarded in-place refresh.
      request().then(data => {
        if (!current() || entries.get(key) !== previous) return;
        const json = JSON.stringify(data);
        remember(key, json);
        fresh.set(path, data);
        if (json !== previous.json) changed();
      }, err => {
        if (!current() || entries.get(key) !== previous) return;
        // Never retain a deleted or no-longer-accessible title. A transient
        // connection failure can leave the restored view in place.
        if (err.status === 403 || err.status === 404) {
          entries.delete(key);
          changed();
        }
      });
      return JSON.parse(previous.json);
    }
    return { load, has: path => !!saved(path) };
  }
  return { visit, clear: () => entries.clear() };
}
