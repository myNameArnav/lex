// Plain-language versions of the errors the player can hit. The raw text
// (a browser's "PipelineStatus::PIPELINE_ERROR_DECODE…", a server's
// refusal) stays available under Details; this says what happened and
// whether trying again can help.

// explainError(raw, ctx) → { title, text, retryHelps } or null when there's
// nothing better to say than the raw text. ctx: { status (HTTP status, if
// any), live (Live TV), stream (a Live TV internet stream), admin }.
// retryHelps false: the same request will fail the same way, so Try again
// isn't the main action; noRetry: don't offer it at all.
export function explainError(raw, { status = 0, live = false, stream = false, admin = false } = {}) {
  const s = String(raw || '');
  if (/transcoding is disabled|remuxing\/transcoding are disabled/i.test(s)) {
    return {
      title: 'Can’t play this here',
      text: `This browser can’t play the video as it is, and converting it is turned off on this server.${admin ? ' Turn on transcoding in Settings › Transcoding.' : ' An admin can turn it on.'}`,
      retryHelps: false, noRetry: true,
    };
  }
  if (/file can.t be read/i.test(s)) {
    return {
      title: 'Can’t play this',
      text: `This file can’t be read. It may be damaged or still downloading.${admin ? ' Dashboard › Library lists unreadable files.' : ''}`,
      retryHelps: false, noRetry: true,
    };
  }
  if (live && /upstream|source didn.t answer|source refused/i.test(s)) {
    return { title: 'This channel isn’t playing', text: 'The channel’s source isn’t answering right now. It may be down, or not available from here.', retryHelps: false };
  }
  if ([502, 503, 504].includes(status) || /Failed to fetch|NetworkError|Load failed|^(Service Unavailable|Bad Gateway|Gateway Timeout)$/i.test(s)) {
    return { title: 'Can’t reach the server', text: 'Lex isn’t answering. It may be restarting, or the connection dropped.', retryHelps: true };
  }
  if (/PIPELINE_ERROR_DECODE|DEMUXER_ERROR|DECODER_ERROR|decode|MEDIA_ERR_SRC_NOT_SUPPORTED|NS_ERROR_DOM_MEDIA/i.test(s)) {
    return stream || live
      ? { title: 'This channel isn’t playing', text: 'The server sends this channel, but this browser couldn’t play its video. It may play in another browser.', retryHelps: false }
      : { title: 'Can’t play this', text: 'This browser couldn’t play the video, even after trying the other playback methods.', retryHelps: false };
  }
  if (live && /stream stopped/i.test(s)) {
    return { title: 'This channel isn’t playing', text: 'The channel’s stream stopped.', retryHelps: true };
  }
  return null;
}
