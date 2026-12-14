// Missing and upcoming episodes on a show page: the episodes the show's
// metadata provider lists that aren't in the library (GET /api/items/{id}/missing).
// Air dates are calendar dates ("2024-03-05", the day it aired where it was
// broadcast), so they're compared with the viewer's local date as strings
// and formatted in UTC, which never shifts them a day (#46).

/** @typedef {import('../../types/api.gen').GuideEpisode} GuideEpisode */

/** The viewer's local date as YYYY-MM-DD. */
export function localDay(now = new Date()) {
  const p = (n) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

/**
 * Whether a guide episode has aired: before today (one airing today may
 * not have yet, and an undated one hasn't).
 */
export const aired = (/** @type {GuideEpisode} */ m, today) => !!m.airDate && m.airDate < today;

function fmtDay(day, today, weekday) {
  const opts = /** @type {Intl.DateTimeFormatOptions} */ ({ month: 'short', day: 'numeric', timeZone: 'UTC', ...(weekday && { weekday: 'short' }) });
  if (day.slice(0, 4) !== today.slice(0, 4)) opts.year = 'numeric';
  const d = new Date(`${day}T00:00:00Z`);
  return Number.isNaN(d.getTime()) ? day : d.toLocaleDateString(undefined, opts);
}

/**
 * The line under a missing episode's title: "Aired Mar 5, 2024",
 * "Airs Tue, Dec 22", "Airs today" or "Air date not announced".
 * @param {GuideEpisode} m
 */
export function missingLabel(m, today) {
  if (!m.airDate) return 'Air date not announced';
  if (m.airDate === today) return 'Airs today';
  if (aired(m, today)) return `Aired ${fmtDay(m.airDate, today, false)}`;
  return `Airs ${fmtDay(m.airDate, today, true)}`;
}

/**
 * A season's rows: its episodes with the missing ones slotted in by
 * number. Episodes keep their order; a missing one goes before the first
 * episode numbered after it.
 * @template E
 * @param {(E & { episode: number })[]} eps
 * @param {GuideEpisode[]} missing every missing episode of the show
 * @param {number} season
 * @returns {({ e: E } | { m: GuideEpisode })[]}
 */
export function mergeSeason(eps, missing, season) {
  const mine = missing.filter((m) => m.season === season).sort((a, b) => a.episode - b.episode);
  /** @type {({ e: E } | { m: GuideEpisode })[]} */
  const out = [];
  let i = 0;
  for (const e of eps) {
    while (i < mine.length && mine[i].episode < e.episode) out.push({ m: mine[i++] });
    out.push({ e });
  }
  while (i < mine.length) out.push({ m: mine[i++] });
  return out;
}

/**
 * Seasons with missing episodes and no season in the library, in order.
 * @param {GuideEpisode[]} missing
 * @param {number[]} have the library's season numbers
 */
export function absentSeasons(missing, have) {
  const set = new Set(have);
  return [...new Set(missing.map((m) => m.season))].filter((s) => s > 0 && !set.has(s)).sort((a, b) => a - b);
}

/**
 * The summary below the season tabs: "3 missing episodes · Next: S2 E5
 * airs Tue, Dec 22", or '' when nothing is missing or coming.
 * @param {GuideEpisode[]} missing
 */
export function missingSummary(missing, today) {
  const gone = missing.filter((m) => aired(m, today)).length;
  const next = missing.filter((m) => m.airDate && m.airDate >= today).sort((a, b) => a.airDate.localeCompare(b.airDate) || a.season - b.season || a.episode - b.episode)[0];
  const parts = [];
  if (gone) parts.push(`${gone} missing episode${gone === 1 ? '' : 's'}`);
  if (next) parts.push(`Next: S${next.season} E${next.episode} ${missingLabel(next, today).replace(/^Airs/, 'airs')}`);
  return parts.join(' · ');
}

/**
 * A season tab's note: "2 missing", "1 upcoming", or '' when it has none.
 * @param {GuideEpisode[]} missing
 */
export function seasonNote(missing, season, today) {
  const mine = missing.filter((m) => m.season === season);
  const gone = mine.filter((m) => aired(m, today)).length;
  if (gone) return `${gone} missing`;
  return mine.length ? `${mine.length} upcoming` : '';
}
