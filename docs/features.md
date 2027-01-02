# Features

## How playback works

| Method | What happens | Server cost |
| --- | --- | --- |
| **Direct Play** | The browser plays the original file with range requests. | None |
| **Direct Stream (in the browser)** | The browser repackages MKV/WebM to fragmented MP4 itself and converts AC-3, E-AC-3, DTS and TrueHD audio to AAC. If the device converts the audio too slowly to play it, the server takes that over. | None |
| **Direct Stream (on the server)** | FFmpeg repackages the file without touching the video; unsupported audio becomes AAC. | Low |
| **Transcode** | FFmpeg re-encodes to H.264 (libx264 or `h264_v4l2m2m`) for unsupported video, image subtitles, bitrate caps or HDR→SDR. | High |

The player asks the browser which containers and codecs it plays, and the
server picks the cheapest method that works. If a method fails, the player
falls back to the next one. Every play records why it wasn't a Direct Play
("container mkv not supported", "bitrate 18000 kbps over 8000 kbps limit", …),
shown in the player stats, the dashboard and the playback history.

Streams go through Media Source Extensions with no temporary files, and ffmpeg
pauses when the browser's buffer is full. When a browser can't decode the
audio, the server converts just the audio and leaves the video alone. Browsers
without MSE (older iOS, some TVs, AirPlay) get HLS.

The same file can play differently per browser. Below, *Tears of Steel* (HEVC
10-bit, E-AC-3, MKV) is repackaged by Chrome itself but transcoded on the
server for a Firefox without HEVC 10-bit; the Xvid AVI of *Elephants Dream*
needs a transcode everywhere.

![Playback history with the method and reason for every play](screenshots/history.webp)

### Casting to a Chromecast or Google TV

On a secure page in desktop or Android Chrome, opening the player for a
movie or episode loads the Cast SDK from Google. A Cast button appears at
the top right when a Cast device is on the network. Where [Play on
TV](#playing-on-a-tv) is available, its button is there instead, and the rest
of this section doesn't apply. The TV plays the
title through Google's Default Media Receiver, and the browser becomes the
remote: play, pause, seek, volume, subtitles, audio, quality and next episode
all work from it, and resume points and watched marks are saved as usual.
Stopping the cast brings playback back to the browser, paused where the TV
was.

The receiver can't say which codecs it decodes, so pick the device type in
the player's Settings › Cast device. The default, Chromecast, gets H.264 and
AAC, which every Cast device plays; the 4K and Google TV types also get HEVC,
VP9 or AV1 as they are, and the Google TV Streamer gets Dolby Digital (Plus).
If a device can't play 5.1 sound, Lex switches to stereo and remembers that
for the device.
Text subtitles go to the TV as WebVTT; image subtitles are burned in. Each
cast shows in the dashboard and history as its own play, named after the
device.

The TV fetches the stream itself, with a key in the URL that only opens that
one play's file and stops working when the play ends. Two things are needed
for it: Lex must be opened over HTTPS (or on `localhost`), as Chrome only
casts from secure pages, and the address in the browser must be one the TV
can reach too (not, for example, a Tailscale name the TV can't resolve).

### Playing on a TV

Play on TV, on a movie's or episode's page and in the phone view, plays the
title on a TV without the browser taking part. The server finds the TVs on
its own network, starts the title, saves the progress and goes on to the next
episode (if Autoplay next episode is on). After four in a row that nobody
touched, it gives the TV its screen back and the remote asks "Still watching?"
for ten minutes, with a button for the next one. [Plonk](https://github.com/myNameArnav/plonk)
asks on the TV itself, so there Lex doesn't. The page becomes a remote and can be closed. It works
from any browser, including Firefox and iPhones, and from outside the home.

The TV button at the top right of the player, or `t`, moves what you are
watching to the TV: same position, audio and subtitles, and paused if it was
paused. The first time you pick the TV; after that one press goes to the last
one, and the arrow beside the button picks another. The browser usually plays
on until the TV has started, so nothing is lost if the TV can't be reached or
someone declines there. A transcode can't run twice, so it waits instead.
Watch here on the remote stops the TV and goes on in the browser from the same
point.

The remote has pause, seek, next episode, audio and subtitles, volume and
stop. Skip intro and Skip credits appear while the intro or the credits play,
if Lex knows where they are; with an episode to follow, the credits offer that
instead. Skip intros automatically and Skip credits automatically (Settings ›
Player) apply here too, as they were when the title was started, also with the
page closed. Changing the audio starts another stream at the same position,
and the next episodes go on in that language. The volume is the TV's own, so
the slider also follows the TV's remote control; a TV with a fixed volume has
none.

Two kinds of TV are found:

- **Google Cast**: Chromecasts and TVs with Google Cast built in. Lex sends
  the best format first and falls back if the TV reports an error: stereo
  instead of 5.1, then H.264 instead of HEVC, then a full transcode. It
  remembers what worked for that TV for two months.
- **FCast**: an [open protocol](https://fcast.org) for player apps on Android
  TV and others. The player gets the original file, so nothing is converted
  unless it fails. Players that speak version 4 get an encrypted connection
  and may ask on the TV before the first play. They say which formats the TV
  decodes: audio it can't is converted, and subtitles it can show, image and
  styled ones too, are switched inside the file. Audio and subtitles chosen
  with the TV's own remote show up here, and the next episodes go on with them.
  The TV also gets a picture, the chapters, the intro and credits to skip, and
  the next episode, so it can offer that itself. Lex remembers for two months
  which kinds of video the TV turned down. With older players, subtitles are chosen on the TV, and any audio track
  but the default one is sent as a stream with just that track, without the
  file's text subtitles. A player may only report its volume once
  something changes it: until then the slider shows no number, and Mute is off.

A TV in standby may not answer. On Linux, Lex remembers the FCast TVs it played
on in the last two months, keeps them in the list, and wakes them with
Wake-on-LAN when you start a title there, which also turns the screen on. The TV
has to allow that, and to be on the same network segment; starting then takes a
few seconds longer. Looking at the list never wakes a TV.

An admin can also add an FCast TV that the search doesn't find, with Add by
address in the same list: it needs a player that speaks version 4, at a private
IPv4 address. Lex keeps the key the TV shows then and connects to no other. If
the player is reinstalled its key changes, and the address has to be added
again.

Settings › Network says who can use it: admins (the default), everyone or
nobody. If the TV shows another app, Lex asks before replacing it. People see
and control only what they started; admins can stop any play from the
dashboard. Restarting Lex stops what it plays on TVs.

The server and the TV have to be on the same network. In a container that
means host networking, as in [the Podman example](../deploy/lex.container). A Lex that
only listens on `127.0.0.1` can't be reached by a TV, so the button is hidden.

## Libraries

- Movies, TV shows or Mixed libraries.
- Parses release-style names, `.plexmatch`/`.nfo` ids, local artwork and local
  trailers/extras; labels editions when a title has several versions.
- Sonarr/Radarr imports and watched folders usually rescan just the affected
  movie or show folder. Renames, ambiguous imports and lost filesystem events
  trigger wider scans. Periodic full scans still catch missed changes.
- Watched library folders pick up files added by hand (a copy, an SMB share)
  about ten seconds after the copy ends. Folders on NFS, SMB or FUSE mounts fall back to
  the periodic scan.
- Admins get a list of unmatched titles and unreadable files.
- A file ffprobe can't read (damaged or still downloading) says so on its page
  instead of offering Play, and stays out of Recently added until it reads.

## Metadata

- TMDB (free key), TVmaze for shows, or a local Radarr.
- Artwork is cached and served by Lex. Titles no provider knows (home videos,
  obscure releases) get a frame of the video as backdrop and a crop of it as
  poster (Settings › Metadata › Generate missing thumbnails and artwork).
- Collections, cast pages, genres, per-user Watchlist and Favorites (My list), manual
  "Fix match".
- Playlists (My list › Playlists): your own ordered lists of movies and
  episodes, from "Add to playlist" in a title's More menu. Play, shuffle,
  drag or arrow to reorder; Up next follows the playlist. A collection's
  page has Play all.
- **Edit details** (admins, ⋯ on a movie or show, or Edit in the unmatched
  titles list): set the title, sort title, year, overview and genres, and
  upload a poster or backdrop, for home videos and anything no provider knows.
  Uploads go into Lex's image cache, so read-only media folders are fine.
  Edited fields survive metadata refreshes and Fix match until you reset them.
- Search covers titles and people.
- **Hide spoilers** in the account menu keeps titles, descriptions and
  thumbnails hidden for unwatched or partly watched episodes across your
  account. Choose **Reveal details** to see one episode in the current view.
  Phone view has the same switch at the end of its home page.
- Show pages list missing episodes (dimmed) and upcoming ones with their air
  date, from the show's TMDB or TVmaze episode guide (renewed daily for airing
  shows). Specials are left out; turn it off in Settings › Interface.

## Player

- Audio and subtitle languages, subtitle mode and appearance, autoplay,
  countdown and skip settings follow your account when you sign in or reload.
  Quality, buffering, playback method, volume, display preferences and
  per-title track and version choices stay local to your account in this browser.
- After upgrading, the first account to sign in on a browser inherits its old
  preferences. Existing account choices take priority. Resetting preferences
  resets synced settings everywhere and local settings in this browser.

- Resume, Up next, chapters, seek-bar thumbnails, speed, PiP.
- Skip intro / Skip credits, detected with audio fingerprints. A title counts
  as watched once the credits start. With autoplay on, the web player
  prepares the next episode’s details shortly before credits. It waits
  until the transition to request a playback plan.
- Night mode and voice boost.
- Keyboard and touch controls.
- Find a line: search the subtitles and jump to that moment.
- Audio and subtitle choices remembered per show.
- Stats for nerds: codecs in/out, reasons, buffer, bandwidth, dropped frames,
  server ffmpeg speed and disk wait. When playback buffers, it says whether the
  network or the server (disk, CPU, memory, throttling) is the cause.
- Expand **Startup** to see elapsed time and the gap between each step
  from Play to the first frame. A browser that only reports when playback
  starts shows an estimate. Admins can inspect the same breakdown in
  Dashboard › Playback › History. Median and 95th percentile times separate
  estimates from frame measurements and exclude interrupted starts.

## Phone view

- The default on phones. **Play** hands the original file to mpv, VLC or
  another player app, which decodes HEVC, DTS, ASS and PGS itself, so the server
  just sends bytes.
- The link is signed and stops working when that device is signed out.
- On Android, Play can start the player where you stopped. A shared or copied
  link starts at 0:00, so the page says where you stopped instead.
- A show's page opens the episode you are on with **Continue**. Back from the
  player, the page picks up the new resume point and watched marks by itself.
- **Shuffle**, on a show's page, opens a random episode of the show or the chosen
  season. Playlists and collections play in order. Player apps get one file at
  a time, so come back and tap the next title under Play to go on.
- **My list** has your Watchlist, favorites and playlists.
- Lex estimates progress from the bytes a player requests. Once the player
  caches the rest, Lex cannot see further playback. You may need to mark
  the title watched yourself.

## Subtitles

- Embedded, external, and OpenSubtitles.com downloads (optionally admins only).
- Styled ASS/SSA rendered with libass and PGS (Blu-ray) drawn in the browser
  instead of burned in.
- Timing, position, font, colour, edge and size controls.

## Live TV

- Channels that play your library at random on a fixed daily schedule.
- Live IPTV channels: single streams, an M3U playlist or a provider's API,
  with XMLTV guides.
- One numbered lineup and a grid guide.
- Channel logos are proxied, so viewers' addresses never reach the IPTV host.

## Dashboard

- Host CPU, memory, temperature, network and disk.
- Every live stream with its method, reason, buffer and ffmpeg state.
- Playback analytics and history.
- Library breakdown by codec, resolution and HDR.
- A diagnostic report for bug reports, with names, titles, paths and addresses
  hidden.

## Users

- Multiple accounts with per-user watch state and library access, and admin
  roles.
- bcrypt passwords and hashed session tokens; everyone can see and sign out
  their own devices.
- Light and dark themes, or follow the system.

## Raspberry Pi

- Hardware HEVC decoding and H.264 encoding when available.
- Transcode limits you control. When every slot is busy, a new video that
  needs converting waits on a "Waiting for the server" screen and starts on
  its own once a slot frees up. Admins see who holds the slots and can stop
  one from there.
- Opening a title's page wakes a sleeping hard drive, so Play doesn't wait for it.
- Optional SSD cache that copies what you're watching off a slow hard drive.
  The copy starts at the play position, playback switches to it once it's
  ahead, and it pauses while another stream waits on the drive. If you stop
  before watching 30 seconds and less than half the file has been copied,
  Lex cancels the automatic copy. Manual and shared copies continue. When space
  runs low, Lex keeps copies used in the last four hours and prefers to
  keep titles with a resume point updated in the last seven days.
- Sustained server load delays periodic scans, cache copies (except of what
  you're watching) and new analysis
  and metadata jobs. Tasks & logs shows when Lex is waiting for recovery.
  Manual scans remain available. Cache cleanup and periodic scans wait for
  playback to finish.
- The Android app on a phone or tablet keeps movies, episodes and whole seasons:
  the download button is on a title's page and beside its episodes, and
  **Downloads** on the home screen lists them with the space they take. Downloads
  go on by themselves after a lost connection or a restart, use Wi-Fi only
  unless you allow mobile data, and leave 300 MB of the phone free. They play
  without a connection, with their subtitles, and the next episode follows if it
  is there too. How far you got reaches the server once the phone is back
  online, unless you watched further on another device since. Signing out
  deletes them. If you take a library away from someone, what their phone
  already has stays there.
- If transcoding is on, the app asks whether to download the original or a
  smaller copy. A copy has one audio track and the text and PGS subtitles. Lex
  also converts what the phone can't play, such as DTS audio, when you choose
  the original, and keeps the picture as it is where it can.
- Copies for phones are converted in the
  background: one at a time, in quiet hours, and only while nothing plays. A
  conversion gives up its transcode slot as soon as a viewer needs it and goes
  on later where it stopped. Copies wait in `offline` in the data folder until the
  phone has fetched them, for three days at most.
- Background work (subtitle extraction, trickplay, intro fingerprints) runs at
  idle priority and waits while something plays from the hard drive. Optional
  **quiet hours** (Settings › Analysis) hold it for a time window. Idle I/O
  priority needs the BFQ scheduler; see
  [Disk scheduler](install.md#disk-scheduler-for-a-usb-hard-drive).
