#!/usr/bin/env bash
# Download as the invoking user. Only the verified installer needs root.
set -euo pipefail

bundle_target() {
    case "$1" in
        x86_64) echo amd64 ;;
        aarch64|arm64)
            case "$2" in
                "Raspberry Pi "*) echo arm64-rpi ;;
                *) echo arm64 ;;
            esac ;;
        *) echo "Unsupported CPU: $1. Lex needs 64-bit ARM or x86 Linux." >&2; return 1 ;;
    esac
}

install_lex() (
    for tool in curl openssl tar sha256sum; do
        command -v "$tool" >/dev/null || { echo "Install $tool first." >&2; exit 1; }
    done
    local model="" target tmp name repo tag
    if [[ -r /proc/device-tree/model ]]; then
        model=$(tr -d '\000' </proc/device-tree/model)
    fi
    target=$(bundle_target "$(uname -m)" "$model")
    name=lex-linux-$target.tar.gz
    repo=https://github.com/myNameArnav/lex/releases
    tmp=$(mktemp -d)
    trap 'rm -rf -- "$tmp"' EXIT
    cd "$tmp"
    cat > release.pub <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAZ4FCCDpArQcCEtHD7draxVx4Ta2qfZHKw+AbvNQ1fh4=
-----END PUBLIC KEY-----
KEY
    fetch() {
        curl -qfsSL --proto '=https' --proto-redir '=https' --retry 3 "$1" -o "$2"
    }
    echo "Checking signed Lex release for $target…"
    fetch "$repo/latest/download/checksums.txt" checksums.txt
    read -r _ tag < checksums.txt
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid release version." >&2; exit 1; }
    fetch "$repo/download/$tag/checksums.txt.sig" checksums.txt.sig
    openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in checksums.txt -sigfile checksums.txt.sig
    echo "Downloading $name ($tag)…"
    fetch "$repo/download/$tag/$name" "$name"
    sha256sum "$name" | grep -Fxf - checksums.txt >/dev/null || { echo "Archive checksum mismatch." >&2; exit 1; }
    tar -xzf "$name" --no-same-owner
    if (( EUID == 0 )); then ./lex/lex install; else sudo ./lex/lex install; fi
)

main() {
    [[ $(uname -s) == Linux && -d /run/systemd/system && $(getconf LONG_BIT) == 64 ]] ||
        { echo "Lex installation requires 64-bit Linux with systemd." >&2; exit 1; }
    install_lex
}
if [[ ${BASH_SOURCE[0]:-} == "$0" || -z ${BASH_SOURCE[0]:-} ]]; then main; fi
