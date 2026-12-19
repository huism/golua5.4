#!/usr/bin/env bash
# test-conformance.sh — run the official Lua 5.4.9 test suite against
# golua54. Requires the reference build (scripts/setup-reference.sh).
#
# Honesty policy (project rules §21/§22):
#  - If the reference is missing        -> print SKIP reason, exit 0.
#  - If the harness is not implemented  -> print SKIP reason + task ID, exit 0.
#  - Once implemented: run upstream tests UNMODIFIED, classify each as
#    PASS/FAIL/SKIP/UNSUPPORTED/INFRASTRUCTURE-ERROR, and report counts.
#    Tests depending on C helper modules are analyzed separately and are
#    NOT counted as passes.
set -euo pipefail

REF_LUA="${GOLUA54_REF_LUA:-$HOME/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua}"
REF_TESTS="${GOLUA54_REF_TESTS:-$HOME/code/lua-ref/lua-5.4.9-tests/lua-5.4.9-tests}"
GOLUA_BIN="${GOLUA54_BIN:-$(pwd)/bin/lua}"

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

# The conformance harness (driving upstream all.lua against golua54 and
# classifying results) is not implemented yet. Tracked in docs/TASKS.md
# «Phase 11» CONF-001 (registered 2026-12-19).
echo "SKIP conformance: harness not implemented yet (see docs/TASKS.md CONF-001)."
echo "  reference suite present at: $REF_TESTS"
exit 0