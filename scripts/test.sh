#!/usr/bin/env bash
# Runs the Go tests with the race detector, for much less CPU than a plain
# `go test -race ./...`. Arguments go to go test:
#
#   scripts/test.sh                                 every package
#   scripts/test.sh ./internal/api -run TestScreen  some tests
#
# - Go keeps the results of packages that didn't change, so run it without
#   arguments and don't add -count=1 unless you are chasing a flaky test.
# - -trimpath lets all worktrees share one build cache. Without it, each new
#   worktree compiles every package again.
# - One run at a time on this machine: others wait here, in any worktree.
#   Several at once have frozen it. LEX_TEST_NOWAIT=1 skips the wait.
set -euo pipefail
cd "$(dirname "$0")/.."

# The race detector watches Lex's own code. In these pure-Go libraries it only
# makes tests several times slower. Keep these the same as RACE in
# .github/workflows/ci.yml.
flags=(
    -race
    '-gcflags=modernc.org/...=-race=false'
    '-gcflags=github.com/deepteams/webp/...=-race=false'
    '-gcflags=golang.org/x/image/...=-race=false'
    -trimpath
)

args=("$@")
packages=false
for arg in "$@"; do
    case "$arg" in ./* | lex/*) packages=true ;; esac
done
if ! $packages; then args=(./... "$@"); fi

run=(nice -n 10 go test "${flags[@]}" "${args[@]}")
if [[ -n ${LEX_TEST_NOWAIT:-} ]]; then exec "${run[@]}"; fi

# Not in TMPDIR, which can differ between agents' sessions. The kernel drops
# the lock when the run ends, however it ends.
cache=${XDG_CACHE_HOME:-$HOME/.cache}
mkdir -p "$cache"
lock=$cache/lex-test.lock
if command -v flock > /dev/null; then
    flock -n "$lock" true || echo "Another Lex test run is going; waiting for it." >&2
    exec flock "$lock" "${run[@]}"
elif command -v lockf > /dev/null; then
    lockf -kst 0 "$lock" true || echo "Another Lex test run is going; waiting for it." >&2
    exec lockf -k "$lock" "${run[@]}"
fi
exec "${run[@]}"
