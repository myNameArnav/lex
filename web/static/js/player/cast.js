// Casting to a Google Cast device (Chromecast, Google TV) through Google's
// Default Media Receiver. The player stays the remote: the server plans the
// stream for the device's capability profile, the TV loads it with the
// session's stream key (it has no cookie), and this page keeps sending the
// heartbeats that save progress. When the session ends, playback comes
// back here, paused where the TV was.
//
// Player methods (installed on the class in player.js). State they use:
// this.casting ({ session, device, player, ctl, loaded, start }) while a
// session is connected, and this.castBtn.

import { state } from '../app.js';
import { castCapable, castState, context, loadCast, onCastChange } from '../cast.js';
import { prefs } from '../prefs.js';
import { protectedEpisode, episodeLabel } from '../spoilers.js';
import { h, icons, streamLabel, toast, fmtEpisode } from '../ui.js';

// Subtitle size on the TV for each of the viewer's sizes.
const FONT_SCALE = { xsmall: 0.7, small: 0.85, medium: 1, large: 1.2, xlarge: 1.4, huge: 1.7 };

const abs = (u) => new URL(u, location.href).href;

export const casting = {
  // initCast loads the SDK (only where it can work) and follows its state.
  // Live TV isn't cast: its stream is tuned on the server for this page.
  initCast() {
    if (this.live || !castCapable()) return;
    loadCast().then((ok) => {
      if (!ok || this.closed) return;
      this.offCast = onCastChange(() => this.castChanged());
      this.castChanged();
    });
  },

  // castChanged shows the Cast button while a device is around and starts
  // or ends casting with the session.
  castChanged() {
    if (this.closed) return;
    const st = castState();
    this.castBtn.hidden = st === 'NO_DEVICES_AVAILABLE';
    const session = st === 'CONNECTED' ? context().getCurrentSession() : null;
    if (session && !this.casting) this.startCasting(session);
    else if (!session && this.casting && st !== 'CONNECTING') this.stopCasting();
    const label = this.casting ? `Casting to ${this.casting.device}` : 'Cast';
    this.labelButton(this.castBtn, label);
    this.castBtn.setAttribute('aria-pressed', String(!!this.casting));
    // Nothing plays here to put in a window (disabled, so nothing moves).
    if (this.pipBtn) this.pipBtn.disabled = !!this.casting;
  },

  // The Cast dialog: pick a device, or (while casting) stop.
  requestCast() {
    context().requestSession().catch((e) => {
      if (e !== 'cancel' && e?.code !== 'cancel') toast(`Couldn’t connect to the Cast device (${e?.code || e})`, 'error');
    });
  },

  // castProfile is the capability profile chosen for this device (the
  // Settings menu), else the baseline every Cast device plays.
  castProfile() {
    return (prefs.get('castDevices') || {})[this.casting?.device] || 'chromecast';
  },

  // castStereo: some devices stop with an error on 5.1 audio they have to
  // decode, and can't say so beforehand. One that did gets stereo.
  castStereo() {
    return !!this.casting?.stereo || !!(prefs.get('castStereo') || {})[this.casting?.device];
  },

  keepCastStereo() {
    const known = prefs.get('castStereo') || {};
    if (!known[this.casting.device]) prefs.set('castStereo', { ...known, [this.casting.device]: true });
  },

  castProfileLabel(key = this.castProfile()) {
    return (state.caps?.castProfiles || []).find((p) => p.key === key)?.label || 'Chromecast';
  },

  setCastProfile(key) {
    prefs.set('castDevices', { ...(prefs.get('castDevices') || {}), [this.casting.device]: key });
    // Another device type gets surround sound tried again.
    const { [this.casting.device]: _, ...stereo } = prefs.get('castStereo') || {};
    prefs.set('castStereo', stereo);
    this.casting.stereo = false;
    this.replan({ resume: true });
  },

  startCasting(session) {
    const device = session.getCastDevice()?.friendlyName || 'Cast device';
    const t = this.started ? this.video.currentTime : (this.startPosition || 0);
    // The TV's play is its own session (its own stream key, and its own
    // row in the history and on the dashboard, named after the device).
    this.newSession();
    const player = new cast.framework.RemotePlayer();
    const ctl = new cast.framework.RemotePlayerController(player);
    const c = this.casting = { session, device, player, ctl, loaded: false, start: t, paused: this.started && this.video.paused, failed: null };
    c.onChange = (e) => this.onRemoteChange(e);
    ctl.addEventListener(cast.framework.RemotePlayerEventType.ANY_CHANGE, c.onChange);
    this.closeMenu();
    // This page stops playing (and streaming) at once.
    this.discardNext();
    this.video.pause();
    this.teardown();
    this.root.classList.add('casting');
    this.castText = h('span', { role: 'status' }, `Connecting to ${device}…`);
    this.castMsg = h('div', { class: 'p-castmsg' }, h('span', { html: icons.cast }), this.castText);
    this.center.appendChild(this.castMsg);
    const known = prefs.get('castDevices') || {};
    if (!(device in known)) {
      // Asked once per device: the receiver can't say which codecs it decodes.
      prefs.set('castDevices', { ...known, [device]: 'chromecast' });
      toast(`${device} gets H.264, which every Chromecast plays. For a 4K or Google TV model, choose it in Settings › Cast device`);
    }
    // Before the item loaded, start() plans for the TV by itself.
    if (this.item) this.loadPlan(t).catch((e) => { if (!this.closed && this.casting === c) this.planFailed(e); });
  },

  // stopCasting brings playback back to this page, paused where the TV was.
  stopCasting() {
    const c = this.casting;
    const t = this.curTime();
    this.newSession();
    c.ctl.removeEventListener(cast.framework.RemotePlayerEventType.ANY_CHANGE, c.onChange);
    this.casting = null;
    this.root.classList.remove('casting');
    this.castMsg?.remove();
    this.castMsg = null;
    this.closeMenu();
    if (this.closed || this.stopped || !this.item || this.errEl) return;
    this.holdPause = true;
    this.playBtn.classList.remove('alternate');
    this.labelButton(this.playBtn, 'Play (k)');
    this.syncVolumeControls(this.video);
    this.renderTime();
    this.loadPlan(t).catch((e) => { if (!this.closed) this.planFailed(e); });
  },

  // castAttach loads the plan on the TV, at start.
  async castAttach(start) {
    const c = this.casting, plan = this.plan, f = this.file;
    const generation = this.attachGeneration;
    c.loaded = false;
    c.start = c.from = start;
    const url = abs(plan.url);
    const key = new URL(url).searchParams.get('k') || '';
    const mime = plan.hls ? 'application/x-mpegurl' : /\.webm$/i.test(f.name || '') ? 'video/webm' : 'video/mp4';
    const mi = new chrome.cast.media.MediaInfo(url, mime);
    mi.contentUrl = url;
    mi.streamType = chrome.cast.media.StreamType.BUFFERED;
    if (this.duration()) mi.duration = this.duration();
    if (plan.hls) {
      const fmp4 = plan.segments === 'm4s';
      mi.hlsSegmentFormat = fmp4 ? chrome.cast.media.HlsSegmentFormat.FMP4 : chrome.cast.media.HlsSegmentFormat.TS;
      mi.hlsVideoSegmentFormat = fmp4 ? chrome.cast.media.HlsVideoSegmentFormat.FMP4 : chrome.cast.media.HlsVideoSegmentFormat.MPEG2_TS;
    }
    mi.metadata = this.castMetadata();
    // Text subtitles go along as WebVTT tracks the TV switches between;
    // image subtitles are burned into the video by the plan.
    const subs = plan.burnSubs ? [] : (f.subtitles || []).filter((s) => s.textSub);
    mi.tracks = subs.map((s) => {
      const tr = new chrome.cast.media.Track(s.index + 1, chrome.cast.media.TrackType.TEXT);
      tr.trackContentId = abs(`/api/files/${f.id}/subs/${s.index}.vtt?sid=${encodeURIComponent(this.sessionId)}&k=${encodeURIComponent(key)}`);
      tr.trackContentType = 'text/vtt';
      tr.subtype = chrome.cast.media.TextTrackType.SUBTITLES;
      tr.name = streamLabel(s);
      tr.language = s.language || 'und';
      return tr;
    });
    const style = new chrome.cast.media.TextTrackStyle();
    style.fontScale = FONT_SCALE[prefs.get('subSize')] || 1;
    style.foregroundColor = '#FFFFFFFF';
    style.backgroundColor = prefs.get('subBg') ? '#000000B3' : '#00000000';
    style.edgeType = prefs.get('subBg') ? chrome.cast.media.TextTrackEdgeType.NONE : chrome.cast.media.TextTrackEdgeType.OUTLINE;
    style.edgeColor = '#000000FF';
    mi.textTrackStyle = style;
    const req = new chrome.cast.media.LoadRequest(mi);
    req.currentTime = start;
    req.autoplay = !c.paused;
    const sub = subs.find((s) => s.index === this.subtitle);
    req.activeTrackIds = sub ? [sub.index + 1] : [];
    this.castText.textContent = `Starting on ${c.device}…`;
    try {
      const err = await c.session.loadMedia(req);
      if (err) throw err;
    } catch (e) {
      if (this.closed || this.casting !== c || generation !== this.attachGeneration) return;
      this.castFailed(`it couldn’t load the stream (${e?.code || e?.description || e})`);
      return;
    }
    if (this.closed || this.casting !== c || generation !== this.attachGeneration) return;
    c.loaded = true;
    this.playBtn.classList.toggle('alternate', !c.paused);
    this.labelButton(this.playBtn, c.paused ? 'Play (k)' : 'Pause (k)');
    this.castText.textContent = `${c.paused ? 'Paused' : 'Playing'} on ${c.device}`;
    this.started = true;
    this.renderTime();
    this.beat();
  },

  castMetadata() {
    const it = this.item, d = this.detail;
    let md;
    if (it.kind === 'episode') {
      md = new chrome.cast.media.TvShowMediaMetadata();
      md.seriesTitle = d.show?.title || it.showTitle || '';
      md.title = protectedEpisode(it) ? fmtEpisode(it) : it.title;
      md.season = it.season;
      md.episode = it.episode;
      md.subtitle = episodeLabel(it);
    } else {
      md = new chrome.cast.media.MovieMediaMetadata();
      md.title = d.extra ? `${it.title}: ${d.extra.title}` : it.title;
      if (it.year) md.releaseDate = String(it.year);
    }
    return md;
  },

  // The TV couldn't play what the plan sent. If that had surround sound, try
  // stereo first: it can keep the video as it is. Then transcode once
  // (H.264/AAC plays on every Cast device), then give up and say so.
  castFailed(why) {
    const c = this.casting;
    if (!c || this.closed) return;
    this.logEvent('fallback', `cast to ${c.device} (${this.castProfile()}) ${this.plan?.method}${this.plan?.hls ? ' (HLS)' : ''}: ${why}`);
    if (this.plan?.surround && !this.castStereo()) {
      c.stereo = true;
      toast(`${c.device} couldn’t play this with surround sound. Trying stereo`);
      // Replanning as before: a forced transcode stays one.
      this.replan({ mode: c.failed ? 'transcode' : undefined, resume: true });
      return;
    }
    if (this.plan && this.plan.method !== 'transcode' && c.failed !== this.plan) {
      c.failed = this.plan;
      toast(`${c.device} couldn’t play the ${this.plan.method === 'direct' ? 'original file' : 'repackaged file'}. Transcoding it instead`);
      this.replan({ mode: 'transcode', resume: true });
      return;
    }
    this.showError(`${c.device} couldn’t play this: ${why}.`, { title: 'Can’t cast this' });
  },

  // What the TV reports: position, pause, buffering, the end of the media
  // and its errors.
  onRemoteChange(e) {
    const c = this.casting;
    if (!c || this.closed) return;
    const p = c.player;
    switch (e.field) {
      case 'currentTime':
        if (c.loaded && p.isMediaLoaded) {
          // The SDK can clear the remote player before it reports a disconnect.
          c.start = p.currentTime;
          // Stereo plays where surround failed: start with it next time.
          if (c.stereo && p.currentTime > c.from + 3) this.keepCastStereo();
          this.renderTime();
          this.checkSkip();
          this.checkUpNext();
        }
        break;
      case 'isPaused':
        c.paused = p.isPaused;
        this.playBtn.classList.toggle('alternate', !p.isPaused);
        this.labelButton(this.playBtn, p.isPaused ? 'Play (k)' : 'Pause (k)');
        if (p.isPaused) this.showUI(true);
        this.beat();
        break;
      case 'volumeLevel': case 'isMuted':
        this.syncVolumeControls({ muted: p.isMuted, volume: p.volumeLevel });
        break;
      case 'playerState': {
        if (!c.loaded) break;
        const st = p.playerState;
        const doing = { BUFFERING: 'Buffering', LOADING: 'Buffering', PLAYING: 'Playing', PAUSED: 'Paused' }[st];
        if (doing) this.castText.textContent = `${doing} on ${c.device}`;
        if (st !== 'IDLE') break;
        const reason = c.session.getMediaSession()?.idleReason;
        if (reason === 'FINISHED') { c.loaded = false; this.onEnded(); }
        else if (reason === 'ERROR') { c.loaded = false; this.castFailed('playback stopped with an error'); }
        break;
      }
    }
  },

  // Turning a subtitle track on or off on the TV.
  castSubtitle(idx) {
    const media = this.casting.session.getMediaSession();
    if (!media) return true;
    const s = this.subById(idx);
    const ids = s?.textSub && !this.plan?.burnSubs ? [s.index + 1] : [];
    return new Promise((resolve) => {
      media.editTracksInfo(new chrome.cast.media.EditTracksInfoRequest(ids), () => resolve(true), (e) => {
        toast(`Couldn’t change subtitles on ${this.casting?.device || 'the TV'} (${e?.code || e})`, 'error');
        resolve(false);
      });
    });
  },

  // newSession ends the play session at the current position; the next
  // plan opens a new one.
  newSession() {
    this.sendStop();
    this.stopSent = false;
    this.sessionId = null;
  },

  // ---- the controls, for whichever is playing: the TV or this page ----

  // curTime is the playback position, here or on the TV.
  curTime() {
    const c = this.casting;
    if (!c) return this.video.currentTime;
    return c.loaded && c.player.isMediaLoaded ? c.player.currentTime : c.start;
  },

  isPaused() { return this.casting ? !!this.casting.paused : this.video.paused; },

  castTogglePlay() {
    const c = this.casting;
    c.paused = !c.paused;
    if (c.loaded) c.ctl.playOrPause();
    this.flash(c.paused ? 'pause' : 'play');
  },

  castSeek(t) {
    const c = this.casting;
    c.start = t;
    if (c.loaded) { c.player.currentTime = t; c.ctl.seek(); }
    this.renderTime();
  },

  castVolume(v) {
    const c = this.casting;
    v = Math.min(1, Math.max(0, v));
    if (c.player.isMuted && v > 0) c.ctl.muteOrUnmute();
    c.player.volumeLevel = v;
    c.ctl.setVolumeLevel();
  },

  // Closing the player stops the TV too: nothing would save its progress.
  endCast() {
    if (!this.casting) return;
    this.casting.ctl.removeEventListener(cast.framework.RemotePlayerEventType.ANY_CHANGE, this.casting.onChange);
    try { context().endCurrentSession(true); } catch {}
    this.casting = null;
  },
};
