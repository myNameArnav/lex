// What the Play on TV remote offers to skip, by the player's rules
// (player/skip-segments.js). Free of the DOM so it can be tested on its own.

/** @typedef {import('../../types/api.gen').screenPlayView} Play */

/**
 * skipNow is what to skip at t: the intro, or the end credits. With an
 * episode after them the credits lead to it (next), as Up next does in the
 * browser; else `to` is where to go on. null when there is nothing to skip.
 * @param {Pick<Play, 'skips' | 'next' | 'duration'>} p @param {number} t
 */
export function skipNow(p, t) {
  const seg = p.skips.find((s) => t >= s.start - 0.5 && t < s.end - 1.5);
  if (!seg) return null;
  if (seg.kind === 'intro') return { label: 'Skip intro', to: seg.end, next: false };
  if (p.next) return { label: `Play ${p.next}`, to: 0, next: true };
  // Credits that run to the end finish the title; after others something may
  // follow, like a scene.
  return { label: 'Skip credits', to: p.duration && seg.end >= p.duration - 5 ? p.duration : seg.end, next: false };
}
