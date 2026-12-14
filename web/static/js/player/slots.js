// Waiting for a transcode slot: the server converts only so many videos at
// once (Settings › Transcoding), and a plan that needs one while they're all
// taken answers "wait" (internal/api/slots.go). The player says so, checks
// again every few seconds and starts once one frees. Pure: tested in
// web/tests/player-slots.test.mjs.

/** How often the player asks whether a slot is free, in ms. */
export const SLOT_POLL_MS = 5000;

/**
 * slotWait words the waiting screen from GET /api/playback/slots. Admins see
 * who holds the slots; the ones that are playback sessions can be stopped
 * (a Live TV channel serves every viewer of it, so it can't).
 * @param {{ used: number, limit: number, holders?: { sessionId?: string, user?: string, title: string, subtitle?: string }[] }} slots
 * @param {boolean} admin
 */
export function slotWait(slots, admin) {
  const other = slots.used > 1 ? 'other videos' : 'another video';
  let text = `The server is busy converting ${other}. Lex starts this as soon as it’s free.`;
  if (admin && slots.limit > 0) text += ` It converts ${slots.limit === 1 ? 'one video' : `${slots.limit} videos`} at a time (Settings › Transcoding).`;
  const holders = admin ? (slots.holders || []).map((x) => ({
    label: [x.user, x.title, x.subtitle].filter(Boolean).join(' · '),
    sessionId: x.sessionId || '',
  })) : [];
  return { title: 'Waiting for the server', text, holders };
}

/** isSlotLimit tells the stream's "transcode limit reached" 503 apart. @param {string} msg @param {number} status */
export const isSlotLimit = (msg, status) => status === 503 && /transcode limit/i.test(msg || '');
