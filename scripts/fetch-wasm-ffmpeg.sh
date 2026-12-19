#!/bin/sh
# Run in the build directory, before configuring either browser library.
set -eu
archive=ffmpeg-${1:?FFmpeg version required}.tar.xz
sha=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
curl -fsSL --retry 3 "https://ffmpeg.org/releases/$archive" -o "$archive"
if command -v sha256sum >/dev/null; then
  echo "$sha  $archive" | sha256sum -c -
else
  echo "$sha  $archive" | shasum -a 256 -c -
fi
tar xJf "$archive"
