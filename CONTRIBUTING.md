# Contributing

## Setup

Use Go 1.26.12 or newer (the `go` line in `go.mod`) and FFmpeg/FFprobe for
playback. The UI is native JavaScript modules: no package install, no build
step. Format Go code with `gofmt`.

TypeScript checks the UI's JavaScript (`bun check`, Bun 1.4.3 or newer). Types
come from JSDoc comments and from `.d.ts` files in `web/types/`. Annotate
function parameters that take options objects, and cast where the DOM returns
something too general, e.g. `/** @type {HTMLElement} */ (document.activeElement)`.
Worker entry points (`web/static/js/*-worker.js`) and the service worker are
checked with the worker globals (`web/tsconfig.worker.json`). Nothing is compiled: the browser runs
the files as written.

`api()` calls are typed from the Go handlers: `web/types/api.gen.d.ts` lists
each route with the type its handler passes to `writeJSON` (and reads with
`readJSON`). After changing the API, regenerate it with
`go run ./cmd/lex-apitypes`; `go test` fails until you do, and the type check
then flags the UI code that reads a field the server no longer sends.

## Before opening a pull request

```sh
go test -race ./...
go vet ./...
node --experimental-vm-modules --test web/tests/*.test.mjs
bun check -p web/tsconfig.json && bun check -p web/tsconfig.worker.json
python3 scripts/check-publication.py
```

CI runs these plus secret and vulnerability scans on every pull request.

- Describe the problem, the new behavior and how you checked it.
- Add regression tests for changes to authentication, authorization, file
  handling or concurrency.
- Try UI and playback changes in a browser.
- For UI changes, run `scripts/focus-ring-audit.mjs` (usage at its top) in
  Chromium and Firefox at phone and desktop widths: it fails when a scrolling
  box cuts off a keyboard focus ring.

## Privacy

Use synthetic usernames, media paths and fixtures, and keep data directories,
credentials, logs and personal media out of commits, screenshots and issues.
The publication check in CI catches common slips such as home paths, private
addresses and personal commit emails.

## Code layout

```text
cmd/lex            flags, wiring, periodic scans
internal/store     SQLite schema and queries
internal/library   scanner, filename parser, ffprobe
internal/meta      TMDB, TVmaze, Radarr, artwork and metadata
internal/stream    playback decisions, ffmpeg jobs, sessions, subtitles
internal/subsearch OpenSubtitles.com search and download
internal/trickplay seek-bar preview thumbnails
internal/cache     optional media disk cache
internal/intro     optional intro & end-credits detection
internal/tv        Live TV channels and their daily schedules
internal/sysstats  host/container statistics
internal/api       HTTP API, auth, images, static files
internal/logx      leveled logger with a recent-lines buffer for the UI
internal/proc      child-process helpers
internal/version   version number and build commit
web/static         vanilla JavaScript UI (no build step, type-checked by TypeScript)
web/types          TypeScript declarations for the UI (not served); api.gen.d.ts is generated
internal/apitypes  generates web/types/api.gen.d.ts from internal/api (cmd/lex-apitypes)
web/static/vendor  prebuilt third-party browser code (JASSUB subtitle renderer, FFmpeg audio converter)
wasm/audio         source of the browser's AC-3/E-AC-3/DTS/TrueHD → AAC converter (scripts/build-audio-wasm.sh)
wasm/remux         source of the browser's MKV/WebM → fragmented MP4 remuxer (scripts/build-remux-wasm.sh)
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
