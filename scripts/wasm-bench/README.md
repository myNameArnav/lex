# Browser FFmpeg comparison

Run from the repository root with Node 24, npm, curl, unzip, FFmpeg and
ffprobe (fixture generation used 9.0.2). Install Chrome and Firefox, setting
CHROME and FIREFOX to their executable paths outside macOS. Use a quiet machine.
The scripts need the baseline commit in local history.

```sh
# Optional clean rebuild with Docker and Emscripten 4.0.15
sh scripts/build-audio-wasm.sh
sh scripts/build-remux-wasm.sh
mkdir .bench && cd .bench
bash ../scripts/wasm-bench/prepare.sh
node run.mjs
node verify.mjs > evidence.json
node ../scripts/wasm-bench/report.mjs > report.html
```

The scratch directory holds public media, dependencies, first outputs and
measurements. Keep it out of commits. Source excerpt from [Big Buck Bunny](https://peach.blender.org/),
© Blender Foundation, [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/).
No movie data is distributed here. Compare input hashes before comparing runs.

The [recorded run](../../docs/wasm-9.1/evidence.json) used an Apple M4,
macOS 27.2.1 and Node 24.14.1. Open the [report](../../docs/wasm-9.1/report.html)
locally. Bundle hashes are ordered loader then WASM. The harness serves the
same Lex adapters for both builds, adding a heap accessor and rewriting the
module URL. Each trial uses a new module worker. Timers exclude output hashing,
ADTS framing, independent validation and disk writes. Remux inputs are local
byte ranges. Audio goes through the complete converter in one call plus flush,
so memory and throughput can differ from streaming playback.
