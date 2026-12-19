import { prefs } from './prefs.js';
import { h, fmtEpisode, fmtProgram, toggle, icons, lazyImg } from './ui.js';

// Only a positive watched flag is enough. Queue entries and guide results
// may have no user data, and a resume position isn't a completed episode.
export function protectedEpisode(it) {
  return prefs.get('hideSpoilers') && it?.kind === 'episode' && it.userData?.played !== true;
}

export function episodeLabel(it) {
  return protectedEpisode(it) ? fmtEpisode(it) : `${fmtEpisode(it)} · ${it.title}`;
}

// External players often display the final path component as a title.
export function streamName(it, name) {
  if (!protectedEpisode(it)) return name || 'video.mkv';
  return 'episode' + (name?.match(/\.[a-z0-9]{2,5}$/i)?.[0] || '.mkv');
}

export function programLabel(it) {
  return protectedEpisode(it) ? [it.showTitle, fmtEpisode(it)].filter(Boolean).join(' · ') : fmtProgram(it);
}

export function spoilerControl(redraw) {
  return h('label', { class: 'spoiler-control' },
    h('span', null, 'Hide spoilers', h('span', { class: 'small muted' }, ' · All shows on this account')),
    toggle(prefs.get('hideSpoilers'), checked => {
      prefs.set('hideSpoilers', checked);
      redraw();
    }, 'Hide spoilers for all shows on your account'));
}

// The caller replaces only its own rendering. Never change a cached item,
// navigation state or the watch flag to reveal an episode.
export function revealButton(label, reveal, style = 'plain-link') {
  return h('button', { class: style + ' reveal-details', type: 'button', 'aria-label': 'Reveal details for ' + label,
    onclick: e => { e.stopPropagation(); reveal(); } }, h('span', { html: icons.eye, 'aria-hidden': 'true' }), 'Reveal details');
}

// Reuse the show's existing hero URL. Without a hero, use the same
// theme-aware fallback as cards, without requesting another image.
export function episodeArt(it, backdrop = '') {
  const label = h('span', { class: 'ph episode-placeholder', 'aria-hidden': 'true' }, fmtEpisode(it));
  return backdrop ? [label, lazyImg(backdrop, '')] : label;
}
