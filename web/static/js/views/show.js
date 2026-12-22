import { protectedEpisode, spoilerControl, revealButton, episodeArt } from '../spoilers.js';
// A show's page: seasons, episodes, and the show's actions (shuffle, resume).

import { h, clear, icons, fmtDuration, toast, spinner, lazyImg, popupMenu, modal, confirmDialog, run, fmtEpisode, datedEpisode, fmtAirDate, plural } from '../ui.js';
import { api, img, backdropURL } from '../api.js';
import { openPlayer, isPlayerOpen } from '../player-loader.js';
import { seasonMenuItems, seasonConfirm } from '../season.js';
import { replaceHash, play, refreshSoft } from '../app.js';
import { progressBar, scroller } from './cards.js';
import { linesButton } from './lines.js';
import { ink, settle } from '../motion.js';
import { prefs } from '../prefs.js';
import { localDay, aired, missingLabel, mergeSeason, absentSeasons, missingSummary, seasonNote } from '../missing.js';
import { trailerButton, extrasRow, hero, heroPoster, facts, episodeCompat, watchedButton, favButton, watchlistButton, genreLinks, moreButton, castRow, retryWhileFetching } from './title.js';

/** @typedef {import('../../../types/api.gen').Item} Item */
/** @typedef {import('../../../types/api.gen').UserData} UserData */
/** @typedef {import('../../../types/api.gen').GuideEpisode} GuideEpisode */

// playShuffle plays a show's (or a season's) episodes in random order.
// The button stays busy while the order loads.
/** @param {Item} it */
async function playShuffle(it, btn) {
  let eps = null;
  if (!(await run(btn, async () => { eps = await api(`/api/items/${it.id}/shuffle`); }))) return;
  if (!eps.length) { toast('Nothing to shuffle yet'); return; }
  openPlayer({ shuffle: eps, onClose: () => { if (!isPlayerOpen()) refreshSoft(); } });
}

// heroActions: the show's play button, watched/favorite/more and the
// "Up next" line, rebuilt in place when an episode is toggled in the list.
function heroActions(d) {
  const it = d.item, next = d.nextEpisode;
  const btns = [];
  // A fully watched show starts over from its first episode.
  const done = !it.unplayedCount && it.childCount > 0;
  if (next) {
    const lbl = done ? `Watch again from ${fmtEpisode(next)}` : `${next.userData?.position > 0 ? 'Resume' : 'Play'} ${fmtEpisode(next)}`;
    btns.push(h('button', { class: 'btn primary lg', dataset: { focusKey: `show-play-${it.id}` }, onclick: () => play(next.id, done ? 0 : null) }, h('span', { html: icons.play }), lbl));
    if (it.childCount > 1) btns.push(h('button', { class: 'btn lg', title: 'Play episodes in random order', dataset: { focusKey: `show-shuffle-${it.id}` }, onclick: (e) => playShuffle(it, e.currentTarget) }, h('span', { html: icons.shuffle }), 'Shuffle'));
  }
  btns.push(trailerButton(it, d.extras),
    h('div', { class: 'title-tools' }, watchedButton(it), favButton(it), watchlistButton(it), linesButton(it), moreButton(it, d)));
  // A placeholder title ("Episode 1") would only repeat the button.
  const upNext = !done && !protectedEpisode(next) && next?.title && !/^Episode \d+$/.test(next.title);
  return h('div', { class: 'hero-cta' }, h('div', { class: 'actions' }, btns), upNext ? h('p', { class: 'muted small' }, `Up next: ${next.title}`) : null);
}

function seasonTabLabel(tab, s) {
  const n = s.unplayedCount || 0;
  tab.setAttribute('aria-label', `${s.title}${n ? `, ${plural(n, 'unwatched episode')}` : ''}`);
  tab.replaceChildren(s.title, n ? h('span', { class: 'dim', 'aria-hidden': 'true', style: { marginLeft: '8px', fontWeight: 600 } }, `${n} unwatched`) : '');
}

export async function showView(ctx, d) {
  const it = d.item;
  const backdrop = backdropURL(it);
  const seasons = d.children || [];
  const poster = heroPoster(it, 'poster', false);
  const next = d.nextEpisode;
  let cta = heroActions(d);
  let warning = episodeCompat(next, ctx.signal, !ctx.soft);
  const n = seasons.filter((s) => s.season > 0).length;
  const info = [h('h1', null, it.title),
    facts(it, [n ? h('span', null, plural(n, 'season')) : null, it.studios?.length ? h('span', null, it.studios[0]) : null, warning])];
  if (it.genres?.length) info.push(genreLinks(it));
  info.push(cta);
  info.push(h('p', { class: 'overview' }, it.overview || (it.metaStatus === 0 ? 'Fetching details…' : 'No description available.')));
  retryWhileFetching(ctx, it);

  // Episodes the provider lists that aren't in the library (missing.js),
  // loaded beside the first season so they don't hold up the page.
  const today = localDay();
  /** @type {GuideEpisode[]} */
  let missing = [];
  const missingP = prefs.get('showMissing') && it.metaStatus === 1
    ? ctx.load(`/api/items/${it.id}/missing`).then((r) => { missing = r.episodes || []; }, () => {})
    : Promise.resolve();
  const summary = h('p', { class: 'missing-summary muted small', hidden: true });

  const listId = `episodes-${it.id}`;
  const tabs = h('div', { class: 'tabs', role: 'group', 'aria-label': 'Seasons' });
  const list = h('div', { class: 'episodes', id: listId, role: 'region', 'aria-label': 'Episodes' });
  const tabFor = (s) => [.../** @type {HTMLCollectionOf<HTMLElement>} */ (tabs.children)].find((b) => +b.dataset.id === s.id);
  // An episode toggled in the list: adjust its season's count now, then
  // refetch the show for the play button, Up next and every season count.
  // s is the episode's season (the user may have switched tabs since).
  let refetch = 0, seq = 0;
  const episodeChanged = (s, played) => {
    s.unplayedCount = Math.max(0, (s.unplayedCount || 0) + (played ? -1 : 1));
    seasonTabLabel(tabFor(s), s);
    refetchShow(400);
  };
  // refetchShow updates the play button, Up next and every season count
  // after a change in the list (debounced: toggles come in bursts).
  const refetchShow = (delay) => {
    clearTimeout(refetch);
    const mine = ++seq;
    refetch = setTimeout(async () => {
      let nd;
      try { nd = await api(`/api/items/${it.id}`); } catch { return; }
      // A later toggle's refetch has the newer state.
      if (!ctx.isCurrent() || mine !== seq) return;
      for (const s of nd.children || []) {
        const old = seasons.find((x) => x.id === s.id), tab = tabFor(s);
        if (old && tab) { old.unplayedCount = s.unplayedCount; seasonTabLabel(tab, old); }
      }
      const key = cta.contains(document.activeElement) ? /** @type {HTMLElement} */ (document.activeElement).dataset.focusKey : null;
      d = nd;
      const n = heroActions(nd);
      cta.replaceWith(n);
      cta = n;
      const updated = episodeCompat(nd.nextEpisode, ctx.signal);
      warning.replaceWith(updated);
      warning = updated;
      if (key) n.querySelector(`[data-focus-key="${key}"]`)?.focus({ preventScroll: true });
    }, delay);
  };
  const wanted = +ctx.query.get('season');
  let active = seasons.find((s) => s.id === wanted) || (next && seasons.find((s) => s.id === next.parentId)) || seasons.find((s) => s.season > 0) || seasons[0];
  let redraw = () => {};
  const renderEpisodes = (s, eps) => {
    redraw = () => renderEpisodes(s, eps);
    clear(list).append(
      ...mergeSeason(eps, missing, s.season).map((r) => 'e' in r ? episodeRow(r.e, (played) => episodeChanged(s, played), backdrop) : missingRow(r.m, today)));
  };
  // The selected season's ⋯ menu: mark it watched/unwatched, shuffle it.
  // Always shown at a fixed size beside the tabs, so switching seasons or
  // acting on one never moves the layout; the menu is built on open.
  const markSeason = async (s, played, btn) => {
    if (!(await confirmDialog(seasonConfirm(s, it.title, played)))) return;
    if (!(await run(btn, () => api(`/api/items/${s.id}/played`, { method: 'POST', body: { played } }), played ? 'Marked watched' : 'Marked unwatched'))) return;
    s.unplayedCount = played ? 0 : s.childCount || 0;
    seasonTabLabel(tabFor(s), s);
    refetchShow(0);
    // Redraw the checks and progress bars in place (no spinner, no jump).
    if (active !== s) return;
    if (!played && prefs.get('hideSpoilers')) {
      redraw = () => {};
      list.replaceChildren(spinner());
    }
    let eps;
    try { eps = await api(`/api/items/${s.id}/children`); } catch { return; }
    if (active !== s || !ctx.isCurrent()) return;
    const key = list.contains(document.activeElement) ? /** @type {HTMLElement} */ (document.activeElement).dataset.focusKey : null;
    renderEpisodes(s, eps);
    if (key) list.querySelector(`[data-focus-key="${key}"]`)?.focus({ preventScroll: true });
  };
  const more = seasons.length ? h('button', { class: 'btn icon ghost sm season-more', type: 'button', title: 'Season actions', 'aria-label': 'Season actions', 'aria-haspopup': 'menu', dataset: { focusKey: `season-more-${it.id}` }, html: icons.more, onclick: (e) => {
    const btn = e.currentTarget, s = active;
    if (!s) return;
    popupMenu(btn, seasonMenuItems(s, {
      summary: () => modal({ title: s.title, body: h('p', { class: 'overview' }, s.overview), sheet: true }),
      mark: (played) => markSeason(s, played, btn),
      shuffle: () => playShuffle(s, btn),
    }));
  } }) : null;
  const showSeason = async (s) => {
    active = s;
    more?.setAttribute('aria-label', `Actions for ${s.title}`);
    // A season that's only in the guide has nothing to act on (hidden,
    // not removed, so the tabs don't move).
    if (more) more.style.visibility = s.absent ? 'hidden' : '';
    for (const b of /** @type {HTMLCollectionOf<HTMLElement>} */ (tabs.children)) {
      const selected = +b.dataset.id === s.id;
      b.classList.toggle('active', selected);
      b.setAttribute('aria-pressed', String(selected));
    }
    ink(tabs, `seasons-${it.id}`, { shape: 'line' });
    if (s.absent) {
      clear(list);
      list.classList.remove('stale');
      renderEpisodes(s, []);
      return;
    }
    // Switching seasons keeps the last season's episodes up, dimmed,
    // until the next arrive (a spinner only if that's slow), so the list
    // doesn't collapse and regrow; the new episodes then settle in.
    const swapping = list.childElementCount > 0;
    let spin = 0;
    if (swapping) { list.classList.add('stale'); spin = setTimeout(() => { list.classList.remove('stale'); clear(list).appendChild(spinner()); }, 400); }
    else clear(list).appendChild(spinner());
    list.setAttribute('aria-busy', 'true');
    try {
      const [eps] = await Promise.all([ctx.load(`/api/items/${s.id}/children`), missingP]);
      if (active !== s || !ctx.isCurrent()) return;
      clearTimeout(spin);
      list.classList.remove('stale');
      renderEpisodes(s, eps);
      if (swapping) settle(list);
      replaceHash(`#/item/${it.id}?season=${s.id}`);
    } catch (e) {
      if (active === s && ctx.isCurrent()) clear(list).append(h('p', { class: 'bad', role: 'alert' }, e.message), h('button', { class: 'btn', onclick: () => showSeason(s) }, 'Try again'));
    } finally {
      if (active === s) list.setAttribute('aria-busy', 'false');
    }
  };
  for (const s of seasons) {
    const tab = h('button', { dataset: { id: s.id, season: s.season }, 'aria-controls': listId, 'aria-pressed': 'false', onclick: () => showSeason(s) });
    seasonTabLabel(tab, s);
    tabs.appendChild(tab);
  }
  // Once the guide is in: a tab for each season with none of its episodes
  // in the library, in season order, and the summary below the tabs.
  missingP.then(() => {
    if (!ctx.isCurrent() || !missing.length) return;
    const text = missingSummary(missing, today);
    summary.replaceChildren(text, ' ', h('a', {
      class: 'plain-link', href: '#/settings/interface?field=Show%20missing%20episodes',
    }, 'Episode display settings'));
    summary.hidden = !text;
    const regular = () => [.../** @type {HTMLCollectionOf<HTMLElement>} */ (tabs.children)].filter((b) => +b.dataset.season > 0);
    for (const n of absentSeasons(missing, seasons.map((s) => s.season))) {
      const s = { id: -n, season: n, title: `Season ${n}`, absent: true };
      const note = seasonNote(missing, n, today);
      const tab = h('button', { class: 'absent', dataset: { id: s.id, season: n }, 'aria-controls': listId, 'aria-pressed': 'false', 'aria-label': `${s.title}, not in the library${note ? `, ${note}` : ''}`, onclick: () => showSeason(s) },
        s.title, note ? h('span', { class: 'dim', 'aria-hidden': 'true', style: { marginLeft: '8px', fontWeight: 600 } }, note) : '');
      const before = regular().find((b) => +b.dataset.season > n);
      const after = regular().filter((b) => +b.dataset.season < n).pop();
      if (before) tabs.insertBefore(tab, before); else if (after) after.after(tab); else tabs.appendChild(tab);
    }
    if (active) ink(tabs, `seasons-${it.id}`, { shape: 'line' });
  });
  const protection = spoilerControl(() => {
    const updated = heroActions(d);
    cta.replaceWith(updated);
    cta = updated;
    redraw();
  });
  const page = h('div', { class: 'item-page' }, hero(it, poster, info),
    h('div', { class: 'page', style: { paddingTop: 0 } }, h('h2', { class: 'sr-only' }, 'Episodes'),
      h('div', { class: 'season-bar' }, scroller(tabs), more, protection), summary, list),
    extrasRow(it, d.extras), castRow(it));
  if (active) await showSeason(active);
  // Many seasons: bring the selected tab into view once the page is laid out.
  requestAnimationFrame(() => {
    const tab = active && tabFor(active);
    if (tab && tabs.scrollWidth > tabs.clientWidth) tabs.scrollLeft = tab.offsetLeft - tabs.offsetLeft - (tabs.clientWidth - tab.offsetWidth) / 2;
  });
  return page;
}

// seasonEpisodes lists an episode's season below its hero, the current one
// marked. It loads after the page so the hero never waits on it, and is left
// out when the season has nothing else to show or fails to load.
export function seasonEpisodes(ctx, it, onCurrentChange, backdrop = '') {
  const list = h('div', { class: 'episodes', role: 'region', 'aria-label': `Season ${it.season} episodes`, 'aria-busy': 'true' }, spinner());
  const sec = h('section', { class: 'page season-eps', style: { paddingTop: 0 } },
    h('h2', { class: 'section-title' }, it.season ? `Season ${it.season}` : 'Specials'), list);
  ctx.load(`/api/items/${it.parentId}/children`).then((eps) => {
    if (!ctx.isCurrent()) return;
    if (eps.length < 2) { sec.remove(); return; }
    clear(list).append(...eps.map((e) => {
      const row = episodeRow(e, e.id === it.id ? onCurrentChange : null, backdrop);
      if (e.id === it.id) { row.classList.add('current'); row.setAttribute('aria-current', 'page'); }
      return row;
    }));
    list.setAttribute('aria-busy', 'false');
  }).catch(() => sec.remove());
  return sec;
}

// missingRow: a guide episode that isn't in the library, dimmed and not
// playable: "Missing" once it has aired, else when it airs.
/** @param {GuideEpisode} m */
function missingRow(m, today, revealed = false) {
  const hidden = !revealed && prefs.get('hideSpoilers') && m.title;
  const gone = aired(m, today);
  const row = h('div', { class: `episode missing${gone ? '' : ' upcoming'}` },
    h('div', { class: 'art' }, gone ? 'Missing' : 'Upcoming'),
    h('div', { class: 'episode-info' },
      h('h3', null, hidden || !m.title ? 'Episode ' + m.episode : [h('span', { class: 'num' }, `${m.episode}.`), ' ', m.title]),
      h('div', { class: 'dim small' }, missingLabel(m, today)),
      hidden ? revealButton('episode ' + m.episode, () => row.replaceWith(missingRow(m, today, true))) : null),
    h('div', { class: 'side' }));
  return row;
}

// episodeRow: onChange(played) runs after the watched toggle succeeds.
function episodeRow(e, onChange, backdrop = '', revealed = false) {
  const hidden = !revealed && protectedEpisode(e);
  const title = hidden ? fmtEpisode(e) : e.title;
  const replace = reveal => {
    const next = episodeRow(e, onChange, backdrop, reveal);
    if (row.classList.contains('current')) {
      next.classList.add('current');
      next.setAttribute('aria-current', 'page');
    }
    row.replaceWith(next);
    const target = /** @type {HTMLElement} */ (next.querySelector(reveal ? 'a' : 'button.watched-btn'));
    target?.focus({ preventScroll: true });
  };
  /** @type {Partial<UserData>} */
  const ud = e.userData || {};
  let busy = false;
  // Unplaced daily-show episodes go by air date, which the line below the title shows.
  const dated = datedEpisode(e);
  const epName = dated ? fmtAirDate(e.premiere) : `episode ${e.episode}`;
  const actionLabel = ud.position > 0 ? 'Resume' : 'Play';
  const left = ud.position > 0 && e.duration > ud.position ? fmtDuration(e.duration - ud.position) + ' left' : '';
  const art = h('button', { class: 'art', type: 'button', dataset: { focusKey: `episode-play-${e.id}` },
    'aria-label': `${actionLabel} ${hidden ? [title, left].filter(Boolean).join(', ') : epName + ': ' + title}`, onclick: () => play(e.id) },
    hidden ? episodeArt(e, backdrop) : lazyImg(img(e, 'thumb', 480), ''),
    h('span', { class: 'ep-play', 'aria-hidden': 'true', html: icons.play }));
  if (ud.position > 0 && e.duration) art.appendChild(progressBar(ud.position, e.duration));
  const badge = h('div', { class: 'badge check', 'aria-hidden': 'true', title: 'Watched', html: icons.check });
  const wbtn = h('button', { class: 'watched-btn', type: 'button', html: icons.check, dataset: { focusKey: `episode-watched-${e.id}` }, onclick: async (ev) => {
    ev.stopPropagation();
    if (busy) return;
    busy = true;
    try {
      await api(`/api/items/${e.id}/played`, { method: 'POST', body: { played: !ud.played } });
      ud.played = !ud.played;
      ud.position = 0;
      e.userData = ud;
      replace(false);
      onChange?.(ud.played);
    } catch (ex) {
      toast(ex.message, 'error');
    } finally {
      busy = false;
    }
  } });
  const action = ud.played ? 'Mark unwatched' : 'Mark watched';
  wbtn.classList.toggle('on', !!ud.played);
  wbtn.title = action;
  wbtn.setAttribute('aria-label', `${action}: ${title}`);
  if (ud.played) art.appendChild(badge);
  // The link is named by its heading; date, progress and synopsis are its description.
  const id = `ep-${e.id}`;
  const number = e.episode + (e.episodeEnd ? '–' + e.episodeEnd : '');
  const heading = hidden && !dated ? 'Episode ' + number : title;
  const row = h('div', { class: hidden ? 'episode protected' : 'episode' },
    art,
    h('div', null, h('a', { class: 'episode-info', href: `#/item/${e.id}`, 'aria-labelledby': `${id}-t`, 'aria-describedby': !hidden && e.overview ? `${id}-m ${id}-o` : `${id}-m` },
      h('h3', { id: `${id}-t` }, hidden || dated ? null : h('span', { class: 'num' }, number + '.'), hidden || dated ? null : ' ', heading),
      h('div', { class: 'dim small', id: `${id}-m` }, [e.premiere && !(hidden && dated) ? fmtAirDate(e.premiere) : '', e.duration ? fmtDuration(e.duration) : '', left].filter(Boolean).join(' · ')),
      !hidden && e.overview ? h('p', { id: `${id}-o` }, e.overview) : null),
      hidden ? revealButton(title, () => replace(true)) : null),
    h('div', { class: 'side' }, wbtn));
  return row;
}
