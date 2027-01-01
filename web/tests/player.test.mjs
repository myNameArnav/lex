import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import vm from 'node:vm';
import * as substyle from '../static/js/substyle.js';
import { subtitleChoice } from '../static/js/track-memory.js';
import { bufferingCause, convertsTooSlowly, diskLevel } from '../static/js/buffering.js';

// Run the actual Player methods with a native video whose play() stays
// pending and never emits an error, as in the Firefox MKV startup hang.
async function fixture({ latency = 0, method = 'direct', hls = false, blocked = false, rejectRemux = false, unsupportedRemux = false, apiGate = null, openGate = null, apiFailures = [], progressError = null, progressGate = null, prefValues = {}, fetchImpl = null, planError = null, caps = { mse: true }, tv = null } = {}) {
  let now = 0;
  let timerID = 0;
  const timers = new Map();
  const progress = [], stops = [];
  const requests = [], errors = [], spinners = [], subtitleCalls = [], toasts = [], events = [], remembered = [];
  class Video extends EventTarget {
    paused = true;
    currentTime = 0;
    readyState = 0;
    playable = false;
    pending = [];
    playCalls = 0;
    play() {
      this.playCalls++;
      if (blocked) return Promise.reject(new DOMException('Autoplay blocked', 'NotAllowedError'));
      this.paused = false;
      this.dispatchEvent(new Event('play'));
      if (this.playable) {
        this.dispatchEvent(new Event('playing'));
        return Promise.resolve();
      }
      return new Promise((resolve, reject) => this.pending.push({ resolve, reject }));
    }
    pause() {
      if (this.paused) return;
      this.paused = true;
      this.dispatchEvent(new Event('pause'));
      for (const p of this.pending.splice(0)) p.reject(new DOMException('Paused', 'AbortError'));
    }
    load() { this.currentTime = 0; this.readyState = 0; }
    removeAttribute() {}
    querySelectorAll() { return []; }
  }
  const video = new Video();
  const history = { state: null, backs: 0, back() { this.backs++; } };
  const context = vm.createContext({
    performance: { now: () => now }, history, fetch: fetchImpl, navigator: {}, AbortController,
    MediaMetadata: class {},
    chrome: { cast: { media: { TvShowMediaMetadata: class {} } } },
    cast: { framework: { RemotePlayerEventType: { ANY_CHANGE: 'change' } } },
    document: new EventTarget(), window: new EventTarget(),
    setInterval: () => 1, clearInterval() {},
    setTimeout: (fn, ms) => { const id = ++timerID; timers.set(id, { fn, at: now + ms }); return id; },
    clearTimeout: id => timers.delete(id),
  });
  const deps = {
    './ui.js': Object.fromEntries(['h', 'toggle', 'vendorURL', 'resLabel', 'lazyImg', 'fmtTime', 'fmtLeft', 'fmtBitrate', 'fmtBytes', 'streamLabel', 'clear', 'langName', 'channelName', 'trackName', 'modal', 'containTab'].map(k => [k, () => {}])),
    './api.js': {
      api: async (path, { body } = {}) => {
        if (path.startsWith('/api/items/')) now += latency;
        if (path.startsWith('/api/items/')) return { item: { id: 1, userData: { position: 45 } }, files: [{ id: 2 }] };
        if (path.startsWith('/api/screens/')) return tv.api(path, body);
        if (path === '/api/playback/event') { events.push(body); return { ok: true }; }
        if (path === '/api/playback/stop') { stops.push(body); return {}; }
        if (path === '/api/playback/progress') {
          progress.push(body);
          if (progressGate) await progressGate;
          if (progressError) throw Object.assign(new Error(progressError.message), { status: progressError.status });
          return {};
        }
        assert.equal(path, '/api/playback/plan');
        now += latency;
        requests.push(body);
        if (apiGate) await apiGate;
        if (planError) throw planError;
        if (apiFailures.length) {
          const status = apiFailures.shift();
          throw Object.assign(new Error(`HTTP ${status}`), { status });
        }
        return { plan: { ...player.plan, method: body.mode, url: '/stream', hls: false }, file: player.file };
      }, img() {},
    },
    './caps.js': { detectCaps: () => caps },
    // No Cast SDK here; tests that cast set player.casting themselves.
    './cast.js': { castCapable: () => false, loadCast: async () => false, onCastChange: () => () => {}, castState: () => 'NO_DEVICES_AVAILABLE', context: () => null },
    './buffering.js': { bufferingCause: (o) => (o.convert ? bufferingCause(o) : null), convertsTooSlowly, diskLevel },
    './audio-fx.js': { AudioFX: class {}, audioFxSupported: () => false, fxLabel: () => '' },
    './substyle.js': { ...substyle },
    './pgs.js': { PgsRenderer: class { setTrack() {} setOffset() {} destroy() {} } },
    './track-memory.js': { trackKey: () => 'show', trackPrefs: (key, get) => ({ audioLang: get('audioLang'), subLang: get('subLang'), subMode: get('subMode'), subOffset: 0 }),
      rememberTracks: (key, patch) => remembered.push([key, patch]), subtitleChoice },
    './versions.js': { versionLabel: f => String(f.id), orderFiles: files => files, chosenFile: (id, files) => files[0], rememberFile() {} },
    './app.js': { state: { me: { id: 1, isAdmin: false }, caps: { playOnTv: !!tv } } },
    './tv-remote.js': { sendToTV: async (to, body) => tv.send(to, body), refreshRemote: () => tv.refreshed++, pickTV() {} },
    './prefs.js': { prefs: { get: k => k in prefValues ? prefValues[k] : k === 'heartbeat' ? 10 : 0, set: (k, v) => { prefValues[k] = v; } }, QUALITIES: [], qualityOptions: () => [], lang1to3: (l) => l },
    './mse.js': { clock: t => String(Math.floor(t)), MseEngine: class {
      constructor(video, plan, options) { this.options = options; }
      async open() {
        if (openGate) await (typeof openGate === 'function' ? openGate() : openGate);
        // MediaSource.addSourceBuffer refusing the stream's codecs.
        if (unsupportedRemux && player.plan.method === 'remux') throw new DOMException("Can't play type", 'NotSupportedError');
        if (rejectRemux && player.plan.method === 'remux') {
          video.error = { code: 3, message: 'Decode failed' };
          video.dispatchEvent(new Event('error'));
          return;
        }
        video.playable = true;
        video.readyState = 4;
      }
      destroy() {}
    } },
  };
  deps['./ui.js'].icons = { play: 'play', pause: 'pause' };
  deps['./ui.js'].langName = value => value;
  deps['./ui.js'].toast = (...args) => toasts.push(args);
  deps['./ui.js'].releaseToasts = () => {};
  deps['./ui.js'].leave = (el, done) => done();
  deps['./ui.js'].confirmDialog = async () => true;
  deps['./ui.js'].run = async (btn, fn) => { await fn(); return true; };
  deps['./ui.js'].METHOD_LABEL = { direct: 'Direct Play', remux: 'Direct Stream', transcode: 'Transcode' };
  deps['./ui.js'].reasonLabel = value => value;
  deps['./ui.js'].fmtEpisode = it => `S${it.season} E${it.episode}`;
  deps['./ui.js'].fmtProgram = it => it.title;
  deps['./ui.js'].fmtClock = ms => String(ms);
  deps['./ui.js'].plural = (n, one, many = one + 's') => `${n} ${n === 1 ? one : many}`;
  deps['./ui.js'].motionOK = () => false;
  // Imports listed in deps are stubbed; the player's own pieces
  // (static/js/player/) load for real, with their imports stubbed the same way.
  const jsRoot = new URL('../static/js/', import.meta.url);
  const loaded = new Map();
  const importModuleDynamically = async (specifier, referrer) => {
    const mod = await link(specifier, referrer);
    if (mod.status === 'unlinked') await mod.link(link);
    if (mod.status === 'linked') await mod.evaluate();
    return mod;
  };
  const link = async (specifier, referrer) => {
    const url = new URL(specifier, referrer.identifier);
    const key = './' + url.href.slice(jsRoot.href.length);
    if (loaded.has(url.href)) return loaded.get(url.href);
    let mod;
    if (deps[key]) {
      const values = deps[key];
      mod = new vm.SyntheticModule(Object.keys(values), function () {
        for (const [name, value] of Object.entries(values)) this.setExport(name, value);
      }, { context, identifier: url.href });
    } else {
      assert.ok(key.startsWith('./player/') || key === './playlist-order.js' || key === './spoilers.js', `player.js imports ${key}: stub it in deps`);
      mod = new vm.SourceTextModule(await readFile(url, 'utf8'), { context, identifier: url.href, importModuleDynamically });
    }
    loaded.set(url.href, mod);
    return mod;
  };
  const playerURL = new URL('player.js', jsRoot);
  const source = await readFile(playerURL, 'utf8');
  const module = new vm.SourceTextModule(source, { context, identifier: playerURL.href });
  await module.link(link);
  await module.evaluate();
  const player = Object.assign(Object.create(module.namespace.Player.prototype), {
    video, plan: { method, hls, url: '/direct', sessionId: 'session', audio: 1 },
    item: { id: 1 }, file: { id: 2 }, trick: { fileId: 2 },
    fx: { routed: false, active: false, state: {}, set() {}, close() {} },
    mode: 'auto', quality: 0, audio: 1, subtitle: -1, sessionId: 'session',
    closed: false, started: false, fallbacks: 0, bufHist: [], slowAudio: new Set(), stalls: { count: 0, secs: 0, since: 0 },
    root: Object.assign(new EventTarget(), { remove() {}, querySelectorAll: () => [], classList: classes() }),
    seek: Object.assign(new EventTarget(), { classList: classes() }),
    playBtn: { classList: classes(), setAttribute() {} }, methodEl: { setAttribute() {} }, fsBtn: { classList: classes(), setAttribute() {} },
    poke() {}, beat() {}, setStatus() {}, setSubtitleTrack: value => subtitleCalls.push(value), hideError() {}, showUI() {},
    clientStats: () => ({ bufferAhead: 0 }), checkUpNext() {}, renderEnds() {},
    showSpinner: value => spinners.push(value), showError: msg => errors.push(msg),
    sendStop() {}, destroyASS() {},
  });
  context.document.body = { style: {} };
  player.bind();
  const flush = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
  const advance = async ms => {
    const until = now + ms;
    do {
      now = Math.min(until, now + 500);
      for (const [id, timer] of [...timers]) if (timer.at <= now) { timers.delete(id); timer.fn(); }
      player.tickUI(); await flush();
    } while (now < until);
  };
  return { player, video, requests, progress, stops, errors, spinners, subtitleCalls, toasts, advance, flush, history, prefValues, events, remembered, navigator: context.navigator, window: context.window };
}

async function hdrFixture() {
  const { player, video, window, navigator } = await fixture();
  const stream = { type: 'video', codec: 'hevc', bitDepth: 10 };
  player.file.info = { streams: [stream] };
  player.host = [];
  video.playbackRate = 1;
  const cs = { bufferAhead: 20, bufferSeconds: 0, bufferEvents: 0, droppedFrames: 0, totalFrames: 100 };
  const hdr = () => player.statsModel(cs).sections.find(s => s.title === 'HDR');
  return { player, window, stream, hdr, navigator };
}

test('HDR stats distinguish source format from browser support, even during a transcode', async () => {
  const { player, stream, window, hdr } = await hdrFixture();
  assert.equal(hdr(), undefined);
  player.plan.method = 'transcode';
  stream.hdr = 'DV+HDR10+';
  stream.dvProfile = 8;
  assert.equal(hdr().rows[0].v, 'Dolby Vision + HDR10+');
  assert.match(hdr().rows[0].sub, /profile 8/);
  assert.equal(hdr().rows[1].v, 'Unknown');
  const matches = new Set();
  window.matchMedia = query => ({ get matches() { return matches.has(query); } });
  assert.equal(hdr().rows[1].v, 'Unknown');
  matches.add('(dynamic-range: standard)');
  assert.equal(hdr().rows[1].v, 'SDR reported');
  delete stream.hdr;
  delete stream.dvProfile;
  assert.equal(hdr(), undefined);
  matches.add('(dynamic-range: high)');
  assert.equal(hdr().sum, 'SDR source · HDR capable');
  matches.add('(video-dynamic-range: standard)');
  assert.equal(hdr(), undefined);
  matches.add('(video-dynamic-range: high)');
  assert.equal(hdr().rows[1].v, 'HDR capable');
});

test('live HDR is independent of cadence and hidden for audio-only channels', async () => {
  const { player, window, hdr } = await hdrFixture();
  window.matchMedia = query => ({ matches: query === '(video-dynamic-range: high)' });
  player.live = { stream: true };
  player.streamInfo = { video: 'hevc', interlaced: true, hdr: 'HLG' };
  assert.equal(hdr().sum, 'HLG source · HDR capable');
  player.streamInfo = { audio: 'aac' };
  assert.equal(hdr(), undefined);
});

function classes() {
  const set = new Set();
  return { add: c => set.add(c), remove: c => set.delete(c), contains: c => set.has(c), toggle: (c, on = !set.has(c)) => (on ? set.add(c) : set.delete(c), on) };
}

function gate() {
  let release;
  const promise = new Promise(resolve => { release = resolve; });
  return { promise, release };
}

test('silent native startup falls back to remux once and preserves resume position', async () => {
  const f = await fixture();
  void f.player.attach(154);
  await f.advance(14999);
  assert.equal(f.requests.length, 0);
  await f.advance(1);
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'remux');
  assert.equal(f.requests[0].start, 154);
  assert.equal(f.requests[0].sessionId, 'session');
  assert.equal(f.player.started, true);
  assert.equal(f.player.playBtn.classList.contains('alternate'), true);
  await f.advance(60000);
  assert.equal(f.requests.length, 1);
  assert.deepEqual(f.errors, []);
});

test('Cast metadata respects spoiler protection until the episode is watched', async () => {
  const { player } = await fixture({ prefValues: { hideSpoilers: true } });
  player.detail = { show: { title: 'Harbor Lights' } };
  player.item = { kind: 'episode', season: 2, episode: 5, title: 'The return' };
  const hidden = player.castMetadata();
  assert.equal(hidden.seriesTitle, 'Harbor Lights');
  assert.equal(hidden.title, 'S2 E5');
  assert.equal(hidden.subtitle, 'S2 E5');
  player.item.userData = { played: true };
  assert.equal(player.castMetadata().title, 'The return');
  assert.equal(player.castMetadata().subtitle, 'S2 E5 · The return');
});

// While a Cast device plays, plans are for it and its position is what
// heartbeats, seeks and replans use; the page's own video stays idle.
test('casting plans for the device and controls the TV', async () => {
  const f = await fixture();
  const calls = [];
  const loads = [];
  f.player.labelButton = () => {};
  f.player.castText = { textContent: '' };
  f.player.casting = {
    device: 'Living Room TV', loaded: true, start: 0, paused: false, failed: null,
    player: { currentTime: 612, isMediaLoaded: true, isPaused: false },
    ctl: { playOrPause: () => calls.push('playOrPause'), seek: () => calls.push(['seek', f.player.casting.player.currentTime]) },
    session: { loadMedia: async (req) => { loads.push(req); } },
  };
  f.player.castAttach = async (start) => { loads.push(start); };
  f.player.duration = () => 3600;
  f.player.renderTime = () => {};
  f.player.flash = () => {};
  assert.equal(f.player.curTime(), 612);
  f.player.seekTo(700);
  assert.deepEqual(calls, [['seek', 700]]);
  assert.equal(f.video.currentTime, 0, 'the local video is not seeked');
  f.player.togglePlay();
  assert.deepEqual(calls.at(-1), 'playOrPause');
  assert.equal(f.player.isPaused(), true);
  await f.player.replan();
  const req = f.requests.at(-1);
  assert.equal(JSON.stringify(req.cast), JSON.stringify({ profile: 'chromecast', device: 'Living Room TV', stereo: false }));
  assert.equal(req.start, 700);
  assert.deepEqual(loads, [700], 'the plan went to the TV, not the local video');
  assert.equal(f.video.playCalls, 0);
});

// A TV that stops on 5.1 gets stereo before a transcode, and once that has
// played, stereo from the start.
test('a Cast device that fails on surround sound gets stereo, remembered once it plays', async () => {
  const f = await fixture({ prefValues: { castDevices: { TV: 'uhd' } } });
  f.player.castAttach = async (start) => { f.player.casting.start = f.player.casting.from = start; };
  f.player.logEvent = () => {};
  f.player.castText = { textContent: '' };
  f.player.renderTime = f.player.checkSkip = () => {};
  const c = f.player.casting = { device: 'TV', loaded: true, start: 0, from: 0, player: { currentTime: 60, isMediaLoaded: true } };
  f.player.plan = { method: 'remux', hls: true, surround: true };
  f.player.castFailed('error');
  await f.flush();
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].cast.stereo, true);
  assert.equal(f.requests[0].mode, 'auto', 'the video can still be copied');
  assert.equal(f.requests[0].start, 60);
  c.player.currentTime = 61;
  f.player.onRemoteChange({ field: 'currentTime' });
  assert.equal(f.prefValues.castStereo, undefined, 'not before it has played');
  c.player.currentTime = 64;
  f.player.onRemoteChange({ field: 'currentTime' });
  assert.equal(f.prefValues.castStereo.TV, true);
  // Stereo failed too: transcode, then give up.
  f.player.plan = { method: 'remux', hls: true };
  f.player.castFailed('error');
  await f.flush();
  assert.equal(f.requests.at(-1).mode, 'transcode');
  f.player.castFailed('error');
  assert.equal(f.requests.length, 2);
  assert.equal(f.errors.length, 1);
  // Choosing the device type again gives surround another try.
  f.player.setCastProfile('streamer');
  await f.flush();
  assert.equal(f.requests.at(-1).cast.stereo, false);
});

test('disconnecting Cast restores local controls and waits paused at the TV position', async () => {
  const { player, video, requests, flush, progress, stops } = await fixture();
  delete player.beat;
  delete player.sendStop;
  player.checkSkip = () => {};
  video.volume = 0.35;
  player.volBtn = { classList: classes(), setAttribute() {} };
  player.volRange = { setAttribute() {} };
  player.renderTime = () => {};
  player.casting = {
    loaded: true, paused: false, ctl: { removeEventListener() {} },
    player: { currentTime: 612, isMediaLoaded: true, isPaused: false },
  };
  player.onRemoteChange({ field: 'currentTime' });
  player.onRemoteChange({ field: 'isPaused' });
  assert.ok(player.playBtn.classList.contains('alternate'));
  assert.equal(progress.at(-1).position, 612);
  assert.equal(progress.at(-1).paused, false);
  player.casting.player.isMediaLoaded = false;
  player.casting.player.currentTime = 0;
  player.stopCasting();
  await flush();
  assert.equal(stops.at(-1).position, 612);
  assert.equal(requests.at(-1).cast, undefined);
  assert.equal(requests.at(-1).start, 612);
  assert.equal(player.playBtn.classList.contains('alternate'), false);
  assert.equal(player.volRange.value, '0.35');
  assert.equal(video.playCalls, 0);
});

test('successful native startup does not fall back', async () => {
  const f = await fixture();
  f.video.playable = true;
  await f.player.attach(0);
  await f.advance(60000);
  assert.equal(f.requests.length, 0);
});

test('autoplay denial does not trigger codec fallback', async () => {
  const f = await fixture({ blocked: true });
  await f.player.attach(0);
  await f.advance(60000);
  assert.equal(f.requests.length, 0);
});

test('pause cancels the startup watch and play starts a fresh deadline', async () => {
  const f = await fixture();
  void f.player.attach(0);
  await f.advance(10000);
  f.video.pause();
  assert.equal(f.player.playBtn.classList.contains('alternate'), false);
  await f.advance(60000);
  assert.equal(f.requests.length, 0);
  f.video.play().catch(() => {});
  assert.equal(f.player.playBtn.classList.contains('alternate'), true);
  await f.advance(14999);
  assert.equal(f.requests.length, 0);
  await f.advance(1);
  assert.equal(f.requests.length, 1);
});

test('media error and startup timeout cannot replan the same source twice', async () => {
  const f = await fixture();
  void f.player.attach(0);
  f.video.error = { code: 4, message: 'Unsupported source' };
  f.video.dispatchEvent(new Event('error'));
  f.video.dispatchEvent(new Event('error'));
  await f.advance(15000);
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'remux');
});

test('a quick pause/play cannot let an old play rejection cancel the new startup watch', async () => {
  const f = await fixture();
  void f.player.attach(0);
  f.video.pause();
  f.video.play().catch(() => {});
  await f.flush();
  await f.advance(15000);
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'remux');
});

test('a failed remux plan can still fall back to transcode', async () => {
  const f = await fixture({ rejectRemux: true });
  void f.player.attach(0);
  await f.advance(15000);
  assert.deepEqual(f.requests.map(r => r.mode), ['remux', 'transcode']);
  assert.equal(f.player.plan.method, 'transcode');
  assert.equal(f.player.started, true);
  assert.equal(f.player.playBtn.classList.contains('alternate'), true);
});

test('a stream type the browser refuses falls back to transcode instead of a dead end', async () => {
  const f = await fixture({ unsupportedRemux: true });
  void f.player.attach(0);
  await f.advance(15000);
  assert.deepEqual(f.requests.map(r => r.mode), ['remux', 'transcode']);
  assert.equal(f.player.plan.method, 'transcode');
  assert.equal(f.player.started, true);
  assert.deepEqual(f.errors, []);
});

test('the old native play rejection does not hide the spinner during MSE startup', async () => {
  const opening = gate();
  const f = await fixture({ openGate: opening.promise });
  void f.player.attach(0);
  await f.advance(15000);
  assert.equal(f.player.plan.method, 'remux');
  assert.equal(f.player.started, false);
  assert.equal(f.spinners.at(-1), true);
  opening.release();
  await f.flush();
  assert.equal(f.player.started, true);
});

test('an unsupported-source rejection cannot hide the spinner during the fallback request', async () => {
  const planning = gate();
  const f = await fixture({ apiGate: planning.promise });
  void f.player.attach(0);
  f.video.error = { code: 4, message: 'Unsupported source' };
  f.video.dispatchEvent(new Event('error'));
  for (const p of f.video.pending.splice(0)) p.reject(new DOMException('Unsupported source', 'NotSupportedError'));
  await f.flush();
  assert.equal(f.requests.length, 1);
  assert.equal(f.spinners.at(-1), true);
  planning.release();
  await f.flush();
  assert.equal(f.player.started, true);
});

test('a superseded MSE open cannot install subtitles or start playback again', async () => {
  const first = gate(), second = gate();
  const openings = [first.promise, second.promise];
  const f = await fixture({ method: 'remux', openGate: () => openings.shift() });
  void f.player.attach(0);
  void f.player.attach(25);
  second.release();
  await f.flush();
  assert.equal(f.video.playCalls, 1);
  assert.equal(f.subtitleCalls.length, 1);
  first.release();
  await f.flush();
  assert.equal(f.video.playCalls, 1);
  assert.equal(f.subtitleCalls.length, 1);
});

test('teardown and close cancel the startup watch', async () => {
  for (const action of ['teardown', 'close']) {
    const f = await fixture();
    void f.player.attach(0);
    f.player[action]();
    await f.advance(60000);
    assert.equal(f.requests.length, 0);
  }
});

test('the direct startup deadline does not apply to HLS or MSE playback', async () => {
  for (const options of [{ hls: true }, { method: 'remux' }, { method: 'transcode' }]) {
    const f = await fixture(options);
    void f.player.attach(0);
    await f.advance(60000);
    assert.equal(f.requests.length, 0);
  }
});

test('a mid-playback stuck remux buffer falls back at the current position', async () => {
  const f = await fixture({ method: 'remux' });
  void f.player.attach(0);
  await f.flush();
  f.video.currentTime = 610;
  await f.player.onStreamError('Buffer quota prevented playback from continuing', 0, true);
  await f.flush();
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'transcode');
  assert.equal(f.requests[0].start, 610);
  assert.equal(f.player.started, true);
  assert.deepEqual(f.errors, []);
});

test('a quota stall rebuilds the same method once before falling back', async () => {
  const f = await fixture({ method: 'remux' });
  void f.player.attach(0);
  await f.flush();
  f.video.currentTime = 610;
  await f.player.onStreamError('Video buffer stalled', 0, true, true);
  await f.flush();
  assert.equal(f.requests[0].mode, 'remux');
  assert.equal(f.requests[0].start, 610);
  assert.equal(f.player.started, true);
  f.video.currentTime = 620;
  await f.player.onStreamError('Video buffer stalled again', 0, true, true);
  await f.flush();
  assert.deepEqual(f.requests.map(r => r.mode), ['remux', 'transcode']);
  assert.equal(f.requests[1].start, 620);
});

test('replanning through a brief server outage recovers at the current position', async () => {
  const f = await fixture({ method: 'remux', apiFailures: [502, 503] });
  f.video.currentTime = 610;
  void f.player.replan({ mode: 'remux' });
  await f.advance(10000);
  assert.equal(f.requests.length, 3);
  assert.ok(f.requests.every(r => r.start === 610 && r.mode === 'remux'));
  assert.deepEqual(f.errors, []);
  assert.equal(f.player.started, true);
});

test('closing during a plan retry does not keep requesting or show an error', async () => {
  const f = await fixture({ method: 'remux', apiFailures: [502] });
  void f.player.replan(); await f.flush();
  f.player.close(); await f.advance(10000);
  assert.equal(f.requests.length, 1);
  assert.deepEqual(f.errors, []);
});

test('a newer playback plan supersedes an older request waiting to retry', async () => {
  const f = await fixture({ method: 'remux', apiFailures: [502] });
  void f.player.replan({ mode: 'remux' }); await f.flush();
  await f.player.replan({ mode: 'transcode' });
  await f.advance(10000);
  assert.deepEqual(f.requests.map(r => r.mode), ['remux', 'transcode']);
  assert.equal(f.player.plan.method, 'transcode');
  assert.deepEqual(f.errors, []);
});

test('planning retries are bounded and permission errors are not retried', async () => {
  for (const status of [503, 403]) {
    const f = await fixture({ method: 'remux', apiFailures: Array(8).fill(status) });
    void f.player.replan();
    await f.advance(60000);
    assert.equal(f.requests.length, status === 503 ? 7 : 1);
    assert.deepEqual(f.errors, [`HTTP ${status}`]);
  }
});

test('a network error mid-file reconnects with the same method instead of a codec fallback', async () => {
  const f = await fixture({ apiFailures: [0, 502] });
  f.video.playable = true;
  await f.player.attach(0);
  f.video.currentTime = 120;
  f.video.pause(); // media errors pause the element
  f.video.error = { code: 2, message: 'Network error' };
  f.video.dispatchEvent(new Event('error'));
  await f.advance(10000);
  assert.equal(f.requests.length, 3);
  assert.ok(f.requests.every(r => r.mode === 'direct' && r.start === 120));
  assert.equal(f.player.mode, 'auto', 'the preferred mode must not change');
  assert.equal(f.player.failedPlan, undefined);
  assert.equal(f.video.paused, false, 'playback resumes on its own');
  assert.deepEqual(f.errors, []);
});

test('an admin stop ends playback for good: no replans, retries or fallbacks', async () => {
  const message = 'Playback was stopped by the server admin';
  const f = await fixture({ progressError: { status: 410, message } });
  f.video.playable = true;
  await f.player.attach(0);
  delete f.player.beat; // use the real heartbeat
  await f.player.beat();
  assert.equal(f.player.stopped, true);
  assert.deepEqual(f.errors, [message]);
  assert.equal(f.video.paused, true);
  // The stream's own failures afterwards change nothing.
  f.video.error = { code: 2, message: 'Network error' };
  f.video.dispatchEvent(new Event('error'));
  await f.player.onStreamError('gone', 410);
  await f.player.fallback('decode');
  await f.advance(30000);
  assert.equal(f.requests.length, 0);
  assert.equal(f.errors.length, 1);
});

test('after an admin stop, media keys can neither resume nor start the next episode', async () => {
  const f = await fixture({ progressError: { status: 410, message: 'stopped' } });
  f.video.playable = true;
  await f.player.attach(0);
  delete f.player.beat;
  await f.player.beat();
  assert.equal(f.player.stopped, true);
  f.video.play(); // what the mediaSession 'play' handler does
  assert.equal(f.video.paused, true, 'the stop sticks');
  f.player.detail = { next: { id: 5 } };
  await f.player.playNext();
  await f.advance(1000);
  assert.equal(f.requests.length, 0);
});

test('Retry after a failed first plan asks for the resume point again', async () => {
  const f = await fixture({ apiFailures: [500] });
  Object.assign(f.player, { started: true, renderTitle() {}, nextBtn: { classList: classes() }, setupMediaSession() {} });
  await f.player.start(1, null);
  assert.deepEqual(f.errors, ['HTTP 500']);
  f.player.retry();
  await f.advance(1000);
  assert.deepEqual(f.requests.map(r => r.start), [45, 45]);
});

test('a direct stream that reconnects by itself cancels the pending recovery replan', async () => {
  const f = await fixture({ apiFailures: [0, 0, 0] });
  f.video.playable = true;
  await f.player.attach(0);
  f.video.currentTime = 105;
  f.video.pause();
  f.video.error = { code: 2, message: 'Network error' };
  f.video.dispatchEvent(new Event('error'));
  await f.flush();
  assert.equal(f.requests.length, 1);
  assert.equal(f.player.recovering, true);
  // The element re-requests the file itself and plays on.
  f.video.currentTime = 107;
  f.video.dispatchEvent(new Event('playing'));
  await f.advance(20000);
  assert.equal(f.requests.length, 1, 'no replan back to the old position');
  assert.equal(f.player.recovering, false);
  assert.deepEqual(f.errors, []);
});

test('a 410 from the media stream stops playback with the server message', async () => {
  const f = await fixture({ method: 'remux' });
  void f.player.attach(0);
  await f.flush();
  await f.player.onStreamError('Playback was stopped by the server admin', 410);
  await f.advance(30000);
  assert.equal(f.player.stopped, true);
  assert.equal(f.requests.length, 0);
  assert.deepEqual(f.errors, ['Playback was stopped by the server admin']);
});

test('closing pops the player history entry unless Back already did', async () => {
  for (const [opts, backs] of [[undefined, 1], [{ fromHistory: true }, 0], [{ keepHistory: true }, 0]]) {
    const f = await fixture();
    f.history.state = { lexPlayer: true };
    f.player.close(opts);
    assert.equal(f.history.backs, backs);
  }
});

test('cancelling Up next lets the episode end without playing the next one', async () => {
  const f = await fixture({ prefValues: { autoplayNext: true } });
  let nexts = 0, ends = 0;
  Object.assign(f.player, { detail: { next: { id: 9 } }, playNext() { nexts++; }, onMovieEnd() { ends++; } });
  f.player.onEnded();
  assert.equal(nexts, 1);
  f.player.cancelUpNext(true);
  f.player.onEnded();
  assert.equal(nexts, 1);
  assert.equal(ends, 1);
});

test('subtitle choices in the player are remembered for the title, not as the global preference', async () => {
  const subs = [{ index: 3, language: 'eng', textSub: true }, { index: 5, language: 'eng', forced: true, textSub: true }, { index: 4, language: 'spa', textSub: true }];
  for (const mode of ['auto', 'always', 'off']) {
    const f = await fixture({ prefValues: { subMode: mode, subLang: 'eng' } });
    Object.assign(f.player, { file: { id: 2, subtitles: subs }, subtitle: 3, trackKey: 'show', tracks: { subMode: mode, subLang: 'eng' } });
    await f.player.chooseSubtitle(-1);
    assert.equal(f.prefValues.subMode, mode, `global mode unchanged from ${mode}`);
    assert.deepEqual(f.remembered.at(-1), ['show', { subMode: 'off' }]);
  }
  // A forced track doesn't become the title's language; a full one does.
  const f = await fixture({ prefValues: { subMode: 'auto', subLang: 'spa' } });
  Object.assign(f.player, { file: { id: 2, subtitles: subs }, subtitle: -1, trackKey: 'show', tracks: { subMode: 'auto', subLang: 'spa' } });
  await f.player.chooseSubtitle(5);
  assert.equal(f.remembered.length, 0);
  await f.player.chooseSubtitle(3);
  assert.deepEqual(f.remembered.at(-1), ['show', { subLang: 'eng', subMode: 'always' }]);
  assert.equal(f.player.tracks.subLang, 'eng');
  assert.equal(f.prefValues.subLang, 'spa', 'the global preference is left alone');
});

test('a subtitle that fails to load is not left selected or remembered', async () => {
  const f = await fixture({
    prefValues: { subMode: 'auto', subLang: 'eng' },
    fetchImpl: async () => ({ ok: false, status: 500, json: async () => ({ error: 'ffmpeg exited 1' }) }),
  });
  delete f.player.setSubtitleTrack; // the real one
  let menus = 0;
  Object.assign(f.player, { file: { id: 2, subtitles: [{ index: 4, language: 'spa', textSub: true }] }, subtitle: -1, menuName: 'tracks', renderMenu() { menus++; } });
  f.video.textTracks = [];
  await f.player.chooseSubtitle(4);
  assert.equal(f.player.subtitle, -1);
  assert.equal(f.prefValues.subLang, 'eng');
  assert.equal(menus, 1, 'an open tracks menu is redrawn');
});

test('the controls stay up while scrubbing or while the mouse rests on them', async () => {
  const f = await fixture();
  delete f.player.poke; delete f.player.showUI;
  let hidden = false;
  f.player.root.querySelector = () => null;
  f.player.showUI = on => { hidden = !on; };
  f.video.paused = false;
  for (const setup of [() => f.player.seek.classList.add('drag'), () => { f.player.overControls = true; }]) {
    f.player.seek.classList.remove('drag'); f.player.overControls = false;
    setup();
    f.player.poke();
    await f.advance(5000);
    assert.equal(hidden, false);
  }
  f.player.seek.classList.remove('drag'); f.player.overControls = false;
  f.player.poke();
  await f.advance(3000);
  assert.equal(hidden, true);
});

const keydown = key => ({ key, target: { tagName: 'DIV', closest: () => null }, preventDefault() {} });

test('player keys: s skips the intro and skips show feedback that adds up', async () => {
  const f = await fixture({ prefValues: { skipBack: 10, skipFwd: 30 } });
  f.player.root.querySelector = () => null;
  let skips = 0;
  const osds = [];
  f.player.skipBtn = { click() { skips++; } };
  f.player.osd = (text, side) => { osds.push([text, side]); return { isConnected: true }; };
  f.player.key(keydown('s'));
  assert.equal(skips, 1);
  f.player.key(keydown('ArrowRight'));
  f.player.key(keydown('l'));
  f.player.key(keydown('ArrowLeft'));
  assert.deepEqual(osds, [['+30s', 'right'], ['+60s', 'right'], ['−10s', 'left']]);
  f.video.volume = 1;
  f.player.key(keydown('ArrowDown'));
  assert.equal(osds.at(-1)[0], 'Volume 95%');
});

test('subtitle timing keys explain themselves when no text subtitle is on, in one toast', async () => {
  const f = await fixture();
  Object.assign(f.player, { file: { id: 2, subtitles: [{ index: 3, textSub: true }, { index: 4, textSub: false }] }, subtitle: -1 });
  f.player.nudgeSubs(0.1);
  f.player.subtitle = 4; // burned in
  f.player.nudgeSubs(-0.1);
  assert.deepEqual(f.toasts.map(([msg, , o]) => [msg, o.key]), [['Turn on text subtitles to adjust timing', 'subOffset'], ['Turn on text subtitles to adjust timing', 'subOffset']]);
  assert.equal(f.player.subOffset || 0, 0);
});

test('stats on or off redraws an open Settings menu so its switch matches', async () => {
  const f = await fixture();
  let menus = 0;
  Object.assign(f.player, { renderMenu() { menus++; }, menuName: 'settings', menuPage: null });
  f.player.statsChanged();
  assert.equal(menus, 1);
  f.player.menuPage = 'speed';
  f.player.statsChanged();
  f.player.menuName = 'tracks'; f.player.menuPage = null;
  f.player.statsChanged();
  assert.equal(menus, 1);
});

test('Retry resumes playback, and reloads the next episode if that never loaded', async () => {
  const f = await fixture();
  f.video.playable = true;
  await f.player.attach(30);
  f.player.started = true;
  f.player.itemId = 1;
  f.video.currentTime = 42;
  f.video.pause(); // showError pauses the video
  f.player.retry();
  await f.advance(1000);
  assert.equal(f.requests.at(-1).start, 42);
  assert.equal(f.video.paused, false, 'Retry plays again');
  // Up next failed to load: Retry must not replan the previous episode.
  const starts = [];
  f.player.start = (id, at) => starts.push([id, at]);
  Object.assign(f.player, { itemId: 9, requestedStart: 0 });
  const plans = f.requests.length;
  f.player.retry();
  await f.flush();
  assert.deepEqual(starts, [[9, 0]]);
  assert.equal(f.requests.length, plans);
});

test('a tap toggles the controls from how they looked when it began', async () => {
  const f = await fixture();
  delete f.player.showUI; delete f.player.poke;
  const shown = [];
  f.player.root.querySelector = () => null;
  f.player.showUI = on => shown.push(on);
  // Hidden at pointerdown, though focusin already showed them: stay shown.
  f.player.toggleUI(true);
  assert.deepEqual(shown, [true]);
  f.player.toggleUI(false);
  assert.deepEqual(shown, [true, false]);
});

function liveFixture(player, { start, end, channels = [{ id: 'a', number: 1, name: 'A' }, { id: 'b', number: 2, name: 'B' }] }) {
  const tuned = [];
  Object.assign(player, {
    live: { channelId: channels[0].id, channels, now: { start, end, item: { id: 1 } }, skew: 0 },
    liveBtn: { classList: classes(), textContent: 'Live', title: '' },
    started: true, resetForNext() {}, tune: async (id, at = 0) => { tuned.push([id, at]); },
  });
  return tuned;
}

test('Live TV moves on once at the end of the program slot, from that end', async () => {
  const { player, video } = await fixture();
  const start = Date.now() - 50_000;
  const tuned = liveFixture(player, { start, end: start + 60_000 });
  video.currentTime = 50;
  player.checkLive();
  assert.deepEqual(tuned, []);
  // The file runs past its slot (cut at midnight): the schedule wins.
  video.currentTime = 59.8;
  player.checkLive();
  player.checkLive();
  assert.deepEqual(tuned, [['a', start + 60_000]]);
});

test('Live TV offers Go live when behind, which seeks to the live point', async () => {
  const { player, video } = await fixture();
  const start = Date.now() - 100_000;
  liveFixture(player, { start, end: start + 3_600_000 });
  const seeks = [];
  const seekTo = player.seekTo.bind(player);
  player.seekTo = (t) => { seeks.push(t); seekTo(t); };
  video.currentTime = 95;
  player.checkLive();
  assert.equal(player.liveBtn.textContent, 'Live');
  video.currentTime = 30;
  player.checkLive();
  assert.equal(player.liveBtn.textContent, 'Go live');
  player.goLive();
  assert.ok(Math.abs(video.currentTime - 100) < 2, `went to ${video.currentTime}`);
  // The viewer can't move along a live program: Go live is the only jump.
  assert.equal(seeks.length, 0);
});

test('Live TV ignores seeking and skipping', async () => {
  const { player, video } = await fixture();
  const start = Date.now() - 100_000;
  liveFixture(player, { start, end: start + 3_600_000 });
  video.currentTime = 95;
  player.seekTo(10);
  player.skip(30);
  assert.equal(video.currentTime, 95);
});

test('Live TV channel switching wraps around and Next means next channel', async () => {
  const { player } = await fixture();
  const start = Date.now();
  const channels = [{ id: 'a', number: 1, name: 'A' }, { id: 'b', number: 2, name: 'B' }, { id: 'c', number: 3, name: 'C' }];
  const tuned = liveFixture(player, { start, end: start + 60_000, channels });
  await player.switchChannel(-1);
  player.live.channelId = 'c';
  await player.playNext();
  assert.deepEqual(tuned, [['c', 0], ['a', 0]]);
});

test('shuffle plays its own order: Next is the next shuffled episode, then nothing', async () => {
  const { player } = await fixture();
  Object.assign(player, {
    queue: { items: [{ id: 1, kind: 'episode' }, { id: 7, kind: 'episode' }], pos: 0, label: 'Shuffle' },
    titleEl: { append() {} }, nextBtn: { classList: classes() },
    loadPlan: async () => {}, setupMediaSession() {},
  });
  await player.start(1, 0);
  assert.equal(player.detail.next.id, 7);
  player.queue.pos = 1;
  await player.start(7, 0);
  assert.equal(player.detail.next, null);
});

test('a queue handed back by a TV, with ids only, goes on in its order', async () => {
  const { player } = await fixture();
  Object.assign(player, {
    queue: { items: [{ id: 1 }, { id: 7 }, { id: 8 }], pos: 0, label: '' },
    titleEl: { append() {} }, nextBtn: { classList: classes() },
    loadPlan: async () => {}, setupMediaSession() {},
  });
  await player.start(1, 0);
  // The title itself, as the server describes it, and not just its id.
  assert.equal(player.detail.next.userData.position, 45);
  assert.equal(player.queue.items.length, 3);
});

test('PgUp / PgDn move between chapters, and PgDn near a chapter start goes to the one before', async () => {
  const f = await fixture();
  const osds = [];
  f.player.root.querySelector = () => null;
  f.player.osd = text => { osds.push(text); return {}; };
  f.player.file = { id: 2, info: { duration: 600, chapters: [
    { start: 300, title: 'Credits' }, { start: 0, title: 'Chapter 1' }, { start: 90, title: '' }, { start: 700, title: 'Past the end' },
  ] } };
  assert.deepEqual(f.player.chapters().map(c => [c.start, c.label, c.named]), [[0, 'Chapter 1', false], [90, 'Chapter 2', false], [300, 'Credits', true]]);
  f.video.currentTime = 10;
  f.player.key(keydown('PageUp'));
  assert.equal(f.video.currentTime, 90);
  f.player.key(keydown('PageUp'));
  assert.equal(f.video.currentTime, 300);
  f.player.key(keydown('PageUp'));
  assert.equal(f.video.currentTime, 300);
  f.video.currentTime = 320; // well into Credits: back to its start
  f.player.key(keydown('PageDown'));
  assert.equal(f.video.currentTime, 300);
  f.player.key(keydown('PageDown')); // at its start: the chapter before
  assert.equal(f.video.currentTime, 90);
  assert.deepEqual(osds, ['Chapter 2', 'Credits', 'Last chapter', 'Credits', 'Chapter 2']);
  f.player.file = { id: 2, info: { duration: 600 } };
  f.player.key(keydown('PageUp'));
  assert.equal(osds.at(-1), 'No chapters');
});

test('a failed audio converter lets the server convert the audio with the same method', async () => {
  const f = await fixture({ method: 'remux' });
  f.player.mode = 'remux';
  f.player.plan.clientAudio = { codec: 'eac3', channels: 2, bitrate: 192 };
  await f.player.fallback('The browser rejected the stream (Browser audio decoding: Decoding audio failed (-1))');
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'remux');
  assert.equal(f.requests[0].caps.clientAudio.length, 0);
  assert.equal(f.player.fallbacks, 0);
});

test('a device that converts audio too slowly hands it to the server after a real stall', async () => {
  const stalled = async ({ speed = 0.8, share = 0.9, count = 1, wait = 3500, started = true } = {}) => {
    const f = await fixture({ method: 'remux' });
    f.player.plan.clientAudio = { codec: 'dts', channels: 6, bitrate: 384 };
    f.player.engine = { retries: 0, stats: () => ({ convert: { speed, share } }), describe: () => '', destroy() {} };
    f.player.statusEl = { dataset: {}, textContent: '' };
    f.player.started = started;
    f.video.paused = false;
    f.player.stalls.count = count - 1;
    await f.advance(500);
    f.video.dispatchEvent(new Event('waiting'));
    await f.advance(wait);
    return f;
  };
  const f = await stalled();
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'auto');
  assert.equal(f.player.fallbacks, 0);
  assert.match(f.toasts[0][0], /converts the audio too slowly/);
  // Only this codec, and for later titles too.
  assert.deepEqual([...f.player.slowAudio], ['dts']);
  // The first moments of a stall say nothing; stalling again does.
  assert.equal((await stalled({ wait: 1000 })).requests.length, 0);
  assert.equal((await stalled({ wait: 1000, count: 2 })).requests.length, 1);
  // Starting takes a moment longer, but not forever.
  assert.equal((await stalled({ started: false, count: 0 })).requests.length, 0);
  assert.equal((await stalled({ started: false, count: 0, wait: 6000 })).requests.length, 1);
  // Fast enough, or waiting for the network instead.
  assert.equal((await stalled({ speed: 3 })).requests.length, 0);
  assert.equal((await stalled({ share: 0.2 })).requests.length, 0);
  assert.equal((await stalled({ speed: 0, share: 0 })).requests.length, 0);
});

test('only the codecs a device was too slow at go to the server', async () => {
  const f = await fixture({ method: 'remux', caps: { mse: true, clientAudio: ['ac3', 'eac3', 'dts'] } });
  f.player.slowAudio.add('dts');
  await f.player.loadPlan(0);
  assert.deepEqual([...f.requests[0].caps.clientAudio], ['ac3', 'eac3']);
});

test("a browser that can't decode the converted AAC lets the server convert the audio, not transcode", async () => {
  // Ladybird with a remux in the browser and E-AC-3 5.1 converted to AAC.
  const f = await fixture({ method: 'remux' });
  f.player.plan.clientRemux = true;
  f.player.plan.clientAudio = { codec: 'eac3', channels: 6, bitrate: 384 };
  f.video.error = { code: 3, message: 'Could not find an audio decoder for codec AAC' };
  await f.player.fallback('remux failed (Could not find an audio decoder for codec AAC)');
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'auto');
  assert.equal(f.requests[0].caps.clientAudio.length, 0);
  assert.equal(f.player.fallbacks, 0);
});

test('a video decode failure keeps converting audio in the browser through to transcode', async () => {
  const f = await fixture({ method: 'remux' });
  f.player.mode = 'remux';
  f.player.plan.clientAudio = { codec: 'eac3', channels: 2, bitrate: 192 };
  await f.player.fallback('remux failed (Decode failed)');
  assert.equal(f.requests[0].mode, 'transcode');
  assert.equal(f.requests[0].caps.clientAudio, undefined);
  // Transcode failing too: the server converts the audio as a last resort.
  await f.player.fallback('transcode failed (Decode failed)');
  assert.equal(f.requests[1].mode, 'transcode');
  assert.equal(f.requests[1].caps.clientAudio.length, 0);
  assert.equal(f.errors.length, 0);
});

test('a failed browser remux lets the server remux with the same method', async () => {
  const f = await fixture({ method: 'remux' });
  f.player.plan.clientRemux = true;
  await f.player.fallback('The browser rejected the stream (Browser remux: Reading the file failed: Invalid data found when processing input)');
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].mode, 'auto');
  assert.equal(f.requests[0].caps.clientRemux.length, 0);
  assert.equal(f.player.fallbacks, 0);
  // The browser refusing the remuxer's output counts too (Chrome's message).
  const g = await fixture({ method: 'remux' });
  g.player.plan.clientRemux = true;
  g.video.error = { code: 3, message: 'CHUNK_DEMUXER_ERROR_APPEND_FAILED: Failed to prepare video sample for decode' };
  await g.player.fallback('remux failed (CHUNK_DEMUXER_ERROR_APPEND_FAILED: Failed to prepare video sample for decode)');
  assert.equal(g.requests[0].caps.clientRemux.length, 0);
  assert.equal(g.requests[0].mode, 'auto');
  // Firefox drops fragments it can't parse; the buffer watchdog sees a gap.
  const h = await fixture({ method: 'remux' });
  h.player.plan.clientRemux = true;
  await h.player.fallback('The browser left an unplayable gap in the video buffer.');
  assert.equal(h.requests[0].caps.clientRemux.length, 0);
  assert.equal(h.requests[0].mode, 'auto');
});

test('a video decode failure on a browser remux still goes to transcode', async () => {
  const f = await fixture({ method: 'remux' });
  f.player.plan.clientRemux = true;
  f.player.plan.clientAudio = { codec: 'eac3', channels: 2, bitrate: 192 };
  f.video.error = { code: 3, message: 'NS_ERROR_DOM_MEDIA_FATAL_ERR (0x806e0005)' };
  await f.player.fallback('remux failed (NS_ERROR_DOM_MEDIA_FATAL_ERR (0x806e0005))');
  assert.equal(f.requests[0].mode, 'transcode');
  assert.equal(f.requests[0].caps.clientRemux, undefined);
  assert.equal(f.requests[0].caps.clientAudio, undefined);
  // The audio converter failing is still the converter's fault, and the
  // remuxer can keep going: only the audio moves to the server.
  const g = await fixture({ method: 'remux' });
  g.player.plan.clientRemux = true;
  g.player.plan.clientAudio = { codec: 'eac3', channels: 2, bitrate: 192 };
  await g.player.fallback('The browser rejected the stream (Browser audio decoding: Decoding audio failed (-1))');
  assert.equal(g.requests[0].caps.clientAudio.length, 0);
  assert.equal(g.requests[0].caps.clientRemux, undefined);
});

test('credits come from detection, then a credits chapter late in the file, else nothing', async () => {
  const f = await fixture();
  f.player.plan.duration = 1400;
  assert.equal(f.player.credits(), null);
  // A chapter named Ending early on is not the credits.
  f.player.file = { id: 2, info: { chapters: [{ start: 0, end: 300, title: 'Ending' }, { start: 300, end: 1300, title: 'Part B' }, { start: 1300, end: 0, title: 'Credits' }] } };
  assert.deepEqual({ ...f.player.credits() }, { kind: 'credits', start: 1300, end: 1400, source: 'chapter' });
  // Words that only contain "ed" or "ending" aren't credits; the short names are.
  const late = (title) => { f.player.file.info.chapters[2].title = title; return f.player.credits()?.start ?? null; };
  for (const t of ['United', 'Betrayed', 'Bending the rules']) assert.equal(late(t), null, t);
  for (const t of ['ED', 'Ending', 'Outro', 'End credits']) assert.equal(late(t), 1300, t);
  f.player.segments = [{ kind: 'intro', start: 10, end: 90 }, { kind: 'credits', start: 1290, end: 1380, source: 'fingerprint' }];
  assert.equal(f.player.credits().start, 1290);
});

test('Skip Credits only shows without an episode up next, and runs to the end card or past the credits', async () => {
  const f = await fixture();
  f.player.plan.duration = 1400;
  f.player.started = true;
  f.player.segments = [{ kind: 'credits', start: 1300, end: 1398 }];
  f.player.detail = { next: { id: 9 } };
  assert.equal(f.player.skippable(1320), null);
  f.player.upNextDismissed = true;
  assert.equal(f.player.skippable(1320).kind, 'credits');
  f.player.detail = {};
  assert.equal(f.player.skippable(1299), null);
  const s = f.player.skippable(1320);
  f.player.skipSegment(s);
  assert.equal(f.video.currentTime, 1399.5); // just short of the end, so 'ended' brings the end card
  // A post-credits scene follows: skip to it.
  f.player.segments = [{ kind: 'credits', start: 1200, end: 1300 }];
  f.player.skipSegment(f.player.skippable(1250));
  assert.equal(f.video.currentTime, 1300);
});

test('auto skip credits jumps once for a film, and plays the next episode without a countdown', async () => {
  const f = await fixture({ prefValues: { autoSkipCredits: true, autoplayNext: true, countdown: 10 } });
  const shown = [];
  Object.assign(f.player.root, { querySelector: () => null, insertBefore: () => shown.push(f.player.skipKind) });
  f.player.plan.duration = 1400;
  f.player.started = true;
  f.player.segments = [{ kind: 'credits', start: 1300, end: 1400 }];
  f.player.detail = {};
  f.video.currentTime = 1310;
  f.player.checkSkip();
  assert.equal(f.video.currentTime, 1399.5);
  assert.deepEqual(f.toasts.at(-1), ['Skipped credits']);
  // Seeking back into the credits doesn't skip them again: the button shows instead.
  f.video.currentTime = 1320;
  f.player.checkSkip();
  assert.equal(f.video.currentTime, 1320);
  assert.deepEqual(shown, ['credits']);

  const g = await fixture({ prefValues: { autoSkipCredits: true, autoplayNext: true, countdown: 10 } });
  let nexts = 0;
  Object.assign(g.player, { detail: { next: { id: 9 } }, playNext() { nexts++; }, closeMenu() {} });
  g.player.plan.duration = 1400;
  g.player.segments = [{ kind: 'credits', start: 1300, end: 1400 }];
  g.video.paused = false;
  g.video.currentTime = 1250;
  const checkUpNext = Object.getPrototypeOf(g.player).checkUpNext;
  checkUpNext.call(g.player);
  assert.equal(nexts, 0);
  g.video.currentTime = 1301;
  checkUpNext.call(g.player);
  assert.equal(nexts, 1);
});

test('video the browser discards after a seek goes to transcode, and the fallback is logged', async () => {
  const f = await fixture({ method: 'remux' });
  f.player.plan.clientRemux = true;
  f.player.plan.clientAudio = { codec: 'eac3', channels: 2, bitrate: 192 };
  f.player.sessionId = 'session';
  f.video.currentTime = 6000;
  await f.player.onStreamError('The browser discarded the video it was sent after 1:40:00', 0, true, false);
  assert.equal(f.requests[0].mode, 'transcode');
  // Not the remuxer's fault: the server remux would copy the same video.
  assert.equal(f.requests[0].caps.clientRemux, undefined);
  const fallback = f.events.find((e) => e.event === 'fallback');
  assert.equal(fallback.sessionId, 'session');
  assert.match(fallback.detail, /^remux \(browser remux, browser audio\) at 6000: The browser discarded the video/);
});

test('discarded video with transcoding off explains what happened instead of the server refusal', async () => {
  const planError = Object.assign(new Error('video must be transcoded (forced transcode) but transcoding is disabled'), { status: 422 });
  const f = await fixture({ method: 'remux', planError });
  await f.player.onStreamError('The browser discarded the video it was sent after 50:13', 0, true, false);
  assert.equal(f.errors.length, 1);
  assert.match(f.errors[0], /only play this video from the beginning/);
  // Other plan failures keep the server's message.
  const g = await fixture({ method: 'remux', planError });
  await g.player.onStreamError('media error 3', 0, true, false);
  assert.match(g.errors[0], /transcoding is disabled/);
});

test('feature modules in player/ are installed as Player methods, like its own', async () => {
  const { player } = await fixture();
  const proto = Object.getPrototypeOf(player);
  for (const name of ['tune', 'goLive', 'switchChannel', 'checkUpNext', 'playNext', 'onMovieEnd', 'checkSkip', 'credits', 'chapters', 'jumpChapter', 'loadTrickplay', 'renderThumb', 'setSubtitleTrack', 'setASS', 'searchSubtitles', 'chooseSubtitle', 'chooseAudio', 'applyFx', 'toggleStats', 'renderStats', 'toggleMenu', 'renderMenu', 'closeMenu']) {
    const desc = Object.getOwnPropertyDescriptor(proto, name);
    assert.equal(typeof desc?.value, 'function', name);
    assert.equal(desc.enumerable, false, name);
  }
  // Own methods stay where they were.
  assert.equal(Object.getOwnPropertyDescriptor(proto, 'seekTo').enumerable, false);
});

test('a delayed admin stop from the previous session cannot stop the next episode', async () => {
  const f = await fixture({ progressError: { status: 410, message: 'stopped' } });
  delete f.player.beat;
  const old = f.player.beat();
  f.player.sessionId = 'next';
  await old;
  assert.ok(!f.player.stopped);
  assert.deepEqual(f.errors, []);
});

test('a delayed heartbeat cannot overwrite a new session’s diagnostics', async () => {
  const f = await fixture();
  delete f.player.beat;
  const old = f.player.beat();
  f.player.sessionId = 'next';
  f.player.serverRate = 123;
  await old;
  assert.equal(f.player.serverRate, 123);
});

test('a decode error awaiting server status cannot replan a replacement source', async () => {
  const wait = gate();
  const f = await fixture({ progressGate: wait.promise });
  delete f.player.beat;
  f.video.error = { code: 3, message: 'decode failed' };
  const handling = f.player.onVideoError();
  f.player.plan = { ...f.player.plan, method: 'remux' };
  f.player.teardown();
  wait.release();
  await handling;
  assert.equal(f.requests.length, 0);
});

test('switching titles invalidates a plan still loading for the previous one', async () => {
  const wait = gate();
  const f = await fixture({ apiGate: wait.promise });
  f.player.rail = { querySelectorAll: () => [] };
  const old = f.player.loadPlan(0, { mode: 'remux' });
  f.player.resetForNext();
  wait.release();
  assert.equal(await old, false);
  assert.equal(f.player.sessionId, null);
});

test('a detached stream cannot report an error or event against a replacement', async () => {
  const f = await fixture({ method: 'remux' });
  await f.player.attach(0);
  const old = f.player.engine.options;
  await f.player.attach(12);
  const before = f.events.length;
  old.onEvent('waiting', 'previous stream');
  await old.onError('previous stream stopped', 410);
  assert.equal(f.events.length, before);
  assert.ok(!f.player.stopped);
  assert.deepEqual(f.errors, []);
});

test('a native pause while a replacement plan is pending survives attach', async () => {
  let release;
  const f = await fixture({ apiGate: new Promise(resolve => { release = resolve; }) });
  f.video.playable = true;
  await f.player.attach(0);
  const pending = f.player.replan({ mode: 'remux' });
  f.video.pause();
  release();
  await pending;
  assert.equal(f.video.playCalls, 1);
  assert.ok(f.video.paused);
  await f.video.play();
  assert.equal(f.video.paused, false);
});

test('video details report fractional source fps once, independent of speed', async () => {
  const { player, stream } = await hdrFixture();
  player.video.playbackRate = 1.5;
  for (const fps of [23.976, 24, undefined]) {
    stream.frameRate = fps;
    const output = JSON.stringify(player.statsModel({ bufferAhead: 20, bufferSeconds: 0, bufferEvents: 0, droppedFrames: 2, totalFrames: 100 }));
    assert.equal(output.split(' fps').length - 1, fps ? 1 : 0);
    if (fps) assert.ok(output.includes(fps + ' fps'));
    assert.match(output, /1.5x/);
    assert.match(output, /Dropped/);
    assert.doesNotMatch(output, /judder|Motion|pulldown|Cadence| Hz/i);
  }
});

async function episodeFixture(fetchImpl, options = {}) {
  const f = await fixture({ fetchImpl, prefValues: { autoplayNext: true, subMode: 'always', subLang: 'eng' }, ...options });
  Object.assign(f.player, { detail: { next: { id: 7, kind: 'episode' } }, started: true,
    renderTitle() {}, nextBtn: { classList: classes() }, setupMediaSession() {}, closeMenu() {},
    rail: { querySelectorAll: () => [] } });
  Object.assign(f.video, { currentTime: 60, paused: false, readyState: 4, playable: true });
  f.player.plan.duration = 100;
  f.video.addEventListener('play', () => { f.video.currentTime = f.player.startPosition; });
  return f;
}

function episodeResponse(id = 7) {
  return { ok: true, json: async () => ({ item: { id, kind: 'episode', userData: { position: 32 } },
    files: [{ id: 2, mtime: 99, info: {}, subtitles: [{ index: 3, language: 'eng', textSub: true }] }] }) };
}

test('prepare only resolved episode details, then recheck tracks and resume at autoplay', async () => {
  const paths = [];
  const f = await episodeFixture(async (path, opts) => { paths.push([path, opts.priority]); return episodeResponse(); });
  delete f.player.checkUpNext;
  f.player.checkUpNext();
  await f.flush();
  f.player.checkUpNext();
  assert.deepEqual(paths, [['/api/items/7', 'low']]);
  assert.equal(f.requests.length, 0);
  f.prefValues.subMode = 'off';
  await f.player.playNext(true);
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].preparedMtime, 99);
  assert.equal(f.requests[0].start, 32);
  assert.equal(f.requests[0].subtitle, -1);
  assert.equal(f.player.startup.result.entry, 'autoplay');
});

test('manual Next never waits for pending preparation and ignores its late result', async () => {
  let resolve, signal;
  const f = await episodeFixture((_, opts) => { signal = opts.signal; return new Promise(r => { resolve = r; }); });
  const pending = f.player.prepareNext(f.player.detail.next, 80);
  await f.player.playNext();
  assert.ok(signal.aborted);
  resolve(episodeResponse());
  await pending;
  assert.equal(f.player.prepared, null);
  assert.equal(f.requests[0].start, 45);
  assert.equal(f.player.startup.result.entry, 'next');
});

test('no preparation without autoplay, on a struggling stream, or after dismissal', async () => {
  let n = 0;
  const f = await episodeFixture(async () => { n++; return episodeResponse(); });
  const prepare = () => f.player.prepareNext(f.player.detail.next, 80);
  f.prefValues.autoplayNext = false;
  await prepare();
  f.prefValues.autoplayNext = true;
  f.video.readyState = 2;
  await prepare();
  f.video.readyState = 4;
  f.player.cancelUpNext(true);
  await prepare();
  assert.equal(n, 0);
});

test('a changed resume point reloads details once on handoff', async () => {
  const f = await episodeFixture(async () => episodeResponse(), { apiFailures: [409] });
  await f.player.prepareNext(f.player.detail.next, 80);
  await f.player.playNext(true);
  assert.deepEqual(f.requests.map(r => r.start), [32, 45]);
  assert.deepEqual(f.errors, []);
});

test('prepared transition removes one 180 ms round trip before playback', async () => {
  for (const prepared of [false, true]) {
    const f = await episodeFixture(async () => episodeResponse(), { latency: 180 });
    if (prepared) await f.player.prepareNext(f.player.detail.next, 80);
    assert.equal(f.player.stalls.count, 0);
    await f.player.playNext(true);
    assert.deepEqual(f.errors, []);
    assert.equal(f.player.startup.result.details, prepared ? 0 : 180);
    assert.equal(f.player.startup.result.frame, prepared ? 180 : 360);
    assert.equal(f.requests.length, 1);
  }
});

test('Media Session pause during MSE open survives the delayed attach with effects enabled', async () => {
  const g = gate();
  const f = await fixture({ method: 'remux', openGate: g.promise });
  const actions = {};
  f.navigator.mediaSession = { setActionHandler(name, fn) { actions[name] = fn; } };
  f.player.fx.active = f.player.fx.routed = true;
  f.player.detail = {};
  f.player.setupMediaSession();
  const pending = f.player.attach(0);
  actions.pause();
  g.release();
  await pending;
  assert.equal(f.video.playCalls, 0);
  await actions.play();
  assert.equal(f.video.playCalls, 1);
  assert.equal(f.video.paused, false);
});

test('Live TV and copied stats lose stale fps on switching to audio only', async () => {
  const { player, navigator } = await hdrFixture();
  player.live = { stream: true };
  player.video.playbackRate = 1.25;
  const cs = { bufferAhead: 20, bufferSeconds: 0, bufferEvents: 0, droppedFrames: 2, totalFrames: 100 };
  player.streamInfo = { video: 'h264', fps: 23.976 };
  const model = () => JSON.stringify(player.statsModel(cs));
  assert.match(model(), /23\.976 fps/);
  assert.match(model(), /1\.25×/);
  player.streamInfo = { audio: 'aac' };
  assert.doesNotMatch(model(), / fps|judder|pulldown|Motion| Hz/i);
  assert.match(model(), /Stalls/);
  player.titleEl = { children: [] };
  player.clientStats = () => cs;
  let copied;
  navigator.clipboard = { writeText: text => { copied = text; } };
  await player.copyStats();
  assert.match(copied, /audio only/);
  assert.doesNotMatch(copied, / fps|judder|pulldown|Motion| Hz/i);
});

test('a system pause at the end cannot be undone by autoplay', async () => {
  const f = await episodeFixture(null);
  f.player.systemPaused = true;
  let finished = false;
  f.player.onMovieEnd = () => { finished = true; };
  f.player.onEnded();
  assert.ok(finished);
  await f.player.playNext(true);
  assert.equal(f.requests.length, 0);
  await f.player.playNext();
  assert.equal(f.requests.length, 1, 'the viewer can still choose Next');
});

test('preparation follows playlist order before credits and drops late, expired or cancelled data', async () => {
  const g = gate();
  const paths = [];
  const f = await episodeFixture(async path => {
    paths.push(path);
    if (path.endsWith('/7')) await g.promise;
    return episodeResponse(Number(path.split('/').pop()));
  });
  const next = id => ({ id, kind: 'episode' });
  const p = f.player;
  p.segments = [{ kind: 'credits', start: 80, end: 100 }];
  const first = p.prepareNext(next(7), p.credits().start);
  await p.prepareNext(next(4), 80);
  g.release();
  await first;
  assert.equal(p.readyNext(4).detail.item.id, 4);
  assert.equal(p.readyNext(7), undefined);
  p.prepared.expires = 0;
  assert.equal(p.readyNext(4), undefined);
  await p.prepareNext(next(3), 80);
  f.video.dispatchEvent(new Event('seeking'));
  assert.equal(p.readyNext(3), undefined);
  await p.prepareNext(next(3), 80);
  await p.prepareNext({ id: 8, kind: 'movie' }, 80);
  await p.prepareNext(null, 80);
  f.navigator.connection = { saveData: true };
  await p.prepareNext(next(2), 80);
  assert.deepEqual(paths, ['/api/items/7', '/api/items/4', '/api/items/3']);
  assert.equal(f.requests.length, 0);
});

// Moving to a TV: the page plays on until the TV does.
const tvStub = (states) => ({ refreshed: 0, sent: [], stops: 0,
  async send(to, body) { this.sent.push(body); return true; },
  async api(path) {
    if (path.endsWith('/control')) { this.stops++; return {}; }
    const s = states.length > 1 ? states.shift() : states[0];
    return { playing: s ? [{ screen: { id: 'tv1' }, ...s }] : [] };
  } });
async function moving(states, options = {}) {
  const tv = tvStub(states), prefValues = {};
  const f = await fixture({ tv, prefValues, ...options });
  Object.assign(f.player, { paintTv: (say = '') => f.said.push(say), newSession() { f.released = true; }, root: {}, started: true });
  f.said = [];
  f.closed = 0;
  f.player.close = () => { f.closed++; f.player.closed = true; };
  f.video.paused = false;
  f.video.currentTime = 612;
  return { ...f, f, tv, prefValues };
}
const den = { id: 'tv1', name: 'Den' };

test('moving to a TV closes the player once the TV plays, and remembers the TV', async () => {
  const { player, f, tv, prefValues } = await moving([{ state: 'playing' }]);
  await player.moveTo(den);
  assert.equal(tv.sent[0].start, 612);
  assert.equal(tv.sent[0].paused, false);
  assert.equal(f.closed, 1);
  assert.equal(tv.refreshed, 1);
  assert.equal(tv.stops, 0);
  assert.equal(prefValues.lastTv.name, 'Den');
});

test('a TV gets what is left of a shuffle, and autoplay as it is set', async () => {
  const { player, tv } = await moving([{ state: 'playing' }], { prefValues: { autoplayNext: true } });
  player.queue = { items: [{ id: 3 }, { id: 9 }, { id: 4 }, { id: 7 }], pos: 1, label: 'Shuffle' };
  await player.moveTo(den);
  assert.deepEqual([...tv.sent[0].queue], [4, 7]);
  assert.equal(tv.sent[0].autoplay, true);
});

test('the last of a shuffle leaves nothing to follow; without one the TV decides', async () => {
  const last = await moving([{ state: 'playing' }]);
  last.player.queue = { items: [{ id: 3 }], pos: 0, label: 'Shuffle' };
  await last.player.moveTo(den);
  assert.deepEqual([...last.tv.sent[0].queue], []);
  const alone = await moving([{ state: 'playing' }]);
  await alone.player.moveTo(den);
  assert.equal(alone.tv.sent[0].queue, undefined);
});

test('a TV that fails leaves the player as it was', async () => {
  const { player, f, tv, toasts, video, requests, prefValues } = await moving([{ state: 'failed', error: 'Den couldn’t play this' }]);
  await player.moveTo(den);
  assert.equal(f.closed, 0);
  assert.equal(video.paused, false);
  assert.equal(requests.length, 0);
  assert.equal(tv.stops, 1, 'the failure is taken off the remote');
  assert.match(toasts[0][0], /couldn’t play/);
  assert.equal(prefValues.lastTv, undefined);
  assert.equal(player.moving, null);
});

test('moving to a TV frees a transcode first, and takes it back if the TV fails', async () => {
  const { player, f, requests } = await moving([null], { method: 'transcode' });
  player.plan = { ...player.plan, method: 'transcode' };
  player.teardown = player.discardNext = () => {};
  await player.moveTo(den);
  assert.equal(f.released, true);
  assert.equal(requests.length, 1);
  assert.equal(requests[0].start, 612);
});

test('calling it off before the TV got the title stops it there afterwards', async () => {
  const { player, tv, f } = await moving([{ state: 'starting' }]);
  let go;
  tv.send = () => new Promise((r) => { go = () => r(true); });
  const done = player.moveTo(den);
  await new Promise((r) => setTimeout(r));
  player.stayHere();
  assert.equal(tv.stops, 0);
  go();
  await done;
  assert.equal(tv.stops, 1);
  assert.equal(f.closed, 0);
});
