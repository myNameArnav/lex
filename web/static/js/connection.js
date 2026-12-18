// The path from this browser to Lex. The bars describe HTTP round-trip
// time, including the server's response time. Only a user action tests speed.
import { h, fmtBitrate, icons, placePopover } from './ui.js';
import { reachable } from './offline.js';

/** @param {number | null} ms */
export function quality(ms) {
  if (ms == null) return { bars: 0, label: 'Unreachable', tone: 'bad' };
  if (ms <= 50) return { bars: 4, label: 'Excellent', tone: 'good' };
  if (ms <= 100) return { bars: 3, label: 'Good', tone: 'good' };
  if (ms <= 200) return { bars: 2, label: 'Fair', tone: 'warn' };
  return { bars: 1, label: 'Slow', tone: 'bad' };
}

// Include request time in the estimate. Reject login pages, compressed
// responses and incomplete transfers rather than showing a misleading rate.
/** @param {AbortSignal} signal */
export async function downloadSpeed(signal) {
  const start = performance.now();
  const res = await fetch('/api/connection/download', { method: 'POST', cache: 'no-store', signal });
  if (!res.ok || res.headers.get('Content-Type') !== 'application/octet-stream' || res.headers.has('Content-Encoding')) throw Error('Invalid test response');
  const bytes = (await res.arrayBuffer()).byteLength;
  if (bytes !== 4 * 1024 * 1024) throw Error('Incomplete test');
  return bytes * 8000 / Math.max(1, performance.now() - start);
}

export function connectionButton() {
  const bars = [1, 2, 3, 4].map(() => h('i'));
  const title = 'Connection to Lex';
  const button = h('button', { type: 'button', class: 'btn icon ghost connection-btn', title, 'aria-label': title,
    popovertarget: 'connection-panel' }, h('span', { class: 'signal-bars', 'aria-hidden': 'true' }, bars));
  const grade = h('span', { class: 'muted' }, 'Checking…');
  const latency = h('dd', null, '—');
  const speed = h('dd', { role: 'status' }, '—');
  const test = h('button', { type: 'button', class: 'btn sm', onclick: runTest });
  function testLabel(again = false) {
    test.replaceChildren(h('span', { html: again ? icons.refresh : icons.download }), again ? 'Test again' : 'Test speed');
  }
  testLabel();
  const panel = h('div', { class: 'connection-panel', id: 'connection-panel', popover: 'auto', role: 'region', 'aria-label': title },
    h('div', { class: 'row' }, h('strong', { class: 'spacer' }, title), grade),
    h('dl', null,
      h('div', null, h('dt', null, 'Latency'), latency),
      h('div', null, h('dt', null, 'Download'), speed)),
    h('div', { class: 'row wrap' }, h('span', { class: 'small muted spacer' }, 'Downloads 4 MiB from Lex to this device.'), test));

  let timer, probing = false;
  /** @type {AbortController | null} */
  let transfer = null;
  function show(ms) {
    const { bars: count, label, tone } = quality(ms);
    const time = ms == null ? '—' : ms < 1 ? '<1 ms' : ms + ' ms';
    bars.forEach((bar, i) => bar.classList.toggle('lit', i < count));
    button.className = 'btn icon ghost connection-btn ' + tone;
    button.title = [title, label, ms == null ? '' : time].filter(Boolean).join(' · ');
    button.setAttribute('aria-label', button.title);
    grade.textContent = label;
    grade.className = tone;
    latency.textContent = time;
  }

  // A small, uncached request once a minute while browsing, more often
  // while the popover is open. Never compete with a speed test or playback.
  async function probe() {
    clearTimeout(timer);
    if (!button.isConnected || probing || transfer) return;
    if (!document.hidden && !document.querySelector('.player')) {
      probing = true;
      const start = performance.now();
      const ok = await reachable();
      probing = false;
      if (!button.isConnected || transfer) return;
      show(ok ? Math.round(performance.now() - start) : null);
    }
    timer = setTimeout(probe, panel.matches(':popover-open') ? 5000 : 60000);
  }

  async function runTest() {
    if (transfer) { transfer.abort(); return; }
    const controller = transfer = new AbortController();
    const timeout = setTimeout(() => controller.abort('timeout'), 30000);
    speed.textContent = 'Testing…';
    test.textContent = 'Cancel';
    try {
      const rate = await downloadSpeed(controller.signal);
      if (transfer === controller && !controller.signal.aborted) speed.textContent = fmtBitrate(rate);
    } catch {
      if (transfer === controller) speed.textContent = controller.signal.reason === 'timeout' ? 'Timed out' : controller.signal.aborted ? '—' : 'Failed';
    } finally {
      clearTimeout(timeout);
      if (transfer === controller) {
        transfer = null;
        testLabel(true);
        probe();
      }
    }
  }

  const hide = () => panel.hidePopover();
  panel.addEventListener('toggle', () => {
    if (panel.matches(':popover-open')) {
      placePopover(button, panel);
      window.addEventListener('hashchange', hide);
      window.addEventListener('resize', hide);
      document.addEventListener('visibilitychange', hide);
      probe();
    } else {
      window.removeEventListener('hashchange', hide);
      window.removeEventListener('resize', hide);
      document.removeEventListener('visibilitychange', hide);
      transfer?.abort();
      transfer = null;
      speed.textContent = '—';
      testLabel();
      if (!probing) {
        clearTimeout(timer);
        timer = setTimeout(probe, 60000);
      }
    }
  });
  timer = setTimeout(probe, 1500);
  return [button, panel];
}
