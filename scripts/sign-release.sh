#!/usr/bin/env bash
# Sign the versioned checksum list. Keep the private key out of argv and disk.
set -euo pipefail
openssl pkeyutl -sign -rawin -inkey <(printf '%s\n' "$LEX_RELEASE_KEY") \
    -in checksums.txt -out checksums.txt.sig
openssl pkeyutl -verify -rawin -pubin -inkey "$1" \
    -in checksums.txt -sigfile checksums.txt.sig
