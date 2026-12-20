# Third-party notices

## Linux release archives

The separate FFmpeg and FFprobe executables use FFmpeg 9.1 built with
`--enable-gpl` and x264. The Raspberry Pi build includes changes from
[Pi FFmpeg](https://github.com/jc-kynesim/rpi-ffmpeg/commit/3d2e4f437aa9b4895de92d1175e3bd2a525d1df1).
See `licenses/` in each download for FFmpeg and library notices. The matching
`-sources.tar.gz` release asset contains the FFmpeg tree before configuration,
the Debian source packages for bundled libraries and the build scripts.
To rebuild from the tagged Lex checkout with Docker Buildx and ARM64
emulation, run `COMMIT=$(git rev-parse --short HEAD) bash scripts/linux-releases.sh`.
The FFmpeg stage of the Dockerfile shows the configuration for each target.


## FFmpeg 9.1 (`web/static/vendor/lexaudio/`)

The browser's AC-3/E-AC-3/DTS/TrueHD → AAC audio converter. `audio.wasm`
and its loader `audio.js` are built by `scripts/build-audio-wasm.sh` from
[FFmpeg 9.1](https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz) (only
libavcodec's AC-3/E-AC-3, DTS and TrueHD/MLP decoders and AAC encoder, plus
libswresample and libavutil, without GPL or nonfree components) linked with
lex's `wasm/audio/audio.c`.
FFmpeg is licensed under the GNU Lesser General Public License 2.1 or later;
see `web/static/vendor/lexaudio/LICENSE`. The FFmpeg source is available at the
link above, and the script rebuilds the files, which can be replaced with
your own build.

## FFmpeg 9.1 (`web/static/vendor/lexremux/`)

The browser's Matroska/WebM → fragmented MP4 remuxer. `remux.wasm` and its
loader `remux.js` are built by `scripts/build-remux-wasm.sh` from
[FFmpeg 9.1](https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz) (only
libavformat's Matroska demuxer and MP4 muxer, the parsers and bitstream
filters a stream copy needs, and libavutil, without GPL or nonfree
components) linked with lex's `wasm/remux/remux.c`. FFmpeg is licensed under
the GNU Lesser General Public License 2.1 or later; see
`web/static/vendor/lexremux/LICENSE`. The FFmpeg source is available at the
link above, and the script rebuilds the files, which can be replaced with
your own build.

## deepteams/webp 1.2.9 (compiled into the server)

The WebP encoder for resized artwork,
[`github.com/deepteams/webp`](https://github.com/deepteams/webp), a pure Go
port of [libwebp](https://chromium.googlesource.com/webm/libwebp). MIT
License (Copyright (c) 2025 DeepTeams), with libwebp's BSD 3-Clause License
(Copyright (c) 2010, Google Inc.) for the ported code; both texts ship with
the module source.

## Cast icon

The [Lucide Cast icon](https://lucide.dev/icons/cast) in the player is
derived from Feather. The [ISC and MIT notices](web/static/vendor/lucide/LICENSE)
ship with the embedded UI, including in minified release builds.

## JASSUB 2.5.16 (`web/static/vendor/jassub/`)

Browser subtitle renderer, bundled unmodified from the npm package
[`jassub@2.5.16`](https://github.com/ThaUnknown/jassub) (JavaScript rebundled
with esbuild; WebAssembly files as published). MIT License; see
`web/static/vendor/jassub/LICENSE`.

The WebAssembly files are compiled from JASSUB's sources and include these
libraries under their own licenses:

| Component | License |
|-----------|---------|
| [libass](https://github.com/libass/libass) | ISC |
| [FreeType](https://freetype.org/) | FreeType License (FTL) |
| [HarfBuzz](https://github.com/harfbuzz/harfbuzz) | MIT ("Old MIT") |
| [FriBidi](https://github.com/fribidi/fribidi) | LGPL-2.1-or-later |

The FriBidi source and the build scripts that produce the WebAssembly files
are available from the JASSUB repository at the matching tag. The WebAssembly
files can be replaced with your own build of the same version.

`web/static/css/fredoka.woff2` is a Latin subset of **Fredoka**
(Copyright 2016 The Fredoka Project Authors), licensed under the
[SIL Open Font License 1.1](https://github.com/google/fonts/blob/main/ofl/fredoka/OFL.txt).
The lex wordmark, banner and icons (`docs/brand/`, `web/static/favicon.svg`,
`web/static/icons/`) are drawn from its glyph outlines.

`default.woff2` is **Liberation Sans**, licensed under the
[SIL Open Font License 1.1](https://github.com/liberationfonts/liberation-fonts/blob/main/LICENSE).
