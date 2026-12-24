// MseEngine plays a server-side remux/transcode (fragmented MP4 over one
// HTTP response) through Media Source Extensions, or the same stream from
// the browser's own remuxer (client-remux.js).
//
// The server keeps the source file's timestamps (ffmpeg -copyts), so the
// video element's timeline is the file's timeline: seeking to an unbuffered
// point just restarts the stream there. Buffering is bounded by `forward`
// seconds: once enough is buffered we stop reading, TCP backpressure stalls
// ffmpeg on the server, and it costs nothing until playback catches up.

import { mediaSourceClass } from './caps.js';
import { AudioWorker, AudioConverter, SpeedMeter } from './client-audio.js';
import { RemuxWorker, RemuxStream } from './client-remux.js';
import { streamError } from './stream-error.js';
import { PpsFix, needsPpsFix } from './h264-pps.js';

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Automatic buffering: fill whatever the browser will hold (Chrome's quota is
// ~150 MB), up to this many seconds.
const AUTO_AHEAD = 1200;
const APPEND_BATCH_BYTES = 1 << 20;
// A stream that has appended this much without anything buffered where it
// started is being thrown away by the browser. Firefox on macOS only
// treats HEVC IDR frames as keyframes (MP4Demuxer, because VideoToolbox can
// fail on a CRA as the first frame after a seek), and open-GOP encodes have
// an IDR only at 0:00, so a seek into one never plays and would read the
// whole file.
const DISCARD_BYTES = 32 << 20;
// A complete stream of at least this much carried media, not only headers.
const TAIL_BYTES = 16 << 10;

// m:ss or h:mm:ss, for log lines.
export const clock = (t) => {
  t = Math.max(0, Math.floor(t || 0));
  const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = String(t % 60).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
};

export class MseEngine {
  constructor(video, plan, opts) {
    this.video = video;
    this.url = plan.url;
    this.mime = plan.mime;
    this.duration = plan.duration;
    this.offset = -(plan.startTime || 0);
    // The server copied audio the browser can't play; convert it here.
    this.clientAudio = plan.clientAudio || null;
    this.meter = this.clientAudio ? new SpeedMeter() : null;
    // The browser remuxes the original file itself (client-remux.js).
    this.clientRemux = plan.clientRemux ? { url: plan.url, audio: plan.audio, fragMs: plan.fragmentMs } : null;
    // onEvent(event, detail) reports what the engine does for the server log.
    this.opts = { forward: 0, back: 30, onError: () => {}, onEnded: () => {}, onEvent: () => {}, ...opts };
    this.gen = 0;
    this.ctrl = null;
    this.bytes = 0;
    this.bandwidth = 0; // bits/s while actually downloading
    this.restarts = -1;
    this.retries = 0;
    this.stalls = 0; // consecutive resumes that added nothing
    this.resumeAfter = 0;
    this.silence = false; // see finishTail
    this.streamFrom = 0;
    this.fetching = false;
    this.ended = false;
    this.eos = false;
    this.destroyed = false;
    this.throttled = false;
    this.onSeeking = this.onSeeking.bind(this);
    this.onIdle = this.onIdle.bind(this);
    this.seekTimer = null;
  }

  async open(start) {
    const MS = mediaSourceClass();
    this.ms = new MS();
    if (window.ManagedMediaSource && MS === window.ManagedMediaSource) this.video.disableRemotePlayback = true;
    this.objUrl = URL.createObjectURL(this.ms);
    const opened = new Promise((res) => this.ms.addEventListener('sourceopen', res, { once: true }));
    this.video.src = this.objUrl;
    await opened;
    if (this.destroyed) return;
    if (this.clientAudio) this.audioWorker = new AudioWorker();
    if (this.clientRemux) this.remuxWorker = new RemuxWorker(this.clientRemux);
    this.sb = this.ms.addSourceBuffer(this.mime);
    this.sb.mode = 'segments';
    try { this.ms.duration = this.duration; } catch {}
    this.sb.timestampOffset = this.offset;
    this.video.addEventListener('seeking', this.onSeeking);
    if (this.meter) {
      this.video.addEventListener('pause', this.onIdle);
      document.addEventListener('visibilitychange', this.onIdle);
    }
    this.timer = setInterval(() => this.tick(), 500);
    this.load(start, false);
    if (start > 0) this.video.currentTime = start;
  }

  destroy() {
    this.destroyed = true;
    this.gen++;
    if (this.ctrl) this.ctrl.abort();
    clearInterval(this.timer);
    clearTimeout(this.seekTimer);
    this.conv?.cancel();
    this.audioWorker?.terminate();
    this.remuxStream?.cancel();
    this.remuxWorker?.terminate();
    this.video.removeEventListener('seeking', this.onSeeking);
    if (this.meter) {
      this.video.removeEventListener('pause', this.onIdle);
      document.removeEventListener('visibilitychange', this.onIdle);
    }
    try { if (this.ms && this.ms.readyState === 'open') this.ms.endOfStream(); } catch {}
    if (this.objUrl) URL.revokeObjectURL(this.objUrl);
  }

  // Browsers slow a background tab's work down and phones a paused one's:
  // what's being converted then says nothing about the device.
  onIdle() { this.meter.skip(); }

  // A piece of audio was converted. That's progress too: a slow device
  // isn't a connection that went silent.
  converted(seconds, ms) {
    if (this.video.paused || document.hidden) this.meter.skip();
    this.meter.add(seconds, ms);
    this.lastData = performance.now();
  }

  // ---------- buffer helpers ----------

  ranges() {
    const out = [];
    try {
      const b = this.sb ? this.sb.buffered : null;
      if (b) for (let i = 0; i < b.length; i++) out.push([b.start(i), b.end(i)]);
    } catch {}
    return out;
  }

  // Seconds buffered contiguously ahead of the playhead.
  ahead(t = this.video.currentTime) {
    for (const [s, e] of this.ranges()) {
      if (s - 1 <= t && t <= e) return e - t;
      if (s > t && s - t < 3) return e - t; // just started a new stream here
    }
    return 0;
  }

  bufferedEnd() {
    const t = this.video.currentTime;
    for (const [s, e] of this.ranges()) if (s - 1 <= t && t <= e + 0.5) return e;
    return t;
  }

  // End of the buffered range the running stream is writing into.
  producingEnd() {
    let end = this.streamFrom;
    for (const [s, e] of this.ranges()) {
      if (s <= this.streamFrom + 5 && e >= this.streamFrom - 1) end = Math.max(end, e);
    }
    return end;
  }

  whenIdle() {
    if (!this.sb || !this.sb.updating) return Promise.resolve();
    return new Promise((res) => {
      const done = () => { this.sb.removeEventListener('updateend', done); this.sb.removeEventListener('error', done); res(undefined); };
      this.sb.addEventListener('updateend', done);
      this.sb.addEventListener('error', done);
    });
  }

  async remove(start, end) {
    if (!this.sb || end <= start) return;
    await this.whenIdle();
    try {
      if (this.ms.readyState === 'closed') return;
      this.sb.remove(start, end);
      await this.whenIdle();
    } catch {}
  }

  async evict(aggressive) {
    // remove() on an ended MediaSource reopens it, and then the video never
    // fires 'ended'. Nothing more is appended after end of stream anyway; a
    // seek outside the buffer goes through load(), which clears eos.
    if (this.eos) return;
    const t = this.video.currentTime;
    const gen = this.gen;
    // Removal extends to the next video keyframe. A tiny back buffer can
    // therefore delete the playhead itself, especially with copied video.
    const back = Math.max(10, this.evictionBack || 0, aggressive ? 10 : this.opts.back);
    const hadPlayhead = this.ranges().some(([s, e]) => s <= t && t < e);
    const r = this.ranges();
    if (r.length && r[0][0] < t - back - 1) await this.remove(0, t - back);
    if (gen !== this.gen || this.destroyed) return;
    if (hadPlayhead && !this.ranges().some(([s, e]) => s <= this.video.currentTime && this.video.currentTime < e)) {
      // Very long GOPs can cross even the safety margin. Retain more of
      // the preceding range on the next attempt so the same removal can't
      // cause a refetch loop, then refill at the playhead without skipping.
      this.evictionBack = Math.max(back * 2, t - r[0][0] + 1);
      this.load(this.video.currentTime, false);
      return;
    }
    if (aggressive) {
      // Also drop stale data far ahead that isn't contiguous with the playhead.
      for (const [s, e] of r) if (s > t + 5 && s > this.bufferedEnd() + 1) await this.remove(s, e);
    }
  }

  // Effective forward target: the user's setting (0 = automatic), capped by
  // what the browser's MSE memory quota turned out to hold.
  wanted() { return this.opts.forward > 0 ? this.opts.forward : AUTO_AHEAD; }

  target() { return Math.min(this.wanted(), this.quotaAhead || Infinity); }

  async append(data, gen) {
    let quotaSince = 0, quotaTime = this.video.currentTime;
    for (;;) {
      if (gen !== this.gen || this.destroyed) return false;
      await this.whenIdle();
      if (gen !== this.gen) return false;
      try {
        if (this.ms.readyState === 'closed') return false;
        this.sb.appendBuffer(data);
        await this.whenIdle();
        return gen === this.gen && !this.destroyed;
      } catch (e) {
        if (e.name !== 'QuotaExceededError') throw e;
        // The SourceBuffer is full (Chrome allows ~150 MB). Drop what's
        // behind the playhead, remember how much fits, and wait for
        // playback to make room. A starving, stuck buffer needs a new
        // playback pipeline instead of waiting forever.
        await this.evict(true);
        if (gen !== this.gen || this.destroyed) return false;
        const ahead = this.ahead();
        const now = performance.now();
        if (this.video.paused || ahead >= 5 || this.video.currentTime !== quotaTime) quotaSince = 0;
        else {
          if (!quotaSince) quotaSince = now;
          if (now - quotaSince >= 15000) throw new DOMException('Buffer quota prevented playback from continuing', 'QuotaStallError');
        }
        quotaTime = this.video.currentTime;
        if (ahead > 10) this.quotaAhead = Math.max(10, Math.floor(ahead * 0.85));
        this.throttled = true;
        await sleep(500);
      }
    }
  }

  // ---------- streaming ----------

  // load (re)starts the server stream at time t. With keep=false the current
  // buffer is dropped (a seek elsewhere); with keep=true it's a resume.
  async load(t, keep) {
    const gen = ++this.gen;
    this.restarts++;
    if (this.ctrl) this.ctrl.abort();
    const ctrl = new AbortController();
    this.ctrl = ctrl;
    this.ended = false;
    this.eos = false;
    this.fetching = true;
    this.bufferFailed = false;
    this.gapSince = 0;
    this.throttled = false;
    this.lastData = performance.now();
    this.syncFrom = keep ? t : null;
    this.driftSamples = 0;
    this.streamFrom = t;
    this.streamBytes = 0;
    this.streamBuffered = false;
    this.conv?.cancel();
    const conv = this.conv = this.clientAudio ? new AudioConverter(this.audioWorker, this.clientAudio, (seconds, ms) => {
      if (gen === this.gen) this.converted(seconds, ms);
    }) : null;
    if (!keep) { this.stalls = 0; this.resumeAfter = 0; this.silence = false; }
    await this.whenIdle();
    if (gen !== this.gen) return;
    try { if (this.ms.readyState === 'open') this.sb.abort(); } catch {}
    if (!keep) await this.remove(0, Infinity);
    if (gen !== this.gen) return;
    try { this.sb.timestampOffset = this.offset; } catch {}

    let reader;
    this.remuxStream?.cancel();
    if (this.remuxWorker) {
      reader = this.remuxStream = new RemuxStream(this.remuxWorker, Math.max(0, t));
    } else {
      let res;
      try {
        res = await fetch(`${this.url}&t=${Math.max(0, t).toFixed(3)}${this.silence ? '&silence=1' : ''}`, { signal: ctrl.signal, credentials: 'same-origin', cache: 'no-store' });
      } catch (e) {
        if (gen === this.gen && !ctrl.signal.aborted && e.name !== 'AbortError') this.networkError(gen, e);
        return;
      }
      if (!res.ok) {
        const { msg, serverError } = streamError(res.status, await res.text().catch(() => ''));
        if (gen !== this.gen || ctrl.signal.aborted) return;
        this.httpError(gen, res.status, msg, serverError);
        return;
      }
      // The server found the audio over by itself.
      if (res.headers?.get('X-Lex-Silence')) this.silence = true;
      reader = res.body.getReader();
    }
    const fix = needsPpsFix(this.mime) ? new PpsFix() : null;
    const append = async (seg) => {
      const data = fix ? fix.push(seg) : seg;
      return fix && !data.byteLength ? gen === this.gen : this.append(data, gen);
    };
    let pending = [], pendingBytes = 0, lastFlush = performance.now();
    const flush = async () => {
      if (!pendingBytes) return true;
      const buf = new Uint8Array(pendingBytes);
      let off = 0;
      for (const c of pending) { buf.set(c, off); off += c.byteLength; }
      pending = []; pendingBytes = 0; lastFlush = performance.now();
      const before = this.producingEnd();
      let ok = true;
      for (const seg of conv ? await conv.push(buf) : [buf]) if (!(ok = await append(seg))) break;
      // Processing queued bytes is progress even if no new read is needed.
      if (ok) {
        this.lastData = performance.now();
        this.streamBytes += buf.byteLength;
        // Anything buffered past where the stream started came from it (a
        // seek clears the buffer first). Sticky: eviction later removes
        // the stream's start once playback has moved on.
        this.streamBuffered ||= this.ranges().some(([, e]) => e > this.streamFrom + 1);
      }
      // Accepted init headers (or duplicate frames) are not recovery.
      if (ok && this.producingEnd() > Math.max(before, this.video.currentTime) + 0.1) this.retries = 0;
      return ok;
    };
    const waitForSpace = async () => {
      let waited = false;
      while (gen === this.gen && this.ahead() > this.target()) {
        if (pendingBytes && !(await flush())) return false;
        this.throttled = true;
        if (!this.throttledSince) this.throttledSince = performance.now();
        waited = true;
        await sleep(300);
      }
      // Intentional backpressure (including quota waits) is not network
      // silence. Start the watchdog clock when we resume processing.
      if (gen !== this.gen) return false;
      if (waited || this.throttled) this.lastData = performance.now();
      this.throttled = false;
      return true;
    };
    try {
      reading: while (gen === this.gen) {
        if (!(await waitForSpace())) break;
        const t0 = performance.now();
        const r = await reader.read();
        this.lastData = performance.now();
        if (r.done) {
          if (await flush() && conv) for (const seg of await conv.end()) if (!(await append(seg))) break;
          const rest = fix?.end();
          if (rest?.byteLength) await this.append(rest, gen);
          if (gen === this.gen) this.streamDone(gen);
          break;
        }
        const n = r.value.byteLength;
        if (n && gen === this.gen && this.opts.onFirstBytes) {
          this.opts.onFirstBytes();
          this.opts.onFirstBytes = null;
        }
        this.bytes += n;
        this.measure(n, performance.now() - t0);
        // Firefox can return hundreds of MB in one read after we pause
        // downloading. One append may then exceed the entire MSE quota,
        // even with an empty buffer. Split it and apply backpressure between
        // batches; SourceBuffer accepts partial MP4 boxes across appends.
        for (let offset = 0; offset < n;) {
          if (!(await waitForSpace())) break reading;
          const size = Math.min(APPEND_BATCH_BYTES - pendingBytes, n - offset);
          pending.push(r.value.subarray(offset, offset + size));
          pendingBytes += size;
          offset += size;
          if (pendingBytes >= APPEND_BATCH_BYTES || performance.now() - lastFlush > 250 || this.ahead() < 3) {
            if (!(await flush())) break reading;
          }
        }
      }
    } catch (e) {
      if (gen === this.gen && !ctrl.signal.aborted && e.name !== 'AbortError') {
        if (e.status > 0) {
          // The remuxer's range request failed.
          this.httpError(gen, e.status, e.message, e.serverError);
        } else if (e.name === 'QuotaStallError') {
          this.bufferError('The video buffer stopped accepting frames.');
        } else if (e.name === 'InvalidStateError' || e.name === 'NotSupportedError') {
          this.fetching = false;
          this.opts.onError(`The browser rejected the stream (${e.message}).`, 0, true);
        } else {
          this.networkError(gen, e);
        }
      }
    } finally {
      reader.cancel().catch(() => {});
      // However the loop ended, a stream that didn't reach the end must be
      // resumable: tick() restarts it from the buffered end.
      if (gen === this.gen && this.fetching) {
        this.fetching = false;
        this.ended = true;
        this.stopped(gen);
      }
    }
  }

  httpError(gen, status, msg, serverError) {
    // Lex's own 503 explains the transcode limit; it isn't an outage.
    if ([502, 504].includes(status) || (status === 503 && !serverError)) this.networkError(gen, new Error(msg));
    else { this.fetching = false; this.opts.onError(msg, status); }
  }

  // Throughput over wall-clock windows (≥1 s) of active downloading, so
  // bytes already queued in the browser don't read as absurd speeds.
  measure(n, _) {
    const now = performance.now();
    if (!this.win) this.win = { start: now, bytes: 0, idle: 0 };
    const w = this.win;
    w.bytes += n;
    if (this.throttledSince) { w.idle += now - this.throttledSince; this.throttledSince = 0; }
    const span = now - w.start - w.idle;
    if (now - w.start >= 1000 && span > 200) {
      const inst = (w.bytes * 8) / (span / 1000);
      this.bandwidth = this.bandwidth ? this.bandwidth * 0.7 + inst * 0.3 : inst;
      this.win = { start: now, bytes: 0, idle: 0 };
    }
  }

  streamDone(gen) {
    this.fetching = false;
    this.ended = true;
    const end = this.bufferedEnd();
    // Silence lasts to the end of the picture (a transcode): that's all.
    if (this.duration && (end >= this.duration - 2 || (this.silence && this.streamBuffered))) this.finish(gen);
    // Otherwise the stream stopped early; tick() resumes it when needed.
    else if (!this.finishTail()) this.stopped(gen);
  }

  // The audio can end before the picture (under the credits). Only what
  // both tracks have counts as buffered, so a stream from past the audio's
  // end buffers nothing, however much video it brings. Ending the
  // MediaSource stretches the shorter track to the end, which is where the
  // picture ends: before the stated duration in a cut-off file. If that
  // adds nothing past the stream's start, it did stop early: reopen.
  finishTail() {
    if (this.streamBuffered || this.streamBytes < TAIL_BYTES || !this.duration) return false;
    if (this.sb.updating || this.ms.readyState !== 'open') return false;
    // Browsers play no picture beside an audio track without a single
    // packet. The browser's remuxer adds one; the server does when asked.
    if (!this.silence && !this.remuxWorker && !this.conv?.config) {
      this.silence = true;
      this.load(this.streamFrom, true);
      return true;
    }
    try { this.ms.endOfStream(); } catch { return false; }
    const end = this.bufferedEnd();
    if (this.ahead() > 0 && (end > this.streamFrom + 1 || end >= this.duration - 2)) {
      this.eos = true;
      return true;
    }
    // remove() reopens it, and past the end there's nothing to remove.
    try { this.sb.remove(this.ms.duration, Infinity); } catch {}
    return false;
  }

  // A stream stopped before the end. If it added nothing past where it
  // started (a truncated or still-downloading file whose probed duration is
  // too long, ffmpeg failing at a damaged spot), back off before tick()
  // resumes it, and after a few such attempts treat what's buffered as the
  // whole file so the video still fires `ended`.
  stopped(gen) {
    if (this.producingEnd() > this.streamFrom + 1) {
      this.stalls = 0;
      this.resumeAfter = 0;
      return;
    }
    this.stalls++;
    if (this.stalls >= 3) {
      if (this.ranges().length) this.finish(gen);
      else { this.resumeAfter = Infinity; this.opts.onError('The stream ended without any playable media.', 0); }
      return;
    }
    this.resumeAfter = performance.now() + 1000 * 2 ** this.stalls;
  }

  finish(gen) {
    this.eos = true;
    this.whenIdle().then(() => {
      if (gen !== this.gen) return;
      try { if (this.ms.readyState === 'open') this.ms.endOfStream(); } catch {}
    });
  }

  networkError(gen, e) {
    // The retry scheduled below owns the resume; leaving `ended` unset keeps
    // tick() from racing it and skipping the backoff.
    this.fetching = false;
    this.retries++;
    if (this.retries > 6) {
      this.opts.onError('Lost connection to the server while streaming.', 0);
      return;
    }
    const at = this.bufferedEnd();
    this.opts.onEvent('retry', `${e.message || e} — retry ${this.retries}/6 from ${clock(at)}`);
    setTimeout(() => { if (gen === this.gen && !this.destroyed) this.load(at, true); }, Math.min(8000, 1000 * this.retries));
  }

  onSeeking() {
    if (this.destroyed) return;
    const t = this.video.currentTime;
    for (const [s, e] of this.ranges()) if (s - 0.3 <= t && t < e - 0.5) return;
    // The running stream is about to reach this point: just wait.
    if (this.fetching && t >= this.streamFrom - 0.5 && t < this.producingEnd() + 8) return;
    clearTimeout(this.seekTimer);
    this.seekTimer = setTimeout(() => {
      const to = this.video.currentTime;
      this.opts.onEvent('seek', `to ${clock(to)} outside the buffer ${this.describe()} — restarting the stream`);
      this.load(to, false);
    }, 150);
  }

  // The buffered ranges and stream state, for log lines.
  describe() {
    const r = this.ranges().map(([s, e]) => `${clock(s)}-${clock(e)}`).join(' ');
    const file = this.remuxWorker ? `, ${((this.remuxWorker.fetched || 0) / 1048576).toFixed(0)} MB of the file read` : '';
    return `[${r || 'empty'}] (stream from ${clock(this.streamFrom)}, ${(this.streamBytes / 1048576).toFixed(0)} MB appended${file})`;
  }

  // A stream the browser won't keep playing. rebuild: worth one fresh
  // pipeline with the same method first; otherwise the player falls back.
  bufferError(message, rebuild = true) {
    if (this.bufferFailed || this.destroyed) return;
    this.bufferFailed = true;
    this.opts.onEvent(rebuild ? 'buffer' : 'discarded', `${message} ${this.describe()}`);
    this.gen++;
    this.ctrl?.abort();
    this.remuxStream?.cancel();
    this.fetching = false;
    this.ended = false;
    this.opts.onError(message, 0, true, rebuild);
  }

  // A resumed stream can start with video from the preceding keyframe.
  // Sample only around the join. Frame timestamps measure presentation
  // against the media clock, not latency at the audio output device.
  checkSync() {
    const v = this.video;
    if (this.syncFrom == null || !v.requestVideoFrameCallback) return;
    if (v.currentTime > this.syncFrom + 30) { this.syncFrom = null; return; }
    const playing = () => !v.paused && !v.seeking && v.readyState >= 3 &&
      v.playbackRate === 1 && v.currentTime >= this.syncFrom && !document.hidden;
    if (!playing()) { this.driftSamples = 0; return; }
    const gen = this.gen;
    if (this.sampleGeneration === gen) return;
    this.sampleGeneration = gen;
    v.requestVideoFrameCallback((now, frame) => {
      if (gen !== this.gen || this.destroyed) return;
      this.sampleGeneration = null;
      // A delayed callback can make a correctly timed frame look late.
      if (this.syncFrom == null || !playing() || Math.abs(now - frame.expectedDisplayTime) > 100) {
        this.driftSamples = 0;
        return;
      }
      const drift = frame.mediaTime - v.currentTime;
      this.driftSamples = Math.abs(drift) > 0.25 ? this.driftSamples + 1 : 0;
      if (this.driftSamples >= 4) {
        this.bufferError(`Video stayed out of sync after resuming (${Math.round(drift * 1000)} ms).`);
      }
    });
  }

  tick() {
    if (this.destroyed || this.bufferFailed || !this.sb) return;
    // Anything that reopened the source after end of stream: close it again.
    if (this.eos && this.ms.readyState === 'open' && !this.sb.updating) {
      try { this.ms.endOfStream(); } catch {}
    }
    const v = this.video;
    const t = v.currentTime;
    this.checkSync();
    // Jump small gaps (audio/video start mismatch after a seek).
    if (!v.seeking && v.readyState < 3) {
      const b = v.buffered;
      for (let i = 0; i < b.length; i++) {
        if (b.start(i) > t && b.start(i) - t < 2.5) { v.currentTime = b.start(i) + 0.05; break; }
      }
    }
    // A healthy download can still leave a large, unplayable hole. The
    // network watchdog cannot see this because bytes continue arriving.
    const b = v.buffered;
    let gap = false;
    if (!v.paused && !v.seeking && v.readyState < 3) {
      for (let i = 0; i < b.length; i++) {
        if (b.start(i) - t >= 2.5 && b.end(i) - b.start(i) > 2) { gap = true; break; }
      }
    }
    if (!gap || Math.abs(t - (this.gapTime ?? t)) > 0.1) this.gapSince = 0;
    this.gapTime = t;
    if (gap) {
      if (!this.gapSince) this.gapSince = performance.now();
      if (performance.now() - this.gapSince >= 15000) {
        this.bufferError('The browser left an unplayable gap in the video buffer.');
        return;
      }
    }
    // Appends that never show up in the buffer: no new pipeline or retry
    // gets past that, so let the player fall back (transcode).
    if (this.fetching && this.streamBytes >= DISCARD_BYTES && !this.streamBuffered) {
      this.bufferError(`The browser discarded the video it was sent after ${clock(this.streamFrom)}`, false);
      return;
    }
    // Resume a stream that stopped before the end of the file (server
    // closed it while we weren't reading, quota…), unless stopped() is
    // backing off after a resume that added nothing.
    if (this.ended && !this.eos && !this.fetching && performance.now() >= this.resumeAfter &&
        this.ahead() < Math.min(20, this.target() / 2)) {
      this.load(this.bufferedEnd(), true);
    }
    // Watchdog: a connection that stays silent while we're starving (e.g. a
    // proxy kept a dead connection open) gets restarted.
    if (this.fetching && !this.throttled && this.ahead() < 5 && this.lastData && performance.now() - this.lastData > 15000) {
      this.opts.onEvent('stall', `no data for ${((performance.now() - this.lastData) / 1000).toFixed(0)}s at ${clock(t)} ${this.describe()}${this.remuxWorker ? ' — restarting the remuxer' : ''}`);
      this.ctrl?.abort();
      // The remuxer's range request can't be aborted: replace its worker.
      this.remuxWorker?.restart();
      this.networkError(this.gen, new Error('Stream stopped delivering data'));
    }
    if (!this.sb.updating && performance.now() - (this.lastEvict || 0) > 5000) {
      this.lastEvict = performance.now();
      this.evict(false);
    }
  }

  stats() {
    const r = this.ranges();
    return {
      ahead: this.ahead(),
      target: this.target(),
      quotaLimited: !!this.quotaAhead && this.quotaAhead < this.wanted(),
      bandwidth: this.bandwidth,
      bytes: this.bytes,
      restarts: Math.max(0, this.restarts),
      ranges: r,
      throttled: this.throttled,
      fetching: this.fetching,
      streamFrom: this.streamFrom,
      // The original file's bytes read by the browser's remuxer, its read
      // rate (bytes/s) and its memory.
      fileBytes: this.remuxWorker ? this.remuxWorker.fetched : null,
      fileRate: this.remuxWorker?.rate || 0,
      remuxHeap: this.remuxWorker?.heap || 0,
      // How fast this device converts the audio (SpeedMeter), if it does.
      convert: this.meter?.read() || null,
    };
  }
}
