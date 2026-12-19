/** @typedef {import('../../types/api.gen').Item} Item */

// Season actions on a show page: the ⋯ menu beside the season tabs. Kept
// free of the DOM so the menu's contents can be tested on their own.

// seasonMenuItems lists the actions for season s (a season item with
// childCount and unplayedCount, both left out of the JSON when 0) as
// popupMenu items. mark(played) and shuffle() run the actions. A partly
// watched season offers both mark actions.
/** @param {Item} s */
export function seasonMenuItems(s, { mark, shuffle, summary }) {
  const total = s.childCount || 0;
  const items = [];
  if (s.overview?.trim()) items.push({ label: 'Season summary (may contain spoilers)', icon: 'info', onClick: summary });
  if (!total) return [...items, { note: 'No episodes in this season yet' }];
  const unplayed = Math.min(s.unplayedCount || 0, total);
  if (unplayed > 0) items.push({ label: 'Mark season watched', icon: 'check', onClick: () => mark(true) });
  if (unplayed < total) items.push({ label: 'Mark season unwatched', icon: 'check', onClick: () => mark(false) });
  if (total > 1) items.push({ label: 'Shuffle season', icon: 'shuffle', onClick: shuffle });
  return items;
}

// markAllConfirm is the confirmation for marking all n episodes of what
// (a quoted title, plus the season's name for a season) as played or not.
// scope names it in the dialog's title: 'season' or 'show'.
export function markAllConfirm(n, what, played, scope) {
  return {
    message: `Mark all ${n} episode${n === 1 ? '' : 's'} of ${what} as ${played ? 'watched' : 'unwatched'}? This clears resume points${played ? '' : ' and watch history'}.`,
    okLabel: played ? 'Mark watched' : 'Mark unwatched',
    danger: !played,
    title: `Mark ${scope} ${played ? 'watched' : 'unwatched'}?`,
  };
}

// seasonConfirm is markAllConfirm for season s of show showTitle.
/** @param {Item} s */
export const seasonConfirm = (s, showTitle, played) => markAllConfirm(s.childCount || 0, `“${showTitle}” ${s.title}`, played, 'season');
