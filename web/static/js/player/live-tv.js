import { programLabel } from '../spoilers.js';
// Live TV: tuning in to a channel, following its schedule from one program
// to the next, the LIVE / Go live button, and switching channels.
//
// Player methods (installed on the class in player.js). State they use:
// this.live = { channelId, channels, token, channel, now, next, skew,
// switching } and this.liveBtn; they call start(), resetForNext(), seekTo().

import { h, clear, toast, fmtClock } from '../ui.js';
import { api } from '../api.js';
import { retryApi } from './retry.js';
import { prefs } from '../prefs.js';

export const liveTv = {
  // tune joins a channel at the program airing now (or at at, server Unix
  // ms: the end of the program that just finished), as far into it as the
  // server's clock says.
  async tune(channelId, at = 0) {
    const live = this.live;
    live.channelId = channelId;
    const token = live.token = (live.token || 0) + 1;
    // Nothing of the next program has played: checkLive waits for it.
    this.started = false;
    this.showSpinner(true);
    this.setStatus('');
    // Until the channel answers: its name from the list right away, and no
    // clock, tracks or method yet (app.css: .p-tuning).
    this.root.classList.add('p-tuning');
    const ch = live.channel?.id === channelId ? null : live.channels.find((c) => c.id === channelId);
    if (ch) { clear(this.titleEl); this.titleEl.append(h('b', null, ch.name), h('span', null, String(ch.number))); }
    try {
      const r = await retryApi(`/api/tv/${encodeURIComponent(channelId)}${at ? `?at=${at}` : ''}`, undefined, {
        cancelled: () => this.closed || token !== live.token,
        onRetry: (n) => this.setStatus(`Reconnecting to the server… (attempt ${n + 1})`),
      });
      if (this.closed || token !== live.token) return;
      // skew: how far this device's clock is ahead of the server's.
      Object.assign(live, { channel: r.channel, now: r.now || null, next: r.next || null, skew: Date.now() - r.serverTime, stream: r.stream || null });
      if (!live.channels.some((c) => c.id === r.channel.id)) live.channels = [r.channel];
      this.root.classList.toggle('p-stream', !!r.stream);
      this.root.classList.remove('p-tuning');
      if (r.stream) { this.playStream(); return; }
      await this.start(r.now.item.id, Math.max(0, this.livePosition()));
    } catch (e) {
      if (this.closed || token !== live.token) return;
      this.root.classList.remove('p-tuning');
      // Live TV turned off, or nothing left to air: no point retrying.
      if (e.status === 404) this.showError(e.message, { title: 'Live TV isn’t available', retry: false });
      else this.planFailed(e);
    }
  },

  // playStream plays a live channel from the internet: the server's MP4 of
  // it, with no seeking and no playback session (nothing to resume).
  playStream() {
    const live = this.live, v = this.video;
    this.teardown();
    this.plan = null; this.file = null; this.files = []; this.segments = [];
    this.detail = { next: null };
    this.item = live.now?.item || { id: 0, kind: 'live', title: live.channel.name };
    this.renderTitle();
    this.nextBtn.classList.toggle('hidden', !(live.channels.length > 1));
    this.started = false;
    // Stats start over with each channel.
    this.stalls = { count: 0, secs: 0, since: 0 };
    this.bufHist = [];
    this.streamInfo = null;
    this.methodEl.textContent = 'Live stream';
    this.methodEl.className = 'p-method hide-mobile stream';
    this.methodEl.title = 'Stats for nerds (i)';
    this.methodEl.setAttribute('aria-label', 'Live stream. Stats for nerds (i)');
    // A new request each time: the server starts fetching it afresh. t
    // names it, for the stats to ask about.
    live.streamT = Date.now();
    v.src = `${live.stream.url}?t=${live.streamT}`;
    v.play().catch(() => { if (!this.closed) { this.playBtn.classList.remove('alternate'); this.showSpinner(false); } });
    this.setupMediaSession();
    if (prefs.get('showStats') && !this.statsEl) this.toggleStats();
    else if (this.statsEl) this.renderStats(this.clientStats());
  },

  // pollStreamInfo asks the server about the stream playing (for the
  // stats), at most every two seconds; the rate is what it sent between two
  // answers.
  pollStreamInfo() {
    const live = this.live;
    if (!live?.stream || this.streamInfoBusy || performance.now() - (this.streamInfoAt || 0) < 2000) return;
    this.streamInfoBusy = true;
    this.streamInfoAt = performance.now();
    const t = live.streamT, id = live.channelId;
    api(`/api/tv/${encodeURIComponent(id)}/stream/info?t=${t}`).then((r) => {
      if (this.closed || !live.stream || live.streamT !== t || live.channelId !== id) return;
      const prev = this.streamInfo;
      const rate = prev?.playing && r.playing && r.seconds > prev.seconds ? ((r.bytes - prev.bytes) * 8) / (r.seconds - prev.seconds)
        : r.seconds ? (r.bytes * 8) / r.seconds : 0;
      this.streamInfo = { ...r, rate };
      if (this.statsEl) this.renderStats(this.clientStats());
    }).catch((e) => {
      if (live.streamT === t) this.streamInfo = { ...(this.streamInfo || {}), error: e.message };
    }).finally(() => { this.streamInfoBusy = false; });
  },

  // The stream failed or ended: say why (the server's answer to the same
  // request), with Retry tuning in again.
  async streamFailed() {
    const live = this.live;
    if (this.closed || this.errEl || !live?.stream) return;
    let msg = 'The channel’s stream stopped.';
    const err = this.video.error;
    const ctl = new AbortController();
    try {
      const res = await fetch(`${live.stream.url}?t=${Date.now()}`, { signal: ctl.signal, credentials: 'same-origin' });
      if (!res.ok) msg = (await res.json().catch(() => null))?.error || msg;
      // The server opens it fine: it's this browser that can't play it
      // (showError says so in words, with this under Details).
      else if (err?.code === 3 || err?.code === 4) msg = err.message || (err.code === 3 ? 'MEDIA_ERR_DECODE' : 'MEDIA_ERR_SRC_NOT_SUPPORTED');
    } catch {}
    ctl.abort();
    if (this.closed || this.errEl || live.stream == null) return;
    this.showError(msg, { title: 'This channel isn’t playing' });
  },

  // A live channel's guide moved on: what's on now and next, for the title.
  async refreshStreamInfo() {
    const live = this.live;
    if (live.refreshing) return;
    live.refreshing = true;
    try {
      const r = await api(`/api/tv/${encodeURIComponent(live.channelId)}`);
      if (this.closed || !live.stream || r.channel.id !== live.channelId) return;
      Object.assign(live, { now: r.now || null, next: r.next || null, skew: Date.now() - r.serverTime });
      this.item = live.now?.item || { id: 0, kind: 'live', title: live.channel.name };
      this.renderTitle();
    } catch {} finally {
      // Without a guide there's nothing to follow; with one, at most a minute apart.
      setTimeout(() => { live.refreshing = false; }, 60000);
    }
  },

  // renderLiveTime draws the read-only bar: how far into the program on
  // now this is (a library title by its playback position, a stream by the
  // clock), with its start and end times; a stream without a guide is just
  // "Live".
  renderLiveTime() {
    const live = this.live;
    const now = live?.now;
    const slot = now ? (now.end - now.start) / 1000 : 0;
    const t = !now ? 0 : live.stream ? (Date.now() - live.skew - now.start) / 1000 : this.video.currentTime;
    const pct = slot ? Math.min(100, Math.max(0, (t / slot) * 100)) : live?.stream ? 100 : 0;
    this.fill.style.width = `${pct}%`;
    this.knob.style.left = `${pct}%`;
    const text = now ? [fmtClock(now.start), fmtClock(now.end)] : ['Live', ''];
    if (this.nowEl.textContent !== text[0]) this.nowEl.textContent = text[0];
    if (this.endEl.textContent !== text[1]) this.endEl.textContent = text[1];
    this.timeEl.classList.toggle('no-end', !now);
    this.endsEl.textContent = '';
    if (this.chapEl.textContent) this.chapEl.textContent = '';
    // Not focusable at all, even by a click: there's nothing to do with it.
    this.seek.removeAttribute('tabindex');
    this.seek.setAttribute('aria-readonly', 'true');
    this.seek.setAttribute('aria-disabled', 'true');
    this.seek.setAttribute('aria-valuemax', String(Math.max(0, Math.floor(slot))));
    this.seek.setAttribute('aria-valuenow', String(Math.max(0, Math.min(Math.floor(t), Math.floor(slot)))));
    this.seek.setAttribute('aria-valuetext', now ? `${programLabel(now.item)}, ${fmtClock(now.start)} to ${fmtClock(now.end)}` : 'Live');
    for (const el of this.rail.querySelectorAll('.buf, .chap, .seg')) el.remove();
  },

  // livePosition: where in the current program the broadcast is now (s).
  livePosition() {
    const { now, skew } = this.live;
    return (Date.now() - skew - now.start) / 1000;
  },

  // The schedule moves on when the program's slot ends (a program running
  // past midnight is cut there), or when its file ends.
  checkLive() {
    const live = this.live;
    if (live?.stream) {
      // The guide moves on at the end of what's on, or (in a gap) when the next starts.
      const due = live.now ? live.now.end : live.next?.start;
      if (due && Date.now() - live.skew >= due) this.refreshStreamInfo();
      return;
    }
    if (!live?.now || !this.started || this.stopped || this.errEl || live.switching) return;
    const slot = (live.now.end - live.now.start) / 1000;
    if (this.video.currentTime >= slot - 0.5) { this.nextProgram(); return; }
    const behind = this.livePosition() - this.video.currentTime > 15;
    if (this.liveBtn.classList.contains('behind') !== behind) {
      this.liveBtn.classList.toggle('behind', behind);
      this.liveBtn.textContent = behind ? 'Go live' : 'Live';
      this.liveBtn.title = behind ? 'Jump to what’s on now' : 'Playing live';
    }
  },

  async nextProgram() {
    const live = this.live;
    if (live.switching || this.stopped) return;
    // A live stream that ended: tell why rather than reconnecting in a loop.
    if (live.stream) { this.streamFailed(); return; }
    live.switching = true;
    try {
      this.resetForNext();
      await this.tune(live.channelId, live.now?.end || 0);
    } finally { live.switching = false; }
  },

  // Back to the live point: a seek within this program, or tuning in again
  // once it has finished airing.
  goLive() {
    const live = this.live;
    if (live?.stream) {
      // As far on as it has arrived.
      const b = this.video.buffered;
      if (b.length) this.video.currentTime = Math.max(0, b.end(b.length - 1) - 1);
      this.video.play().catch(() => {});
      return;
    }
    if (!live?.now) return;
    const pos = this.livePosition();
    if (pos < (live.now.end - live.now.start) / 1000 - 5) {
      // Not seekTo: that's for the viewer, and Live TV can't be skipped.
      this.video.currentTime = pos;
      this.video.play().catch(() => {});
    } else this.nextProgram();
  },

  // The channel list (the Channels button): every channel with what's on
  // it now, from the guide (loaded when the list opens).
  async loadChannelGuide() {
    const live = this.live;
    try {
      const r = await api('/api/tv');
      live.guide = new Map(r.channels.map((c) => [c.id, c.programs]));
      live.channels = r.channels.map(({ id, number, name }) => ({ id, number, name }));
      live.skew = Date.now() - r.serverTime;
    } catch { return; }
    if (this.menuName === 'channels') this.renderMenu();
  },

  fillChannels(m) {
    const { channels, channelId, guide } = this.live;
    m.classList.add('pm-wide');
    m.append(h('div', { class: 'pm-title' }, 'Channels'),
      h('div', { role: 'radiogroup', 'aria-label': 'Channels' }, channels.map((ch) => {
        const now = guide?.get(ch.id)?.[0];
        const on = ch.id === channelId;
        return h('button', { class: `pm-opt pm-chan${on ? ' on' : ''}`, role: 'radio', 'aria-checked': String(on), 'data-key': `ch-${ch.id}`, onclick: () => this.chooseChannel(ch.id) },
          h('span', { class: 'pm-chan-n' }, ch.number),
          h('span', { class: 'pm-opt-l' }, ch.name, now ? h('small', null, `${programLabel(now.item)} · until ${fmtClock(now.end)}`) : null));
      })));
  },

  async chooseChannel(id) {
    this.closeMenu();
    if (id === this.live.channelId) { this.goLive(); return; }
    const ch = this.live.channels.find((c) => c.id === id);
    if (ch) toast(`${ch.number} · ${ch.name}`);
    this.resetForNext();
    await this.tune(id);
  },

  async switchChannel(dir) {
    const { channels, channelId } = this.live;
    if (channels.length < 2 || this.stopped) return;
    const i = channels.findIndex((c) => c.id === channelId);
    const ch = channels[(i + dir + channels.length) % channels.length];
    toast(`${ch.number} · ${ch.name}`);
    this.resetForNext();
    await this.tune(ch.id);
  },
};
