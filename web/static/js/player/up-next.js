import { protectedEpisode, episodeLabel } from '../spoilers.js';
// What happens at the end of a title: the Up next card and its countdown,
// playing the next episode, and the Finished card when nothing follows.
//
// Player methods (installed on the class in player.js). State they use:
// this.detail.next, this.upNextShown / upNextDismissed / upNextAt /
// upNextEl, this.cdTimer, this.endCard, this.queue.

import { h, icons, toast, fmtEpisode } from '../ui.js';
import { img } from '../api.js';
import { prefs } from '../prefs.js';
import { StartupClock } from './startup.js';
import { nextLabel } from './queue.js';

export const upNext = {
  checkUpNext() {
    const next = this.detail?.next;
    const d = this.duration(), t = this.curTime();
    if (this.live || !next || !d) return this.discardNext();
    const credits = this.credits();
    const at = credits ? credits.start : d - Math.max(20, prefs.get('countdown') + 5);
    if (!this.casting) this.prepareNext(next, at);
    if (this.upNextShown || this.upNextDismissed || this.isPaused() || this.errEl || t < at) return;
    this.upNextShown = true;
    this.upNextAt = at;
    let n = prefs.get('countdown');
    const autoplay = prefs.get('autoplayNext');
    // Skipping credits with autoplay on: no countdown, the next episode starts now.
    if (credits && autoplay && prefs.get('autoSkipCredits') && !this.creditsSkipped) {
      this.creditsSkipped = true;
      toast('Skipped credits');
      this.playNext(true);
      return;
    }
    // One text node: the button's flex gap would split 'Play in 9 s'.
    const label = h('span', null, autoplay ? `Play in ${n}s` : 'Play now');
    // Announced once, not on every tick of the countdown.
    const live = h('span', { class: 'sr-only', 'aria-live': 'polite' });
    const hidden = protectedEpisode(next);
    const name = nextLabel(next, this.item, fmtEpisode, hidden);
    const card = h('div', { class: 'upnext', role: 'region', 'aria-label': 'Up next', onclick: (e) => e.stopPropagation() },
      hidden ? null : h('img', { src: img(next, 'thumb', 480), alt: '' }),
      h('div', { class: 'b' },
        h('div', { class: 'small muted' }, 'Up next'),
        h('b', null, name),
        h('div', { class: 'row' },
          h('button', { class: 'btn primary sm', onclick: () => this.playNext() }, h('span', { html: icons.play, style: { width: '16px', display: 'inline-flex' } }), label),
          h('button', { class: 'btn sm', onclick: () => { this.cancelUpNext(true); this.playBtn.focus(); } }, 'Cancel'))),
      live);
    // Never cover an open menu.
    this.closeMenu();
    this.root.appendChild(card);
    this.upNextEl = card;
    setTimeout(() => { live.textContent = `Up next: ${name}${autoplay ? `, playing in ${n} seconds` : ''}`; }, 100);
    if (autoplay) {
      this.cdTimer = setInterval(() => {
        if (this.isPaused()) return;
        n--;
        label.textContent = `Play in ${n}s`;
        if (n <= 0) { clearInterval(this.cdTimer); this.playNext(true); }
      }, 1000);
    }
  },

  // dismiss: the viewer cancelled Up next, so this episode just ends.
  cancelUpNext(dismiss) {
    this.discardNext();
    clearInterval(this.cdTimer);
    this.cdTimer = null;
    this.upNextEl?.remove();
    this.upNextEl = null;
    if (dismiss) this.upNextDismissed = true;
  },

  onEnded() {
    if (this.live) return this.nextProgram();
    if (this.detail?.next && prefs.get('autoplayNext') && !this.upNextDismissed && !this.systemPaused && !this.holdPause) this.playNext(true);
    else this.onMovieEnd();
  },

  // Nothing plays next: offer the way out, or watching again. No auto-close.
  onMovieEnd() {
    this.cancelUpNext(false);
    this.removeEndCard();
    this.showUI(true);
    if (!this.item || this.errEl) return;
    const it = this.item;
    const card = h('div', { class: 'upnext end-card', role: 'region', 'aria-label': 'Finished', onclick: (e) => e.stopPropagation() },
      h('div', { class: 'b' },
        h('div', { class: 'small muted' }, 'Finished'),
        h('b', null, it.kind === 'episode' ? episodeLabel(it) : it.title),
        h('div', { class: 'row' },
          h('button', { class: 'btn primary sm', onclick: () => this.close() }, 'Back to details'),
          h('button', { class: 'btn sm', onclick: () => { this.removeEndCard(); this.seekTo(0); this.video.play().catch(() => {}); } }, 'Play from start'),
          // Autoplay off or Up next cancelled: the next episode is still a click away.
          this.detail?.next ? h('button', { class: 'btn sm', onclick: () => this.playNext() }, this.detail.next.kind === 'episode' ? `Play ${fmtEpisode(this.detail.next)}` : 'Play next') : null)));
    this.closeMenu(false);
    this.root.appendChild(card);
    this.endCard = card;
    card.querySelector('button').focus();
  },

  removeEndCard() {
    if (!this.endCard) return;
    const hadFocus = this.endCard.contains(document.activeElement);
    this.endCard.remove();
    this.endCard = null;
    if (hadFocus) this.root.focus();
  },

  async playNext(automatic = false) {
    if (this.live) return this.switchChannel(1);
    const next = this.detail?.next;
    if (!next || this.stopped || this.closed || (automatic && (this.systemPaused || this.holdPause))) return;
    const startup = new StartupClock(automatic ? 'autoplay' : 'next');
    const prepared = this.readyNext(next.id);
    if (this.queue) this.queue.pos++;
    this.resetForNext();
    this.startup = startup;
    await this.start(next.id, null, prepared);
    if (this.onClose) this.onChanged = true;
  },
};
