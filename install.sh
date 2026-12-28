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

check_existing_install() {
    if [[ -f $1/managed && -x $1/current/lex ]]; then
        echo "Lex is already installed. Run 'lex update --check' to check for updates or 'sudo lex setup' to configure it." >&2
        return 1
    fi
}

install_lex() (
    local requested="" channel=latest/download tool
    local usage="Usage: bash install.sh [--version X.Y.Z] [--port PORT] [--yes]"
    # Passed on to lex install.
    local -a options=()
    while (( $# )); do
        case "$1" in
            --help|-h) echo "$usage"; exit 0 ;;
            --version)
                if [[ ! ${2-} =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
                    echo "Expected --version X.Y.Z" >&2
                    exit 1
                fi
                requested=v${2#v}
                channel=download/$requested
                shift ;;
            --port)
                if [[ ! ${2-} =~ ^[1-9][0-9]{3,4}$ ]] || (( $2 < 1024 || $2 > 65535 )); then
                    echo "Expected --port with a number from 1024 to 65535" >&2
                    exit 1
                fi
                options+=(--port "$2")
                shift ;;
            --yes) options+=(--yes) ;;
            *) echo "$usage" >&2; exit 1 ;;
        esac
        shift
    done
    check_existing_install /opt/lex
    if (( EUID != 0 )) && ! command -v sudo >/dev/null; then
        echo "Install sudo to run the verified Lex installer." >&2
        exit 1
    fi
    for tool in curl openssl tar gzip sha256sum grep mktemp tr; do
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
        local progress=--silent
        if [[ -t 2 && $2 == *.tar.gz ]]; then progress=--progress-bar; fi
        curl -qfSL "$progress" --proto '=https' --proto-redir '=https' --retry 3 "$1" -o "$2"
    }
    echo "Checking signed Lex release for $target…"
    fetch "$repo/$channel/checksums.txt" checksums.txt
    read -r _ tag < checksums.txt
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid release version." >&2; exit 1; }
    echo "Fetching and verifying the release signature for $tag…"
    fetch "$repo/download/$tag/checksums.txt.sig" checksums.txt.sig
    openssl pkeyutl -verify -pubin -inkey release.pub -rawin -in checksums.txt -sigfile checksums.txt.sig
    if [[ -n $requested && $tag != "$requested" ]]; then
        echo "Requested $requested but received a manifest for $tag." >&2
        exit 1
    fi
    echo "Downloading $name ($tag)…"
    fetch "$repo/download/$tag/$name" "$name"
    echo "Verifying the downloaded archive checksum…"
    sha256sum "$name" | grep -Fxf - checksums.txt >/dev/null || { echo "Archive checksum mismatch." >&2; exit 1; }
    echo "Extracting Lex, FFmpeg and FFprobe…"
    tar -xzf "$name" --no-same-owner
    echo "Starting the verified system installer…"
    # With curl | bash, stdin belongs to the script. Give only the verified
    # installer the terminal, and never consume script bytes as answers.
    local -a installer=(./lex/lex install ${options[@]+"${options[@]}"})
    if (( EUID != 0 )); then installer=(sudo "${installer[@]}"); fi
    if [[ -t 1 ]] && { exec 3</dev/tty; } 2>/dev/null; then
        "${installer[@]}" <&3 3<&-
    else
        "${installer[@]}" </dev/null
    fi
)

main() {
    [[ $(uname -s) == Linux && -d /run/systemd/system && $(getconf LONG_BIT) == 64 ]] ||
        { echo "Lex installation requires 64-bit Linux with systemd." >&2; exit 1; }
    install_lex "$@"
}
if [[ ${BASH_SOURCE[0]:-} == "$0" || -z ${BASH_SOURCE[0]:-} ]]; then main "$@"; fi
