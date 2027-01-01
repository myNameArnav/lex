# Maintaining lex

Notes for the maintainer: releases, CI details and manual stress testing.
Contributors only need [contributing](../CONTRIBUTING.md).

## Releases

The version number lives in `internal/version/VERSION`; builds add the commit
they came from (`lex -version` prints e.g. `lex 0.0.34 (1507120)`, also shown
in Settings › About and the account menu). To release, bump that file, commit,
and push a matching tag:

```sh
git tag -a v0.0.34 -m "lex v0.0.34" && git push origin v0.0.34
```

The container image workflow checks the tag against the file, publishes the
arm64 image and creates a GitHub Release with Linux downloads, corresponding
sources and signed checksums. Both the image and downloads use the same
[bundled UI](../CONTRIBUTING.md#release-ui).

The release also has the Android app. If nothing in the app changed since the
last release, its file is copied over instead of built again. See
[its README](../android/README.md#releases).

## CI

`main` has a ruleset: a pull request can only be merged, by anyone, once
`check`, `app` and `security` have passed. All three report on every pull
request, or it could never be merged: `check` passes by itself when only docs,
the Android app or the version number changed, and `app` is skipped, which
counts, when the app didn't. To get around it in an emergency, turn the ruleset
off in the repository's settings.

CI runs on pull requests only (merging doesn't run it again). It checks formatting, module
consistency, race tests, `go vet`, JavaScript/shell syntax, Compose
configuration, publication privacy, secrets and vulnerabilities, as parallel
jobs. `scripts/test-go.py` spreads each package's Go tests over several
processes, because most of them wait. PRs that change the Dockerfile or its packaging inputs also build the
arm64 image and test the Linux downloads. The plain ARM64 download is only built
when the Docker build itself changed. PRs that change `android/` also
test, lint and build the app; its release build is only tried when a library,
build file or shrinking rule changed.
To run the extra scans locally:

```sh
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact --no-banner --log-opts="HEAD" .
go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 ./...
```

The publication script checks working files and branch/tag history for private
deployment addresses, home paths, runtime/configuration files and personal
commit attribution; `--since origin/main` checks only the branch's commits, as
CI does. Commit emails must be a GitHub no-reply address (or the old neutral
`Lex contributors` one); any name is fine. It complements manual review and cannot
detect every form of PII.

Never `git push --mirror`: application checkpoint refs are local metadata.

## Playback stress test

Copy `web/tests/browser-stress.html` and `web/tests/browser-stress.js` to
`web/static/stress.html` and `web/static/stress.js` in a temporary checkout and
rebuild. In a signed-in Firefox tab, open
`/stress.html?items=<episode-id>,<movie-id>,<movie-id>&minutes=20`. It checks
seeks, pause/resume, network failures, buffer pressure, a real server restart
(restart the server when the page says `RESTART SERVER NOW`) and continuous
playback, then downloads a JSON result, restores preferences and suppresses
watch progress. Add `restartOnly` to repeat the restart, movie and continuous
checks, or `continuousOnly` for just the endurance check. Remove the temporary
files before building a release.
