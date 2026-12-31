#!/usr/bin/env bash
# Run from the repository root with a buildx builder and ARM64 emulation.
set -euo pipefail
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir -p dist
# No arguments builds the complete release locally. CI passes one target.
if (( $# == 0 )); then set -- arm64-rpi arm64 amd64; fi
archives=()
for target in "$@"; do
    case "$target" in
        arm64-rpi|arm64|amd64) ;;
        *) echo "Unknown Linux target: $target" >&2; exit 2 ;;
    esac
    cache=()
    if [[ -n ${BUNDLE_CACHE:-} ]]; then
        cache+=(--cache-from "type=registry,ref=$BUNDLE_CACHE")
        if [[ ${WRITE_CACHE:-} == true ]]; then
            cache+=(--cache-to "type=registry,ref=$BUNDLE_CACHE,mode=max,oci-mediatypes=true,image-manifest=true")
        fi
    fi
    arch=${target%-rpi}
    rpi=no
    if [[ $target == arm64-rpi ]]; then rpi=yes; fi
    name=lex-linux-$target
    docker buildx build "${cache[@]}" --platform "linux/$arch" --target download \
        --build-arg "COMMIT=$COMMIT" --build-arg "RPI_FFMPEG=$rpi" \
        --output "type=local,dest=$out/$target" .
    archives+=("$name.tar.gz" "$name-sources.tar.gz")
    echo "$target" > "$out/$target/lex/target"
    tar -C "$out/$target" -czf "dist/$name.tar.gz" lex
    tar -C "$out/$target" -czf "dist/$name-sources.tar.gz" sources

    # Exercise the actual download in a fresh OS with no FFmpeg installed.
    mkdir "$out/check-$target"
    tar -C "$out/check-$target" -xzf "dist/$name.tar.gz"
    docker run --rm --pull always --platform "linux/$arch" --network none \
        -v "$out/check-$target/lex:/opt/lex:ro" debian:trixie-slim sh -ec '
        cd /tmp
        test "$(/opt/lex/lex version)" = "$(/opt/lex/lex -version)"
        if /opt/lex/lex start; then exit 1; fi
        /opt/lex/lex help | grep -q uninstall
        /opt/lex/lex --help 2>&1 | grep -q -- -healthcheck
        for command in setup library config scan api lan install update uninstall start stop restart status doctor logs version; do
            /opt/lex/lex help "$command" > topic
            /opt/lex/lex "$command" --help > direct
            test "$(cat topic)" = "$(cat direct)"
            grep -q "lex $command" topic
        done
        if /opt/lex/lex help unknown; then exit 1; fi
        test ! -e /tmp/data
        /opt/lex/bin/ffmpeg -v error -f lavfi -i color=size=64x64 \
            -frames:v 1 -threads 1 -c:v libx264 test.mp4
        codec=$(/opt/lex/bin/ffprobe -v error -show_entries stream=codec_name \
            -of default=nw=1:nk=1 test.mp4)
        test "$codec" = h264
    '
    if [[ $arch == amd64 ]]; then
        docker run --rm --platform linux/amd64 --network none \
            -v "$out/check-$target/lex:/download:ro" \
            -v "$PWD/scripts/test-service.sh:/test-service.sh:ro" \
            debian:trixie-slim bash /test-service.sh
    fi
done
echo "# v$(cat internal/version/VERSION)" > dist/checksums.txt
cd dist
sha256sum "${archives[@]}" >> checksums.txt
