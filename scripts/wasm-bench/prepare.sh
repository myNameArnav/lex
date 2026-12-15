#!/bin/bash
# Run from an empty scratch directory directly under the checkout.
set -euo pipefail
base=2e3a51967271368324826bd3570bdb87b0ea2f15
git -C .. archive "$base" web/static/vendor/{lexaudio,lexremux} | tar -x --strip-components=3
npm install --no-save puppeteer-core@24.37.5
cp ../scripts/wasm-bench/{run.mjs,worker.js,verify.mjs} .
if [[ ! -f source.mov ]]; then
  curl -fsSL https://download.blender.org/peach/bigbuckbunny_movies/big_buck_bunny_720p_h264.mov.zip -o bunny.zip
  unzip -p bunny.zip '*big_buck_bunny_720p_h264.mov' >source.mov
fi
echo '45c8bafeb9a53df7f491198d2e71529701bcf1cd51805782089fac1d32869f9b  source.mov' | shasum -a 256 -c -
ffmpeg -v error -ss 120 -i source.mov -t 30 -map 0:v:0 -map 0:a:0 -c:v copy -ac 2 -c:a aac input.mkv
for c in ac3 eac3 dca truehd mlp; do
  ffmpeg -v error -ss 120 -i source.mov -t 30 -map 0:a:0 -ac 2 -ar 48000 -c:a "$c" -strict -2 -f "${c/dca/dts}" "$c.bin"
  ffprobe -v error -f "${c/dca/dts}" -show_entries packet=size,duration_time -of json "$c.bin" >"$c.json"
done
