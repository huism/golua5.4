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
#     (default: all — full fidelity ≈ 45-60 min on this host class,
#      dominated by the fuzz job's 10×120s)
#   FUZZTIME=10s ./scripts/ci-local.sh fuzz            # shortened sweep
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
    'go build ./... && go build -o bin/lua ./cmd/lua && go build -o bin/luac ./cmd/luac'
  step test "test" env CGO_ENABLED=0 go test -count=1 ./...
  # ADR-0006 Validation: every example family runs independently (each is
  # a self-verifying main package — non-zero exit fails CI).
  step test "examples (each independently runnable)" env CGO_ENABLED=0 bash -c \
    'go run ./examples/embedding && go run ./examples/native_function && go run ./examples/userdata && go run ./examples/coroutine && go run ./examples/sandbox'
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
  step reference "conformance" ./scripts/test-conformance.sh
  step reference "differential" ./scripts/test-differential.sh
  rm -f "$envfile" "$summaryfile"
}

# --- fuzz.yml: weekly sweep (fixed duration each; FUZZTIME override) ---------
job_fuzz() {
  local ft="${FUZZTIME:-120s}" t
  for t in FuzzLexer FuzzParser FuzzNumeric FuzzCompiler FuzzChunkLoad \
           FuzzPattern FuzzPack FuzzUTF8 FuzzTable FuzzBudget; do
    step fuzz "$t ($ft)" env CGO_ENABLED=0 \
      go test -fuzz="$t" -fuzztime="$ft" ./tests/fuzz/
  done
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
  # directories the merge-multiple download leaves in dist/).
  step release "checksums (publish-job mirror)" bash -c \
    'cd dist && find . -type f ! -name SHA256SUMS.txt -printf "%P\n" | sort | xargs -d "\n" sha256sum > SHA256SUMS.txt && cat SHA256SUMS.txt'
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
  # Host smoke: run the linux/amd64 artifact (the only cell matching the
  # host platform; the other cells stay compile-only).
  d="dist/golua54_${ver}_linux_amd64"
  printf 'print(1+1)\n' > "$LOG_DIR/smoke.lua"
  step release "host smoke: lua artifact runs a script" env BIN="$d/lua" SRC="$LOG_DIR/smoke.lua" \
    bash -c 'out=$("$BIN" "$SRC"); [ "$out" = "2" ] || { echo "unexpected output: $out"; exit 1; }'
  step release "host smoke: luac artifact lists bytecode" env BIN="$d/luac" SRC="$LOG_DIR/smoke.lua" \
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
  ok_count=$(grep -c '^ok' "$SUMMARY" 2>/dev/null || echo 0)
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