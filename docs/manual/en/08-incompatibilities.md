# 08 — Incompatibilities (Divergences from the Official Implementation and Registered Deviations)

> English translation of the Chinese original: [../08-incompatibilities.md](../08-incompatibilities.md).

> Corresponds to Part 8 "8 – Incompatibilities with the Previous Version"
> of the official Lua 5.4 manual. **Adaptation note**: the intent of this
> chapter in the official manual = listing the divergences of the current
> version relative to the previous version (8.1 Language / 8.2 Libraries /
> 8.3 API); the corresponding surface for golua54 = **listing the
> divergences of golua54 relative to the official reference implementation
> (Lua 5.4.9)**. Discipline: no premature compatibility claims
> (CLAUDE.md §10/§1); the single authority for registered divergences =
> [KNOWN_ISSUES.md](../../KNOWN_ISSUES.md).
> Basis (extracted 2026-12-20): KNOWN_ISSUES.md (52 KI entries, five
> sections), the attribution table in
> [compatibility/README.md](../../compatibility/README.md) (FIN-003(B)/(C)
> audit: 52↔52 bidirectional comm, zero dangling, zero surplus), the
> twelve matrices,
> [official-tests.md](../../compatibility/official-tests.md).

## 8.1 Language Version Divergence Note

The language baseline of golua54 is **Lua 5.4.9 itself** (not a subset, not
a mixed version): the official "5.3→5.4 divergences" do not constitute a
divergence surface for golua54 — to-be-closed variables, `warn`,
goto/labels, the integer/float distinction, bitwise operators, integer
division `//`, and other 5.4 semantics are implemented directly
(Chapter 03; the feature table in
[language.md](../../compatibility/language.md), with the DOC-002
line-by-line re-review with evidence). Readers migrating from 5.1/5.2/5.3:
for inter-version divergences, the official manual Part 8 is authoritative;
golua54 follows the 5.4 convention throughout.

## 8.2 Design Boundaries (Not Defects, but Must Be Recorded)

The boundary families in the «Design Boundaries» section of KNOWN_ISSUES
(each entry has full text + probe evidence; this chapter only points to
them):

- **No C ABI / C dynamic extension loading**: the C shared-object path of
  `package.loadlib` returns an explicit, documented error and never fakes
  success (Chapter 01 §1.3, Chapter 06 §6.3;
  [package.md](../../compatibility/package.md)).
- **Go embedding model**: GoFunc rather than C closures; post-Close
  behavior is binary (the official use-after-close is undefined; golua54
  defines it as ErrStateClosed/empty-state value, never panics) —
  Chapter 04 §4.8,
  [embedding.md](../../compatibility/embedding.md).
- **Resource limits and capability trimming are specific to golua54** (no
  official counterpart):
  [ADR-0010](../../adr/ADR-0010-security-resource-limits.md),
  [SECURITY.md](../../../SECURITY.md), CLI `--sandbox` (Chapter 07 §7.1).
- **CLI identity line**: the version banner / interactive banner is the
  golua54 identity line; the upstream LUA_COPYRIGHT is not printed
  (registered as CLI-001; Chapter 07 §7.1).

## 8.3 Overview of Registered Divergences (52 Entries, Five Sections)

Section structure of [KNOWN_ISSUES.md](../../KNOWN_ISSUES.md) (extracted
2026-12-20):

| Section | Content |
|---|---|
| Design boundaries | Boundary records that are not defects (each family in §8.2) |
| Defects | Known behavioral defects (including fix status and probe evidence) |
| Platform divergence records | Platform-related behavioral divergences |
| Performance issues | Known performance items |
| Temporary implementations / technical debt | Items pending elaboration (TD family) |

Attribution discipline (FIN-003(B)/(C) audit record): KI references across
all documentation 52 = 52 registered; the attribution column 52/52
non-empty; bidirectional comm has zero dangling, zero surplus — every KI
has a number, full text, probe evidence, and matrix placement.

## 8.4 High-Frequency Divergence Families (Pointer Examples)

- **Floating-point fidelity family**: libm transcendental-function
  divergences (KI-010/KI-029, indexed via language.md) — the corpus
  convention avoids transcendental functions and floating-point `^`
  (registered in the CLI-003 test file header; Chapter 06 §6.7).
- **GC count accounting convention**: TD-005/KI-017 →
  [gc-memory.md](../../compatibility/gc-memory.md) matrix (the convention
  aspect; ADR-0012).
- **Platform divergences**: the data-model / host-form family →
  [platform.md](../../compatibility/platform.md).
- **Unpublished surface**: the official C API's unpublished /
  differently-named surface → «Unpublished Surface Register» in
  [embedding.md](../../compatibility/embedding.md).
- **CLI divergence matrix**: KI-044/KI-045 placement confirmed (DOC-001
  audit record).
- **Security / resource limits**: the SEC-001..003 budget and capability
  aspects → [security.md](../../compatibility/security.md).

## 8.5 Compatibility Commitment and Verification Mechanism

- **Differential testing**: byte-level comparison of stdout/stderr/exit
  code/artifacts against the official 5.4.9 reference build (outside the
  repo at `~/code/lua-ref/`; build and verification records in
  [upstream.md](../../compatibility/upstream.md)) — tests/differential/
  (the programs corpus + command-effect battery + CMP probe family).
- **Conformance of the official test suite**: the upstream original tests
  are preserved, distinguishing
  PASS/FAIL/SKIP/UNSUPPORTED/INFRA ERROR —
  [official-tests.md](../../compatibility/official-tests.md)
  (CONF-001 record: run convention / latest results / per-file analysis /
  index of known expected registrations).
- **No premature compatibility claims**: v1.0 «no claim before
  acceptance» (the «Version Strategy Record» in ROADMAP; FIN-003(E)
  audit).