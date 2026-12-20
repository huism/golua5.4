# State Lifecycle and Ownership

> English translation of the Chinese original: [../state.md](../state.md).

> Part 1 of the embedding API guide (the five documents: see
> [README](../README.md)). Code-level GoDoc lives in the `lua` package
> (`lua/doc.go` overview + per-file comments); this guide is written for
> host authors; conventions follow ADR-0006 (including revision records
> R1-R3) and the implementation. Runnable example: `examples/embedding`
> (`go run ./examples/embedding`).

## NewState and Options

```go
s := lua.NewState(
    lua.WithStdout(os.Stdout),        // default is the process os.Stdout/os.Stdin/os.Stderr
    lua.WithContext(ctx),             // cancellation/timeout binding (see limits.md)
    lua.WithLimits(lua.Limits{...}),  // resource budgets (see limits.md)
    lua.WithCapabilities(lua.Capabilities{...}), // capability trimming (see limits.md)
)
defer s.Close()
```

Options are installed once, at NewState time: budgets and capability
policies take effect before any user code; the context binding is a
group-shared interruption unit (coroutines inherit the creator's,
ADR-0010 / R3 item 6). The programmer-error contract on the option surface
is panic (a friendly message with the option name; it cannot return errors)
— negative budget fields and illegal capability entries are rejected at
NewState.

## Ownership and Concurrency

- **A single State does not support concurrent use by multiple goroutines**:
  the official lua_State has no internal locks and golua54 mirrors that —
  concurrent use of one State is a data race and is not supported. Passing
  a State across goroutines requires an explicit handoff.
- **Multiple independent States can run in parallel**: each State owns its
  runtime state and GC group (the interruption unit, registry, and GC group
  are all per-State). The 4-worker probe in `examples/embedding` pins this
  contract (for -race coverage see TestMultiStateParallel in
  `lua/context_test.go`).

## Opening Libraries

```go
s.OpenLibs()                      // all of them (the official compatibility default set)
s.OpenLibs("string", "table")     // selective loading
s.OpenBaseLibs()                  // base only (the requiref("_G") verbatim convention)
```

Explicitly requesting a library disabled by the capability policy is a Go
error (the host asks by name); opening everything silently installs the stub
tables (SEC-003 convention, see compatibility/security.md).

## Behavior After Close (R1 Item 1: the Two-Way Contract)

`Close` is idempotent (mirrors the official lua_close: frame unwinding,
protected running of `<close>` finalizers, release of all objects). After
close, **no operation panics and nothing reads stale data**:

| Operation family | Behavior after close |
|---|---|
| Mutating (Push/Pop/Set/SetTop/Insert/Remove/Check* families) | returns `ErrStateClosed` |
| Query (no error channel: Top/Get/Type/Is* families) | deterministic empty-stack semantic values: `Top()==0`, Get→Nil, Type→TypeNone, IsNone→true, remaining Is*→false |

**Closing the main handle tears down the whole group** (official convention):
the coroutine handles inside the group die with it and the host must not use
them again (officially, use-after-lua_close is undefined; the runtime drops
dead references, so there is no physical corruption, but running freed
objects is not defined behavior). **Closing a coroutine handle only marks
itself** (R3 item 5, registered divergence: there is no handle registry, so
the closed flag cannot be passed to sibling handles; group teardown is the
main handle's responsibility — the remaining paths for a coroutine's
lifecycle are GC or CloseThread).

## Index Convention (doc.go "Index caliber")

Stack indices follow the official C API convention (index2stack,
lapi.c:93-107): a positive index = frame function slot + index — at the
host level (the base frame) index 1 is the first pushed value, while inside
a native function frame index 1 is the first argument; negative indices
count from the top (-1 = stack top). Index 0 and out-of-range indices are
illegal (the official api_check "invalid index" arm; golua54 validates and
reports instead of relying on the official debug-build assertions).

## SetTop/Pop/Remove Follow the Same Convention

Officially lua_pop is lua_settop(-(n)-1) (lua.h:405) and lua_remove is
rotate + lua_pop(1) (lua.h:403) — all three route through the same
close-aware settop implementation: truncation first runs the `<close>`
finalizers of the popped range (lapi.c:200-203), and a finalizer failure
propagates before the truncation lands (the stack state stays clean).

## The Running-Thread View (viewOf)

The `*State` received by a GoFunc and HookFn is **a view of the running
thread**: a native/hook triggered inside a coroutine body acts on that
coroutine's own stack (Yield/Resume/IsYieldable semantics) and shares the
creator's cancellation context (R3 item 10: Register/NewFunction share the
same wrapper, maintaining the raise contract in one place).

## Documented Divergences (three: Push/Get/Set, registered in doc.go)

- `Push` returns an error on stack exhaustion (official raw push reserves
  headroom + longjmp "stack overflow");
- `Get` is a peek, not a push (official lua_get pushes a copy — achieved by
  combining Get+Push);
- `Set` writes in place (officially there is no bare in-place write; the
  closest is lua_replace's top→index move).