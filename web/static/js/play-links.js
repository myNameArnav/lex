// Links that open a media player app on a signed play link (see
// internal/api/playlink.go). Pure functions: views/pocket.js uses them and
// web/tests/play-links.test.mjs checks them.

/** detectPlatform is 'android', 'ios' or 'other' (a computer). */
export function detectPlatform(ua, touchPoints = 0) {
  if (/Android/i.test(ua)) return 'android';
  // iPadOS asks for desktop pages as a Mac with a touch screen.
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1)) return 'ios';
  return 'other';
}

/**
 * opensPocket says whether a visit to the home page opens the phone view.
 * stored is the remembered choice ('1' phone view, '0' full app); with no
 * choice yet, phones get the phone view and tablets and computers the full app.
 * @param {string | null} stored
 * @param {string} ua
 */
export function opensPocket(stored, ua) {
  if (stored === '1' || stored === '0') return stored === '1';
  return /iPhone|iPod/.test(ua) || (/Android/i.test(ua) && /Mobile/.test(ua));
}

/**
 * playIntent is an Android intent link that offers video to every installed
 * player app (mpv, VLC, MX Player, ...): Android shows its chooser, or opens
 * the app picked as the default. title and start (seconds) are extras most
 * players read: "title", and "position" as an int of milliseconds.
 * @param {{ video: string, title?: string, start?: number }} o
 */
export function playIntent({ video, title = '', start = 0 }) {
  const u = new URL(video);
  const extras = [];
  if (title) extras.push(`S.title=${encodeURIComponent(title)}`);
  const ms = Math.round(start * 1000);
  if (ms > 0) extras.push(`i.position=${ms}`);
  return `intent://${u.host}${u.pathname}${u.search}#Intent;scheme=${u.protocol.replace(':', '')};action=android.intent.action.VIEW;type=video/*;${extras.map((e) => e + ';').join('')}end`;
}

/**
 * linkNote is the line under the phone view's play button. Only Android's
 * Play can start the player at a time (playIntent); a shared or copied link
 * always starts at 0:00, so where the viewer stopped (at, as shown, '' for
 * none) is said instead of offered.
 * @param {'android' | 'ios' | 'other'} platform
 * @param {string} [at]
 */
export function linkNote(platform, at = '') {
  if (platform === 'android') return 'Pick audio and subtitles in the player. Lex saves where you stop.';
  const how = platform === 'ios' ? 'Share it to a player app.' : 'Paste it into any video player.';
  return at ? `${how} ${resumeHint(at)} Lex saves where you stop.` : `${how} Lex saves where you stop.`;
}

/** resumeHint tells a viewer copying a link where they stopped. @param {string} at */
export const resumeHint = (at) => `It starts at 0:00 there: skip to ${at}, where you stopped.`;


// A raw link has no start time. Quote it for POSIX shells and PowerShell,
// including apostrophes left alone by encodeURIComponent in file names.
/** @param {string} player @param {string} video @param {number} start */
export function playerCommand(player, video, start) {
  const option = player === 'mpv' ? 'mpv --start' : 'vlc --start-time';
  return `${option}=${Math.floor(start)} '${video.replaceAll("'", '%27')}'`;
}
