// Works around a decoding failure in Chromium browsers on macOS. Some H.264
// (typically Blu-ray) sends its picture parameter set (PPS) with every frame
// and changes what's in it from frame to frame. At an IDR frame whose PPS
// differs from the frame before, Chromium hands VideoToolbox the new PPS
// only in a new format description, which VideoToolbox accepts but doesn't
// apply over the last PPS it was sent with a frame. If the next frame's PPS
// is the same as the IDR's, Chromium doesn't send that one either, and
// decoding stops with PIPELINE_ERROR_DECODE, -12909.
//
// PpsFix makes the PPS of such IDR frames differ from the next frame's, so
// Chromium sends the next one. It flips weighted_pred_flag, which only
// applies to P slices: an IDR frame has none, so its picture is the same,
// and so is its size.

import { fourcc, parseFragment, parseInit } from './mp4.js';

/** @typedef {{ at: number, bytes: Uint8Array }} Pps */

export function needsPpsFix(mime, ua = globalThis.navigator?.userAgent || '') {
  return /avc[13]/.test(mime || '') && /Macintosh/.test(ua) && /Chrome\//.test(ua);
}

const same = (a, b) => a.byteLength === b.byteLength && a.every((v, i) => v === b[i]);
const zeros = (b) => b.some((v, i) => !v && b[i + 1] === 0);

// flipWeightedPred returns a copy of a PPS NAL unit with weighted_pred_flag
// inverted, or null for one it can't change in place.
export function flipWeightedPred(pps) {
  // Two zero bytes in a row could be, or become, an escape sequence.
  if (zeros(pps)) return null;
  let at = 8; // after the NAL unit header
  const bit = () => {
    if (at >= pps.byteLength * 8) throw new Error('short PPS');
    const v = pps[at >> 3] >> (7 - (at & 7)) & 1;
    at++;
    return v;
  };
  const ue = () => {
    let n = 0, v = 1;
    while (!bit()) n++;
    for (; n; n--) v = v * 2 + bit();
    return v - 1;
  };
  ue(); ue(); // pic_parameter_set_id, seq_parameter_set_id
  bit(); bit(); // entropy_coding_mode_flag, bottom_field_pic_order_in_frame_present_flag
  if (ue()) return null; // slice groups
  ue(); ue(); // num_ref_idx_l0/l1_default_active_minus1
  bit();
  at--;
  const out = pps.slice();
  out[at >> 3] ^= 0x80 >> (at & 7);
  return zeros(out) ? null : out;
}

// PpsFix rewrites one fragmented MP4 stream, given in pieces of any size.
// It holds back an IDR frame until it has seen the start of the next frame.
// A stream it can't parse goes through as it is.
export class PpsFix {
  constructor() {
    this.buf = new Uint8Array(0);
    this.base = 0; // stream offset of buf[0]
    this.at = 0; // stream offset parsed up to
    this.mdatEnd = 0;
    this.lengthSize = 4;
    /** @type {{ at: number, size: number }[]} */
    this.samples = []; // the video samples left in this fragment
    /** @type {Pps[] | null} */
    this.idr = null; // the PPSs of the IDR frame held back
    this.off = false;
  }

  // Returns the bytes that are ready, which can be none.
  push(bytes) {
    if (this.off) return bytes;
    if (this.buf.byteLength) {
      const b = new Uint8Array(this.buf.byteLength + bytes.byteLength);
      b.set(this.buf);
      b.set(bytes, this.buf.byteLength);
      this.buf = b;
    } else this.buf = bytes;
    try {
      while (this.step());
    } catch {
      this.off = true;
      return this.end();
    }
    return this.take(Math.min((this.idr ? this.idr[0].at : this.at) - this.base, this.buf.byteLength));
  }

  // The rest, at the end of the stream.
  end() { return this.take(this.buf.byteLength); }

  take(n) {
    const out = this.buf.subarray(0, n);
    this.buf = this.buf.subarray(n);
    this.base += n;
    return out;
  }

  // The n bytes at a stream offset, or null until they have arrived.
  peek(at, n) {
    const from = at - this.base;
    return from + n <= this.buf.byteLength ? this.buf.subarray(from, from + n) : null;
  }

  // Parses the next sample or box; false when it needs more data.
  step() {
    const s = this.samples[0];
    if (s) {
      this.at = s.at;
      const head = this.readHead(s);
      if (!head) return false;
      this.frame(head);
      this.samples.shift();
      this.at = s.at + s.size;
      return true;
    }
    if (this.mdatEnd) {
      this.at = this.mdatEnd;
      this.mdatEnd = 0;
    }
    const h = this.peek(this.at, 8);
    if (!h) return false;
    const type = fourcc(h, 4);
    let size = new DataView(h.buffer, h.byteOffset).getUint32(0);
    if (size === 1) {
      const large = this.peek(this.at, 16);
      if (!large) return false;
      size = Number(new DataView(large.buffer, large.byteOffset).getBigUint64(8));
    }
    if (size < 8) throw new Error('unsupported MP4 box size');
    if (type === 'mdat') {
      this.samples = this.next || [];
      this.next = null;
      this.mdatEnd = this.at + size;
      if (this.samples.some((v) => v.at + v.size > this.mdatEnd)) throw new Error('fragment sample outside its mdat');
      return true;
    }
    if (type === 'moov' || type === 'moof') {
      const b = this.peek(this.at, size);
      if (!b) return false;
      if (type === 'moov') this.openInit(b);
      else this.next = this.videoSamples(b);
    }
    this.at += size;
    return true;
  }

  openInit(moov) {
    this.init = parseInit(moov);
    this.video = this.init.tracks.find((t) => t.handler === 'vide');
    if (!/^avc[13]$/.test(this.video?.codec || '')) throw new Error('no H.264 track');
    // The avcC box holds the size of the NAL unit length fields.
    const b = this.video.bytes;
    for (let i = 0; i + 9 <= b.byteLength; i++) {
      if (b[i] === 0x61 && fourcc(b, i) === 'avcC') { this.lengthSize = (b[i + 8] & 3) + 1; break; }
    }
  }

  videoSamples(moof) {
    if (!this.init) throw new Error('fragment before the init segment');
    const start = this.at + moof.byteLength, out = [];
    // The mdat hasn't arrived: ask for where its samples will be.
    /** @type {any} */
    const mdat = { byteLength: Infinity, subarray: (from, to) => ({ at: start + from, size: to - from }) };
    for (const t of parseFragment(moof, mdat, this.init.trex)) {
      if (t.id === this.video.id) for (const s of t.samples) out.push(/** @type {any} */ (s.data));
    }
    return out.sort((a, b) => a.at - b.at);
  }

  // readHead reads a sample up to its first slice: the PPSs before it and
  // whether it's an IDR frame. null until that much has arrived.
  readHead(s) {
    /** @type {Pps[]} */
    const pps = [];
    for (let at = s.at; at + this.lengthSize < s.at + s.size;) {
      const h = this.peek(at, this.lengthSize + 1);
      if (!h) return null;
      let size = 0;
      for (let i = 0; i < this.lengthSize; i++) size = size * 256 + h[i];
      const type = h[this.lengthSize] & 31;
      at += this.lengthSize;
      if (at + size > s.at + s.size) throw new Error('NAL unit outside its sample');
      if (type >= 1 && type <= 5) return { idr: type === 5, pps };
      if (type === 8) {
        const bytes = this.peek(at, size);
        if (!bytes) return null;
        pps.push({ at, bytes: bytes.slice() });
      }
      at += size;
    }
    return { idr: false, pps };
  }

  frame({ idr, pps }) {
    for (const p of this.idr || []) {
      if (!pps.some((n) => same(n.bytes, p.bytes))) continue;
      const flipped = flipWeightedPred(p.bytes);
      if (flipped) this.buf.set(flipped, p.at - this.base);
    }
    this.idr = idr && pps.length ? pps : null;
  }
}
