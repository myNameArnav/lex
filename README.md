<p align="center"><img src="docs/brand/banner.svg" alt="lex: no P, no pay. A self-hosted media server for small Linux hosts." width="640"></p>

# lex

A lightweight, self-hosted media server for small Linux hosts like a Raspberry
Pi. One Go binary, SQLite, FFmpeg, and an embedded web UI.

> [!NOTE]
> Built by LLM coding agents under human direction. See
> [AI disclosure](#ai-disclosure).

![Lex home screen](docs/screenshots/home.webp)

## Download Lex

On Debian 13 or compatible 64-bit Linux with systemd, run the
[installer](install.sh) as your regular user.

```sh
curl -fsSL https://raw.githubusercontent.com/myNameArnav/lex/main/install.sh | bash
```

It selects AMD64, ARM64 or Raspberry Pi, verifies the signed release and
uses sudo to install Lex with FFmpeg and FFprobe.
Choose a port (default 8240). On a trusted home network, answer **yes** when the installer asks about
other devices. Create your admin account in the terminal and open the
printed URL. Press Enter to keep Lex on localhost.
See [connecting from another device](docs/install.md#connecting-from-another-device)
for LAN and Tailscale access.

Or have an AI agent do it. On the machine that will run Lex, tell it:

> Set up Lex for me by following
> https://raw.githubusercontent.com/myNameArnav/lex/main/docs/agent-setup.md

Run `lex help` for all commands, `lex update --check` to check for a release
and `sudo lex doctor` to diagnose playback or file access problems.
The [Android app](https://github.com/myNameArnav/lex/releases/latest/download/lex-android.apk)
for phones, tablets and TVs connects to your server.
[Manual downloads](docs/install.md#linux-downloads) and [Docker](docs/install.md#docker)
are also available.

## Why Lex

Most media servers transcode without telling you. Lex tells you how each file
will play in your browser, and why:

- **Asks the browser** what it can play, then picks the cheapest option: play
  as-is, repackage, or re-encode.
- **Shows the reason** for every play that isn't direct, e.g. "audio codec eac3
  converted in the browser".
- **Lets you choose where the work runs**: repackaging and audio conversion can
  happen in the browser (WebAssembly) instead of on your Pi.

<p>
  <img src="docs/screenshots/player-stats.webp" width="49%" alt="Stats for nerds: the playback method, why, and what the browser and server are doing">
  <img src="docs/screenshots/browser-caps.webp" width="49%" alt="What this browser can play directly, convert and remux">
</p>
<p>
  <img src="docs/screenshots/settings.webp" width="49%" alt="Transcoding settings: convert audio and remux in the browser or on the server">
  <img src="docs/screenshots/dashboard.webp" width="49%" alt="Dashboard: live streams and why each one is converted">
</p>

## Features

- Movies and TV libraries, with metadata from TMDB, TVmaze or Radarr
- Skip intro / Skip credits, chapters, seek thumbnails, stats for nerds
- Find a line: search the subtitles and jump to that moment
- Phone view: hand a title to mpv or VLC
- Styled ASS/SSA and PGS subtitles, plus OpenSubtitles downloads
- Live TV: library channels and IPTV with a guide
- Dashboard with live streams, host stats and playback history
- Multiple users, per-user watch state and library access
- Pi-friendly: hardware decoding, transcode limits, optional SSD cache, and
  background work that gives way to playback

Details: [features and how playback works](docs/features.md).

## Docs

- [Install](docs/install.md): Linux downloads, from source (Go 1.26.12+), Docker, or as a service
- [Setting up with an AI agent](docs/agent-setup.md), or any script: `lex setup`
- [Linux performance tuning](https://gist.github.com/myNameArnav/280545b877fbff619b46482145e795c4) — benchmarks, monitoring scripts and rollback steps for small servers
- [Backups](docs/backups.md)
- [Contributing](CONTRIBUTING.md)
- [Security](SECURITY.md): read before exposing Lex beyond your LAN

## AI disclosure

LLM coding agents wrote the code, tests, docs and screenshots; a human chose
the features and tested on real hardware. Commits name the model in a
`Co-Authored-By` trailer. Lex hasn't had an independent security review, and it
calls no AI service at runtime.

## License

[MIT](LICENSE). Third-party components keep their own terms; see
[third-party notices](THIRD_PARTY_NOTICES.md).

<sub>Screenshots use the Blender Foundation's open movies (© Blender
Foundation, [blender.org](https://www.blender.org/about/projects/), CC BY).</sub>
