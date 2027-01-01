#!/usr/bin/env python3
"""Run every Go test like `go test`, but split packages across processes.

Many tests mostly wait (for FFmpeg, a TV, a timer), and those of a package run
one after another. Here each package's tests are dealt out to several runs of
its test program. Arguments go to `go test -c`, such as -race:

    python3 scripts/test-go.py -race
"""
import os
import re
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SKIP = {"lex/internal/apitypes"}  # type-checks the whole API: slow, and CI's lint job runs it
PER_RUN = 8
cpus = os.cpu_count() or 4

listed = subprocess.check_output(
    ["go", "list", "-f", "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{.Dir}}{{end}}", "./..."], text=True)
packages = [line.split(" ", 1) for line in listed.splitlines() if line]
packages = {path: folder for path, folder in packages if path not in SKIP}
names = {path: path.rsplit("/", 1)[1] + ".test" for path in packages}
if len(set(names.values())) != len(names):
    sys.exit("Two packages would have a test program of the same name.")

with tempfile.TemporaryDirectory() as tmp:
    start = time.time()
    subprocess.run(["go", "test", *sys.argv[1:], "-c", "-o", tmp + "/", *packages], check=True)
    print(f"compiled {len(packages)} packages in {time.time() - start:.0f}s", flush=True)

    def split(path):
        program = str(Path(tmp, names[path]))
        out = subprocess.check_output([program, "-test.list", "."], cwd=packages[path], text=True)
        tests = re.findall(r"^(?:Test|Fuzz|Example)\w*$", out, re.M)
        runs = -(-len(tests) // PER_RUN)
        return [(path, program, tests[i::runs]) for i in range(runs)]

    def run(job):
        path, program, tests = job
        start = time.time()
        p = subprocess.run([program, "-test.v", "-test.timeout=5m", "-test.run", f"^({'|'.join(tests)})$"],
                           cwd=packages[path], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace")
        # Each test must have said how it went, so that none is left out unnoticed.
        done = set(re.findall(r"^--- (?:PASS|SKIP): (\w+) ", p.stdout, re.M))
        ok = p.returncode == 0 and done >= {t for t in tests if not t.startswith("Example")}
        if not ok:
            print(f"--- FAILED {path}: {' '.join(tests)}\n{p.stdout}", flush=True)
        return path, ok, len(tests), time.time() - start

    with ThreadPoolExecutor(cpus * 3) as pool:
        jobs = [job for jobs in pool.map(split, packages) for job in jobs]
        # The packages with the most tests have the slowest ones.
        size = {path: sum(len(j[2]) for j in jobs if j[0] == path) for path in packages}
        results = list(pool.map(run, sorted(jobs, key=lambda j: -size[j[0]])))

for path in packages:
    mine = [r for r in results if r[0] == path]
    print("ok  " if all(r[1] for r in mine) else "FAIL", path, f"{sum(r[2] for r in mine)} tests, longest run {max((r[3] for r in mine), default=0):.1f}s")
print(f"{sum(r[2] for r in results)} tests in {time.time() - start:.0f}s")
sys.exit(not all(r[1] for r in results))
