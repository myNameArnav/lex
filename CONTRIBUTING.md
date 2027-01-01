# Contributing

For interface changes, follow the [Lex design and interaction guide](docs/design.md) and its review checklist.

## Setup

Use Go 1.26.12 or newer (the `go` line in `go.mod`) and FFmpeg/FFprobe for
playback. In development Go embeds the UI's native JavaScript modules
directly. You don't need to install packages or build the UI. Format Go
code with `gofmt`.

CI uses Bun 1.5.0 to type-check the UI's JavaScript with `bun check`. Types
come from JSDoc comments and from `.d.ts` files in `web/types/`. Annotate
function parameters that take options objects, and cast where the DOM returns
something too general, e.g. `/** @type {HTMLElement} */ (document.activeElement)`.
Worker entry points (`web/static/js/*-worker.js`) and the service worker are
checked with the worker globals (`web/tsconfig.worker.json`).

`api()` calls are typed from the Go handlers: `web/types/api.gen.d.ts` lists
each route with the type its handler passes to `writeJSON` (and reads with
`readJSON`). After changing the API, regenerate it with
`go run ./cmd/lex-apitypes`; `go test` fails until you do, and the type check
then flags the UI code that reads a field the server no longer sends.

## Before opening a pull request

```sh
scripts/test.sh
go vet ./...
node --experimental-vm-modules --test web/tests/*.test.mjs
bun check -p web/tsconfig.json && bun check -p web/tsconfig.worker.json
python3 scripts/check-publication.py
```

CI runs these plus secret and vulnerability scans on every pull request.

`scripts/test.sh` is `go test -race ./...` with the flags CI uses, which leave
SQLite and the image libraries out of the race detector. It waits while another
run is going on the same machine, and takes the same arguments as `go test`:
`scripts/test.sh ./internal/api -run TestScreen`.

Tests that run the real FFmpeg skip when it isn't installed. They call
`fftest.Need(t)` and their names end in `_FFmpeg`. CI installs FFmpeg and sets
`LEX_REQUIRE_FFMPEG=1`, so there they fail instead of skipping. To run just these: `go test -run '_FFmpeg$' ./...`.

- Describe the problem, the new behavior and how you checked it.
- Add regression tests for changes to authentication, authorization, file
  handling or concurrency.
- Try UI and playback changes in a browser.
- For UI changes, run `scripts/focus-ring-audit.mjs` (usage at its top) in
  Chromium and Firefox at phone and desktop widths: it fails when a scrolling
  box cuts off a keyboard focus ring.

## Release UI

The Dockerfile uses Bun 1.5.0 on the build host for both the container and
Linux downloads. It bundles and minifies first-party JavaScript, minifies
the separate stylesheets, then precompresses the assets before Go embeds
them. The player, Settings and Pocket still load separately. The offline
reconnect page needs a standalone script. Vendor libraries, fonts and Wasm
keep their original paths under the build prefix. Bun isn't needed at runtime.

To inspect the output, run `bun scripts/build-ui.mjs "$(mktemp -d)/static"`
from the repo root, or pass any new directory outside `web/static`.
Add new lazy entry points and workers to `scripts/build-ui.mjs` so they
are present in the release too.

### Comparing UI download sizes

With Bun, Bash, Brotli and gzip on your path, run this from the repo root.

```sh
go test -tags=uisizes -run '^TestUISizes$' -count=1 -v ./internal/api
```

The test builds temporary variants, runs the release precompression script
and asks Lex's static file handler for the response sizes in bytes. It
compares the source modules, minification, split JS bundles and the
release combination. The `+` rows count additional files after the initial
page. The `all` row counts every first-party JS module and stylesheet once,
including the media workers. It excludes vendor files, fonts, WebAssembly,
the service worker and HTTP headers. Load time requires a browser test.

## Privacy

Use synthetic usernames, media paths and fixtures, and keep data directories,
credentials, logs and personal media out of commits, screenshots and issues.
The publication check in CI catches common slips such as home paths, private
addresses and personal commit emails.

## Code layout

```text
cmd/lex            flags, wiring, periodic scans, command line (setup.go, settings.go, client.go)
internal/store     SQLite schema and queries
internal/library   scanner, filename parser, ffprobe
internal/meta      TMDB, TVmaze, Radarr, artwork and metadata
internal/stream    playback decisions, ffmpeg jobs, sessions, subtitles
internal/subsearch OpenSubtitles.com search and download
internal/trickplay seek-bar preview thumbnails
internal/cache     optional media disk cache
internal/pathaccess why a media folder can't be read, for the API and lex doctor
internal/intro     optional intro & end-credits detection
internal/tv        Live TV channels and their daily schedules
internal/sysstats  host/container statistics
internal/api       HTTP API, auth, images, static files
internal/logx      leveled logger with a recent-lines buffer for the UI
internal/proc      child-process helpers
internal/version   version number and build commit
web/static         vanilla JavaScript UI (bundled only for releases)
web/types          TypeScript declarations for the UI (not served); api.gen.d.ts is generated
internal/apitypes  generates web/types/api.gen.d.ts from internal/api (cmd/lex-apitypes)
internal/flat      reads and writes FlatBuffers, for FCast v4
web/static/vendor  prebuilt third-party browser code (JASSUB subtitle renderer, FFmpeg audio converter)
wasm/audio         source of the browser's AC-3/E-AC-3/DTS/TrueHD → AAC converter (scripts/build-audio-wasm.sh)
wasm/remux         source of the browser's MKV/WebM → fragmented MP4 remuxer (scripts/build-remux-wasm.sh)
android            the app for phones, tablets and Android TV (its own README)
deploy             Linux deployment examples
docker             Raspberry Pi archive keys for the container build
scripts            release, WebAssembly builds and publication privacy checks
```

## License

lex is licensed under the [MIT License](LICENSE). By contributing, you agree
that your contributions are licensed under the same terms.

## Signing Linux downloads

The tagged build stages a draft release. A separate publish job signs
`checksums.txt` (including its version header) using the Ed25519 key in
the `lex-release` GitHub environment. Only `v*` tags can use that environment.
The job verifies the signature against `cmd/lex/release.pub` before publishing.
The installer carries the same public key. Keep both copies in sync.
Run `bash scripts/test-installer.sh` for an offline test with a disposable key.

The private key is the environment secret `LEX_RELEASE_KEY`. Never add it
to the repository. Key changes require a transition release trusted by
existing clients. If the key is lost, clients will need to reinstall from
a trusted source before they can accept updates signed with a replacement.

The Android app has a key of its own in the same environment,
`ANDROID_KEYSTORE_BASE64` and `ANDROID_KEYSTORE_PASSWORD` (alias `lex`).
Android only installs an update signed with the same key, so if it is lost,
everyone has to uninstall the app first.
