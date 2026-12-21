#!/usr/bin/env bash
# ci-local.sh — local replay of the repository's GitHub CI flows
# (.github/workflows/{ci,fuzz,benchmark,release}.yml).
#
# Purpose: make the CI gates reproducible and inspectable on the dev host
# and verify the release/packaging pipeline without a remote or a GitHub
# runner (CI-002, user instruction 2026-12-20).
#
# Honesty policy (project rules §21/§22):
#  - Steps mirror the workflows' `run:` blocks verbatim (same commands,
#    same env). Matrix cells needing another platform (macOS/Windows OS
#    cells of the ci.yml test job) or a second Go toolchain ("stable" vs
#    the host's) cannot be replayed here; the cross job covers OS/arch
#    COMPILATION only (the workflow's own note: never claim
#    cross-compiled binaries were "tested").
#  - Outward-facing release steps (tag push, GitHub Release creation via
#    softprops/action-gh-release) are NEVER executed here; the release
#    job mirrors only the build + checksums steps. Release/tag/push
#    remain deferred per user authorization (docs/ROADMAP.md
#    «版本策略记录»).
#  - Runner-environment simulation: GITHUB_ENV / GITHUB_STEP_SUMMARY
#    point at temp files (setup-reference.sh --ci writes GITHUB_ENV; the
#    benchmark env-recording step writes GITHUB_STEP_SUMMARY).
#  - Host tooling gaps are reported as-is: e.g. no `zip` binary →
#    release.sh's documented fallback fires for the windows targets
#    (binaries left unarchived; ubuntu runners preinstall zip).
#  - Every job's output lands under $CI_LOCAL_LOGDIR (default
#    /tmp/ci-local-<timestamp>); the summary lists ok/FAIL per step.
#
# Usage:
#   ./scripts/ci-local.sh [job...]
#     jobs: test race cross coverage reference fuzz benchmark release
#     (default: all — full fidelity; since CI-003 the fuzz job replays
#      its 10 targets concurrently, so wall ≈ fuzztime + overhead
#      instead of 10x that — the old sequential estimate was ≈ 45-60 min)
#   FUZZTIME=10s ./scripts/ci-local.sh fuzz            # shortened sweep
#   CI_LOCAL_FUZZ_PARALLEL=1 ./scripts/ci-local.sh fuzz   # sequential
#      (CI-faithful: full workers per target, wall = 10x fuzztime +
#       overhead; 4 = staged waves; default 10 = all at once)
#   RELEASE_VERSION=v0.0.0-rc.1 ./scripts/ci-local.sh release   # naming check
#   CI_LOCAL_LOGDIR=/tmp/mylogs ./scripts/ci-local.sh test
#
# Exit codes: 0 = all selected steps ok; 1 = any FAIL (listed);
# 2 = argument error.

set -uo pipefail

cd "$(dirname "$0")/.." || exit 2

LOG_DIR="${CI_LOCAL_LOGDIR:-/tmp/ci-local-$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$LOG_DIR"
SUMMARY="$LOG_DIR/summary.txt"

JOBS_ALL="test race cross coverage reference fuzz benchmark release"
FAILED=()

log() { printf '%s\n' "$*" | tee -a "$SUMMARY"; }

# step <job> <label> <cmd...> — run one workflow step, capture output to
# $LOG_DIR/<job>.log, record ok/FAIL. Failures never abort the replay
# (mirrors the workflows' fail-fast: false).
step() {
  local job="$1" label="$2" rc t0 t1
  shift 2
  { printf '\n== [%s] %s\n$ %s\n' "$job" "$label" "$*"; } >>"$LOG_DIR/$job.log"
  t0=$(date +%s)
  "$@" >>"$LOG_DIR/$job.log" 2>&1
  rc=$?
  t1=$(date +%s)
  if [ "$rc" -eq 0 ]; then
    log "ok   [$job] $label ($((t1 - t0))s)"
  else
    log "FAIL [$job] $label (rc=$rc, $((t1 - t0))s) — see $LOG_DIR/$job.log"
    FAILED+=("$job/$label")
  fi
}

# --- ci.yml: test job (ubuntu cell, host toolchain) -------------------------
job_test() {
  step test "gofmt check" bash -c \
    'out=$(gofmt -l .); if [ -n "$out" ]; then echo "not gofmt-clean:"; echo "$out"; exit 1; fi'
  step test "go vet" go vet ./...
  step test "build (pure Go)" env CGO_ENABLED=0 bash -c \
    'go build ./... && GOEXE=$(go env GOEXE) && go build -o "bin/lua$GOEXE" ./cmd/lua && go build -o "bin/luac$GOEXE" ./cmd/luac'
  step test "test" env CGO_ENABLED=0 go test -count=1 ./...
  # ADR-0006 Validation: every example family runs independently (each is
  # a self-verifying main package — non-zero exit fails CI).
  step test "examples (each independently runnable)" env CGO_ENABLED=0 bash -c \
    'go run ./examples/embedding && go run ./examples/native_function && go run ./examples/userdata && go run ./examples/coroutine && go run ./examples/sandbox && go run ./examples/limits && go run ./examples/context && go run ./examples/hook && go run ./examples/loading'
  log "note [test] matrix cells NOT replayable locally: macos/windows OS cells and the go \"stable\" toolchain cell (host: $(go version)) — the cross job covers OS/arch compilation only"
}

# --- ci.yml: race job (CGO allowed for tooling) -----------------------------
job_race() {
  step race "go test -race" go test -race -count=1 ./...
}

# --- ci.yml: cross-compile job (6 cells; compile-only per the workflow note) --
job_cross() {
  local os arch d
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      d="$LOG_DIR/cross/$os-$arch"
      mkdir -p "$d"
      # ci.yml builds into /tmp/lua; the local run keeps per-cell binaries
      # as evidence (deviation noted in docs/development/ci-local.md).
      step cross "$os/$arch" env CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
        bash -c "go build ./... && go build -o '$d/lua' ./cmd/lua && go build -o '$d/luac' ./cmd/luac"
    done
  done
  log "note [cross] compile-only verification (the workflow's own note): cross-compiled binaries are never claimed 'tested'"
}

# --- ci.yml: coverage job (self caliber; the §7 gate caliber is the TD-004
# union discipline, measured separately — this job is the CI regression signal)
job_coverage() {
  step coverage "collect coverage" env CGO_ENABLED=0 \
    go test -coverprofile=coverage.out -covermode=atomic ./...
  step coverage "summary" bash -c 'go tool cover -func=coverage.out | tail -1'
}

# --- ci.yml: reference-tests job (official 5.4.9 reference found/built) ------
job_reference() {
  local envfile summaryfile
  envfile="$(mktemp)"; summaryfile="$(mktemp)"
  export GITHUB_ENV="$envfile" GITHUB_STEP_SUMMARY="$summaryfile"
  step reference "build official Lua 5.4.9 reference" ./scripts/setup-reference.sh --ci
  # The runner exports GITHUB_ENV contents to subsequent steps; simulate.
  if [ -s "$envfile" ]; then set -a; . "$envfile"; set +a; fi
  # Mirror the ci.yml build step verbatim: the conformance gate needs
  # bin/lua[.exe] (test-conformance.sh SKIPs exit 0 without it — a fresh
  # tree would replay a vacuous ok).
  step reference "build golua54 CLI (conformance gate prerequisite)" env CGO_ENABLED=0 bash -c \
    'go build -o "bin/lua$(go env GOEXE)" ./cmd/lua'
  step reference "conformance" ./scripts/test-conformance.sh
  step reference "differential" ./scripts/test-differential.sh
  rm -f "$envfile" "$summaryfile"
}

# --- fuzz.yml: weekly sweep (fixed duration each; FUZZTIME override) ---------
# The workflow runs one matrix cell per target (fuzz.yml, CI-003); this
# job mirrors that parallelism locally. -fuzztime is WALL-clock per
# target, so concurrent targets bound the sweep at ~fuzztime + overhead
# instead of 10x that — trading per-target exec throughput for wall
# time. CI_LOCAL_FUZZ_PARALLEL: 10 (default) = all at once (fastest
# behavioral gate); 4 = staged waves; 1 = the old sequential replay
# (CI-faithful full workers, wall = 10x fuzztime). Coverage depth lives
# in the weekly CI matrix — full runner throughput per cell there.
#
# Worker budget: an explicit GOMAXPROCS=N yields N go-fuzz workers
# (observed 2026-12-20: 1→1, 2→2, 4→4; the unset default is 2x NumCPU).
# Total workers are budgeted ≈ cores so concurrent targets do not
# thrash: par ≥ cores → 1 worker each; par < cores → cores/par each.
# The first CI-003 prototype left workers unbounded (16 per target x 10
# concurrent = 20:1 oversubscription) and two targets died with the
# engine's "context deadline exceeded" shutdown race — environmental,
# not semantic (no assertion failures, no failing inputs written).
job_fuzz() {
  local ft="${FUZZTIME:-120s}" t
  local par="${CI_LOCAL_FUZZ_PARALLEL:-10}"
  local targets="FuzzLexer FuzzParser FuzzNumeric FuzzCompiler FuzzChunkLoad FuzzPattern FuzzPack FuzzUTF8 FuzzTable FuzzBudget"
  if [ "$par" -le 1 ]; then
    for t in $targets; do
      step fuzz "$t ($ft)" env CGO_ENABLED=0 \
        go test -fuzz="$t" -fuzztime="$ft" ./tests/fuzz/
    done
    return
  fi
  local launched=0 t0all cores gmp=1
  t0all=$(date +%s)
  cores=$(nproc 2>/dev/null || echo 8)
  if [ "$par" -lt "$cores" ]; then gmp=$((cores / par)); fi
  for t in $targets; do
    (
      tlog="$LOG_DIR/fuzz-$t.log"
      { printf '\n== [fuzz] %s (%s)\n$ env CGO_ENABLED=0 go test -fuzz=%s -fuzztime=%s ./tests/fuzz/\n' \
          "$t" "$ft" "$t" "$ft"; } >>"$tlog"
      tt0=$(date +%s)
      env CGO_ENABLED=0 GOMAXPROCS="$gmp" go test -fuzz="$t" -fuzztime="$ft" ./tests/fuzz/ >>"$tlog" 2>&1
      rc=$?
      tt1=$(date +%s)
      if [ "$rc" -eq 0 ]; then
        printf 'ok   [fuzz] %s (%s) (%ss) — see %s\n' "$t" "$ft" "$((tt1 - tt0))" "$tlog" | tee -a "$SUMMARY"
      else
        printf 'FAIL [fuzz] %s (%s) (rc=%s, %ss) — see %s\n' "$t" "$ft" "$rc" "$((tt1 - tt0))" "$tlog" | tee -a "$SUMMARY"
        : >"$LOG_DIR/fuzz-fail-$t"
      fi
    ) &
    launched=$((launched + 1))
    if [ $((launched % par)) -eq 0 ]; then wait; fi
  done
  wait
  # Bridge subshell failures into the parent FAILED array (a subshell
  # cannot append to it); markers are consumed here so repeated runs of
  # the same job directory stay clean.
  local f
  for f in "$LOG_DIR"/fuzz-fail-*; do
    [ -e "$f" ] || continue
    FAILED+=("fuzz/${f##*fuzz-fail-}")
    rm -f "$f"
  done
  log "note [fuzz] parallel replay: par=$par, GOMAXPROCS=$gmp/target (total workers $((par * gmp)) on $cores logical cores), wall $(( $(date +%s) - t0all ))s — per-target execs are reduced vs the sequential replay; the coverage-depth tier is the weekly CI matrix"
}

# --- benchmark.yml: weekly benchmarks + environment recording ---------------
job_benchmark() {
  local summaryfile="${GITHUB_STEP_SUMMARY:-$(mktemp)}"
  export GITHUB_STEP_SUMMARY="$summaryfile"
  step benchmark "run benchmarks" env CGO_ENABLED=0 bash -c \
    'set -o pipefail; go test -run="^$" -bench=. -benchmem -count=1 ./... | tee bench.txt'
  # Environment recording step (runner metadata → local host metadata).
  {
    echo "## Benchmark environment"
    echo "- date: $(date -u +%FT%TZ)"
    echo "- runner: local host $(uname -sm)"
    go version
    echo "- commit: $(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
  } >>"$summaryfile"
  log "note [benchmark] env record → $summaryfile (runner simulation); bench.txt kept in the repo root (gitignored)"
}

# --- release.yml: build job (6 cells) + publish checksums step ---------------
# Outward-facing steps (tag trigger, gh-release creation) are never run —
# see the header honesty policy.
job_release() {
  local ver="${RELEASE_VERSION:-v0.0.0-dev}" os arch f d
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      step release "build $os/$arch (VERSION=$ver)" env CGO_ENABLED=0 \
        GOOS="$os" GOARCH="$arch" VERSION="$ver" ./scripts/release.sh
    done
  done
  # The publish job's checksums step (mirror of the fixed workflow —
  # CI-002 376e5b2: files only; the bare glob fails on the per-target
  # directories the merge-multiple download leaves in dist/). Portable
  # form for the dev host: the workflow's `find -printf` / `xargs -d`
  # are GNU-only (BSD find/xargs on macOS reject them), and sha256sum
  # may be absent where shasum -a 256 ships (same output format).
  step release "checksums (publish-job mirror, portable)" bash -c \
    'cd dist && if command -v sha256sum >/dev/null 2>&1; then SHA=sha256sum; elif command -v shasum >/dev/null 2>&1; then SHA="shasum -a 256"; else echo "sha256sum or shasum required" >&2; exit 1; fi; find . -type f ! -name SHA256SUMS.txt | sort | while read -r f; do $SHA "${f#./}"; done > SHA256SUMS.txt && cat SHA256SUMS.txt'
  # Archive integrity: list every tar.gz produced. (windows zip depends on
  # host tooling — release.sh's documented fallback fires without `zip`.)
  for f in dist/*.tar.gz; do
    [ -e "$f" ] || continue
    step release "archive listing $(basename "$f")" tar -tzf "$f"
  done
  if command -v zip >/dev/null 2>&1; then
    log "note [release] zip present — windows archives produced"
  else
    log "note [release] host has no \`zip\` binary — release.sh's documented fallback fired for the windows targets (binaries left unarchived; ubuntu runners preinstall zip)"
  fi
  # Host smoke: run the artifact of the cell matching the host platform
  # (linux/amd64 on the CI-faithful ubuntu replay; darwin/arm64 etc. on a
  # dev host — the old hardcoded linux cell cannot execute on macOS). The
  # other cells stay compile-only.
  host_os="$(go env GOOS)"; host_arch="$(go env GOARCH)"
  host_exe="lua"; host_comp="luac"
  [ "$host_os" = "windows" ] && { host_exe="lua.exe"; host_comp="luac.exe"; }
  d="dist/golua54_${ver}_${host_os}_${host_arch}"
  printf 'print(1+1)\n' > "$LOG_DIR/smoke.lua"
  step release "host smoke: lua artifact runs a script" env BIN="$d/$host_exe" SRC="$LOG_DIR/smoke.lua" \
    bash -c 'out=$("$BIN" "$SRC"); [ "$out" = "2" ] || { echo "unexpected output: $out"; exit 1; }'
  step release "host smoke: luac artifact lists bytecode" env BIN="$d/$host_comp" SRC="$LOG_DIR/smoke.lua" \
    bash -c '"$BIN" -l "$SRC" > /dev/null'
  log "note [release] outward-facing steps (tag push, gh-release creation) NOT executed — deferred per user authorization"
}

main() {
  local sel=("$@") j
  if [ "${#sel[@]}" -eq 0 ] || [ "${sel[0]}" = "all" ]; then
    sel=($JOBS_ALL)
  fi
  log "=== ci-local replay — host: $(uname -sm), $(go version)"
  log "    $(date -u +%FT%TZ), commit $(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
  log "    logs: $LOG_DIR"
  for j in "${sel[@]}"; do
    case "$j" in
      test|race|cross|coverage|reference|fuzz|benchmark|release) "job_$j" ;;
      *) log "unknown job: $j (available: $JOBS_ALL all)"; exit 2 ;;
    esac
  done
  local ok_count
  # grep -c prints "0" with rc 1 when the file exists but matches
  # nothing (the old `|| echo 0` then appended a second 0); the
  # fallback below covers only the missing-file case (empty output).
  ok_count=$(grep -c '^ok' "$SUMMARY" 2>/dev/null || true)
  [ -n "$ok_count" ] || ok_count=0
  log "=== summary: $ok_count ok, ${#FAILED[@]} FAIL ==="
  if [ "${#FAILED[@]}" -gt 0 ]; then
    log "failed steps:"
    local f
    for f in "${FAILED[@]}"; do log "  - $f"; done
    exit 1
  fi
  log "ALL SELECTED JOBS PASS (local replay — see the header honesty notes for cells not replayable)"
}

main "$@"