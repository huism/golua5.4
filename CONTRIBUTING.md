# Contributing to golua54

Thank you for your interest in improving golua54.

## Ground rules

1. **Correctness first, compatibility first.** Behavior must match the Lua
   5.4 specification (baseline: Lua 5.4.9). When in doubt, verify against the
   official reference implementation and the official test suite, and record
   the evidence.
2. **Never fake results.** No hardcoded outputs, no deleted failing tests, no
   loosened assertions, no marking unimplemented features as done.
3. **Pure Go.** `CGO_ENABLED=0` must keep working. No `unsafe` without an
   approved ADR. No runtime dependency on an existing Lua interpreter.
4. **Tests with every change.** Unit tests are table-driven; bug fixes must
   add a regression test; language behavior changes require differential
   checks against official Lua 5.4.9 where applicable.

## Workflow

1. Read `CLAUDE.md`, `docs/ROADMAP.md`, `docs/TASKS.md`, `docs/PROGRESS.md`.
2. Pick or file a task (unique ID, e.g. `LEX-001`) in `docs/TASKS.md`.
3. Branch: `feat/<topic>` or `fix/<topic>` off `main`.
4. Follow the task loop: spec → verify official behavior → write failing test
   → implement → run → fix → refactor → docs → commit.
5. Commit style: [Conventional Commits](https://www.conventionalcommits.org/)
   — `feat(scope): ...`, `fix(scope): ...`, `test: ...`, `docs: ...`, etc.
   Small, buildable, testable commits.
6. Before opening a PR: `make check` (fmt + vet + tests) must pass; update
   `docs/TASKS.md`, `docs/PROGRESS.md`, compatibility matrices, and
   `CHANGELOG.md`.

## Local setup

- Go ≥ 1.25.
- Optional (for differential/conformance testing): build the official Lua
  5.4.9 reference **outside** this repo via `./scripts/setup-reference.sh`
  (user-authorized; dev/test only, never in production code paths).

## Reporting bugs

Include: golua54 commit, Go version, OS/arch, the Lua script, expected
behavior (with official Lua 5.4.9 output where relevant), and actual output.