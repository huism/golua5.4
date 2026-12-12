# Changelog

All notable changes to this project will be documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).
Project versioning is independent from the Lua language version targeted
(Lua 5.4.9 baseline).

## [Unreleased]

### Added

- Phase 2 (in progress): AST node set (`internal/ast`) covering the full
  Lua 5.4 grammar — every statement and expression kind verified against
  the official parser and reference probes, source positions, pre-order
  `Walk` with inspector pruning, and deterministic single-line S-expression
  `Dump` for golden testing (100% statement coverage).
- Phase 1: Lua 5.4.9 lexer (`internal/lexer`) and token set (`internal/token`)
  — full token vocabulary, position tracking with official line-break rules,
  names/keywords, numerals (decimal/hex integers, floats, hex floats with
  saturating exponent handling), short strings with all escapes, long
  strings/comments with level delimiters, and the complete official lexical
  error set with txtToken/lexerror near-fragment semantics (differential-
  verified against the official 5.4.9 reference; coverage: lexer 98.6%,
  token 100%).
- `tests/fuzz`: FuzzLexer with determinism/error-shape invariants and a
  15-seed regression corpus (20s run: 2,428,708 execs, no crashes).
- `tests/differential`: lexer differential harness comparing error
  Msg/Near/Line against official Lua 5.4.9 luac output over a 26-case
  corpus; SKIPs honestly when the reference build is absent.

### Changed

- Shebang/BOM handling clarified as a loader-layer concern (official
  lauxlib.c skipBOM/skipcomment): the lexer emits raw tokens for `#!` and
  BOM bytes, matching official lexer behavior (docs/TASKS.md LEX-007).

### Known deviations

- "lexical element too long" buffer cap not implemented (unreachable in
  practice; KI-004). Hex-float exponent overflow handled with a documented
  saturating strategy matching the reference build's measured behavior
  (KI-005).

- Phase 0: project skeleton, engineering rules (CLAUDE.md), ROADMAP, TASKS,
  PROGRESS, KNOWN_ISSUES, 10 architecture ADRs, MIT LICENSE, CI/benchmark/
  release workflows, Makefile, upstream verification record for Lua 5.4.9.
- `cmd/lua`, `cmd/luac` stub entry points that fail loudly until implemented
  (tracked in docs/TASKS.md).

<!-- No remote repository is configured yet; add the compare link once a
     remote exists (remote pushes require explicit authorization). -->