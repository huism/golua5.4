# Resource Limits & Security

> **Boundary statement** (same as README / SECURITY.md): "disabling a few
> libraries" is **not** a complete sandbox; resource limits and capability
> trimming are in-process defenses, not isolation. Design rationale:
> ADR-0010; measured overhead and the regression band:
> docs/compatibility/security.md (Chinese).

## Resource budgets: WithLimits

`lua.NewState(lua.WithLimits(lua.Limits{...}))` — ten fields (rules
one-to-one with the field comments in `lua/limits.go`):

| Field | Type | Rule | Default |
|---|---|---|---|
| InstructionBudget | int64 | total VM instruction-dispatch budget; exhaustion is **persistent** — pcall catches it, but later instructions re-raise; the error carries a `*runtime.BudgetError` typed cause | 0 = off |
| MaxStackSlots | int | per-thread stack-slot cap (official LUAI_MAXSTACK rules; default 1,000,000); error "stack overflow" | 0 = official default |
| MaxCCalls | int | nested non-yieldable C-call chain depth (official LUAI_MAXCCALLS rules; default 200); error "C stack overflow" | 0 = official default |
| MaxCoroutines | int | live-coroutine cap for the group; error "too many active coroutines" (gates creation, not loops) | 0 = unlimited |
| MemoryBudget | int64 | cumulative Lua-managed allocation of the group, in bytes; persistent; error "memory budget exhausted" | 0 = off |
| MaxStringLen | int64 | per-construction byte cap for a single string (stateless per construction); error "string length budget exhausted" | 0 = off |
| MaxTableNodes | int64 | node cap of a single table (logical array+hash sum); error "table capacity budget exhausted" (the table stays unchanged; catchable) | 0 = off |
| MaxChunkSize | int64 | byte cap of one loaded source/bytecode; returns the official nil+message shape (never a Go error) | 0 = off |
| MaxParseDepth | int | parser recursion depth; 0 = official default (bare "C stack overflow"); when set, exceeding raises "parse depth budget exhausted" (a golua54 extension) | 0 = official default |
| PatternBudget | int64 | pattern-match step budget per library-level operation (find/match/gsub/gmatch whole operations, gmatch iteration included); error "pattern complexity budget exhausted"; literal find exempt | 0 = off |

**A negative field panics at NewState** (programmer errors should explode
at construction). Limits compose with `WithContext` and the IO options.

## Cancellation: WithContext

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
L := lua.NewState(lua.WithContext(ctx))
```

ctx cancellation/deadlines abort a running evaluation as an error;
`errors.Is` sees through the error boundary; combined with
InstructionBudget it acts as the cooperative-cancellation channel (the
ADR-0010 pairing).

## Capability trimming: WithCapabilities

Five fields (rules from the comments in `lua/capabilities.go`):

| Field | Type | Rule |
|---|---|---|
| DisabledLibs | []string | only io/os/debug/package may be trimmed whole; a disabled library's global becomes a raising stub table (the official dispatch rules); explicitly opening it = host error; an unknown entry = panic |
| DisabledFuncs | []string | `"<lib>.<fn>"` qualified names; core libraries cannot be trimmed (naming one panics); a disabled function raises "capability disabled: \<lib\>.\<fn\>"; explicit entries win over whole-library entries; os.execute/io.popen are gated by AllowProcessSpawn, os.getenv by DisableEnvRead |
| FileRoots | []string | path jail: path arguments must fall inside the roots (byte-exact comparison; the Windows case-insensitivity caveat is registered); io.tmpfile/os.tmpname and the stdin arms of loadfile/dofile are exempt; empty = no jail |
| AllowProcessSpawn | bool | opt-in for os.execute/io.popen; default off (the trimmed posture) |
| DisableEnvRead | bool | opt-out for os.getenv; default allowed |

## CLI: --sandbox

`lua --sandbox` installs the curated strict posture (a golua54-specific
option; the official usage does not include it). See SECURITY.md.

## Where to go next

- `go run ./examples/sandbox`, `go run ./examples/limits`,
  `go run ./examples/context` (full-class probes, self-verifying).
- [ADR-0010](../../adr/ADR-0010-security-resource-limits.md) (design
  rationale), [SECURITY.md](../../../SECURITY.md) (threat model),
  docs/compatibility/security.md (measured overhead, Chinese).