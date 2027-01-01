#!/bin/bash
# Run in a clean build tree before go:embed. HTML and sw.js change at startup.
set -euo pipefail
cd web/static
mkdir packed
pack() {
  set -euo pipefail
  file=$1 out="packed/$1"
  mkdir -p "$(dirname "$out")"
  brotli -q 11 -c "$file" > "$out.br"
  if [[ ${BENCHMARK_ZSTD:-0} == 1 ]]; then
    zstd -q --single-thread --ultra -22 --zstd=wlog=23 -c "$file" > "$out.zstd"
    zstd -qdc "$out.zstd" | cmp - "$file"
  fi
  gzip -9nc "$file" > "$out.gzip"
  brotli -dc "$out.br" | cmp - "$file"
  gzip -dc "$out.gzip" | cmp - "$file"
}
export -f pack
find . -path ./packed -prune -o -type f ! -path ./sw.js \
  \( -name '*.js' -o -name '*.css' -o -name '*.wasm' -o -name '*.svg' -o -name '*.json' \) \
  -size +512c -print0 |
  xargs -0 -n 1 -P "$(getconf _NPROCESSORS_ONLN)" bash -c 'pack "$1"' _
