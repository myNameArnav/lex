import assert from 'node:assert/strict';
import test from 'node:test';
import { reachable, reconnect } from '../static/js/offline.js';

test('a captive portal, gateway or failed connection is not a successful reconnect', async () => {
  for (const response of [new Response('login'), new Response('{}'), new Response('{}', { status: 503 }), null]) {
    globalThis.fetch = async () => { if (!response) throw Error('offline'); return response; };
    assert.equal(await reachable(), false);
  }
  globalThis.fetch = async () => Response.json({ serverName: 'Demo' });
  assert.equal(await reachable(), true);
});

test('a hidden tab waits, retries back off, and network hints do not overlap probes', async () => {
  globalThis.document = Object.assign(new EventTarget(), { hidden: true });
  globalThis.window = new EventTarget();
  const timers = [];
  const original = globalThis.setTimeout;
  globalThis.setTimeout = (fn, ms) => { timers.push({ fn, ms }); };
  try {
    let calls = 0, recovered = 0;
    const r = reconnect(async () => ++calls === 7, () => recovered++);
    r.start();
    assert.equal(calls, 0);
    document.hidden = false;
    document.dispatchEvent(new Event('visibilitychange'));
    window.dispatchEvent(new Event('online'));
    r.start();
    await Promise.resolve();
    assert.equal(calls, 1);
    for (const ms of [2000, 4000, 8000, 16000, 30000, 30000]) {
      const timer = timers.shift();
      assert.equal(timer.ms, ms);
      await timer.fn();
    }
    assert.equal(recovered, 1);
    window.dispatchEvent(new Event('online'));
    assert.equal(calls, 7);
  } finally { globalThis.setTimeout = original; }
});
