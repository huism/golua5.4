# 07 — Lua Standalone (Standalone Runtime Forms: lua and luac)

> English translation of the Chinese original: [../07-lua-standalone.md](../07-lua-standalone.md).

> Corresponds to Part 7 "7 – Lua Standalone" of the official Lua 5.4
> manual. The standalone form of golua54 consists of two CLIs:
> `lua` (cmd/lua/main.go, a verbatim port of the official lua.c) and
> `luac` (cmd/luac/main.go, a verbatim port of the official luac.c).
> Basis (extracted 2026-12-20): cmd/lua/main.go (754 lines),
> cmd/luac/main.go (339 lines) — the usage blocks are checked verbatim
> against the official lua.c/luac.c; the CLI-001..003 task records; the
> testdata/scripts/programs/ corpus and the
> tests/differential/programs_diff_test.go battery.

## 7.1 lua — Script Execution and Interactive Interpretation

- **Positioning**: a verbatim port of the official lua.c. The pmain flow
  mirrors the official: collectargs → usage/version → LUA_NOENV →
  openlibs → arg table → GC restart+generation → LUA_INIT →
  script/REPL (porting notes in the main.go header; `createargtable`
  mirrors lua.c:180-190).
- **Option set** (usage block verbatim official, main.go:327-339):
  - `-e stat` — executes the string 'stat'
  - `-i` — enters interactive mode after executing 'script'
  - `-l mod` / `-l g=mod` — requires library 'mod' into global 'mod'/'g'
  - `-v` — displays version information
  - `-E` — ignores environment variables
  - `-W` — enables warnings
  - `--` — stops option processing
  - `-` — stops option processing and executes stdin
- **golua54-specific extensions**: `--sandbox` (SEC-003 capability
  trimming — main.go:226 `hasSandbox = 32`, the comment explicitly states
  "not official"; :252-253 parses in the same arm as `--`). Conventions:
  [SECURITY.md](../../../SECURITY.md),
  [limits.md](../../api/en/limits.md),
  [security.md](../../compatibility/security.md).
- **Version banner (registered deviation)**: the official prints
  LUA_COPYRIGHT (lua.c:168-170); golua54 prints its own identity line
  (`golua54VersionBanner`, the banner for -v and interactive mode — the
  upstream copyright is not ours to print; KNOWN_ISSUES CLI-001).
- **Environment variables**: handling of LUA_NOENV (-E; registry flag set
  at main.go:160) and LUA_INIT (main.go:178 error path) mirrors the
  official.
- **shebang**: the convention for skipping a first-line `#!` mirrors the
  loader (main.go:560 comment).
- **Exit codes and stdio**: the stdout/stderr/exit conventions for script
  errors/exceptions are byte-identical to the official — CLI-003
  differential verification (including stdin execution `lua -`).
- **REPL**: interactive mode (official convention; the `-i` and no-script
  forms).

## 7.2 luac — Bytecode Compiler

- **Positioning**: a verbatim port of the official luac.c; Lua source →
  Lua 5.4 bytecode ([ADR-0007](../../adr/ADR-0007-bytecode-format.md)
  format; interoperation of the artifacts with the official luac verified
  byte-level via CLI-003).
- **Option set** (usage mirrors official luac.c:54-72, main.go:195-213):
  - `-l` — list (disassembly listing; `-l -l` full listing — via
    bytecode.Dump, the BC-002 port of luaU_dump, strip-aware)
  - `-o name` — output file (default OUTPUT = PROGNAME ".out", the
    luac.c:32 convention — main.go:65-67)
  - `-p` — parse only (parse only, no artifact, rc 0)
  - `-s` — strip debug information
  - `-v` — version information
  - `--` — stops option processing; `-` — stdin
- **Multiple files**: combined into a single artifact (CLI-003 verified:
  artifact + listing identical to the official).
- **Disassembler discipline**: constant comments are printed verbatim —
  constants containing `%` are not rendered as format strings (CMP-010
  fix; the TestPercentConstantComments regression golden pins the
  `"%d\|%x\|%%"` form).

## 7.3 Verification Record (CLI-003, 2026-12-20)

- **Corpus**: twelve real programs, p01–p12, in testdata/scripts/programs/
  (fizzbuzz/closures/metable OO/strings/tables/coroutines/errors/goto/
  const·close/numeric semantics/JSON round-trip/game of life).
  Deterministic cross-implementation-safe conventions (registered in the
  test file header): no dependence on pairs order, no os time/environment,
  no math.random, no transcendental functions and no floating-point `^`
  (libm divergences), no `#` on holes, total order for sort, ASCII, no
  output dependence on chunkname.
- **Differential battery**: six groups of command effects in
  tests/differential/programs_diff_test.go: execution (file + stdin) with
  byte-identical stdout/stderr/exit / listing (`-l` and `-l -l`, addresses
  normalized) / artifact (byte-identical with `-o` + identical `-s` strip +
  identical re-dump + artifact execution round-trip == source execution) /
  `-p` parse only / multi-file combine — 80/80 subtests PASS (against the
  official 5.4.9 reference build).
- **Derived fixes**: CMP-009 (line attribution = the line at which the
  consumed token was lexically completed) and CMP-010 (constant comment
  format-string rendering) — 18 probes, instruction-level
  pc:line:opcode MATCH + byte-identical error output (Chapter 03 §3.1).

## 7.4 Related Entry Points

- Go embedding examples: examples/ (nine families, API-005) →
  Chapters 04/05.
- Build and local commands:
  [development/workflow.md](../../development/workflow.md),
  [ci-local.md](../../development/ci-local.md).