// This entry must work even with an empty HTTP cache. Keep it free of
// imports so the recovery controls only need the worker's precached files.
export async function reachable() {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 5000);
  try {
    const res = await fetch('/api/public/info', { cache: 'no-store', signal: controller.signal });
    // A captive portal or proxy can return 200 with an HTML body.
    return res.ok && typeof (await res.json()).serverName === 'string';
  } catch { return false; }
  finally { clearTimeout(timer); }
}

// Retry while visible, at most one request at a time. The browser's online
// event says the device has a network, not whether the server is reachable.
export function reconnect(check, recovered, status = (_text) => {}) {
  let timer, busy = false, active = false, delay = 2000;
  const attempt = async () => {
    if (busy || !active || document.hidden) return;
    clearTimeout(timer);
    busy = true;
    status('Checking the connection…');
    const ok = await check();
    busy = false;
    if (ok) {
      active = false;
      delay = 2000;
      recovered();
    } else {
      status(`Trying again in ${delay / 1000} seconds.`);
      timer = setTimeout(attempt, delay);
      delay = Math.min(30000, delay * 2);
    }
  };
  document.addEventListener('visibilitychange', () => { if (!document.hidden) attempt(); });
  window.addEventListener('online', attempt);
  return {
    start() { if (!active) { active = true; attempt(); } },
    retry: attempt,
  };
}

if (typeof document !== 'undefined' && document.getElementById('retry-status')) {
  const status = document.getElementById('retry-status');
  const monitor = reconnect(reachable, () => {
    if (location.pathname === '/offline.html') location.replace('/' + location.hash);
    else location.reload();
  }, text => { status.textContent = text; });
  document.getElementById('retry').addEventListener('click', monitor.retry);
  monitor.start();
}
