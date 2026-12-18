"""Compare packed representations after running BENCHMARK_ZSTD=1 bash scripts/precompress.sh."""
from pathlib import Path

root = Path("web/static")
packed = root / "packed"
formats = ("gzip", "br", "zstd")
files = [p.relative_to(packed).with_suffix("") for p in packed.rglob("*.br")]
if not files:
    raise SystemExit("No packed assets found")

sizes = {p: {enc: (packed / f"{p}.{enc}").stat().st_size for enc in formats}
         for p in files}

for group, paths in [
    ("all", files),
    ("JS/CSS", [p for p in files if p.suffix in (".js", ".css")]),
    ("Wasm", [p for p in files if p.suffix == ".wasm"]),
]:
    raw = sum((root / p).stat().st_size for p in paths)
    if not raw:
        continue
    print(f"{group}: {len(paths)} files, {raw} original bytes")
    for accepted in [("gzip",), ("br",), ("zstd",), ("gzip", "br"),
                     ("gzip", "zstd"), ("br", "zstd"), formats]:
        total = sum(min(sizes[p][enc] for enc in accepted) for p in paths)
        print(f"  {','.join(accepted):16} {total:9} bytes ({total/raw:.2%} of original)")
    for enc in formats:
        saved = [min(sizes[p][other] for other in formats if other != enc)
                 - sizes[p][enc] for p in paths]
        wins = [n for n in saved if n > 0]
        print(f"  {enc}: {len(wins)} outright wins, {sum(wins)} marginal bytes saved")
