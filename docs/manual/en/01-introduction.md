# 01 — Introduction

> English translation of the Chinese original: [../01-introduction.md](../01-introduction.md).

> Corresponds to part 1 "1 – Introduction" of the official Lua 5.4 manual.
> Sources (extracted 2026-12-20): root README.md / README.zh-CN.md (Goals /
> non-goals / License sections), [upstream.md](../../compatibility/upstream.md)
> (baseline verification record), [ROADMAP.md](../../ROADMAP.md).

## 1.1 What Is Lua (Official Positioning)

Lua is a lightweight, embeddable, expressive, and efficient scripting
language. It supports procedural, object-oriented, functional, and
data-driven programming as well as data description. Lua combines simple
procedural syntax with powerful data description constructs based on
associative arrays and extensible semantics. Lua is dynamically typed,
runs by interpreting bytecode for a register-based virtual machine, and
has automatic memory management (garbage collection), which makes it
suitable for configuration, scripting, and rapid prototyping.

(The above is a paraphrase of the gist of §1 of the official manual; the
official manual is authoritative for Lua language semantics. Lua was
created at PUC-Rio (Pontifical Catholic University of Rio de Janeiro,
Brazil) starting in 1993; for historical details see the official manual
and lua.org.)

## 1.2 golua54: A Pure-Go Implementation of Lua 5.4

golua54 implements a **runnable, maintainable, extensible, and embeddable**
Lua 5.4 in **pure Go** (`CGO_ENABLED=0`) — not a teaching interpreter, not
a language subset:

- **Baseline**: Lua **5.4.9** — verified to exist on the official lua.org
  FTP; the verification record (URL / SHA256 / build parameters) is in
  [upstream.md](../../compatibility/upstream.md). Reference priority:
  official manual > version-pinned official source > official test suite >
  official defect records.
- **Full pipeline**: Source → Lexer → Tokens → Parser → AST → Semantic
  Analysis → Compiler → Lua 5.4 Bytecode → Register VM → Runtime →
  Standard Libraries / Go Host API.
- **Coverage**: register VM (not tree-walking), explicit tagged `Value`
  (no unsafe), array+hash hybrid `Table`, closures/upvalues, coroutines
  (explicit VM state suspend/resume), incremental + generational
  dual-mode GC, the full set of 10 standard library modules, bytecode
  interoperability (dump/undump/disassembly), Go embedding SDK, `lua`/`luac`
  CLI and REPL, debugging interface, resource limits, and capability
  trimming.
- **Platforms**: six targets, Linux/macOS/Windows × amd64/arm64; no
  `unsafe` (unless approved after evaluation and recorded in an ADR); no
  dependence on Go runtime private interfaces.
- **Architecture overview**: see
  [architecture/overview.md](../../architecture/overview.md) and
  [adr/](../../adr/) (full coverage of the ten decisions, ADR-0001..0012).

## 1.3 Explicit Boundaries (non-goals)

The following boundaries are part of the design and must not be
overstated (root README "Explicit non-goals / boundaries"; the «Design
boundaries» section of [KNOWN_ISSUES.md](../../KNOWN_ISSUES.md)):

- **No pursuit of Lua C ABI binary compatibility.** Native C dynamic
  extension loading (`package.loadlib` / C shared objects) is a hard
  boundary: return an explicit, documented error, never fake success
  (implementation anchor `internal/stdlib/package/package.go`; comparison
  surface [package.md](../../compatibility/package.md)).
- **Go-native embedding does not require the C ABI**: a high-level Go API
  plus a low-level stack API is provided (Chapter 04 of this manual;
  [docs/api/](../../api/README.md);
  [ADR-0006](../../adr/ADR-0006-embedding-api.md)).
- **"Disabling a few libraries" does not equal a complete sandbox**: the
  optional resource-limit and capability-trimming modes (SEC-001/002/003,
  including CLI `--sandbox`) are documented separately
  ([SECURITY.md](../../../SECURITY.md),
  [ADR-0010](../../adr/ADR-0010-security-resource-limits.md),
  [security.md](../../compatibility/security.md)).
- **Compatibility target ≠ compatibility claim**: every divergence is
  registered item by item —
  [KNOWN_ISSUES.md](../../KNOWN_ISSUES.md) (52 entries) +
  [compatibility/](../../compatibility/README.md) (12 matrices); see
  Chapter 08 of this manual for the summary.

## 1.4 Documentation Map

| Domain | Entry point |
|---|---|
| This manual (implementation manual after the official structure) | [README.md](../README.md) (index) |
| Architecture overview and data flow | [architecture/overview.md](../../architecture/overview.md) |
| Architecture decision records (12 ADRs) | [adr/](../../adr/) |
| Compatibility matrices (12) and audit records | [compatibility/README.md](../../compatibility/README.md) |
| Go embedding API guide (5 documents) + GoDoc | [api/README.md](../../api/README.md), `lua/doc.go` |
| Opcode specification | [specifications/opcodes.md](../../specifications/opcodes.md) |
| Development workflow / local CI / performance | [development/workflow.md](../../development/workflow.md) and others |
| Dynamic progress / tasks / known issues | PROGRESS.md, TASKS.md, KNOWN_ISSUES.md |

## 1.5 License

This project is released under the **MIT** license (see
[LICENSE](../../../LICENSE)); upstream Lua reference materials are
© 1994-2026 Lua.org, PUC-Rio, under the Lua license — see
[THIRD_PARTY_NOTICES.md](../../../THIRD_PARTY_NOTICES.md). Copyright of
the official manual text belongs to Lua.org; this manual is an original
Chinese paraphrase that follows the official table-of-contents structure
but does not copy official text.