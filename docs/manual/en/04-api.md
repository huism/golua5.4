# 04 — The Application Program Interface (Embedding API / Go Host Interface)
> English translation of the Chinese original: [../04-api.md](../04-api.md).

> Corresponds to Part 4, "4 – The Application Program Interface", of the
> official Lua 5.4 manual. **Key difference**: the official manual documents a
> C API; golua54 provides a **Go host API** — it does not pursue Lua C ABI
> binary compatibility (hard boundary; see Chapter 01 §1.3 and
> [ADR-0006](../../adr/ADR-0006-embedding-api.md)). This chapter mirrors the
> official subsection structure (4.1–4.7) and gives the Go equivalent surface
> section by section; golua54-specific surfaces (with no official counterpart)
> are collected separately in §4.8.
> Basis (extracted 2026-12-20): the full export surface of the `lua` package
> (anchors cited per section), `lua/doc.go`, the five guides in
> [docs/api/](../../api/README.md), and
> [embedding.md](../../compatibility/embedding.md) (comparison with the
> official C API and the registry of non-public surfaces).

## 4.0 Overview and Ownership Model

- Public package `lua`: State lifecycle, low-level stack API, value exchange,
  and the Check\* argument-validation family (overview in `lua/doc.go`).
- **Ownership and concurrency**: a State is owned by a single goroutine — the
  official lua_State has no internal locks, and golua54 mirrors that
  convention; multiple independent States may run in parallel (each owning its
  runtime state and GC group; the CLI and the test harness use exactly this
  pattern).
- **Wiring seam**: the public API drives Lua closures through the runtime
  registration seam (`lua/wire.go`, database/sql driver-registry pattern);
  calling an unregistered Lua closure fails explicitly (ErrUnimplemented
  boundary, CLAUDE.md §6) — no faked implementations.
- Detailed guides: [state.md](../../api/en/state.md) (lifecycle),
  [values.md](../../api/en/values.md) (value conversion),
  [calling.md](../../api/en/calling.md) (bidirectional calling),
  [limits.md](../../api/en/limits.md) (budgets/limited mode),
  [errors.md](../../api/en/errors.md) (error model).

## 4.1 The Stack

The Go equivalent surface for official 4.1 (including 4.1.1 Stack Size,
4.1.2 Valid and Acceptable Indices, 4.1.3 Pointers to strings):

- **Stack operations**: `Push(v)` / `Pop(n)` / `Top()` / `Get(i)` / `Set(i, v)`
  / `SetTop(n)` / `Insert(i)` / `Remove(i)` / `Type(i)`
  (lua/api.go:47-196). `SetTop`/`Pop`/`Remove` follow the official convention —
  lua_pop IS lua_settop(-(n)-1) (lua.h:405), lua_remove IS rotate +
  lua_pop(1) (lua.h:403); all three go through the same close-aware settop
  implementation (`lua/doc.go` «Stack operations»); the truncated region runs
  the `<close>` finalizers of the popped values.
- **Index convention** (official 4.1.2): mirrors the official index2stack
  (lapi.c:93-107, pinned against the reference build by probe on 2026-12-18) —
  positive index = function slot + index; inside a native frame, index 1 = the
  first argument; negative indices count from the top (-1 = top of the stack);
  index 0 and out-of-range indices are invalid — golua54 **validates and
  reports** them (the official implementation relies on debug-build
  assertions; golua54 does not rely on the assertion path).
- **Stack size** (official 4.1.1): the upper-bound semantics follow the
  official manual; for the golua54 resource-limit surface see §4.8 and
  [limits.md](../../api/en/limits.md).
- **String pointers** (official 4.1.3): Go strings are immutable and GC-managed,
  so there is no pointer-API counterpart; strings go through the
  `Get(i).Str()` path ([values.md](../../api/en/values.md)).

## 4.2 C Closures → Go Closures (GoFunc)

The Go equivalent surface for the official `lua_CFunction`/`lua_pushcclosure`:

- `Register(name string, fn GoFunc) error` (library.go:187) — global
  registration (naming/overwrite conventions pinned:
  TestRegisterNaming/TestRegisterOverwrite).
- `NewFunction(fn GoFunc) (Value, error)` (library.go:210) — turns a closure
  into a value for stack exchange.
- **GoFunc contract**: arguments are read through the index convention,
  failures are returned as errors, and panics are converted into Lua errors at
  protected boundaries (ADR-0008) — the full contract is in
  [calling.md](../../api/en/calling.md) «GoFunc contract».
- Internal seam: `internal/runtime.NativeFunc` (the ten stdlib libraries are
  built on it; see Chapter 06).

## 4.3 Registry

The Go equivalent surface for the official `LUA_REGISTRYINDEX`/`luaL_ref`
family (lua/ref.go):

- `Registry() Value` (ref.go:39) — the registry pseudo-index.
- `Ref(v Value) (RegistryRef, error)` (ref.go:68) — anchors a value.
- `Unref(ref RegistryRef) error` (ref.go:119),
  `GetRef(ref RegistryRef) Value` (ref.go:142).

## 4.4 Error Handling in C → Go Error Model

The Go equivalent surface for official 4.4 (including 4.4.1 Status Codes):

- **Status codes** (official 4.4.1): the six `ThreadStatus` constants mirror
  the official lua.h:49-54 verbatim — `StatusOK`(LUA_OK)/`StatusYield`(LUA_YIELD)/
  `StatusErrRun`(LUA_ERRRUN)/`StatusErrSyntax`(LUA_ERRSYNTAX)/
  `StatusErrMem`(LUA_ERRMEM)/`StatusErrErr`(LUA_ERRERR)
  (lua/coroutine.go:17-22).
- **Error types** (lua/errors.go): `ErrStateClosed` (:15),
  `*OpError` (:22, operation context), `*TypeError` (:42, type mismatch),
  `*Error` (:76, a Lua error value plus an optional cause; `Unwrap` supports
  errors.Is unwrapping).
- **Protected calls**: `PCall(fn Value, args ...Value)` (execute.go:66),
  `Call(name string, args ...Value)` (execute.go:43); top-level execution via
  `DoString`/`DoFile` (execute.go:115/132).
- **Panic boundary**: a Go panic is not the whole error semantics — it is only
  caught and converted at protected boundaries (ADR-0008; the
  `classifyBoundaryError` convention in errors.go).
- Error-channel mapping, the traceback convention, and the cancellation/budget
  cause chains → [errors.md](../../api/en/errors.md).

## 4.5 Handling Yields → Coroutine Handles

The Go equivalent surface for the official `lua_yield`/`lua_checkstatus`
surface (lua/coroutine.go):

- `CreateThread(body Value) (*State, error)` (:52),
  `Resume(co *State, args ...Value) ([]Value, ThreadStatus, error)`
  (:136), `Yield(args ...Value) error` (:242),
  `IsYieldable() bool` (:303), `CloseThread(co *State) error`
  (:328).
- **Yielding across the Go boundary**: the GoFunc contract allows controlled
  yield (yield completes via re-entrancy through the wire seam;
  [calling.md](../../api/en/calling.md)).
- **Lifecycle registered divergence**: the official manual leaves
  use-after-lua_close undefined; golua54 defines it — Close on a COROUTINE
  handle only marks that handle, group reclamation is the responsibility of
  the main handle, and the coroutine's own lifecycle is managed by GC
  (`lua/doc.go` «Lifecycle»; registered in embedding.md).

## 4.6 Functions and Types

The Go equivalent surface for the official `lua_type`/`lua_objlen`/`lua_t*`
queries and the table/userdata access surface:

- **Type vocabulary**: the `Type` enum = the official lua_T\* vocabulary —
  `TypeNone`(LUA_TNONE, -1)/`TypeNil`/`TypeBoolean`/`TypeNumber`/
  `TypeString`/`TypeTable`/`TypeFunction`/`TypeUserData`/`TypeThread`
  (lua/value.go:16-24); `Type()`/`TypeName()` follow the official-name
  convention (value.go:33/118/121; the full vocabulary section in values.md).
  Integers and floats are two internal kinds but both present externally as
  `TypeNumber` (`IsInteger` refines).
- **Query family**: stack-level `IsNone/IsNoneOrNil/IsNil/IsBoolean/IsNumber/
  IsString/IsTable/IsFunction/IsUserData/IsThread/IsInteger`
  (api.go:196-256); value-level `Value.Is*` uses the same vocabulary
  (value.go:128-186, including `IsTrue`/`IsFalse`).
- **Check family**: `CheckInteger(i) (int64, error)` (api.go:257),
  `CheckNumber(i) (float64, error)` (:288), `CheckString(i)
  (string, error)` (:321) — official luaL_check\* semantics; failures return
  an error; for boundary values (large integers/NaN/Infinity/NUL) see the
  convention in values.md.
- **Table access**: on the host side, through the metamethod-aware seam
  (`GetIndexed`/`SetIndexed`, mirroring the official lua_geti/lua_seti,
  lapi.c:695-709/877-893; see the `tableAccess` comment in library.go); global
  read/write via `Gets`/`Sets` (library.go:72/94; the metamethod convention and
  the raise convention are pinned:
  TestGetsSetsMetamethodCaliber/TestGetsSetsRaiseCaliber).
- **Userdata**: `NewUserdata(payload any)` (userdata.go:25) — wraps a Go
  payload; the metadata golden is pinned (TestUserdataMetatableGolden).
- **Loading**: `LoadString(src)`/`LoadFile(filename)`/`LoadReader(r,
  chunkname, mode)` (load.go:31-65) — dual text/bytecode modes and the mode
  convention: see load.go and Chapter 07 (luac artifact interop, ADR-0007).

## 4.7 The Debug Interface → Hook Interface

The Go equivalent surface for the official `lua_sethook` (mask/count) surface:

- `SetHook(fn HookFn, mask, count int) error` (lua/hook.go:73) — the
  hook-event vocabulary matches the official one (the debug library's
  hookNames mirrors ldblib.c:324-325: "call"/"return"/"line"/"count"/
  "tail call"); firing golden, script capture, and thread-view tests are
  pinned (hook_test.go).
- The full debug-library surface (17 functions) → Chapter 06 §6.10.

## 4.8 golua54-Specific Surface (No Official Counterpart, Registered)

The following surfaces have no counterpart in the official C API; they are
golua54 design extensions
([ADR-0010](../../adr/ADR-0010-security-resource-limits.md),
[SECURITY.md](../../../SECURITY.md)):

- **Options**: `WithContext(ctx)` (cancellation binding — expiry of ctx aborts
  evaluation and the error carries the ctx error, with errors.Is unwrapping
  across the boundary), `WithStdin/WithStdout/WithStderr` (the official stdio
  convention binds the process os.Stdin/Stdout/Stderr by default, doc.go
  «Lifecycle»).
- **Resource limits**: `WithLimits(l Limits)` (limits.go:174) — for the
  budget-field table and the persistence tiers see
  [limits.md](../../api/en/limits.md).
- **Capability trimming**: `WithCapabilities(c Capabilities)`
  (capabilities.go:96) — for the SEC-003 capability three-surface messages and
  the CLI `--sandbox` convention see limits.md and SECURITY.md; "disabling a
  few libraries" does not make a complete sandbox (Chapter 01 §1.3).
- **Post-Close behavior dichotomy** (registered divergence): the official
  manual leaves use-after-close undefined; golua54 defines it — mutating
  operations return `ErrStateClosed`, queries return empty-state values
  (Top()==0, Get→Nil, Type→TypeNone, Is\*→false), and it never panics
  (doc.go «Lifecycle»; state.md «Post-Close behavior dichotomy»).