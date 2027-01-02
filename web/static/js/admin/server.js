// Server settings pages: General, Network, Transcoding, Metadata, Previews & intros, Sonarr & Radarr.

import { h, toast, confirmDialog, run, debounce, latest } from '../ui.js';
import { api } from '../api.js';
import { unmatchedModal } from './dashboard.js';
import { heading, field, select, configForm, toggleRow } from './forms.js';

// The webhook URL carries a secret token: offer a copy button, falling back
// to selecting the text where the clipboard API is unavailable (plain http).
function copyableUrl(url) {
  const code = h('code', { class: 'mono' }, url);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      toast('Webhook URL copied', 'ok');
    } catch {
      getSelection().selectAllChildren(code);
      toast('Press Ctrl+C (⌘C) to copy the selected URL');
    }
  };
  return h('div', { class: 'webhook-url' }, code, ' ', h('button', { class: 'btn sm', type: 'button', onclick: copy }, 'Copy'));
}

// One Sonarr/Radarr: its connection status and a Connect button. Lex adds
// the rescan webhook through the app's API, trying each of its addresses
// until the app's own Test passes, so nobody has to copy URLs between apps.
// urlKey/keyKey are the config fields holding the app's address and API key;
// the unsaved form values are used, so Connect works before Save.
function arrRow(name, draft, urlKey, keyKey, missing) {
  const app = name.toLowerCase();
  const status = h('span', { class: 'arr-status muted', role: 'status' });
  const btn = h('button', { class: 'btn sm', type: 'button' }, 'Connect');
  const show = (text, cls = 'muted') => { status.className = `arr-status ${cls}`; status.replaceChildren(...[text].flat()); };
  const body = () => ({ url: draft[urlKey] || '', key: draft[keyKey] || '', origin: location.origin });
  const ready = () => !!(draft[urlKey] && draft[keyKey]);
  const connected = (st) => {
    btn.textContent = 'Reconnect';
    show(['Connected', h('span', { class: 'muted' }, ` · ${st.app || name} calls ${st.url}`)], 'good');
  };
  const next = latest();
  const check = async () => {
    const signal = next();
    if (!ready()) { btn.disabled = true; btn.textContent = 'Connect'; show(missing); return; }
    btn.disabled = false;
    show('Checking…');
    try {
      const st = await api(`/api/admin/arr/${app}/status`, { method: 'POST', body: body(), signal });
      if (signal.aborted) return;
      if (st.connected) connected(st);
      else { btn.textContent = 'Connect'; show('Not connected'); }
    } catch (e) {
      if (!signal.aborted) show(`Can’t check ${name}: ${e.message}`, 'bad');
    }
  };
  btn.onclick = () => run(btn, async () => {
    next();
    show(`Connecting… ${name} is trying each of Lex’s addresses`);
    try {
      const st = await api(`/api/admin/arr/${app}/connect`, { method: 'POST', body: body() });
      connected(st);
      toast(`${name} will now tell Lex when it imports something`, 'ok');
    } catch (e) {
      show(`${e.message}. You can set it up by hand below.`, 'bad');
    }
  });
  const row = h('div', { class: 'arr-row' }, h('b', null, name), status, btn);
  row.recheck = check;
  check();
  return row;
}

// The by-hand fallback for apps Lex can't reach (or other tools): one URL
// to copy, plus the LAN addresses for apps in containers.
function webhookManual(path, lanBases) {
  const lan = (lanBases || []).filter((b) => b !== location.origin);
  return h('details', { class: 'arr-manual' },
    h('summary', null, 'Set it up by hand'),
    h('div', { class: 'help' },
      'In Sonarr or Radarr, add Settings › Connect › Webhook with this URL (method POST or PUT):',
      copyableUrl(location.origin + path),
      lan.length ? ['If its Test fails (common when the app runs in Docker or Podman), use a LAN address instead:', ...lan.map((b) => copyableUrl(b + path))] : null));
}

// Both apps' addresses and keys live here: lex uses them for the rescan
// webhook, and Radarr's also as a keyless movie metadata source.
export function arrPage() {
  return configForm(({ text, info, draft }) => {
    const radarr = arrRow('Radarr', draft, 'radarrUrl', 'radarrKey', 'Enter Radarr’s address and API key above');
    const sonarr = arrRow('Sonarr', draft, 'sonarrUrl', 'sonarrKey', 'Enter Sonarr’s address and API key above');
    const later = (row) => debounce(() => row.recheck(), 600);
    return [h('div', { class: 'form-section', dataset: { searchSection: 'Sonarr & Radarr' } }, heading('Sonarr & Radarr', 'Once connected, Lex scans as soon as they import, upgrade, rename or delete something, instead of waiting for the next scheduled scan. Radarr also supplies movie details, matched by folder name, so you don’t need a TMDB key for those.'),
      h('div', { class: 'form-grid', oninput: later(radarr) },
        field('Radarr URL', text('radarrUrl', { placeholder: 'http://127.0.0.1:7878' })),
        field('Radarr API key', text('radarrKey', { type: 'password', autocomplete: 'off' }), 'Radarr › Settings › General › API Key')),
      h('div', { class: 'form-grid', oninput: later(sonarr) },
        field('Sonarr URL', text('sonarrUrl', { placeholder: 'http://127.0.0.1:8989' })),
        field('Sonarr API key', text('sonarrKey', { type: 'password', autocomplete: 'off' }), 'Sonarr › Settings › General › API Key')),
      h('div', { class: 'arr-rows' }, radarr, sonarr),
      webhookManual(info.webhookUrl, info.webhookLanUrls))];
  });
}

// Checking, installing and restarting share one lock. Only the server can
// tell us that an install started elsewhere is finished.
function serverActions() {
  const status = h('span', { class: 'help', role: 'status' }, 'Loading version…');
  const check = h('button', { type: 'button', class: 'btn' }, 'Check for updates');
  const install = h('button', { type: 'button', class: 'btn primary hidden' }, 'Update server…');
  const restart = h('button', { type: 'button', class: 'btn' }, 'Restart…');
  let target = '';
  let running = false;
  const lock = (busy) => {
    check.disabled = busy;
    install.disabled = restart.disabled = busy || running;
  };
  const action = async (button, busyLabel, request) => {
    await run(button, async () => {
      lock(true);
      await request();
    }, null, { busyLabel });
    lock(false);
  };
  restart.onclick = async () => {
    if (!await confirmDialog('Restarting Lex stops playback for everyone and interrupts background jobs.', 'Restart', true, 'Restart server?')) return;
    await action(restart, 'Restarting…', async () => {
      await api('/api/admin/restart', { method: 'POST', body: {} });
      const deadline = Date.now() + 60000;
      while (Date.now() < deadline) {
        await new Promise(resolve => setTimeout(resolve, 1000));
        try {
          if ((await api('/api/admin/restart', { timeout: 3000 })).ready) { toast('Lex restarted', 'ok'); return; }
        } catch { /* The listener is offline during restart. */ }
      }
      throw new Error('Couldn’t confirm the restart. Check the server’s logs.');
    });
  };
  const refresh = async () => {
    const u = await api('/api/admin/update', { timeout: 5000 });
    target = u.latest;
    running = u.running;
    install.classList.toggle('hidden', !u.available || running || u.mode !== 'enabled');
    if (running) status.textContent = `Installing ${target}… Lex will restart.`;
    else if (u.failed) status.textContent = `The update failed. You’re still on ${u.current}. Check the server’s update logs.`;
    else if (!u.available) status.textContent = u.latest ? `Lex ${u.current} is up to date.` : `Installed version ${u.current}`;
    else {
      status.textContent = `Lex ${target} is available. You have ${u.current}. `;
      if (u.mode === 'manual') status.append('Replace the installed files to update. ',
        h('a', { href: 'https://github.com/myNameArnav/lex/releases/latest', target: '_blank', rel: 'noopener' }, 'View release'));
      else if (u.mode === 'container') status.append('Pull the new image on the server, or ',
        h('a', { href: 'https://github.com/myNameArnav/lex/blob/main/docs/install.md#update-a-container-from-settings', target: '_blank', rel: 'noopener' }, 'set up updates from this page'), '.');
    }
    if (!running && (u.mode === 'managed' || u.mode === 'disabled')) {
      status.append(h('br'), u.mode === 'disabled' ? 'Updating from this page is turned off. To turn it on, run ' : 'To update from this page, run ', h('code', null, 'sudo lex update --enable-web'), ' on the server.');
    }
    return u;
  };
  const follow = async (tag) => {
    const deadline = Date.now() + 21 * 60 * 1000;
    while (Date.now() < deadline && status.isConnected) {
      await new Promise(resolve => setTimeout(resolve, 3000));
      if (!status.isConnected) return;
      try {
        const u = await refresh();
        if (running) continue;
        if (u.current === tag) {
          status.textContent = `Updated to ${tag}. `;
          status.append(h('button', { type: 'button', class: 'plain-link', onclick: () => location.reload() }, 'Reload Lex'));
        } else if (!u.failed) status.textContent = `Still running ${u.current}. Check the server logs.`;
        return;
      } catch { /* The listener is offline during restart. */ }
    }
    status.textContent = 'Couldn’t confirm the update. Check for updates again.';
  };
  const load = async () => {
    const u = await refresh();
    if (running) await follow(u.latest);
  };
  check.onclick = () => action(check, 'Checking…', async () => {
    await api('/api/admin/update/check', { method: 'POST', body: {} });
    await load();
  });
  install.onclick = async () => {
    const tag = target;
    if (!await confirmDialog('Back up your data first. Lex will restart, which stops playback for everyone and interrupts background jobs.', 'Update server', false, `Install Lex ${tag}?`)) return;
    await action(install, 'Installing…', async () => {
      await api('/api/admin/update', { method: 'POST', body: { tag } });
      running = true;
      install.classList.add('hidden');
      status.textContent = `Installing ${tag}… Lex will restart.`;
      await follow(tag);
    });
  };
  lock(true);
  load().catch(() => { status.textContent = 'Couldn’t load the installed version.'; }).finally(() => lock(false));
  return h('div', { class: 'form-section server-actions' }, h('h2', null, 'Server maintenance'),
    h('div', { class: 'toggle-row' },
      h('div', { class: 'lbl' }, h('b', null, 'Server updates'), status),
      h('div', { class: 'row wrap' }, check, install)),
    h('div', { class: 'toggle-row' },
      h('div', { class: 'lbl' }, h('b', null, 'Restart server'),
        h('span', { class: 'help' }, 'Stops playback for everyone.')),
      restart));
}

export async function generalSection() {
  const form = await configForm(({ num, text }) => [
    h('div', { class: 'form-section' }, h('h2', null, 'Server preferences'),
      field('Server name', text('serverName')),
      field('Keep history for (days)', num('historyRetentionDays', { min: 0, max: 36500 }),
        h('span', { class: 'help' }, 'Older plays are deleted every hour. 0 keeps everything.'))),
  ]);
  return h('div', { class: 'form general-settings' }, form, serverActions());
}

export function networkSection() {
  return configForm(({ draft, num, list, tg }) => [
    h('div', { class: 'form-section' }, h('h2', null, 'Server addresses'),
      field('Addresses for the Android app (comma separated)', list('addresses', { placeholder: 'http://192.168.1.10:8420, https://lex.example.com' }), 'Where phones and TVs can reach this server, at home and away. Signed-in apps get this list and use whichever works, the home address first, so nobody has to type them.')),
    h('div', { class: 'form-section' }, h('h2', null, 'Remote access'),
      field('Remote bitrate limit (kbps)', num('remoteMaxBitrate', { min: 0, step: 500 }), '0 means no limit. Applies to devices outside the local networks below. Files above the limit are transcoded.'),
      field('Local networks (CIDR, comma separated)', list('localNetworks'))),
    h('div', { class: 'form-section' }, heading('Play on TV', 'Lex finds TVs on the server’s own network (Google Cast, or an FCast player) and plays titles on them itself. Your phone or computer is only the remote: it can be anywhere, and the TV keeps playing if you close the page.'),
      field('Who can play on TVs', select(draft.playOnTv, [['admins', 'Admins only'], ['everyone', 'Everyone'], ['off', 'Nobody']], (v) => { draft.playOnTv = v; }),
        'Anyone allowed can take over a TV that’s in use, after confirming. Pages that are already open show the change once reloaded.')),
    h('div', { class: 'form-section' }, h('h2', null, 'Reverse proxy'),
      tg('trustProxy', 'Trust reverse-proxy headers', 'Turn this on only behind a proxy that overwrites the forwarding headers clients send.'),
      field('Trusted proxy peers (CIDR, comma separated)', list('trustedProxies'), 'Only these addresses may tell Lex a visitor’s IP address and whether they use HTTPS. The default is this machine (loopback). List exact proxy addresses where you can.')),
    h('div', { class: 'form-section' }, h('h2', null, 'Advanced'),
      field('Stream write buffer (KB)', num('streamBufferKb', { min: 32, max: 4096 }))),
  ]);
}

export function transcodingSection() {
  let first = null;
  // With every method off nothing can play.
  const check = (d) => (!d.enableDirectPlay && !d.enableRemux && !d.enableTranscode ? ['Leave at least one playback method on', first] : null);
  return configForm(({ draft, num, tg, info }) => {
    const encs = info.ffmpeg.encoders || [];
    const encOpts = [['libx264', `libx264 (software)${encs.includes('libx264') ? '' : ' (not available)'}`], ['h264_v4l2m2m', `h264_v4l2m2m (Raspberry Pi hardware)${encs.includes('h264_v4l2m2m') ? (info.ffmpeg.v4l2Device ? '' : ', no /dev/video11') : ', not in this ffmpeg'}`]];
    const direct = tg('enableDirectPlay', 'Direct Play', 'Sends the original file untouched. Uses almost no CPU.');
    first = direct.querySelector('input');
    return [
      h('div', { class: 'form-section' }, h('h2', null, 'Playback methods'),
        direct,
        tg('enableRemux', 'Direct Stream (remux)', 'Repackages the file as MP4 without re-encoding the video. Uses very little CPU. Audio is converted to AAC only when needed.'),
        tg('enableTranscode', 'Transcode', 'Re-encodes the video to H.264. Heavy on the CPU, especially on small boards.'),
        h('div', { class: 'form-grid' },
          field('Max simultaneous video transcodes', num('maxTranscodes', { min: 0, max: 16 }), '0 means no limit. 1 suits a Raspberry Pi.'),
          field('Max transcode resolution', h('select', { onchange: (e) => { draft.maxTranscodeHeight = +e.target.value; } }, [[480, '480p'], [720, '720p'], [1080, '1080p'], [2160, '4K']].map(([v, l]) => h('option', { value: v, selected: draft.maxTranscodeHeight === v }, l)))))),
      h('div', { class: 'form-section' }, h('h2', null, 'Video encoder'),
        field('Encoder', h('select', { onchange: (e) => { draft.videoEncoder = e.target.value; } }, encOpts.map(([v, l]) => h('option', { value: v, selected: draft.videoEncoder === v, disabled: !encs.includes(v) }, l)))),
        h('div', { class: 'form-grid' },
          field('x264 preset', h('select', { onchange: (e) => { draft.x264Preset = e.target.value; } }, ['ultrafast', 'superfast', 'veryfast', 'faster', 'fast', 'medium'].map((v) => h('option', { value: v, selected: draft.x264Preset === v }, v))), 'Faster presets use less CPU at slightly lower quality.'),
          field('x264 CRF', num('x264Crf', { min: 15, max: 35 }), 'Target quality, within the bitrate limit. Lower numbers look better and use more bandwidth.'),
          field('Threads', num('transcodeThreads', { min: 0, max: 64 }), '0 picks automatically.'),
          field('Process priority (nice)', num('ffmpegNice', { min: 0, max: 19 }), 'Higher numbers leave more of the CPU to other services.')),
        tg('hwDecode', 'Hardware HEVC decoding (Raspberry Pi)', info.ffmpeg.hevcHwDecode ? 'Uses the Pi’s HEVC decoder (/dev/video19) when transcoding HEVC, and switches to software if that fails.' : info.ffmpeg.hevcHwDecodeIssue ? `Unavailable: ${info.ffmpeg.hevcHwDecodeIssue}` : 'Unavailable. It needs an ffmpeg with the drm hwaccel, and dtoverlay=vc4-kms-v3d in /boot/firmware/config.txt followed by a reboot.', { disabled: !info.ffmpeg.hevcHwDecode }),
        info.hwFallback ? h('p', { class: 'help warn' }, `Hardware decoding last fell back to software ${new Date(info.hwFallback.at).toLocaleString()} (${info.hwFallback.source}, ${info.hwFallback.count}× since start): ${info.hwFallback.message}`) : null,
        tg('tonemap', 'HDR → SDR tone mapping', info.ffmpeg.hasZscale ? 'Converts HDR colors for SDR screens when transcoding. Heavy on the CPU.' : 'Unavailable: this ffmpeg has no zscale filter.', { disabled: !info.ffmpeg.hasZscale })),
      h('div', { class: 'form-section' }, h('h2', null, 'Audio'),
        h('div', { class: 'form-grid' },
          field('Transcoded audio channels', h('select', { onchange: (e) => { draft.audioChannels = +e.target.value; } }, [[2, 'Stereo'], [6, '5.1 surround']].map(([v, l]) => h('option', { value: v, selected: draft.audioChannels === v }, l)))),
          field('AAC bitrate (stereo, kbps)', num('audioBitrate', { min: 64, max: 640, step: 16 }))),
        tg('clientAudio', 'Convert Dolby and DTS audio in the browser', 'Browsers that can’t play AC-3, E-AC-3, TrueHD or DTS (such as Firefox and Chrome) convert it to AAC themselves, so the server doesn’t have to.')),
      h('div', { class: 'form-section' }, h('h2', null, 'Streaming'),
        h('div', { class: 'form-grid' },
          field('Minimum fragment duration (ms)', num('fragmentMs', { min: 200, max: 10000, step: 100 }), 'Fragments start at video keyframes. Direct Stream uses the source file’s own.'),
          field('Keyframe interval (s)', num('keyframeSec', { min: 1, max: 10 }), 'For transcodes. Shorter intervals make seeking more precise.')),
        tg('clientRemux', 'Remux in the browser', 'For Direct Stream of MKV and WebM files. The browser reads the original file and repackages it, so the server only sends data and doesn’t run ffmpeg.')),
    ];
  }, { check });
}

// The fields need Save; the Actions below the form run at once, with the
// saved settings.
export async function metadataSection() {
  const form = await configForm(({ draft, text, tg }) => [
    h('div', { class: 'form-section' }, heading('Providers', 'TMDB gives the richest details: posters, backdrops, cast and episode stills. Get a free API key at themoviedb.org › Settings › API. Without one, Lex uses TVmaze for shows and your own Radarr (found automatically, or set under ', h('a', { href: '#/settings/arr' }, 'Sonarr & Radarr'), ') for movies. Neither needs a TMDB key.'),
      field('TMDB API key or read access token', text('tmdbKey', { type: 'password', placeholder: 'v3 key or v4 token', autocomplete: 'off' }), 'Saving a new key also retries unmatched titles.'),
      field('Language', text('metadataLanguage', { placeholder: 'en-US' })),
      tg('enableTmdb', 'Use TMDB'),
      tg('enableTvmaze', 'Use TVmaze for shows (no key)')),
    h('div', { class: 'form-section' }, h('h2', null, 'Local files'),
      tg('useLocalMetadata', 'Use local artwork & hints', 'Reads poster.jpg, fanart.jpg and *-thumb.jpg next to your files, and IDs from .plexmatch and .nfo files.'),
      tg('generateThumbs', 'Generate missing thumbnails and artwork', 'Takes a frame from the video for episodes without a still, and for titles without a poster or backdrop.')),
    h('div', { class: 'form-section' }, heading('Subtitle downloads', 'Find and download subtitles from the player (Subtitles › Search online). You need a free API key: create an account at opensubtitles.com, then go to Profile › API consumers › New consumer. The username and password are optional, but raise the daily download limit.'),
      field('OpenSubtitles API key', text('openSubtitlesKey', { type: 'password', autocomplete: 'off' })),
      h('div', { class: 'form-grid' },
        field('OpenSubtitles username', text('openSubtitlesUser', { autocomplete: 'off' })),
        field('OpenSubtitles password', text('openSubtitlesPass', { type: 'password', autocomplete: 'new-password' }))),
      field('Who can download subtitles', select(draft.subtitleDownloads, [['everyone', 'Everyone'], ['admins', 'Admins only']], (v) => { draft.subtitleDownloads = v; }),
        'Everyone shares this server’s one OpenSubtitles account and its daily limit, and downloaded subtitles are added to the file for everyone. Users can always remove subtitles they downloaded.')),
  ]);
  const actions = h('div', { class: 'form-section' }, h('h2', null, 'Actions'), h('p', { class: 'help', style: { margin: 0 } }, 'These use the saved settings, so save your changes first.'),
    h('div', { class: 'row wrap' },
      h('button', { class: 'btn', type: 'button', onclick: (e) => run(e.currentTarget, () => api('/api/admin/metadata/refresh', { method: 'POST', body: { missingOnly: true } }), 'Retrying unmatched titles') }, 'Retry unmatched titles'),
      h('button', { class: 'btn', type: 'button', 'aria-haspopup': 'dialog', onclick: () => unmatchedModal() }, 'Show unmatched titles'),
      h('button', { class: 'btn', type: 'button', onclick: async (e) => {
        const btn = e.currentTarget;
        if (await confirmDialog('Lex fetches the details of every title again. Matches you picked yourself are kept.', 'Refresh', false, 'Refresh all metadata?')) await run(btn, () => api('/api/admin/metadata/refresh', { method: 'POST', body: {} }), 'Refreshing all metadata in the background');
      } }, 'Refresh all metadata')));
  return h('div', { class: 'form' }, form, actions);
}

// The browser's time zone, offered when quiet hours are switched on: the
// server often runs in UTC, which isn't what the admin means by "1 AM".
const browserZone = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch { return ''; } };
const zoneList = () => { try { return Intl.supportedValuesOf('timeZone'); } catch { return []; } };
// The server has the last word (its own zone database), but most typos are
// caught here, next to the field.
const knownZone = (z) => { try { new Intl.DateTimeFormat('en', { timeZone: z }); return true; } catch { return false; } };
const quietCheck = (d, form) => {
  if (!d.quietStart || !d.quietEnd) return ['Enter both a start and an end time.', form.querySelector('input[type=time]:invalid')];
  const tz = (d.quietTimezone || '').trim();
  if (tz && !knownZone(tz)) return [`Unknown time zone “${tz}”. Pick one from the list, like Europe/Berlin.`, form.querySelector('input[list=quiet-tz-list]')];
  return null;
};

// Quiet hours: when the heavy background work below may run.
function quietSection({ draft, text, tg }) {
  const tz = text('quietTimezone', { list: 'quiet-tz-list', placeholder: browserZone() || 'Server time zone', autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' });
  const on = toggleRow('Only during quiet hours', 'Seek previews and intro & credits detection wait for these hours, and still make way for playback. “Detect intros & credits now” doesn’t wait for quiet hours, only for playback.', !!draft.quietHours, (v) => {
    draft.quietHours = v;
    if (v && !draft.quietTimezone && browserZone()) { draft.quietTimezone = browserZone(); tz.value = draft.quietTimezone; }
  });
  return h('div', { class: 'form-section' }, heading('Quiet hours', 'Runs heavy background work when nobody is likely to be watching. If the end is earlier than the start, the window runs past midnight.'),
    on,
    h('div', { class: 'form-grid' },
      field('From', text('quietStart', { type: 'time', required: true })),
      field('Until', text('quietEnd', { type: 'time', required: true })),
      field('Time zone', tz, 'Leave empty to use the server’s time zone.')),
    h('datalist', { id: 'quiet-tz-list' }, zoneList().map((z) => h('option', { value: z }))),
    tg('quietWhenIdle', 'Also run when nobody is watching', 'Outside quiet hours, work runs while nothing is playing and stops as soon as someone starts watching.'));
}

// Seek previews and intro/credits detection: background work on the media
// files themselves. Detect now runs at once, with the saved settings.
export async function analysisSection() {
  const tasks = await api('/api/admin/tasks').catch(() => null);
  const introOK = tasks?.intro?.available !== false;
  const form = await configForm(({ draft, text, tg, num }) => [
    quietSection({ draft, text, tg }),
    h('div', { class: 'form-section' }, heading('Seek previews', 'Thumbnails shown when you point at or drag the seek bar. Lex makes them in the background at the lowest priority, and pauses during playback (except for files in the SSD cache). A movie takes about 1–3 MB.'),
      tg('trickplayEnabled', 'Generate seek previews'),
      h('div', { class: 'form-grid' },
        field('Interval (seconds)', num('trickplayInterval', { min: 2, max: 60 }), 'Applies to new previews only.'),
        field('Thumbnail width (px)', num('trickplayWidth', { min: 120, max: 480, step: 20 })))),
    h('div', { class: 'form-section' }, heading('Intro & credits detection', 'Finds intros and end credits by comparing the audio of neighboring episodes, or from chapters named Intro, Opening, Credits or Ending. Runs after scans, in the background at the lowest CPU priority.'),
      tg('introDetect', 'Detect intros'),
      h('div', { class: 'form-grid' },
        field('Analyze the first (seconds)', num('introScanSecs', { min: 120, max: 1800, step: 30 }), 'After a cold open, the intro can start a few minutes in.'),
        field('Shortest intro (seconds)', num('introMinSecs', { min: 5, max: 60 })),
        field('Longest intro (seconds)', num('introMaxSecs', { min: 20, max: 300 }))),
      tg('creditsDetect', 'Detect end credits', '“Up next” then appears when the credits start, and movies and last episodes get a “Skip credits” button.'),
      h('div', { class: 'form-grid' },
        field('Analyze the last (seconds)', num('creditsScanSecs', { min: 120, max: 1200, step: 30 }), 'At most 40% of an episode is analyzed.'),
        field('Shortest credits (seconds)', num('creditsMinSecs', { min: 5, max: 120 }))),
      h('div', { class: 'row wrap' },
        h('button', { class: 'btn', type: 'button', disabled: !introOK, 'aria-describedby': introOK ? null : 'intro-unavail', onclick: (e) => run(e.currentTarget, () => api('/api/admin/intro/scan', { method: 'POST' }), 'Intro & credits detection started') }, 'Detect intros & credits now')),
      introOK ? h('p', { class: 'help', style: { margin: 0 } }, 'This uses the saved settings, so save your changes first.') : h('div', { class: 'help', id: 'intro-unavail' }, 'Unavailable: this ffmpeg has no chromaprint support.')),
  ], { check: (d) => quietCheck(d, form) });
  return form;
}
