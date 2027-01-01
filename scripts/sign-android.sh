#!/usr/bin/env bash
# Sign the Android app:      sign-android.sh unsigned.apk signed.apk
# Check that Lex signed it:  sign-android.sh --verify signed.apk
# Signing needs KEYSTORE (the keystore in base64) and KEYSTORE_PASSWORD.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tools=$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)
if [ "$1" = --verify ]; then
    certs=$("$tools/apksigner" verify --print-certs "$2")
    echo "$certs"
    grep -qF "certificate SHA-256 digest: $(cat "$root/android/signing-cert.sha256")" <<< "$certs"
    exit
fi
test -n "$KEYSTORE" || { echo "The Android signing key isn't set up." >&2; exit 1; }
key=$(mktemp)
trap 'rm -f "$key"' EXIT
printf '%s' "$KEYSTORE" | base64 -d > "$key"
"$tools/apksigner" sign --ks "$key" --ks-key-alias lex --ks-pass env:KEYSTORE_PASSWORD \
    --v4-signing-enabled false --in "$1" --out "$2"
