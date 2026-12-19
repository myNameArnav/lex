import { state } from '../app.js';
import { prefs } from '../prefs.js';
import { detectCaps } from '../caps.js';
import { chosenFile, orderFiles } from '../versions.js';
import { trackKey, trackPrefs } from '../track-memory.js';
import { pickAudio, pickSubtitle } from './tracks.js';

export function subtitleURL(file, idx) {
  return `/api/files/${file.id}/subs/${idx}.vtt?v=${file.mtime || 0}`;
}

// Never send a speculative request to the subtitle endpoint. Even a GET
// can start a full-file extraction. Sidecars need fresh validation too.
async function cachedText(file, track, signal) {
  if (!track?.textSub || /^(ass|ssa)$/.test(track.codec) || typeof Request === 'undefined') return;
  const url = subtitleURL(file, track.index);
  const request = new Request(url, { cache: 'only-if-cached', mode: 'same-origin', signal, priority: 'low' });
  if (request.cache !== 'only-if-cached') return;
  const res = await fetch(request);
  if (!res.ok || res.headers.has('X-Lex-Partial') || !res.headers.get('Cache-Control')?.includes('max-age=')) return;
  const size = Number(res.headers.get('Content-Length'));
  if (size > 0 && size <= 512 * 1024) return { url, text: await res.text(), partial: false };
}

export const preparation = {
  discardNext() {
    this.prepared?.controller.abort();
    this.prepared = null;
  },

  async prepareNext(next, at) {
    const owner = state.me?.id;
    const t = this.video.currentTime;
    const network = /** @type {Navigator & {connection?: {saveData?: boolean, effectiveType?: string}}} */ (navigator).connection;
    if (!owner || !this.started || !prefs.get('autoplayNext') || next?.kind !== 'episode' || this.live || this.extra ||
        this.upNextDismissed || this.closed || this.stopped || this.errEl || !at || t < at - 20 ||
        network?.saveData || network?.effectiveType?.includes('2g') || navigator.onLine === false ||
        this.recovering || this.waitingSince || this.video.seeking || this.video.readyState < 3) {
      this.discardNext();
      return;
    }
    const id = next.id;
    if (this.prepared && (this.prepared.id !== id || this.prepared.owner !== owner || this.prepared.expires <= performance.now())) this.discardNext();
    if (this.video.paused || this.systemPaused || t >= at || this.attemptedNext === id || this.prepared) return;
    this.attemptedNext = id;
    const controller = new AbortController();
    const entry = this.prepared = { owner, id, controller, expires: performance.now() + 60000 };
    try {
      const response = await fetch('/api/items/' + id, { signal: controller.signal, priority: 'low' });
      if (!response.ok) return;
      const d = await response.json();
      if (this.prepared !== entry || owner !== state.me?.id || d.item?.id !== id || d.item.kind !== 'episode') return;
      const file = chosenFile(id, orderFiles(d.files || []));
      if (!file?.info) return;
      const tp = trackPrefs(trackKey(d.item, false), k => prefs.get(k));
      const idx = pickSubtitle(file, pickAudio(file, tp.audioLang), tp);
      // detectCaps memoizes browser support. The actual plan still runs at handoff.
      detectCaps();
      entry.detail = d;
      entry.sub = await cachedText(file, file.subtitles?.find(s => s.index === idx), controller.signal);
    } catch { /* Silent. Normal playback will retry missing work. */ }
  },

  readyNext(id) {
    const e = this.prepared;
    if (e?.id === id && e.owner === state.me?.id && e.expires > performance.now() && prefs.get('autoplayNext') && e.detail) return e;
  },
};
