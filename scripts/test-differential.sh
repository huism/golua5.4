#!/usr/bin/env bash
# test-differential.sh — differential testing: run the same Lua scripts
# through official Lua 5.4.9 and golua54, comparing stdout/stderr/exit
# codes/error categories. Only genuinely non-deterministic things are
# normalized (addresses, undefined table order, time, platform info,
# non-fixed randomness). Failures keep script, seed, versions, both
# outputs, and a minimal repro (project rules §22).
#
# Honesty policy:
#  - reference missing        -> SKIP with reason, exit 0
#  - harness not implemented  -> SKIP with reason + task ID, exit 0
set -euo pipefail

REF_LUA="${GOLUA54_REF_LUA:-$HOME/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua}"
GOLUA_BIN="${GOLUA54_BIN:-$(pwd)/bin/lua}"
CASES_DIR="$(pwd)/tests/differential/cases"

if [ ! -x "$REF_LUA" ]; then
  echo "SKIP differential: official Lua 5.4.9 reference not found."
  echo "  expected: $REF_LUA"
  echo "  build it with: ./scripts/setup-reference.sh"
  exit 0
fi

if [ ! -x "$GOLUA_BIN" ]; then
  echo "SKIP differential: golua54 binary not built (run 'make build' first)."
  exit 0
fi

if [ ! -d "$CASES_DIR" ] || [ -z "$(ls -A "$CASES_DIR" 2>/dev/null)" ]; then
  echo "SKIP differential: no cases yet in $CASES_DIR (lands with Phase 1)."
  exit 0
fi

# Differential harness not implemented yet (lands with LEX-010).
echo "SKIP differential: harness not implemented yet (see docs/TASKS.md LEX-010)."
exit 0