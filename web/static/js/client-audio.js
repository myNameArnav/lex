// Browser-side audio conversion. When the browser can't decode a file's
// audio (AC-3/E-AC-3, DTS or TrueHD in Firefox and Chrome), the server
// copies it into the stream untouched and AudioConverter swaps it for AAC on
// the way into Media Source Extensions: video fragments pass through, audio
// samples go through the WebAssembly decoder/encoder in audio-worker.js.

import { BoxReader, parseInit, parseFragment, initSegment, audioTrak, audioTrex, videoFragment, audioFragment } from './mp4.js';
import DECODERS from '../vendor/lexaudio/codecs.js';

// The codec of each audio sample entry the server's MP4 can carry.
const SAMPLE_ENTRIES = { 'ac-3': 'ac3', 'ec-3': 'eac3', dtsc: 'dts', dtsh: 'dts', dtsl: 'dts', dtse: 'dts', mlpa: 'truehd' };
// ffmpeg writes DTS as mp4a with one of these object types.
const DTS_OBJECT_TYPES = [0xa9, 0xaa, 0xab, 0xac];

// audioCodec names the codec of a track from parseInit, as the server does.
export function audioCodec(t) {
  if (t.codec === 'mp4a') return DTS_OBJECT_TYPES.includes(t.objectType) ? 'dts' : null;
  return SAMPLE_ENTRIES[t.codec] || null;
}

// The codecs the converter decodes and an MP4 stream can carry (MP4 has no
// MLP), as the server names them.
export const CLIENT_AUDIO = DECODERS.filter((c) => Object.values(SAMPLE_ENTRIES).includes(c));

export const clientAudioSupported = () => typeof WebAssembly === 'object' && typeof Worker === 'function';

const failure = (msg) => new DOMException(`Browser audio decoding: ${msg}`, 'NotSupportedError');

import { WorkerRPC } from './worker-rpc.js';

// AudioWorker is the main-thread side of audio-worker.js.
export class AudioWorker extends WorkerRPC {
  constructor() {
    super(new URL('./audio-worker.js', import.meta.url), failure, "the decoder didn't load");
  }
}

// How many video fragments may wait for the first decoded audio (which
// the init segment needs) before giving up.
const MAX_WAITING = 8;

// Audio is decoded about this many seconds at a time. A fragment is as long
// as the video's keyframe distance, often 10 s: on a slow device one request
// for all of it would look like a stream that stopped.
const PIECE_SECONDS = 1;

// SpeedMeter measures how fast audio is converted, over the last pieces.
// skip() leaves out the piece being converted, whose time isn't
// representative (the tab went to the background).
const METER_PIECES = 8;
const METER_MIN_SECONDS = 3;
export class SpeedMeter {
  constructor(now = () => performance.now()) {
    this.now = now;
    this.pieces = [];
    this.last = now();
  }

  // seconds of audio converted in ms of work.
  add(seconds, ms) {
    const now = this.now(), wall = now - this.last;
    this.last = now;
    if (this.skipped) { this.skipped = false; return; }
    if (!(seconds > 0) || !(ms > 0)) return;
    this.pieces.push({ seconds, ms, wall: Math.max(wall, ms) });
    if (this.pieces.length > METER_PIECES) this.pieces.shift();
  }

  skip() { this.skipped = true; }

  // speed: seconds of audio converted per second of work (0: not known yet).
  // share: how much of the time went to converting (0-1). The rest is
  // waiting for data, or for room in the buffer.
  read() {
    const sum = { seconds: 0, ms: 0, wall: 0 };
    for (const p of this.pieces) for (const k in sum) sum[k] += p[k];
    if (sum.seconds < METER_MIN_SECONDS) return { speed: 0, share: 0 };
    return { speed: sum.seconds * 1000 / sum.ms, share: sum.ms / sum.wall };
  }
}

// AudioConverter rewrites one server stream. push() takes the stream's
// bytes in order and returns the segments to append to the SourceBuffer.
// onWork(seconds, ms) hears of each piece of audio converted.
export class AudioConverter {
  constructor(worker, { channels = 2, bitrate = 192 } = {}, onWork = null) {
    this.worker = worker;
    this.onWork = onWork;
    this.channels = channels;
    this.bitrate = bitrate;
    this.reader = new BoxReader();
    this.seq = 0;
    this.waiting = [];
  }

  // cancel stops a converter whose stream was replaced (a seek): its
  // pending work mustn't reach the worker, which the new stream reopens.
  cancel() { this.cancelled = true; }

  request(msg, transfer) {
    if (this.cancelled) return Promise.reject(new DOMException('Stream replaced', 'AbortError'));
    return this.worker.request(msg, transfer);
  }

  async push(bytes) {
    try {
      return await this.convert(bytes);
    } catch (e) {
      // An MP4 that can't be parsed comes out the same on every retry: it
      // isn't a lost connection.
      throw e instanceof DOMException ? e : failure(e.message);
    }
  }

  async convert(bytes) {
    this.reader.push(bytes);
    const out = [];
    for (let b; (b = this.reader.next());) {
      switch (b.type) {
        case 'ftyp': this.ftyp = b.bytes; break;
        case 'moov': await this.openInit(b.bytes); break;
        case 'moof': this.moof = b.bytes; break;
        case 'mdat':
          if (!this.moof || !this.init) break;
          out.push(...await this.fragment(this.moof, b.bytes));
          this.moof = null;
          break;
      }
    }
    return out;
  }

  // end() flushes the encoder at the end of the stream.
  async end() {
    if (!this.audio) return [];
    const res = await this.request({ op: 'flush' });
    return this.output(null, res);
  }

  async openInit(moov) {
    if (!this.ftyp) throw failure('the stream has no ftyp');
    this.init = parseInit(moov);
    this.audio = this.init.tracks.find((t) => t.handler === 'soun');
    const codec = this.audio && audioCodec(this.audio);
    if (!CLIENT_AUDIO.includes(codec)) throw failure(`unexpected audio track ${this.audio?.codec || 'none'}`);
    await this.request({ op: 'open', codec, timescale: this.audio.timescale, channels: this.channels, bitrate: this.bitrate });
  }

  async fragment(moof, mdat) {
    const trafs = parseFragment(moof, mdat, this.init.trex);
    const video = trafs.filter((t) => t.id !== this.audio.id);
    const audio = trafs.find((t) => t.id === this.audio.id);
    const vfrag = video.length ? videoFragment(++this.seq, moof, video) : null;
    if (!audio || !audio.samples.length) return this.output(vfrag, null);
    const out = [], { samples } = audio, { timescale } = this.audio;
    for (let i = 0; i < samples.length;) {
      let j = i, ticks = 0;
      while (j < samples.length && ticks < PIECE_SECONDS * timescale) ticks += samples[j++].duration;
      const res = await this.decode(samples.slice(i, j));
      this.onWork?.(ticks / timescale, res.ms);
      out.push(...this.output(i ? null : vfrag, res));
      i = j;
    }
    return out;
  }

  decode(samples) {
    const sizes = samples.map((s) => s.data.byteLength);
    const data = new Uint8Array(sizes.reduce((a, b) => a + b, 0));
    let at = 0;
    for (const s of samples) { data.set(s.data, at); at += s.data.byteLength; }
    return this.request({ op: 'decode', data, sizes, pts: samples.map((s) => s.time) }, [data.buffer]);
  }

  // output turns a video fragment and converted audio into segments. Until
  // the encoder reports its configuration there's no init segment, so
  // video fragments wait.
  output(vfrag, res) {
    const out = [];
    if (res?.config && !this.config) {
      this.config = res.config;
      const trak = audioTrak({ id: this.audio.id, rate: res.config.rate, channels: res.config.channels, asc: res.config.asc, bitrate: this.bitrate * 1000 });
      out.push(initSegment(this.ftyp, this.init, this.audio.id, trak, audioTrex(this.audio.id)), ...this.waiting);
      this.waiting = [];
    }
    if (vfrag) {
      if (this.config) out.push(vfrag);
      else if (this.waiting.push(vfrag) > MAX_WAITING) throw failure('no audio could be decoded');
    }
    // AAC frames before zero are encoder priming; MP4 can't place them.
    const frames = (res?.frames || []).filter((f) => f.pts >= 0);
    // A fragment per contiguous run (a gap in the source restarts timing).
    for (let i = 0; i < frames.length;) {
      let j = i + 1;
      while (j < frames.length && frames[j].pts === frames[j - 1].pts + frames[j - 1].duration) j++;
      if (this.config) out.push(audioFragment(++this.seq, this.audio.id, frames.slice(i, j)));
      i = j;
    }
    return out;
  }
}
