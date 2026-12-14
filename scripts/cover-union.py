#!/usr/bin/env python3
"""Union-dedup coverage parser for multi-section Go coverage profiles.

`go test ./... -coverpkg=./internal/... -coverprofile=X` merges one
profile section per test binary: every instrumented block appears once
per binary (15x for this repo's 15 test packages), so `go tool cover
-func` double-counts denominators and reports wrong totals. This parser
unions the sections: a block is covered iff ANY section has count > 0,
and each unique position contributes its statement count exactly once.

Measurement discipline (TD-004 — learned the hard way, twice):

  * ALWAYS pass -count=1. Without it Go replays cached per-package
    coverpkg profiles, and a replay can mix block positions from an
    older source state with current ones (observed during COR-001: 46
    pre-edit state.go blocks merged with 48 current ones, reporting a
    false 88.3% against a true 95.2%; the same class of artifact hit
    mid-VM-009).
  * Sanity-check per-file unique position counts against the package's
    self-mode profile (`go test ./<pkg> -coverprofile=Y`): they must
    match. A cross-mode profile with MORE positions than self-mode is
    cache-poisoned, not real.
  * Validation anchor: this parser reproduces VM-009's recorded
    cross-package baseline exactly (5442/5718 = 95.2% on the profile
    captured at that task).

Usage: python3 scripts/cover-union.py <coverprofile>
Prints the union total, then per-file covered/total statements.
"""
import sys
from collections import defaultdict

path = sys.argv[1]
blocks = {}
with open(path) as f:
    for line in f:
        line = line.strip()
        if not line or line.startswith("mode:"):
            continue
        pos, nstmt, count = line.rsplit(" ", 2)
        n = int(nstmt)
        if pos not in blocks:
            blocks[pos] = [n, False]
        if int(count) > 0:
            blocks[pos][1] = True

total = sum(v[0] for v in blocks.values())
covered = sum(v[0] for v in blocks.values() if v[1])
print(f"UNION total: {covered}/{total} = {100.0 * covered / total:.1f}%")

per = defaultdict(lambda: [0, 0])
for pos, (n, c) in blocks.items():
    f = pos.rsplit(":", 1)[0]
    per[f][0] += n
    if c:
        per[f][1] += n
for f in sorted(per):
    n, c = per[f]
    if n:
        print(f"{100.0 * c / n:5.1f}%  {c:5d}/{n:<5d} {f}")