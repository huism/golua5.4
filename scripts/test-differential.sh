#!/usr/bin/env bash
# test-differential.sh — differential testing: run the same Lua scripts
# through official Lua 5.4.9 and golua54, comparing stdout/stderr/exit
# codes/error categories. Only genuinely non-deterministic things are
# normalized (addresses, undefined table order, time, platform info,
# non-fixed randomness). Failures keep script, seed, versions, both
# outputs, and a minimal repro (project rules §22).
#
# The differential harness is the Go battery in tests/differential/
# (lexer/parser/compiler/bytecode/disasm/vm/runtime/value/stdlib/CLI
# differential tests against the reference build; inputs live in
# testdata/scripts/<family>/). There is no separate cases/ shell
# runner: evaluated and dropped 2026-12-19 (CI-001) — the Go battery
# is the harness, and failure artifacts stay in test logs while
# minimal repros are pinned as regression tests per project rules.
#
# Honesty policy:
#  - reference missing        -> SKIP with reason, exit 0
set -euo pipefail

# Platform-aware default: the MSVC Windows reference build produces
# lua.exe beside the sources (build-reference-msvc.ps1).
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) REF_SUFFIX=.exe ;;
  *)                    REF_SUFFIX= ;;
esac
REF_LUA="${GOLUA54_REF_LUA:-$HOME/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua$REF_SUFFIX}"

if [ ! -x "$REF_LUA" ]; then
  echo "SKIP differential: official Lua 5.4.9 reference not found."
  echo "  expected: $REF_LUA"
  echo "  build it with: ./scripts/setup-reference.sh"
  exit 0
fi

# The Go battery locates the reference binaries itself
# (GOLUA54_REF_LUA / GOLUA54_REF_LUAC, defaults as above) and skips
# individual tests honestly when a needed binary is missing.
CGO_ENABLED=0 go test -count=1 ./tests/differential/