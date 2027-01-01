#!/usr/bin/env bash
# Prints reuse=<tag> if the app is the same as in the last release, whose APK
# this release can then have too, or reuse= if it has to be built.
# Needs the tags and full history. The version number alone is not a change.
set -euo pipefail
cd "$(dirname "$0")/.."
# Notes, tests and tools aren't in the APK.
app=(android ':!android/**.md' ':!android/**/src/test/**' ':!android/tools' ':!android/signing-cert.sha256')
reuse=
last=$(gh release view --repo "${GITHUB_REPOSITORY:-myNameArnav/lex}" --json tagName,assets \
    --jq 'select(any(.assets[]; .name == "lex-android.apk")) | .tagName')
if [ -z "$last" ]; then
    echo "The last release has no Android app, so it will be built." >&2
elif git diff --quiet "$last" HEAD -- "${app[@]}"; then
    echo "The app hasn't changed since $last, so its APK will be used again." >&2
    reuse=$last
else
    echo "The app changed since $last, so it will be built:" >&2
    git diff --stat "$last" HEAD -- "${app[@]}" >&2
fi
echo "reuse=$reuse"
