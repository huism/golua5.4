# Resource Budgets and Restricted Mode

> English translation of the Chinese original: [../limits.md](../limits.md).

> Part 4 of the embedding API guide. Convention baseline: ADR-0010
> (SEC-001/002/003), docs/compatibility/security.md (budget/capability
> matrix + message registry + convention/exemption registry). Runnable
> examples: `examples/sandbox` (capability-trimming probes for every class),
> `cmd/lua --sandbox` (the CLI curated posture).

## Two Modes (ADR-0010)

- **Default compatibility mode**: configure no options — every budget gate
  is one predictable branch; the stack / C-call caps mirror the official
  constants (LUAI_MAXSTACK = 1,000,000, LUAI_MAXCCALLS = 200); the
  capability policy is nil (one nil check per gate). The overhead was
  actually measured to stay within the baseline noise band (security.md
  «性能记录»).
- **Restricted mode**: `WithLimits` / `WithContext` / `WithCapabilities`
  are installed on the main thread at NewState and take effect before any
  user code runs; coroutines inherit them via newState (group properties).
  Overhead = the execution itself: about 1.5-1.8 ns/dispatch (fib +6.5%,
  loop +19%, table +12% vs default).

## WithLimits Field Table

| Field | Type | Semantics | Persistence |
|---|---|---|---|
| `InstructionBudget` | int64 | VM dispatch countdown (group-shared; N = exactly N dispatches) | **persistent** |
| `MemoryBudget` | int64 | cumulative logical accounting (ADR-0004 estimation convention; never decreases — GC collection does not restore capacity) | **persistent** |
| `MaxStringLen` | int64 | single-string cap (lexer token + construction-result gate: concat/rep/format/gsub) | stateless |
| `MaxTableNodes` | int64 | total logical nodes of one table (array+hash; the growth check happens before allocation) | stateless |
| `MaxChunkSize` | int64 | source/bytecode size (all load entry points; as-read convention) | stateless |
| `MaxParseDepth` | int | parse nesting depth (0 = the official default arm "C stack overflow") | stateless |
| `PatternBudget` | int64 | matcher steps (whole-library operations share one budget) | stateless |
| `MaxCoroutines` | int | number of active coroutines (gated at the creation entry; slot release/transfer all pinned) | group-shared count |
| `MaxStackSlots` | int | stack slots per thread (0 = official mirror 1,000,000; minimum BasicStackSize) | per-thread |
| `MaxCCalls` | int | C call chain depth (0 = official mirror 200; includes the Go stack-overflow guard) | per-thread |

**0 = off (default); a negative value = NewState panic** (the option surface
cannot return errors, so the friendly message carries the option name and
field). `WithContext(ctx)` pairs with the instruction budget (ADR-0010):
cancellation maps to a run error through the group-shared interruption unit;
`errors.Is(err, context.Canceled)` penetrates the public `*Error` boundary;
goroutines are never killed outright.

**Persistence tiers**: the instruction countdown and the memory counter are
persistent — an exhaustion error can be caught by pcall but re-triggers at
the next checkpoint; catching it does not restore execution capacity (a host
that needs more work should create a new State); the other five are
stateless caps (per construction/operation/object).

## WithCapabilities (SEC-003 Capability Trimming)

**Presence-activation surface**: without `WithCapabilities` = the official
compatibility default (every library, every path available);
`WithCapabilities(lua.Capabilities{})` (zero value) = the surface is
activated + the ADR default posture (process spawn **off**, env reads
allowed, no jail, no trimming).

| Field | Semantics |
|---|---|
| `DisabledLibs` | whole-library disabling, limited to io/os/debug/package — stub tables raise per field; disabling package also stubs the require global |
| `DisabledFuncs` | per-function disabling, "<lib>.<fn>" qualified names (the base library is "_G.<fn>") — constructor stub or call-time gate |
| `FileRoots` | path jail: Abs (relative resolved against cwd) + Clean + separator-boundary prefix; rejections use a fixed message (no path echo); Abs failure fails closed |
| `AllowProcessSpawn` | os.execute/io.popen — off by default, explicit true re-enables |
| `DisableEnvRead` | turns off os.getenv reads |

The exemption families (tmpfile/tmpname, the stdin arm, package.path
bootstrapping LUA_PATH, Go natives / host API) and the platform caveats
(Windows byte exactness, symlinks not resolved) are registered in
security.md «SEC-003 口径与豁免登记».

## Error Messages

The budget and capability messages are golua54's own extension surface
(there is no official mechanism to mirror); each one is registered
(wording, decoration convention, typed cause) in security.md «错误消息登记»:
`instruction budget exhausted`, `memory budget exhausted`, `string length
budget exhausted`, `table capacity budget exhausted`, `chunk size budget
exhausted`, `parse depth budget exhausted`, `pattern complexity budget
exhausted`, `too many active coroutines`, `capability disabled: <name>`,
`file access outside capability roots`. Typed causes travel through the
ADR-0008 channel: `errors.As` reaches `*runtime.BudgetError` (kind/limit
value) and `*runtime.CapabilityError` (kind/name) — the table-growth channel
carries only the message (registered divergence).

## CLI --sandbox (cmd/lua/sandbox.go curated constants)

Instruction budget 100 million dispatches / memory 256 MiB / string 16 MiB
/ table 4M nodes / chunk 4 MiB / pattern 10 million steps / 64 coroutines;
io/os/debug/package off + _G.dofile/_G.loadfile trimmed + env off + process
spawn off. The usage block stays verbatim official — the options are
registered in SECURITY.md (the bad-option differential pins the bytes).

## Boundaries (ADR-0010 — do not overstate)

These are **in-process budgets**, not OS isolation. Strict isolation = a
separate process + OS-level protection; a Lua-managed memory budget is not
a hard memory limit on the Go process; Go natives are not bound by the
instruction budget; disabling some libraries ≠ a complete sandbox; native C
dynamic extension loading always returns an explicit error (KI-001).