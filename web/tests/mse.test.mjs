import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';
import { SpeedMeter } from '../static/js/client-audio.js';
import { PpsFix } from '../static/js/h264-pps.js';

async function fixture(response, { quota = false, keyframeInterval = 0, remux = null, ppsFix = false } = {}) {
  let now = 1000, timerID = 0;
  const timers = new Map(), requests = [], errors = [], remuxStarts = [];
  let ranges = [[600, 610]];
  const buffered = () => ({ length: ranges.length, start: i => ranges[i][0], end: i => ranges[i][1] });
  const video = Object.assign(new EventTarget(), {
    currentTime: 610, paused: false, seeking: false, readyState: 2,
  });
  const sb = Object.assign(new EventTarget(), {
    updating: false,
    abort() {},
    remove(start, end) {
      if (keyframeInterval && Number.isFinite(end)) end = Math.ceil(end / keyframeInterval) * keyframeInterval;
      ranges = ranges.flatMap(([s, e]) => e <= start || s >= end ? [[s, e]] : [
        ...(s < start ? [[s, start]] : []), ...(e > end ? [[end, e]] : []),
      ]);
    },
    appendBuffer(data) {
      if (typeof quota === 'function' ? quota() : quota) throw new DOMException('Buffer full', 'QuotaExceededError');
      // An initialization fragment is accepted but adds no playable frames.
      if (data[0] === 2) ranges = [[600, 625]];
    },
  });
  Object.defineProperty(video, 'buffered', { get: buffered });
  Object.defineProperty(sb, 'buffered', { get: buffered });
  const context = vm.createContext({
    Uint8Array, AbortController, DOMException, window: {}, document: { hidden: false },
    performance: { now: () => now },
    fetch: (url, opts) => { requests.push(url); return response(opts, requests.length); },
    setTimeout: (fn, ms) => { const id = ++timerID; timers.set(id, { at: now + ms, fn }); return id; },
    clearTimeout: id => timers.delete(id), clearInterval() {},
  });
  const source = await readFile(new URL('../static/js/mse.js', import.meta.url), 'utf8');
  const module = new vm.SourceTextModule(source, { context });
  const streamError = await readFile(new URL('../static/js/stream-error.js', import.meta.url), 'utf8');
  await module.link((specifier) => specifier === './stream-error.js'
    ? new vm.SourceTextModule(streamError, { context })
    : specifier === './client-audio.js'
    ? new vm.SyntheticModule(['AudioWorker', 'AudioConverter', 'SpeedMeter'], function () {
      this.setExport('SpeedMeter', SpeedMeter);
      this.setExport('AudioWorker', class {});
      this.setExport('AudioConverter', class {});
    }, { context })
    : specifier === './h264-pps.js'
    ? new vm.SyntheticModule(['PpsFix', 'needsPpsFix'], function () {
      this.setExport('PpsFix', PpsFix);
      this.setExport('needsPpsFix', () => ppsFix);
    }, { context })
    : specifier === './client-remux.js'
    ? new vm.SyntheticModule(['RemuxWorker', 'RemuxStream'], function () {
      this.setExport('RemuxWorker', class {});
      // The browser's remuxer: remux(time, n) returns the n-th stream's reader.
      this.setExport('RemuxStream', class { constructor(_, t) { remuxStarts.push(t); return remux(t, remuxStarts.length); } });
    }, { context })
    : new vm.SyntheticModule(['mediaSourceClass'], function () {
      this.setExport('mediaSourceClass', () => null);
    }, { context }));
  await module.evaluate();
  const engine = new module.namespace.MseEngine(video, {
    url: '/stream?sid=test', mime: 'video/mp4', duration: 1200,
  }, { forward: 60, back: 30, onError: (...args) => errors.push(args) });
  engine.ms = { readyState: 'open', endOfStream() {} };
  engine.sb = sb;
  if (remux) engine.remuxWorker = { terminate() {} };
  const flush = async () => { for (let i = 0; i < 30; i++) await Promise.resolve(); };
  const advance = async ms => {
    const until = now + ms;
    while (now < until) {
      now = Math.min(until, now + 500);
      for (const [id, timer] of [...timers]) if (timer.at <= now) { timers.delete(id); timer.fn(); }
      engine.tick();
      await flush();
    }
  };
  return { engine, video, sb, requests, errors, remuxStarts, advance, flush, setRanges: value => { ranges = value; } };
}

const hanging = ({ signal }) => new Promise((resolve, reject) => {
  signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), { once: true });
});

function fragmentThenError(marker = 1) {
  let reads = 0;
  return { ok: true, body: { getReader: () => ({
    read: async () => {
      if (reads++ === 0) return { value: new Uint8Array([marker]), done: false };
      throw new TypeError('Connection closed');
    }, cancel: async () => {},
  }) } };
}

test('a mid-playback connection that repeatedly hangs has a bounded recovery budget', async () => {
  const f = await fixture(hanging);
  void f.engine.load(610, true);
  await f.advance(240000);
  assert.equal(f.errors.length, 1);
  assert.ok(f.requests.length <= 7, `made ${f.requests.length} requests without playable progress`);
  assert.equal(f.engine.fetching, false);
  f.engine.destroy();
});

test('accepted init fragments must not reset the retry budget without playable media', async () => {
  const f = await fixture(async () => fragmentThenError());
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.equal(f.errors.length, 1);
  assert.ok(f.requests.length <= 7);
  f.engine.destroy();
});

test('a transient silent connection resumes from the buffered end when delivery recovers', async () => {
  const f = await fixture((opts, attempt) => attempt === 1 ? hanging(opts) : Promise.resolve({
    ok: true, body: { getReader: () => ({
      read: async () => ({ value: new Uint8Array([2]), done: false }), cancel: async () => {},
    }) },
  }));
  // Hold subsequent reads after the recovered media so the harness doesn't
  // keep appending forever while microtasks are flushed.
  const realAppend = f.sb.appendBuffer;
  f.sb.appendBuffer = data => { realAppend(data); f.engine.opts.forward = 1; };
  void f.engine.load(610, true);
  await f.advance(18000);
  assert.equal(f.requests.length, 2);
  assert.match(f.requests[1], /t=610\.000/);
  assert.ok(f.engine.ahead() >= 15);
  assert.deepEqual(f.errors, []);
  assert.equal(f.engine.retries, 0);
  f.engine.destroy();
});

test('persistent quota rejection after the buffer drains cannot wait forever', async () => {
  const f = await fixture(async () => fragmentThenError(2), { quota: true });
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.equal(f.errors.length, 1);
  assert.equal(f.errors[0][2], true, 'a stuck SourceBuffer must request a fresh playback pipeline');
  f.engine.destroy();
});

for (const aggressive of [false, true]) {
  test(`buffer eviction preserves frames at the playhead (aggressive=${aggressive})`, async () => {
    const f = await fixture(hanging, { keyframeInterval: 10 });
    f.setRanges([[0, 120]]);
    f.video.currentTime = 65;
    f.engine.opts.back = 0;
    await f.engine.evict(aggressive);
    assert.ok(f.engine.ranges().some(([s, e]) => s <= 65 && e > 65));
    assert.equal(f.requests.length, 0, 'ordinary eviction must not restart playback');
    f.engine.destroy();
  });
}

test('unusually long keyframes that cross eviction recover at the playhead instead of skipping ahead', async () => {
  const f = await fixture(hanging, { keyframeInterval: 100 });
  f.setRanges([[0, 200]]);
  f.video.currentTime = 65;
  await f.engine.evict(true);
  await f.flush();
  assert.equal(f.requests.length, 1);
  assert.match(f.requests[0], /t=65\.000/);
  f.engine.destroy();
});

test('an intentionally paused full buffer waits without triggering fallback', async () => {
  const f = await fixture(async () => fragmentThenError(2), { quota: true });
  f.video.paused = true;
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.deepEqual(f.errors, []);
  assert.equal(f.requests.length, 1);
  f.engine.destroy();
});

test('normal backpressure on a healthy full forward buffer does not consume retries', async () => {
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => { throw new Error('read while forward buffer full'); }, cancel: async () => {},
  }) } }));
  f.setRanges([[600, 900]]);
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.deepEqual(f.errors, []);
  assert.equal(f.requests.length, 1);
  assert.equal(f.engine.retries, 0);
  f.engine.destroy();
});

test('temporary quota pressure recovers when space becomes available', async () => {
  let full = true;
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => ({ value: new Uint8Array([2]), done: false }), cancel: async () => {},
  }) } }), { quota: () => full });
  const realAppend = f.sb.appendBuffer;
  f.sb.appendBuffer = data => { realAppend(data); f.engine.opts.forward = 1; };
  void f.engine.load(610, true);
  await f.advance(5000);
  full = false;
  await f.advance(1000);
  assert.ok(f.engine.ahead() >= 15);
  assert.deepEqual(f.errors, []);
  assert.equal(f.requests.length, 1);
  f.engine.destroy();
});

test('a long-GOP eviction recovery does not repeatedly discard and refetch the same playhead', async () => {
  const f = await fixture(hanging, { keyframeInterval: 100 });
  f.video.currentTime = 65;
  for (let i = 0; i < 5; i++) {
    f.setRanges([[0, 200]]);
    await f.engine.evict(false);
    await f.flush();
  }
  assert.equal(f.requests.length, 1);
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('a download resumed after healthy backpressure gets a fresh silence deadline', async () => {
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: () => new Promise(() => {}), cancel: async () => {},
  }) } }));
  f.setRanges([[600, 900]]);
  void f.engine.load(610, true);
  await f.advance(60000);
  f.video.currentTime = 898;
  await f.advance(5000);
  assert.equal(f.engine.retries, 0);
  assert.equal(f.requests.length, 1);
  await f.advance(14000);
  assert.equal(f.requests.length, 2);
  f.engine.destroy();
});

test('watchdog aborts reported as network errors do not double-count a retry', async () => {
  const f = await fixture(({ signal }) => new Promise((resolve, reject) => {
    signal.addEventListener('abort', () => reject(new TypeError('Network request aborted')), { once: true });
  }));
  void f.engine.load(610, true);
  await f.advance(18000);
  assert.equal(f.engine.retries, 1);
  assert.equal(f.requests.length, 2);
  f.engine.destroy();
});

test('a large playable-buffer hole recovers even while network data keeps arriving', async () => {
  const f = await fixture(hanging);
  f.video.currentTime = 610.8;
  f.setRanges([[600, 611], [615, 700]]);
  void f.engine.load(610.8, true);
  // A live download masks the stall from the network-silence watchdog.
  for (let i = 0; i < 50; i++) {
    f.engine.lastData += 500;
    await f.advance(500);
  }
  assert.equal(f.errors.length, 1);
  assert.equal(f.errors[0][2], true);
  assert.equal(f.errors[0][3], true, 'try a fresh same-method pipeline');
  assert.equal(f.engine.fetching, false);
  f.engine.destroy();
});

test('paused playback and a hole that fills promptly do not rebuild the pipeline', async () => {
  const f = await fixture(hanging);
  f.video.currentTime = 610.8;
  f.setRanges([[600, 611], [615, 700]]);
  f.video.paused = true;
  await f.advance(30000);
  f.video.paused = false;
  await f.advance(10000);
  f.setRanges([[600, 700]]);
  f.video.readyState = 4;
  await f.advance(30000);
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('temporary proxy errors during a server restart retry and recover', async () => {
  const f = await fixture(async (_opts, attempt) => attempt <= 2
    ? { ok: false, status: attempt === 1 ? 502 : 503, text: async () => '<html>Bad gateway</html>' }
    : { ok: true, body: { getReader: () => ({
      read: async () => ({ value: new Uint8Array([2]), done: false }), cancel: async () => {},
    }) } });
  const realAppend = f.sb.appendBuffer;
  f.sb.appendBuffer = data => { realAppend(data); f.engine.opts.forward = 1; };
  void f.engine.load(610, true);
  await f.advance(10000);
  assert.equal(f.requests.length, 3);
  assert.deepEqual(f.errors, []);
  assert.ok(f.engine.ahead() >= 15);
  assert.equal(f.engine.retries, 0);
  f.engine.destroy();
});

test('a permanently unavailable proxy uses the same bounded retry budget', async () => {
  const f = await fixture(async () => ({ ok: false, status: 502, text: async () => '{}' }));
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.equal(f.requests.length, 7);
  assert.equal(f.errors.length, 1);
  f.engine.destroy();
});

test('the server transcode-limit 503 stays terminal and retains its explanation', async () => {
  const message = 'transcode limit reached: too many simultaneous transcodes on this server';
  const f = await fixture(async () => ({ ok: false, status: 503, text: async () => JSON.stringify({ error: message }) }));
  void f.engine.load(610, true);
  await f.advance(60000);
  assert.equal(f.requests.length, 1);
  assert.deepEqual(f.errors, [[message, 503]]);
  f.engine.destroy();
});

test('a large Firefox network read is appended in bounded batches', async () => {
  const payload = new Uint8Array(8 * 1024 * 1024 + 123);
  payload.fill(7);
  let reads = 0;
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => reads++ === 0 ? { value: payload, done: false } : { done: true },
    cancel: async () => {},
  }) } }));
  let appended = 0;
  f.sb.appendBuffer = data => {
    assert.ok(data.byteLength <= 1024 * 1024, `oversized append: ${data.byteLength}`);
    assert.equal(data[0], 7); assert.equal(data[data.length - 1], 7);
    appended += data.byteLength;
  };
  await f.engine.load(610, true);
  assert.equal(appended, payload.byteLength);
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('backpressure also pauses processing within one large network read', async () => {
  let reads = 0, appends = 0;
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => reads++ === 0 ? { value: new Uint8Array(4 * 1024 * 1024), done: false } : { done: true },
    cancel: async () => {},
  }) } }));
  f.engine.opts.forward = 5;
  f.sb.appendBuffer = () => { appends++; f.setRanges([[600, f.video.currentTime + 15]]); };
  void f.engine.load(610, true);
  await f.flush();
  assert.equal(appends, 1);
  await f.advance(1000);
  assert.equal(appends, 1, 'a queued network read must obey the forward buffer limit');
  f.video.currentTime += 15;
  await f.advance(500);
  assert.equal(appends, 2, 'processing should resume after buffered video is consumed');
  assert.equal(reads, 1, 'do not read again until the current chunk is processed');
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('a superseded large read cannot change the replacement stream state', async () => {
  let appends = 0, cancelled = 0;
  const f = await fixture((opts, attempt) => attempt > 1 ? hanging(opts) : Promise.resolve({
    ok: true, body: { getReader: () => ({
      read: async () => ({ value: new Uint8Array(4 * 1024 * 1024), done: false }),
      cancel: async () => { cancelled++; },
    }) },
  }));
  f.engine.opts.forward = 5;
  f.sb.appendBuffer = () => { appends++; f.setRanges([[600, 625]]); };
  void f.engine.load(610, true);
  await f.flush();
  assert.equal(appends, 1);
  void f.engine.load(610, false);
  await f.flush();
  f.engine.lastData = 1234; f.engine.throttled = true;
  await f.advance(500);
  assert.equal(appends, 1);
  assert.equal(cancelled, 1);
  assert.equal(f.engine.lastData, 1234);
  assert.equal(f.engine.throttled, true);
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('quota recovery partway through a split read keeps every byte in order', async () => {
  const payload = new Uint8Array(3 * 1024 * 1024 + 123);
  for (let i = 0; i < payload.length; i++) payload[i] = i % 251;
  let reads = 0, attempts = 0, acceptedBytes = 0;
  const accepted = new Uint8Array(payload.length);
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => reads++ === 0 ? { value: payload, done: false } : { done: true },
    cancel: async () => {},
  }) } }));
  f.sb.appendBuffer = data => {
    if (++attempts === 2) throw new DOMException('Transient quota pressure', 'QuotaExceededError');
    accepted.set(data, acceptedBytes);
    acceptedBytes += data.length;
  };
  void f.engine.load(610, true);
  await f.flush();
  assert.equal(acceptedBytes, 1024 * 1024);
  await f.advance(500); await f.flush();
  assert.equal(acceptedBytes, payload.length);
  assert.equal(attempts, 5, 'four batches, with only the rejected batch retried');
  assert.ok(accepted.every((value, i) => value === payload[i]), 'no bytes lost, duplicated or reordered');
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('a fully streamed file stays ended so the video can fire ended', async () => {
  const f = await fixture(hanging);
  // Per the MSE spec, remove() on an ended MediaSource reopens it.
  const ms = { readyState: 'ended', endOfStream() { this.readyState = 'ended'; } };
  f.engine.ms = ms;
  let removes = 0;
  const realRemove = f.sb.remove;
  f.sb.remove = (start, end) => { removes++; ms.readyState = 'open'; realRemove(start, end); };
  f.setRanges([[1000, 1200]]);
  f.video.currentTime = 1199;
  f.engine.eos = true;
  f.engine.ended = true;
  await f.advance(20000);
  assert.equal(removes, 0, 'eviction after end of stream reopens the source');
  assert.equal(ms.readyState, 'ended');
  assert.equal(f.requests.length, 0);
  // Anything else that reopens the source is closed again on the next tick.
  ms.readyState = 'open';
  await f.advance(500);
  assert.equal(ms.readyState, 'ended');
  f.engine.destroy();
});

test('a browser remux feeds the same pipeline; its lost connections retry and HTTP errors are reported', async () => {
  const f = await fixture(hanging, { remux: (t, n) => {
    let reads = 0;
    return { read: async () => {
      if (reads++ === 0) return { value: new Uint8Array([2]), done: false };
      // The first stream loses the server, the second hits an admin stop.
      throw Object.assign(new Error(n === 1 ? 'Lost connection to the server while streaming.' : 'Playback was stopped by the server admin'), { status: n === 1 ? 0 : 410 });
    }, cancel: async () => {} };
  } });
  void f.engine.load(610, true);
  await f.advance(5000);
  assert.deepEqual(f.remuxStarts, [610, 625]);
  assert.equal(f.requests.length, 0, 'nothing fetched from the server stream');
  assert.deepEqual(f.errors, [['Playback was stopped by the server admin', 410]]);
  f.engine.destroy();
});

test('a browser remux failure is a decode error that names the remuxer', async () => {
  const f = await fixture(hanging, { remux: () => ({
    read: async () => { throw new DOMException('Browser remux: Remuxing failed: Invalid data found when processing input', 'NotSupportedError'); },
    cancel: async () => {},
  }) });
  void f.engine.load(610, true);
  await f.advance(1000);
  assert.equal(f.errors.length, 1);
  assert.match(f.errors[0][0], /Browser remux: Remuxing failed/);
  assert.equal(f.errors[0][2], true);
  f.engine.destroy();
});

test('a browser remux stuck in a range request gets a fresh worker from the watchdog', async () => {
  // The worker blocks in a synchronous request: reads never settle.
  const f = await fixture(hanging, { remux: () => ({ read: () => new Promise(() => {}), cancel: async () => {} }) });
  let restarts = 0;
  f.engine.remuxWorker.restart = () => { restarts++; };
  void f.engine.load(610, true);
  await f.advance(17000);
  assert.equal(restarts, 1);
  assert.equal(f.remuxStarts.length, 2, 'resumed on the new worker');
  f.engine.destroy();
});

test('a stream whose appends never reach the buffer falls back instead of reading the whole file', async () => {
  // Firefox drops HEVC that starts at a CRA keyframe without an error: every
  // append succeeds and nothing is ever buffered at the seek point.
  let reads = 0;
  const f = await fixture(hanging, { remux: () => ({
    read: async () => { reads++; return { value: new Uint8Array(1 << 20), done: false }; },
    cancel: async () => {},
  }) });
  const events = [];
  f.engine.opts.onEvent = (...e) => events.push(e);
  f.setRanges([]);
  f.video.currentTime = 6000;
  void f.engine.load(6000, false);
  await f.advance(60000);
  assert.equal(f.errors.length, 1);
  assert.match(f.errors[0][0], /discarded the video it was sent after 1:40:00/);
  // A decode failure without a rebuild: the player falls back to transcode.
  assert.equal(f.errors[0][2], true);
  assert.equal(f.errors[0][3], false);
  assert.ok(reads < 40, `read ${reads} MB before giving up`);
  assert.equal(events.at(-1)[0], 'discarded');
  assert.match(events.at(-1)[1], /\[empty\] \(stream from 1:40:00, 3\d MB appended/);
  f.engine.destroy();
});

test('a healthy stream that buffers what it appends is not mistaken for a discarding one', async () => {
  const f = await fixture(hanging, { remux: () => ({
    read: async () => ({ value: new Uint8Array(1 << 20), done: false }), cancel: async () => {},
  }) });
  // Every append extends the buffer, and playback evicts what's behind it,
  // so the stream's start soon leaves the buffer (the case Chrome hit).
  let end = 6000;
  f.sb.appendBuffer = () => { end += 2; f.setRanges([[Math.max(5995, end - 20), end]]); f.video.currentTime = Math.max(6000, end - 10); };
  f.engine.opts.forward = 1200;
  f.video.currentTime = 6000;
  void f.engine.load(6000, false);
  await f.advance(20000);
  assert.ok(f.engine.streamBytes > 32 << 20, `only ${f.engine.streamBytes} bytes appended`);
  assert.ok(f.engine.ranges()[0][0] > 6005);
  assert.deepEqual(f.errors, []);
  f.engine.destroy();
});

test('a device converting audio slowly is not a connection that went silent', async () => {
  const f = await fixture(() => fragmentThenError());
  f.engine.meter = new SpeedMeter(() => 0);
  f.engine.fetching = true;
  f.engine.throttled = false;
  f.engine.lastData = 1000;
  // A second of audio every 2 s, for longer than the 15 s watchdog.
  for (let i = 0; i < 12; i++) { await f.advance(2000); f.engine.converted(1, 1900); }
  assert.equal(f.engine.retries, 0);
  assert.ok(Math.abs(f.engine.stats().convert.speed - 1 / 1.9) < 0.01);
});

test('conversion speed leaves out a paused or background tab', async () => {
  const f = await fixture(() => fragmentThenError());
  let now = 0;
  f.engine.meter = new SpeedMeter(() => now);
  const convert = (ms) => { now += ms; f.engine.converted(1, ms); };
  for (let i = 0; i < 4; i++) convert(200);
  assert.deepEqual(f.engine.stats().convert, { speed: 5, share: 1 });
  f.video.paused = true;
  convert(5000);
  f.video.paused = false;
  // Paused and played again while a piece was being converted.
  f.engine.onIdle();
  convert(60000);
  convert(200);
  assert.deepEqual(f.engine.stats().convert, { speed: 5, share: 1 });
});

test('past the audio of a cut-off file, the picture plays to where it ends without reopening the stream', async () => {
  const f = await tail(1 << 20, [[1098, 1110]]);
  await f.advance(20000);
  assert.deepEqual([f.engine.eos, f.eos, f.remuxStarts, f.errors], [true, 1, [1100], []]);
  f.engine.destroy();
});

test('a server stream without any audio is asked for again with silence, until the next seek', async () => {
  const f = await fixture(async () => {
    let reads = 0;
    return { ok: true, body: { getReader: () => ({ cancel: async () => {},
      read: async () => (reads++ ? { done: true } : { value: new Uint8Array(1 << 20), done: false }) }) } };
  });
  f.engine.ms = { readyState: 'open', duration: 1200, endOfStream() { this.readyState = 'ended'; f.setRanges([[1098, 1110]]); } };
  f.video.currentTime = 1100;
  f.setRanges([]);
  void f.engine.load(1100, false);
  await f.advance(10000);
  assert.deepEqual(f.requests, ['/stream?sid=test&t=1100.000', '/stream?sid=test&t=1100.000&silence=1']);
  assert.deepEqual([f.engine.eos, f.errors], [true, []]);
  f.engine.ms.readyState = 'open';
  f.video.currentTime = 300;
  void f.engine.load(300, false);
  await f.flush();
  assert.equal(f.requests[2], '/stream?sid=test&t=300.000');
  f.engine.destroy();
});

test('a transcode the server gave silence ends where its picture does', async () => {
  for (const silence of ['1', null]) {
    const f = await fixture(async () => {
      let reads = 0;
      return { ok: true, headers: { get: (name) => (name === 'X-Lex-Silence' ? silence : null) }, body: { getReader: () => ({ cancel: async () => {},
        read: async () => (reads++ ? { done: true } : { value: new Uint8Array([2]), done: false }) }) } };
    });
    void f.engine.load(610, false);
    await f.advance(500);
    // Buffered to 625 of 1200 s: any other stream is resumed from there.
    assert.equal(f.engine.eos, silence === '1');
    await f.advance(500);
    assert.equal(f.requests.length > 1, silence !== '1');
    f.engine.destroy();
  }
});

test('persistent frame drift after a resume requests a fresh pipeline once', async () => {
  const f = await fixture(hanging);
  const { video, engine } = f;
  let frame;
  video.requestVideoFrameCallback = cb => { frame = cb; };
  video.readyState = 4;
  video.playbackRate = 1;
  f.setRanges([[600, 640]]);
  void engine.load(610, true);
  await f.flush();
  async function sample(lag) {
    video.currentTime += 0.5;
    await f.advance(500);
    const cb = frame;
    frame = null;
    cb?.(0, { mediaTime: video.currentTime - lag, expectedDisplayTime: 0 });
  }
  for (const lag of [0.4, 0.4, 0.4, 0.03, 0.4, 0.4, 0.4]) await sample(lag);
  assert.deepEqual(f.errors, []);
  await sample(0.4);
  await sample(0.4);
  assert.equal(f.errors.length, 1);
  assert.match(f.errors[0][0], /out of sync/);
  assert.deepEqual(f.errors[0].slice(1), [0, true, true]);
  engine.destroy();
});

test('a seek invalidates pending sync samples from a resumed stream', async () => {
  const f = await fixture(hanging);
  const { video, engine } = f;
  let frame;
  video.requestVideoFrameCallback = cb => { frame = cb; };
  video.readyState = 4;
  video.playbackRate = 1;
  void engine.load(610, true);
  await f.advance(500);
  assert.equal(typeof frame, 'function');
  void engine.load(900, false);
  video.currentTime = 900;
  await f.flush();
  frame(0, { mediaTime: 610, expectedDisplayTime: 0 });
  assert.equal(engine.driftSamples, 0);
  assert.deepEqual(f.errors, []);
  engine.destroy();
});

// One complete stream of n bytes that buffers nothing: the audio ended
// before where it starts. ended is what the browser shows once the
// MediaSource has ended.
async function tail(n, ended) {
  const f = await fixture(hanging, { remux: () => {
    let reads = 0;
    return { read: async () => (reads++ ? { done: true } : { value: new Uint8Array(n), done: false }), cancel: async () => {} };
  } });
  f.eos = 0;
  f.engine.ms = { readyState: 'open', duration: 1200, endOfStream() { f.eos++; this.readyState = 'ended'; f.setRanges(ended); } };
  const { remove } = f.sb;
  f.sb.remove = (start, end) => { if (f.engine.ms.readyState === 'ended') { f.engine.ms.readyState = 'open'; f.setRanges([]); } remove(start, end); };
  f.video.currentTime = 1100;
  f.setRanges([]);
  void f.engine.load(1100, false);
  return f;
}

test('a seek past the end of the audio plays the rest of the picture at once', async () => {
  const f = await tail(1 << 20, [[1098, 1200]]);
  await f.advance(500);
  assert.equal(f.engine.eos, true);
  await f.advance(20000);
  assert.deepEqual([f.eos, f.remuxStarts, f.errors], [1, [1100], []]);
  f.engine.destroy();
});

test('a stream that really stopped early is reopened and retried, not taken for the end', async () => {
  const f = await tail(1 << 20, [[1098, 1100.5]]);
  await f.advance(500);
  assert.deepEqual([f.engine.eos, f.engine.ms.readyState], [false, 'open']);
  await f.advance(20000);
  assert.equal(f.remuxStarts.length, 3);
  assert.equal(f.errors.length, 1);
  f.engine.destroy();
});

test('a stream of headers alone does not end the MediaSource', async () => {
  const f = await tail(1000, [[1098, 1200]]);
  await f.advance(500);
  assert.equal(f.eos, 0);
  f.engine.destroy();
});

test('the PPS fix passes on every byte, and what it held back at the end', async () => {
  const mp4 = Uint8Array.from([0, 0, 0, 12, 0x66, 0x72, 0x65, 0x65, 1, 2, 3, 4, 0, 0, 0, 9, 0x66]); // ends inside a box header
  let reads = 0;
  const f = await fixture(async () => ({ ok: true, body: { getReader: () => ({
    read: async () => (reads++ === 0 ? { value: mp4, done: false } : { done: true }), cancel: async () => {},
  }) } }), { ppsFix: true });
  const got = [];
  f.sb.appendBuffer = (data) => { got.push(...data); };
  await f.engine.load(610, true);
  assert.deepEqual(got, [...mp4]);
  f.engine.destroy();
});
