// The player's menus: Subtitles, Audio, and Settings (quality,
// playback method, speed, chapters, versions, toggles), with their
// sub-pages and arrow-key navigation.
//
// Player methods (installed on the class in player.js). State they use:
// this.menu / menuName / menuPage / menuOpener; choices call back into
// replan(), chooseAudio(), chooseSubtitle() and friends.

import { state } from '../app.js';
import { QUALITIES, prefs, qualityOptions } from '../prefs.js';
import { SUB_STYLE_DEFAULTS, SUB_COLORS, SUB_SIZES, SUB_POSITIONS, SUB_POS, subPosPct, subPosLabel, snapSubPos, subLabel, SUB_FONTS, SUB_OPACITIES, SUB_BG_OPACITIES, SUB_EDGES } from '../substyle.js';
import { h, clear, icons, motionOK, streamLabel, trackName, channelName, METHOD_LABEL, fmtBitrate, fmtTime, fmtBytes } from '../ui.js';
import { versionLabel, rememberFile } from '../versions.js';
import { SPEEDS } from './format.js';
import { canRemoveSub } from './tracks.js';

export const menus = {
  // Two-level menus: a main list of "Label  value ›" rows and toggles; a row
  // opens a sub-page of choices with a back button.
  // restore: focus goes back to the button that opened the menu, if it was
  // inside the menu.
  closeMenu(restore = true) {
    if (!this.menu) return;
    const hadFocus = this.menu.contains(document.activeElement);
    // A short fade out (app.css: .p-menu.closing), none with reduced motion.
    const el = this.menu;
    if (motionOK() && el.isConnected) {
      el.classList.add('closing');
      el.inert = true;
      const done = () => el.remove();
      el.addEventListener('animationend', done, { once: true });
      setTimeout(done, 200);
    } else el.remove();
    this.menu = null; this.menuName = null; this.menuPage = null;
    const opener = this.menuOpener;
    this.menuOpener = null;
    opener?.setAttribute('aria-expanded', 'false');
    if (restore && hadFocus) opener?.focus();
  },

  toggleMenu(name) {
    if (this.menuName === name) { this.closeMenu(); return; }
    this.closeMenu(false);
    this.menuName = name;
    this.menuPage = null;
    this.menuOpener = { tracks: this.ccBtn, audio: this.audioBtn, channels: this.chanBtn }[name] || this.gearBtn;
    this.menuOpener.setAttribute('aria-expanded', 'true');
    this.menu = h('div', { class: 'p-menu', role: 'dialog', 'aria-label': { tracks: 'Subtitles', audio: 'Audio', channels: 'Channels' }[name] || 'Settings', onclick: (e) => e.stopPropagation() });
    this.root.appendChild(this.menu);
    // Use layout offsets so the opening scale doesn't skew the origin.
    const trigger = this.menuOpener.getBoundingClientRect();
    const x = trigger.left + trigger.width / 2 - this.root.getBoundingClientRect().left - this.menu.offsetLeft;
    this.menu.style.transformOrigin = Math.max(0, Math.min(x, this.menu.offsetWidth)) + 'px 100%';
    this.renderMenu();
    // Start on the chosen track, or on the channel list, the channel playing.
    (name !== 'settings' && this.menu.querySelector('.pm-list .pm-opt.on, .pm-chan.on') || this.menu.querySelector('.pm-row, .pm-opt'))?.focus();
    if (name === 'channels') this.loadChannelGuide();
    this.showUI(true);
  },

  // The chapter list opens as a Settings page, so Back leads to Settings.
  toggleChapters() {
    if (this.menuName === 'settings' && this.menuPage === 'chapters') { this.closeMenu(); return; }
    if (this.menuName !== 'settings') this.toggleMenu('settings');
    this.openPage('chapters');
  },

  openPage(page) {
    const from = this.menuPage;
    this.menuPage = page;
    this.renderMenu({ from });
  },

  // Up/Down (and Home/End) move between the menu's controls.
  menuKey(e) {
    const els = [...this.menu.querySelectorAll('button:not(:disabled), input:not(:disabled)')];
    if (!els.length) return;
    const i = els.indexOf(document.activeElement);
    const n = els.length;
    const next = { ArrowDown: i < 0 ? 0 : (i + 1) % n, ArrowUp: i < 0 ? n - 1 : (i - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
    els[next].focus();
  },

  qualityLabel(k) {
    const q = QUALITIES.find(([v]) => v === k);
    return q ? q[1] : 'Original';
  },

  // Re-renders the open menu. Focus follows: to Back when a sub-page opens,
  // to the row it came from when going back (opts.from), otherwise it stays
  // on the same control (e.g. a timing step).
  renderMenu(opts) {
    const m = this.menu;
    if (!m) return;
    const active = m.contains(document.activeElement) ? /** @type {HTMLElement} */ (document.activeElement) : null;
    const key = active?.dataset.key;
    clear(m);
    m.classList.remove('pm-wide', 'peek');
    this.fillMenu(m);
    let target = null;
    if (opts && 'from' in opts) target = this.menuPage ? m.querySelector('.pm-back') : m.querySelector(`[data-key="${opts.from}"]`) || m.querySelector('.pm-row');
    else if (key) target = m.querySelector(`[data-key="${key}"]`);
    if (target || active) (target || m.querySelector('.pm-row, .pm-opt'))?.focus();
  },

  fillMenu(m) {
    if (this.menuName === 'channels') { this.fillChannels(m); return; }
    const row = (label, value, page) => h('button', { class: 'pm-row', 'data-key': page, onclick: () => this.openPage(page) },
      h('span', { class: 'pm-label' }, label), h('span', { class: 'pm-val' }, value), h('span', { class: 'pm-chev', html: icons.chevR }));
    const sw = (label, on, set, hint) => h('label', { class: 'pm-row pm-toggle' },
      h('span', { class: 'pm-label' }, label, hint ? h('small', null, hint) : null),
      h('span', { class: 'switch' }, h('input', { type: 'checkbox', 'data-key': `sw-${label}`, checked: on, onchange: (e) => set(e.target.checked) }), h('i')));
    // Choices are a radio group; actions (e.g. 'Search online…') follow it.
    // back: the page Back returns to (the main list by default).
    const head = (title, back = null) => m.append(h('div', { class: 'pm-head' },
      h('button', { class: 'pm-back', 'data-key': 'back', html: icons.chevL, 'aria-label': 'Back', onclick: () => this.openPage(back) }), h('b', null, title)));
    const opt = (it, role) => h('button', { class: `pm-opt ${it.active ? 'on' : ''}`, role, 'aria-checked': role ? String(!!it.active) : null, 'data-key': it.key || null, onclick: it.on },
      h('span', { class: 'ck', html: it.active ? icons.check : '' }),
      h('span', { class: 'pm-opt-l' }, it.label, it.sub ? h('small', null, it.sub) : null),
      it.right ? h('span', { class: 'pm-val' }, it.right) : null);
    const page = (title, items, back = null) => {
      head(title, back);
      m.append(h('div', { class: 'pm-list', role: 'radiogroup', 'aria-label': title }, items.filter((it) => !it.action).map((it) => opt(it, 'radio'))));
      for (const it of items.filter((x) => x.action)) m.append(opt(it, null));
    };
    // A live stream has no file, tracks, speed, quality, method or chapters
    // to choose (the server sends it as it comes): just the stats.
    if (this.live?.stream) {
      m.append(h('div', { class: 'pm-title' }, 'Settings'));
      m.append(sw('Stats for nerds', !!this.statsEl, () => this.toggleStats(), 'Shortcut: I'));
      return;
    }
    const auds = (this.file.info?.streams || []).filter((s) => s.type === 'audio');
    const styleCustom = () => Object.keys(SUB_STYLE_DEFAULTS).some((k) => k !== 'subSize' && k !== 'subPos' && String(prefs.get(k)) !== String(SUB_STYLE_DEFAULTS[k]));
    // Subtitle timing: nudges either way, and the offset itself resets it.
    const timing = () => {
      const off = this.subOffset || 0;
      const fmt = `${off > 0 ? '+' : ''}${off.toFixed(1)}s`;
      const step = (d) => h('button', { class: 'pm-step', 'data-key': `step-${d}`, 'aria-label': `Subtitles ${d > 0 ? 'later' : 'earlier'} by ${Math.abs(d)} seconds`, onclick: () => this.setSubOffset(Math.round((off + d) * 10) / 10) }, d > 0 ? `+${d}` : `${d}`);
      return h('div', { class: 'pm-row pm-stepper pm-timing', role: 'group', 'aria-label': 'Subtitle timing' },
        h('span', { class: 'pm-label' }, 'Timing', h('small', null, 'Keys G / H')),
        h('div', { class: 'pm-steps' }, step(-0.5), step(-0.1),
          h('button', { class: 'pm-step pm-zero', 'data-key': 'step-zero', title: 'Reset', 'aria-label': `Reset subtitle timing (now ${fmt})`, onclick: () => this.setSubOffset(0) }, fmt),
          step(0.1), step(0.5)));
    };
    // A native range slider (arrow keys and screen readers work as usual) with
    // its value in words; set runs on every move, snap adjusts a pointer drag.
    // While adjusting a slider, the rest of the menu fades on small screens so the
    // subtitles behind it show.
    /** @param {string} label @param {{ min: number, max: number, value: number, text: (v: number) => string, set: (v: number) => void, snap?: (v: number) => number, ticks: number[] }} o */
    const slider = (label, { min, max, value, text, set, snap, ticks }) => {
      const out = h('span', { class: 'pm-val' }, text(value));
      let dragging = false;
      const input = h('input', { type: 'range', class: 'pm-range', min, max, step: 1, value, 'data-key': `range-${label}`, 'aria-label': `Subtitle ${label.toLowerCase()}`, 'aria-valuetext': text(value) });
      const row = h('div', { class: 'pm-row pm-stepper pm-timing pm-slider' }, h('span', { class: 'pm-label' }, label, out), input,
        h('div', { class: 'pm-ticks', 'aria-hidden': 'true' }, ticks.map((t) => h('i', { style: { left: `${((t - min) / (max - min)) * 100}%` } }))));
      let timer = 0;
      const peek = () => { clearTimeout(timer); m.classList.add('peek'); row.classList.add('live'); };
      const end = () => {
        clearTimeout(timer);
        dragging = false;
        if (row.parentElement === m) m.classList.remove('peek');
        row.classList.remove('live');
      };
      input.addEventListener('pointerdown', () => { dragging = true; peek(); });
      for (const ev of ['pointerup', 'pointercancel', 'blur']) input.addEventListener(ev, end);
      input.addEventListener('input', () => {
        // Native keyboard and assistive input have no pointerup. Match the
        // sample caption's lifetime and restart it on each adjustment.
        if (!dragging) { peek(); timer = setTimeout(end, 1500); }
        const v = dragging && snap ? snap(+input.value) : +input.value;
        input.value = String(v);
        out.textContent = text(v);
        input.setAttribute('aria-valuetext', text(v));
        set(v);
        this.previewSubs();
      });
      return row;
    };
    const subs = this.file.subtitles || [];
    // Below 900px the menu spans the subtitles: close it so the change shows.
    const styled = (back = null) => (matchMedia('(max-width: 900px)').matches ? this.closeMenu() : this.openPage(back));
    // A subtitle style choice: saved, applied at once, then back to Style.
    const choose = (title, key, list) => page(title, list.map(([k, l, sub]) => ({
      label: l, sub: typeof sub === 'string' ? sub : null, active: String(prefs.get(key)) === String(k),
      right: list === colors ? swatch(k) : null,
      on: () => { prefs.set(key, k); this.applySubStyle(); styled('style'); },
    })), 'style');
    const swatch = (k) => h('i', { class: 'pm-swatch', style: { background: (SUB_COLORS.find((c) => c[0] === k) || [])[2] } });
    const colors = SUB_COLORS.map(([k, l]) => [k, l]);

    if (this.menuName === 'tracks') {
      const cur = this.subById(this.subtitle);
      const imageSub = cur && !cur.textSub;
      switch (this.menuPage) {
        case 'subs':
          return page('Subtitles', [
            { label: 'Off', active: this.subtitle < 0, on: () => { this.chooseSubtitle(-1); this.closeMenu(); } },
            ...subs.map((s) => ({ label: streamLabel(s), active: this.subtitle === s.index, on: () => { this.chooseSubtitle(s.index); this.closeMenu(); } })),
            // Hidden when search isn't set up, unless there are downloads this user may remove.
            state.caps?.subtitleSearch !== false || subs.some((s) => s.downloaded && canRemoveSub(s))
              ? { label: 'Search online…', sub: 'OpenSubtitles.com', action: true, on: () => { this.closeMenu(); this.searchSubtitles(); } } : null,
          ].filter(Boolean));
        case 'subopts': {
          // Everything about how subtitles look and line up, on one page.
          head('Subtitle settings');
          if (cur && (cur.textSub || this.pgs)) m.append(timing());
          const sizes = SUB_SIZES.map(([k]) => k), si = Math.max(0, sizes.indexOf(prefs.get('subSize')));
          m.append(slider('Size', {
            min: 0, max: sizes.length - 1, value: si, text: (i) => String(SUB_SIZES[i][1]), ticks: sizes.map((_, i) => i),
            set: (i) => { prefs.set('subSize', sizes[i]); this.applySubStyle(); },
          }));
          m.append(slider('Position', {
            min: SUB_POS.min, max: SUB_POS.max, value: subPosPct(prefs.get('subPos')), text: subPosLabel, snap: snapSubPos,
            ticks: SUB_POSITIONS.map(([p]) => p),
            set: (v) => { prefs.set('subPos', v); this.applySubStyle(); },
          }));
          if (!imageSub) {
            m.append(h('div', { class: 'pm-sep' }));
            m.append(row('Style', styleCustom() ? 'Custom' : 'Default', 'style'));
          }
          return;
        }
        case 'style': {
          const srow = (label, value, pg, sw2) => {
            const r = row(label, value, pg);
            if (sw2) r.querySelector('.pm-val').prepend(swatch(sw2));
            return r;
          };
          head('Subtitle style', 'subopts');
          m.append(srow('Font', subLabel(SUB_FONTS, prefs.get('subFont')) || 'Sans-serif', 'sFont'));
          m.append(srow('Text color', subLabel(SUB_COLORS, prefs.get('subColor')) || 'White', 'sColor', prefs.get('subColor')));
          m.append(srow('Text opacity', subLabel(SUB_OPACITIES, prefs.get('subOpacity')) || '100%', 'sOpacity'));
          m.append(sw('Bold', prefs.get('subWeight') !== 'normal', (v) => { prefs.set('subWeight', v ? 'bold' : 'normal'); this.applySubStyle(); }));
          m.append(h('div', { class: 'pm-sep' }));
          m.append(sw('Background box', prefs.get('subBg'), (v) => { prefs.set('subBg', v); this.applySubStyle(); this.renderMenu(); }));
          // Rows that don't apply stay in place, disabled, so toggling never moves the menu.
          const off = (r, on) => { r.disabled = !on; return r; };
          m.append(off(srow('Background color', subLabel(SUB_COLORS, prefs.get('subBgColor')) || 'Black', 'sBgColor', prefs.get('subBgColor')), prefs.get('subBg')));
          m.append(off(srow('Background opacity', subLabel(SUB_BG_OPACITIES, prefs.get('subBgOpacity')) || `${Math.round(prefs.get('subBgOpacity') * 100)}%`, 'sBgOpacity'), prefs.get('subBg')));
          m.append(srow('Edge', subLabel(SUB_EDGES, prefs.get('subEdge')) || 'Automatic', 'sEdge'));
          m.append(off(srow('Edge color', subLabel(SUB_COLORS, prefs.get('subEdgeColor')) || 'Black', 'sEdgeColor', prefs.get('subEdgeColor')), prefs.get('subEdge') !== 'none'));
          m.append(h('div', { class: 'pm-sep' }));
          m.append(h('button', { class: 'pm-opt', 'data-key': 'sReset', onclick: () => {
            for (const k of Object.keys(SUB_STYLE_DEFAULTS)) if (k !== 'subSize' && k !== 'subPos') prefs.set(k, SUB_STYLE_DEFAULTS[k]);
            this.applySubStyle(); this.renderMenu();
          } }, h('span', { class: 'ck' }), h('span', { class: 'pm-opt-l' }, 'Reset style', h('small', null, 'Size and position stay'))));
          if (this.jassub) m.append(h('p', { class: 'pm-note' }, 'Styled (ASS) subtitles keep their own font.'));
          return;
        }
        case 'sFont': return choose('Font', 'subFont', SUB_FONTS.map(([k, l]) => [k, l]));
        case 'sColor': return choose('Text color', 'subColor', colors);
        case 'sOpacity': return choose('Text opacity', 'subOpacity', SUB_OPACITIES);
        case 'sBgColor': return choose('Background color', 'subBgColor', colors);
        case 'sBgOpacity': return choose('Background opacity', 'subBgOpacity', SUB_BG_OPACITIES);
        case 'sEdge': return choose('Edge', 'subEdge', SUB_EDGES);
        case 'sEdgeColor': return choose('Edge color', 'subEdgeColor', colors);
      }
      // Main page: the subtitle list, so a pick is one click; how subtitles
      // look and their timing are one row away.
      const subLabel2 = (s) => ({ label: trackName(s) + (s.forced ? ' (Forced)' : '') + (s.hearingImpaired ? ' (SDH)' : ''),
        sub: [s.external ? 'External' : '', s.downloaded ? 'Downloaded' : '', !s.textSub && s.codec !== 'hdmv_pgs_subtitle' ? 'Burned in' : ''].filter(Boolean).join(' · '), key: `s-${s.index}` });
      m.append(h('div', { class: 'pm-title' }, 'Subtitles'));
      m.append(h('div', { class: 'pm-list', role: 'radiogroup', 'aria-label': 'Subtitles' }, [
        { label: 'Off', key: 's-off', active: this.subtitle < 0, on: () => { this.chooseSubtitle(-1); this.closeMenu(); } },
        ...subs.map((s) => ({ ...subLabel2(s), active: this.subtitle === s.index, on: () => { this.chooseSubtitle(s.index); this.closeMenu(); } })),
      ].map((it) => opt(it, 'radio'))));
      if (state.caps?.subtitleSearch !== false || subs.some((s) => s.downloaded && canRemoveSub(s))) {
        m.append(h('button', { class: 'pm-opt pm-action', 'data-key': 'search', onclick: () => { this.closeMenu(); this.searchSubtitles(); } },
          h('span', { class: 'ck', html: icons.search || '' }), h('span', { class: 'pm-opt-l' }, 'Search online…')));
      }
      if (imageSub && this.plan?.burnSubs) return;
      m.append(h('div', { class: 'pm-sep' }));
      const off = this.subOffset || 0;
      const summary = [off ? `${off > 0 ? '+' : ''}${off.toFixed(1)}s` : '', subLabel(SUB_SIZES, prefs.get('subSize')) || 'Medium', !imageSub && styleCustom() ? 'custom style' : ''].filter(Boolean).join(' · ');
      m.append(row('Subtitle settings', summary, 'subopts'));
      return;
    }

    if (this.menuName === 'audio') {
      m.append(h('div', { class: 'pm-title' }, 'Audio'));
      if (auds.length > 1) {
        m.append(h('div', { class: 'pm-list', role: 'radiogroup', 'aria-label': 'Audio' }, auds.map((a) => opt({
          label: trackName(a), sub: [(a.codec || '').toUpperCase(), channelName(a.channels)].filter(Boolean).join(' '), key: `a-${a.index}`,
          active: this.audio === a.index, on: () => { if (a.index !== this.audio) this.chooseAudio(a.index); this.closeMenu(); },
        }, 'radio'))));
      }
      if (auds.length && this.fxAvailable()) {
        m.append(h('div', { class: 'pm-chips', role: 'group', 'aria-label': 'Sound' },
          /** @type {[string, string, string, () => void][]} */ ([['nightMode', 'Night mode', 'Quiet parts louder, loud parts quieter', () => this.applyFx()],
            ['voiceBoost', 'Boost voices', 'Clearer dialogue', () => { this.applyFx(); if (this.voiceNeedsReplan()) this.replan(); }]]).map(([k, l, tip, apply]) => h('button', {
            class: `pm-chip${prefs.get(k) ? ' on' : ''}`, 'aria-pressed': String(!!prefs.get(k)), title: tip, 'data-key': `fx-${k}`,
            onclick: () => { prefs.set(k, !prefs.get(k)); apply(); this.renderMenu(); },
          }, h('span', { class: 'ck', html: prefs.get(k) ? icons.check : '' }), l))));
      }
      return;
    }

    // settings
    const src = this.file?.info?.bitrate ? Math.round(this.file.info.bitrate / 1000) : 0;
    // Transcoding off on the server: no Transcode method and no bitrate limits.
    const transcode = state.caps?.transcode !== false;
    const modes = [
      ['auto', 'Automatic', transcode ? `${METHOD_LABEL.direct}, then ${METHOD_LABEL.remux}, then ${METHOD_LABEL.transcode}` : `${METHOD_LABEL.direct}, then ${METHOD_LABEL.remux}`],
      ['direct', METHOD_LABEL.direct, 'Original file'],
      ['remux', METHOD_LABEL.remux, 'New container; video untouched'],
      ['transcode', METHOD_LABEL.transcode, 'Re-encode on the server'],
      ['hls', 'HLS', 'For AirPlay and older devices'],
    // HLS needs native support (Safari, iOS); elsewhere it only falls back.
    ].filter(([k]) => (k !== 'hls' || this.mode === 'hls' || this.nativeHls()) && (k !== 'transcode' || transcode));
    const upper = (t) => t.charAt(0).toUpperCase() + t.slice(1);
    // [pref, label, short name for the summary, apply]
    /** @type {() => [string, string, string, ((on: boolean) => void)?][]} */
    const autoOpts = () => [
      ['autoSkipIntro', 'Skip intros', 'intros'],
      ['autoSkipCredits', 'Skip credits', 'credits'],
      ['autoplayNext', 'Autoplay next episode', 'next episode', (v) => { if (!v) this.cancelUpNext(false); }],
    ];
    switch (this.menuPage) {
      case 'quality':
        return page('Quality', qualityOptions({ maxHeight: state.caps?.maxTranscodeHeight, srcHeight: this.file?.height, srcKbps: src})
          .filter(([k]) => !k || !src || k <= src * 1.5 || k === this.quality).map(([k, l]) => ({
          label: l, active: this.quality === k, right: k === 0 && src ? fmtBitrate(src * 1000) : '',
          on: () => { this.quality = k; prefs.set('quality', k); this.closeMenu(); this.replan(); },
        })));
      case 'advanced':
        // The playback method is a fix for a file that won't play, so it
        // sits with the diagnostics rather than with the everyday controls.
        page('Advanced', modes.map(([k, l, d]) => ({ label: l, sub: d, key: `mode-${k}`, active: this.mode === k, on: () => { this.mode = k; prefs.set('mode', k); this.fallbacks = 0; this.swEncode = false; this.noClientAudio = false; this.noClientRemux = false; this.closeMenu(); this.replan(); } })));
        m.querySelector('.pm-list').before(sw('Stats for nerds', !!this.statsEl, () => this.toggleStats(), 'Shortcut: I'), h('div', { class: 'pm-sep' }), h('div', { class: 'pm-title pm-subtitle' }, 'Playback method'));
        return;
      case 'auto':
        head('Autoplay & skipping');
        for (const [k, l, , apply] of autoOpts()) m.append(sw(l, prefs.get(k), (v) => { prefs.set(k, v); apply?.(v); }));
        return;
      case 'speed':
        // The default rate survives load(), so the speed outlasts track,
        // quality and method changes, fallbacks and the next episode.
        return page('Speed', SPEEDS.map((sp) => ({ label: sp === 1 ? 'Normal' : `${sp}x`, active: this.video.playbackRate === sp, on: () => { this.video.defaultPlaybackRate = this.video.playbackRate = sp; this.openPage(null); } })));
      case 'chapters': {
        const list = this.chapters(), cur = this.chapterAt(this.curTime(), list);
        return page('Chapters', list.map((c, i) => ({ label: c.label, right: fmtTime(c.start), active: i === cur, on: () => { this.seekTo(c.start); this.closeMenu(); } })));
      }
      case 'cast':
        // The receiver can't say what it decodes: the viewer says what it is.
        return page('Cast device', (state.caps?.castProfiles || []).map((p) => ({
          label: p.label, sub: p.note, active: this.castProfile() === p.key,
          on: () => { this.closeMenu(); if (p.key !== this.castProfile()) this.setCastProfile(p.key); },
        })));
      case 'version':
        return page('Version', this.files.map((f) => ({ label: versionLabel(f, this.files, { size: false }), right: fmtBytes(f.size), active: this.file.id === f.id, on: () => { this.file = { ...f, subtitles: f.subtitles }; rememberFile(this.item.id, f.id, this.files); this.chaptersDrawn = false; this.closeMenu(); this.replan(); } })));
    }
    m.append(h('div', { class: 'pm-title' }, 'Settings'));
    // Everyday controls first; set-and-forget preferences and the
    // diagnostics are one level down.
    if (this.casting) m.append(row('Cast device', this.castProfileLabel(), 'cast'));
    // The TV plays at normal speed (the Default Media Receiver has no speed control).
    else m.append(row('Speed', this.video.playbackRate === 1 ? 'Normal' : `${this.video.playbackRate}x`, 'speed'));
    if (transcode) m.append(row('Quality', this.qualityLabel(this.quality), 'quality'));
    const chaps = this.chapters();
    if (chaps.length > 1) m.append(row('Chapters', chaps[this.chapterAt(this.curTime(), chaps)]?.label || chaps[0].label, 'chapters'));
    if (this.files.length > 1) m.append(row('Version', versionLabel(this.files.find((f) => f.id === this.file.id) || this.file, this.files, { size: false }), 'version'));
    m.append(h('div', { class: 'pm-sep' }));
    const auto = autoOpts().filter(([k]) => prefs.get(k)).map(([, , short]) => short);
    m.append(row('Autoplay & skipping', auto.length ? upper(auto.join(', ')) : 'Off', 'auto'));
    m.append(row('Advanced', this.statsEl ? 'Stats on' : this.mode === 'auto' ? '' : (modes.find(([k]) => k === this.mode) || modes[0])[1], 'advanced'));
  },
};
