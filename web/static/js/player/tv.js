// Moving playback from this page to a TV (tv-remote.js has the TV's side).
// This page goes on playing until the TV has started, so nothing is lost if
// it doesn't. Where Play on TV is available it takes the place of the
// browser's own Cast button (player/cast.js).
//
// Player methods (installed on the class in player.js). State they use:
// this.tvBox with its buttons, and this.moving ({ tv, sent }) while a TV starts.

import { api } from '../api.js';
import { state } from '../app.js';
import { prefs } from '../prefs.js';
import { h, icons, toast } from '../ui.js';

const POLL = 600;

export const toTv = {
  // buildTv makes the button: the TV used last, with another button to
  // choose a different one. null where a TV can't take over.
  buildTv() {
    if (this.live || this.extra || !state.caps?.playOnTv) return null;
    const stop = (fn) => (e) => { e.stopPropagation(); fn(); };
    this.tvText = h('span', { class: 'p-tvtext' });
    this.tvBtn = h('button', { class: 'p-tvbtn', type: 'button', onclick: stop(() => this.tvButton()) }, h('span', { html: icons.tv, 'aria-hidden': 'true' }), this.tvText);
    this.tvMore = h('button', { class: 'pbtn p-tvmore', type: 'button', title: 'Choose another TV', 'aria-label': 'Choose another TV', 'aria-haspopup': 'dialog', html: icons.chevR, onclick: stop(() => this.pickTv()) });
    this.tvBox = h('div', { class: 'p-tvs' }, this.tvBtn, this.tvMore);
    this.paintTv();
    return this.tvBox;
  },

  // paintTv shows which TV the button leads to, or with `say`, what the TV
  // that is starting is doing.
  paintTv(say = '') {
    const last = prefs.get('lastTv');
    this.tvBox.classList.toggle('moving', !!this.moving);
    this.tvMore.hidden = !last || !!this.moving;
    const text = say || last?.name || '';
    if (this.tvText.textContent !== text) this.tvText.textContent = text;
    this.labelButton(this.tvBtn, this.moving ? `${say}. Press to stay here (t)` : last ? `Play on ${last.name} (t)` : 'Play on TV (t)');
    if (this.moving || last) this.tvBtn.removeAttribute('aria-haspopup'); else this.tvBtn.setAttribute('aria-haspopup', 'dialog');
  },

  tvButton() {
    if (!this.tvBox) return;
    const last = prefs.get('lastTv');
    if (this.moving) this.stayHere();
    else if (last) this.moveTo(last);
    else this.pickTv();
  },

  async pickTv() {
    if (this.moving || this.closed) return;
    this.closeMenu();
    const { pickTV } = await import('../tv-remote.js');
    if (!this.closed && !this.root.querySelector('.modal-bg')) pickTV({ parent: this.root, onPick: (tv) => this.moveTo(tv) });
  },

  // moveTo starts this title on the TV, from here and with these tracks.
  /** @param {{ id: string, name: string }} tv */
  async moveTo(tv) {
    if (this.moving || this.closed || !this.item || !this.file || this.stopped) return;
    const m = this.moving = { tv, sent: false };
    const live = () => this.moving === m;
    this.paintTv(`Starting on ${tv.name}…`);
    const at = this.started ? this.video.currentTime : this.startPosition || 0;
    const paused = this.started && this.video.paused;
    // The TV may need the transcode that this page is using.
    const gaveUp = this.plan?.method === 'transcode';
    if (gaveUp) {
      this.newSession();
      this.discardNext();
      this.video.pause();
      this.teardown();
      this.showSpinner(true);
    }
    const { sendToTV, refreshRemote } = await import('../tv-remote.js');
    const audio = this.file.audio?.find((a) => a.index === this.audio);
    let why = null;
    try {
      const sent = await sendToTV(tv, {
        itemId: this.item.id, fileId: this.file.id, start: at, paused, audio: this.audio, audioLang: audio?.language || this.tracks?.audioLang || '', subtitle: this.subtitle,
        // The TV goes on in the order of the show, unless it is told another.
        queue: this.queue ? this.queue.items.slice(this.queue.pos + 1).map((it) => it.id) : undefined,
        autoplay: !!prefs.get('autoplayNext'),
      }, { parent: this.root });
      m.sent = sent;
      // Called off before the TV had been told to start. If it is starting
      // something newer by now, that has replaced this.
      if (sent && !live() && !this.moving) this.stopTv(tv);
      if (sent && live()) {
        await this.untilOnTv(tv, live);
        if (live()) {
          prefs.set('lastTv', { id: tv.id, name: tv.name });
          this.moving = null;
          this.close();
          refreshRemote();
          return;
        }
      }
    } catch (e) {
      why = e;
    }
    if (live()) this.moving = null;
    if (this.closed) return;
    this.paintTv();
    if (why) toast(why.message, 'error');
    if (!gaveUp || this.moving) return;
    this.holdPause = paused;
    this.loadPlan(at).catch((e) => { if (!this.closed) this.planFailed(e); });
  },

  // untilOnTv waits until the TV shows the title, or throws why it won't.
  async untilOnTv(tv, live) {
    for (;;) {
      const { playing } = await api('/api/screens/playing');
      if (!live()) return;
      const p = playing.find((x) => x.screen.id === tv.id);
      if (!p) throw new Error(`It was stopped on ${tv.name}`);
      if (p.state === 'failed') {
        this.stopTv(tv);
        throw new Error(p.error);
      }
      if (p.state === 'playing' || p.state === 'paused') return;
      this.paintTv(p.state === 'waiting' ? `Allow Lex on ${tv.name}` : `Starting on ${tv.name}…`);
      await new Promise((r) => setTimeout(r, POLL));
      if (!live()) return;
    }
  },

  // stayHere calls it off while the TV is still starting.
  stayHere() {
    const m = this.moving;
    if (!m) return;
    this.moving = null;
    this.paintTv();
    if (m.sent) this.stopTv(m.tv);
  },

  stopTv(tv) {
    api(`/api/screens/${tv.id}/control`, { method: 'POST', body: { action: 'stop' } }).catch(() => {});
  },
};
