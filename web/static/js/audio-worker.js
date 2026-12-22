// Runs the audio converter (audio-codec.js) off the main thread. Requests
// are handled in order; each reply carries the request's id and how long the
// work took (ms), without the time it queued.

import { loadCodec } from './audio-codec.js';

const loading = loadCodec();

self.onmessage = async ({ data: m }) => {
  try {
    const handle = await loading;
    const t0 = performance.now();
    const res = handle(m);
    self.postMessage({ id: m.id, ms: performance.now() - t0, ...res }, res.frames ? res.frames.map((f) => f.data.buffer) : []);
  } catch (e) {
    self.postMessage({ id: m.id, error: e.message || String(e) });
  }
};
