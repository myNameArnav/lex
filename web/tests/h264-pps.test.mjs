import assert from 'node:assert/strict';
import test from 'node:test';
import { PpsFix, flipWeightedPred, needsPpsFix } from '../static/js/h264-pps.js';
import { box } from '../static/js/mp4.js';

const u32 = (...v) => { const b = new Uint8Array(v.length * 4), d = new DataView(b.buffer); v.forEach((n, i) => d.setUint32(i * 4, n)); return b; };
const cat = (...p) => Uint8Array.from(p.flatMap((b) => [...b]));
const nal = (...b) => cat(u32(b.length), b);

// The PPSs of a Blu-ray: the same id with 1 and 4 reference frames.
const PPS1 = [0x68, 0xee, 0x35, 0x25], PPS4 = [0x68, 0xe9, 0x23, 0x52, 0x50];
const FLIPPED1 = [0x68, 0xef, 0x35, 0x25];
const SPS = [0x67, 0x64, 0, 0x29], IDR = [0x65, 1, 2, 3, 4, 5], P = [0x41, 6, 7, 8];
const frame = (...nals) => cat(...nals.map((n) => nal(...n)));

function moov(codec = 'avc1') {
  const trak = (id, handler, entry) => box('trak', box('tkhd', u32(0, 0, 0, id)), box('mdia',
    box('mdhd', u32(0, 0, 0, 24000)), box('hdlr', u32(0, 0), new TextEncoder().encode(handler)),
    box('minf', box('stbl', box('stsd', u32(0, 1), entry)))));
  return box('moov', box('mvhd', u32(0)),
    trak(1, 'vide', box(codec, new Uint8Array(78), box('avcC', Uint8Array.of(1, 100, 0, 41, 0xff, 0xe0, 0)))),
    trak(2, 'soun', box('ac-3', new Uint8Array(28))),
    box('mvex', box('trex', u32(0, 1, 1, 0, 0, 0)), box('trex', u32(0, 2, 1, 0, 0, 0))));
}

// A fragment with the video frames, then an audio sample.
function fragment(...frames) {
  const audio = Uint8Array.of(0, 0, 0, 4, 0x68, 0xee, 0x35, 0x25);
  const traf = (id, samples, offset) => box('traf', box('tfhd', u32(0x20000, id)),
    box('trun', u32(0x201, samples.length, offset), u32(...samples.map((s) => s.byteLength))));
  const make = (n) => box('moof', traf(1, frames, n), traf(2, [audio], n + frames.reduce((a, f) => a + f.byteLength, 0)));
  return cat(make(make(0).byteLength + 8), box('mdat', ...frames, audio));
}

function run(stream, size) {
  const fix = new PpsFix(), out = [];
  for (let i = 0; i < stream.byteLength; i += size) out.push(...fix.push(stream.slice(i, i + size)));
  out.push(...fix.end());
  return { out, fix };
}

const stream = (...fragments) => cat(box('ftyp', u32(0)), moov(), ...fragments);

function check(input, want) {
  for (const size of [1, 7, 64, input.byteLength]) {
    const { out, fix } = run(input, size);
    assert.equal(fix.off, false, 'parsed');
    assert.deepEqual(out, [...want], `in pieces of ${size}`);
  }
}

test('an IDR frame whose PPS the next frame repeats gets a different one of the same size', () => {
  const frames = (pps) => fragment(frame(SPS, PPS4, P), frame(SPS, pps, IDR), frame(SPS, PPS1, P), frame(SPS, PPS4, P));
  check(stream(frames(PPS1)), stream(frames(FLIPPED1)));
});

test('the next frame can be in the next fragment', () => {
  const next = fragment(frame(PPS1, P));
  check(stream(fragment(frame(PPS1, IDR)), next), stream(fragment(frame(FLIPPED1, IDR)), next));
});

test('a PPS the next frame relies on or already changes is left alone', () => {
  for (const next of [frame(P), frame(PPS4, P)]) {
    const s = stream(fragment(frame(PPS1, IDR), next));
    check(s, s);
  }
  const last = stream(fragment(frame(PPS1, IDR)));
  check(last, last);
});

test('a stream that cannot be parsed passes through', () => {
  const s = cat(box('ftyp', u32(0)), moov('hvc1'), fragment(frame(PPS1, IDR), frame(PPS1, P)));
  for (const size of [5, s.byteLength]) assert.deepEqual(run(s, size).out, [...s]);
});

test('only weighted_pred_flag changes', () => {
  assert.deepEqual([...flipWeightedPred(Uint8Array.from(PPS1))], FLIPPED1);
  assert.deepEqual([...flipWeightedPred(flipWeightedPred(Uint8Array.from(PPS4)))], PPS4);
  assert.equal(flipWeightedPred(Uint8Array.of(0x68, 0xee, 0, 0, 3)), null);
});

test('only Chromium on macOS playing H.264 needs it', () => {
  const chrome = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36';
  const safari = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Safari/605.1.15';
  const h264 = 'video/mp4; codecs="avc1.640029,mp4a.40.2"';
  assert.equal(needsPpsFix(h264, chrome), true);
  assert.equal(needsPpsFix('video/mp4; codecs="hvc1.2.4.L150"', chrome), false);
  assert.equal(needsPpsFix(h264, safari), false);
  assert.equal(needsPpsFix(h264, chrome.replace('Macintosh; Intel Mac OS X 10_15_7', 'Windows NT 10.0; Win64; x64')), false);
});
