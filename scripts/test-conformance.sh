#!/usr/bin/env bash
# test-conformance.sh — run the official Lua 5.4.9 test suite against
# golua54. Requires the reference build (scripts/setup-reference.sh).
#
# Honesty policy (project rules §21/§22):
#  - If the reference is missing        -> print SKIP reason, exit 0.
#  - Run upstream tests UNMODIFIED (zero tampering) in a scratch copy;
#    the reference tree is never written to.
#  - Classify every run as one of:
#      PASS / SKIP / FAIL / UNSUPPORTED / INFRASTRUCTURE-ERROR
#    and report counts. Tests depending on the testC "T" internal library
#    (requires Lua recompiled with -DLUA_USER_H='"ltests.h"') are guarded
#    by the suite itself when T is absent; they are analyzed separately in
#    docs/compatibility/official-tests.md and are NOT counted as passes.
#  - Known-issue expectations are declared explicitly below with their
#    docs/KNOWN_ISSUES.md references ("*-expected"). An unexpected FAIL or
#    any INFRASTRUCTURE-ERROR exits non-zero so CI surfaces regressions.
#
# Official invocations (https://www.lua.org/tests/, fetched 2026-12-19):
#  - basic:    lua -e"_U=true" all.lua     (primary signal)
#  - complete: build libs/ C helpers, then lua all.lua
#              (official: "You may need to adjust small details"; golua54
#              stops at main.lua:230 — the native C extension loading
#              boundary, KI-001 — by design)
#  - internal (testC): out of scope — needs a special debug recompile.
#
# Environment overrides:
#  GOLUA54_REF_LUA    official lua binary      (default: ~/code/lua-ref/...)
#  GOLUA54_REF_TESTS  official test suite dir  (default: ~/code/lua-ref/...)
#  GOLUA54_REF_SRC    official src dir (headers for C helper build)
#  GOLUA54_BIN        golua54 lua binary       (default: <repo>/bin/lua)
#  GOLUA54_CONF_CASE_TIMEOUT  per-case timeout seconds (default 600)
#  GOLUA54_CONF_SUITE_TIMEOUT suite timeout seconds     (default 900)
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
REF_LUA="${GOLUA54_REF_LUA:-$HOME/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua}"
REF_SRC="${GOLUA54_REF_SRC:-$HOME/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src}"
REF_TESTS="${GOLUA54_REF_TESTS:-$HOME/code/lua-ref/lua-5.4.9-tests/lua-5.4.9-tests}"
GOLUA_BIN="${GOLUA54_BIN:-$ROOT/bin/lua}"
CASE_TIMEOUT="${GOLUA54_CONF_CASE_TIMEOUT:-600}"
SUITE_TIMEOUT="${GOLUA54_CONF_SUITE_TIMEOUT:-900}"

if [ ! -x "$REF_LUA" ] || [ ! -d "$REF_TESTS" ]; then
  echo "SKIP conformance: official Lua 5.4.9 reference not found."
  echo "  expected: $REF_LUA and $REF_TESTS"
  echo "  build it with: ./scripts/setup-reference.sh"
  exit 0
fi

if [ ! -x "$GOLUA_BIN" ]; then
  echo "SKIP conformance: golua54 binary not built (run 'make build' first)."
  exit 0
fi

# ---------------------------------------------------------------------------
# Scratch + C helpers
#
# The suite writes into the CWD (time.txt; attrib.lua rewrites libs/*.lua;
# main.lua spawns subprocesses with CWD-relative paths), so every run gets a
# fresh copy. The libs/ C helpers are built once (official makefile, official
# headers) and are only exercised where native-module loading happens: the
# complete-suite run and the standalone main.lua case. With the helpers
# present, golua54 reaches its declared KI-001 boundary error instead of a
# misleading "module not found".
# ---------------------------------------------------------------------------
SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/golua-conf-XXXXXX")"
trap 'rm -rf "$SCRATCH"' EXIT

fresh_copy () { # $1 = destination dir
  mkdir -p "$1"
  cp -a "$REF_TESTS/." "$1/"
}

HELPERS_OK=0
if command -v gcc >/dev/null 2>&1 && command -v make >/dev/null 2>&1 \
   && [ -f "$REF_SRC/lua.h" ]; then
  H="$SCRATCH/helpers"
  mkdir -p "$H"
  cp -a "$REF_TESTS/libs/." "$H/"
  if (cd "$H" && make LUA_DIR="$REF_SRC" >/dev/null 2>&1); then
    HELPERS_OK=1
  fi
fi

install_helpers () { # $1 = scratch dir
  [ "$HELPERS_OK" = 1 ] || return 1
  cp "$SCRATCH"/helpers/*.so "$1/libs/" 2>/dev/null
}

# Strips host Lua env overrides so suite defaults apply. Must be an
# executable vector — `timeout` execs its command directly and cannot see
# shell functions (rc 127) — hence the array form.
CLEANENV=(env -u LUA_PATH -u LUA_CPATH -u LUA_INIT)

# first "file.lua:NNN" location mentioned in a Lua error message/traceback
first_loc () { grep -oE "[A-Za-z0-9_./-]+\.lua:[0-9]+" "$1" | head -1; }

elapsed_s () { awk "BEGIN{printf \"%.1f\", ($2-$1)/1000000000}"; }

BOUNDARY_MSG="C extension loading is not supported in pure-Go golua54"

# Known-expected outcomes (docs/KNOWN_ISSUES.md references). Keys:
#   scope|file|class  values: KI ref.  scope: suite-basic/suite-complete/per-file
declare -A KNOWN=(
  # dosteps pacing thin window: golua54 structural table charge (~367B/table)
  # vs official C sizeof(Table); step engine arithmetic verified a faithful
  # mirror via C-harness ground truth. Guarded by `if not _port` => fires
  # only in standalone default context. (KI-048)
  ["per-file|gc.lua|FAIL|KI-048"]=1
  # residual tolerance collectgarbage("count") <= m+1 KB: golua54
  # structural-estimate caliber leaves the residual ~0.03KB over; official
  # itself is host-context sensitive (CLI 0.68 vs harness 1.93). (KI-049)
  ["suite-basic|gc.lua|FAIL|KI-049"]=1
  # native C extension loading is a declared boundary (KI-001): with C
  # helpers built the complete suite stops at main.lua:230 with the
  # boundary error. Standalone main.lua likewise.
  ["suite-complete|main.lua|UNSUPPORTED|KI-001"]=1
  ["per-file|main.lua|UNSUPPORTED|KI-001"]=1
  # events.lua:464 debug.setmetatable(10, mt): golua54 does not model the
  # per-type default metatable slots (number/bool/function/thread) the
  # official keeps in G(L)->mt[ttype], so it raises explicitly. (KI-042)
  ["per-file|events.lua|FAIL|KI-042"]=1
  # literals.lua:225-228 / strings.lua:189: string.format("%p") ADDRESS
  # identity. golua54 has no interning (TD-005(3)): constants dedup only
  # within one function's table, so equal-content strings across functions
  # (long-string constants) or runtime short strings do not share an
  # address. Content equality (==) is faithful; only %p diverges. (KI-050)
  ["per-file|literals.lua|FAIL|KI-050"]=1
  ["per-file|strings.lua|FAIL|KI-050"]=1
)

known_hit () { # $1 scope, $2 file, $3 class -> prints KI ref, rc 0 when found
  local k s f c ki
  for k in "${!KNOWN[@]}"; do
    IFS='|' read -r s f c ki <<< "$k"
    if [ "$s" = "$1" ] && [ "$f" = "$2" ] && [ "$c" = "$3" ]; then
      echo "$ki"; return 0
    fi
  done
  return 1
}

unexpected_fails=0
infra_errors=0
n_pass=0; n_skip=0; n_known=0; n_unsup_expected=0

# classify_and_report <scope> <label> <log> <rc> <elapsed>
#
# Order discipline: the exit status decides FIRST — a completed run (rc=0)
# is a pass/Skip even when its log carries the boundary message, because
# the suite itself prints that message as test output in the loadlib
# NO-DL branch (official attrib.lua:269-274: golua54's loadlib mirrors the
# no-dlopen fallback caliber, loadlib.c:218-232, and the official test
# prints the error it receives). The boundary grep therefore runs only on
# failed runs, where it distinguishes "the run stopped at the declared
# KI-001 boundary" from an ordinary failure.
classify_and_report () {
  local scope="$1" label="$2" log="$3" rc="$4" el="$5"
  local result detail loc f ki
  if [ "$rc" = 124 ]; then
    result="INFRA-ERROR"; detail="timeout"; infra_errors=$((infra_errors + 1))
  elif [ "$rc" -ge 128 ]; then
    result="INFRA-ERROR"; detail="killed by signal $((rc - 128))"
    infra_errors=$((infra_errors + 1))
  elif [ "$rc" = 0 ]; then
    case "$label" in
      all.lua*)
        # A suite run only counts as PASS when it ran to completion; a bare
        # exit 0 without the official trailer (e.g. an early `return`) is a
        # silent abort, not a pass.
        if grep -q "final OK !!!" "$log" 2>/dev/null; then
          result="PASS"; detail="final OK"; n_pass=$((n_pass + 1))
        else
          result="FAIL"; detail="exited 0 without 'final OK !!!' (early exit)"
          unexpected_fails=$((unexpected_fails + 1))
        fi ;;
      api.lua)
        # Entire body is gated on the testC module (all.lua sets T=nil in
        # normal mode); without the internal recompile it tests nothing.
        result="SKIP"; detail="official guard: testC (T) inactive — internal test, out of scope"
        n_skip=$((n_skip + 1)) ;;
      *)
        result="PASS"
        detail="$(grep -o 'skipping[^<]*' "$log" | head -1)"
        [ -n "$detail" ] && detail="note: $detail"
        n_pass=$((n_pass + 1)) ;;
    esac
  elif grep -qF "$BOUNDARY_MSG" "$log" 2>/dev/null; then
    loc="$(first_loc "$log")"; f="${loc%%:*}"
    ki="$(known_hit "$scope" "$f" UNSUPPORTED || true)"
    if [ -n "$ki" ]; then
      result="UNSUPPORTED(expected)"; detail="$loc ($ki boundary)"
      n_unsup_expected=$((n_unsup_expected + 1))
    else
      result="UNSUPPORTED"; detail="$loc (boundary at unexpected site)"
      unexpected_fails=$((unexpected_fails + 1))
    fi
  else
    loc="$(first_loc "$log")"; f="${loc%%:*}"
    ki="$(known_hit "$scope" "$f" FAIL || true)"
    if [ -n "$ki" ]; then
      result="FAIL(expected)"; detail="$loc ($ki)"
      n_known=$((n_known + 1))
    else
      result="FAIL"; detail="$loc"
      unexpected_fails=$((unexpected_fails + 1))
    fi
  fi
  printf '%-14s %-24s %-58s [%ss, rc=%s]\n' \
    "$label" "$result" "$detail" "$el" "$rc"
}

echo "golua54 official conformance harness"
echo "  suite:   $REF_TESTS (unmodified; scratch copy per run)"
echo "  binary:  $GOLUA_BIN"
echo "  C helpers built: $([ "$HELPERS_OK" = 1 ] && echo yes || echo no)"
echo

# ---------------------------------------------------------------------------
# Suite runs (each in its own fresh copy — the suite shares CWD state)
# ---------------------------------------------------------------------------
echo "== suite runs =="

D="$SCRATCH/suite-basic"
fresh_copy "$D"
start=$(date +%s%N)
(cd "$D" && timeout "$SUITE_TIMEOUT" "${CLEANENV[@]}" "$GOLUA_BIN" -e "_U=true" all.lua) \
  > "$D/log.txt" 2>&1
rc=$?; end=$(date +%s%N); el=$(elapsed_s "$start" "$end")
classify_and_report "suite-basic" "all.lua basic" "$D/log.txt" "$rc" "$el"

D="$SCRATCH/suite-complete"
fresh_copy "$D"
if [ "$HELPERS_OK" = 1 ]; then install_helpers "$D"; fi
start=$(date +%s%N)
if [ "$HELPERS_OK" = 1 ]; then
  (cd "$D" && timeout "$SUITE_TIMEOUT" "${CLEANENV[@]}" "$GOLUA_BIN" all.lua) \
    > "$D/log.txt" 2>&1
  rc=$?
else
  rc=97  # helpers unavailable — infrastructure, not a conformance result
fi
end=$(date +%s%N); el=$(elapsed_s "$start" "$end")
if [ "$rc" = 97 ]; then
  printf '%-14s %-24s %-58s [%ss, rc=%s]\n' "all.lua complete" "INFRA-ERROR" \
    "C helpers not built (gcc/make/headers unavailable)" "$el" "$rc"
  infra_errors=$((infra_errors + 1))
else
  classify_and_report "suite-complete" "all.lua complete" "$D/log.txt" "$rc" "$el"
fi
echo

# ---------------------------------------------------------------------------
# Per-file standalone runs (official convention: every test file is
# standalone-runnable; default context, testC absent)
# ---------------------------------------------------------------------------
echo "== per-file standalone (default context) =="
CASES="api attrib big bitwise calls closure code constructs coroutine cstack db errors events files gc gengc goto literals locals main math nextvar pm sort strings tpack utf8 vararg verybig"
for c in $CASES; do
  D="$SCRATCH/case-$c"
  fresh_copy "$D"
  if [ "$c" = "main" ] && [ "$HELPERS_OK" = 1 ]; then install_helpers "$D"; fi
  start=$(date +%s%N)
  if [ "$c" = "big" ]; then
    # Official all.lua:176-180 drives big.lua with coroutine.wrap(loadfile):
    # big.lua yields 'b' at top level, so a bare `lua big.lua` fails
    # identically on BOTH binaries ("yield outside coroutine"). Mirror the
    # official driver exactly.
    (cd "$D" && timeout "$CASE_TIMEOUT" "${CLEANENV[@]}" "$GOLUA_BIN" \
      -e 'local f = coroutine.wrap(assert(loadfile("big.lua"))); assert(f() == "b"); assert(f() == "a")' \
      > "$D/log.txt" 2>&1)
  else
    (cd "$D" && timeout "$CASE_TIMEOUT" "${CLEANENV[@]}" "$GOLUA_BIN" "$c.lua" > "$D/log.txt" 2>&1)
  fi
  rc=$?; end=$(date +%s%N); el=$(elapsed_s "$start" "$end")
  classify_and_report "per-file" "$c.lua" "$D/log.txt" "$rc" "$el"
  rm -rf "$D"
done

# heavy.lua is a resource-exhaustion test (toomanyidx fills a table until
# memory runs out; the heavier subtests are commented out in the official
# file). Unbounded it OOM-kills the host (observed rc=137 SIGKILL for BOTH
# binaries) and Go cannot be capped with `ulimit -v` (it reserves a large
# virtual arena), so a bounded run is not clean either; the official/golua54
# OOM models diverge by design (KI-051: official malloc-NULL -> catchable
# LUA_ERRMEM; golua Go-runtime allocation failure is a process fatal).
# Reported as SKIP without executing; analysis: official-tests.md.
printf '%-14s %-24s %-58s\n' "heavy.lua" "SKIP" \
  "resource-exhaustion: unbounded run is a host OOM hazard; OOM model diverges (KI-051)"
n_skip=$((n_skip + 1))
echo

# ---------------------------------------------------------------------------
# Summary
# ---------------------------------------------------------------------------
echo "== notes =="
echo "- testC (T) dependent sections are suite-guarded and out of scope;"
echo "  per-file analysis: docs/compatibility/official-tests.md."
echo "- complete-suite mode cannot pass on golua54 by design (KI-001 native"
echo "  C extension loading boundary); the run verifies the boundary error."
echo "- standalone main.lua additionally expects a readline-built reference"
echo "  for its REPL echo assertion (main.lua:385); golua54's CLI mirrors"
echo "  the official non-readline fallback, so that assertion is"
echo "  environment-dependent for both builds (official-tests.md)."
echo "- attrib.lua's loadlib section is environment-dependent for BOTH"
echo "  builds: the official's 'if not st' branch (:270-274) asserts the"
echo "  NO-DL caliber ('absent'), which a dlopen-enabled official build"
echo "  does not produce standalone without the built helpers (it answers"
echo "  'open' — verified: the official fails attrib.lua:272 unassisted)."
echo "  golua54's loadlib mirrors the official NO-DL fallback"
echo "  (loadlib.c:218-232), so it completes that branch and the file"
echo "  (analysis: docs/compatibility/official-tests.md)."
echo
echo "== counts =="
echo "PASS: $n_pass   SKIP: $n_skip   known-expected: $((n_known + n_unsup_expected))"
echo "  (FAIL-expected + UNSUPPORTED-expected)   unexpected FAIL: $unexpected_fails"
echo "  INFRA-ERROR: $infra_errors"
if [ "$unexpected_fails" -gt 0 ] || [ "$infra_errors" -gt 0 ]; then
  echo "EXIT 1 — unexpected failures or infrastructure errors present"
  exit 1
fi
echo "EXIT 0 — no unexpected failures (known-expected outcomes listed above)"
exit 0
