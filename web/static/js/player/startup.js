// One clock per title. Source replacements cancel observers but keep the
// original origin. Only the successful attempt contributes plan/byte offsets.
export class StartupClock {
  sent = false;
  /** @type {import('../../../types/api.gen').Startup} */
  result;
  constructor(entry, origin = performance.now()) {
    this.origin = origin;
    this.sample = { entry, ready: this.elapsed(), details: 0, plan: 0, bytes: undefined, interrupted: false };
  }

  elapsed() { return Math.round(performance.now() - this.origin); }

  details(start) {
    if (this.result) return;
    this.sample.details = this.elapsed();
    if (start > 0 && this.sample.entry === 'play') this.sample.entry = 'resume';
  }

  interrupt() { if (!this.result) this.sample.interrupted = true; }

  planned() { if (!this.result) this.planAt = this.elapsed(); }

  observe(video, start) {
    if (this.result) return;
    const sample = this.sample;
    sample.plan = this.planAt ?? this.elapsed();
    delete sample.bytes;
    let id;
    const cancel = () => {
      if (id != null) video.cancelVideoFrameCallback?.(id);
      video.removeEventListener('playing', playing);
      this.cancel = null;
    };
    const finish = (time, estimated) => {
      if (this.cancel !== cancel) return;
      // Ignore a poster frame at zero while a resume seek is pending.
      if (video.paused || video.seeking || (start > 0 && (!(time > 0) || Math.abs(time - start) > 2))) {
        if (this.elapsed() > 600000 || time > start + 2) cancel();
        else if (!estimated) id = video.requestVideoFrameCallback(frame);
        return;
      }
      cancel();
      this.result = { ...sample, estimated, frame: this.elapsed() };
    };
    const frame = (_, meta) => finish(meta.mediaTime, false);
    const playing = () => finish(video.currentTime, true);
    this.cancel = cancel;
    if (video.requestVideoFrameCallback) id = video.requestVideoFrameCallback(frame);
    else video.addEventListener('playing', playing);
  }

  bytes() {
    if (this.cancel) this.sample.bytes ??= this.elapsed();
  }
}

export function startupLabel(s) {
  const entry = { play: 'Play', resume: 'Resume', autoplay: 'Autoplay', next: 'Next' }[s.entry];
  return [entry, (s.estimated ? '≈' : '') + s.frame + ' ms', s.interrupted && 'includes pause'].filter(Boolean).join(' · ');
}

export function startupRows(s) {
  let previous = 0;
  return [
    ['Player ready', s.ready], ['Title details', s.details], ['Playback plan', s.plan],
    ['First media bytes', s.bytes], [s.estimated ? 'Playing (estimate)' : 'First frame', s.frame],
  ].filter(([, value]) => value != null).map(([name, value]) => {
    const delta = value - previous;
    previous = value;
    return [name, value + ' ms', '+' + delta + ' ms'];
  });
}
