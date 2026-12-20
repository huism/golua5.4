# Go ↔ Lua Bidirectional Calls

> English translation of the Chinese original: [../calling.md](../calling.md).

> Part 3 of the embedding API guide. Convention baseline: ADR-0006 R2
> (execution surface / metamethod convention / load-phase gold standard /
> errfunc convention) and R3 (coroutine / reference / Userdata / Hook).
> Runnable examples: `examples/native_function`, `examples/userdata`,
> `examples/coroutine`.

## Go → Lua: Execution Entry Points

```go
s.DoString(src)                  // compile + run, discard results (registered divergence, R2 item 6)
s.DoFile(name)                   // file entry (official errfile wording, R2 item 8)
chunk, err := s.LoadString(src)  // compile only; chunk is a function Value
s.LoadFile(name) / s.LoadReader(r, chunkname, mode)
vals, err := s.Call(name, args...)          // call by global name
vals, err := s.PCall(fnValue, args...)      // protected call (results in []Value)
```

- **Multiple return values**: `Call/PCall` results come back as `[]Value`
  (the LUA_MULTRET convention collects them all); `DoString` discards the
  results (officially the MULTRET region is left on the stack — the Go host
  script-run entry has no use for stray stack values, registered divergence).
- **chunkname convention** (R2 item 5, gold standard): "=name" renders the
  bare name, "@file" renders the bare path, plain source renders the
  `[string ...]` form; LUA_IDSIZE truncates at 45 characters; the
  mode-mismatch wording carries no decoration; runtime decoration carries a
  frame-chain snapshot, load-phase Traceback is empty.
- **Host-boundary errfunc convention** (R2 item 4): protectedCall takes the
  ef=0 form — "no handler" inside the protected region, restored afterwards;
  a raise inside a nested host PCall does not trigger the outer xpcall
  handler.

## Global Exchange (Metamethod-Aware Convention, R2 Item 1)

```go
s.Sets("name", lua.Str("v"))   // miss-write triggers __newindex; hit-write is a raw overwrite
v, err := s.Gets("name")       // hit-read is raw (__index not triggered); miss-read triggers __index
```

These route through the metamethod-aware GetIndexed/SetIndexed seam
(auxgetstr lapi.c:639-653 / auxsetstr lapi.c:829-844). Every host operation
is protected: an __index/__newindex raise is returned as-is as *Error and
the frame state is restored.

## Lua → Go: the GoFunc Contract

```go
type GoFunc func(s *State, args ...Value) ([]Value, error)
s.Register("name", fn)          // register as a global function
v, err := s.NewFunction(fn)     // standalone function value (same wrapper, R3 item 10)
```

`args` is a frame-relative argument count (vararg-friendly); the results
become the return values of the call. Error channels (item by item in the
library.go GoFunc doc):

| GoFunc return | Effect on the Lua side |
|---|---|
| `nil` error | success, len(results) return values |
| the suspension signal returned by `s.Yield(...)` | **forwarded as-is** — the Resume boundary classifies it as suspension (swallowing it would turn suspension into a normal return) |
| an error chain carrying a runtime Lua error (including a `*Error` returned from a nested boundary — Unwrap exposes the object) | the Lua error **object propagates unchanged** (a table error value round-trips unmodified) |
| any other error | Lua error value `Str(err.Error())` — catchable by scripts (pcall/xpcall), same channel as the panic path |

**A Go panic never pierces through**: the outer protected boundary recovers
and converts it into a Lua error (carrying the panic summary, rendered as
`internal error: <summary>`, ADR-0008 (b)); the traceback snapshot is
captured at the unwinding point.

## Low-Level Stack Exchange

The `Push/Pop/Top/Get/Set/Insert/Remove/SetTop` + `Type/Is*` + `Check*`
families — index convention and close-aware semantics: see
[state.md](state.md). Get is a peek; combining `Get(i)` + `Push(v)` achieves
the official lua_get copy pattern.

## Userdata

```go
ud, err := s.NewUserdata(payload any)   // official lua_newuserdatauv convention (nuvalue=0)
p, ok := ud.Userdata()                  // payload round-trip; light userdata = (nil, false)
s.SetMetatable(ud, mtTableValue)        // official lua_setmetatable convention
mt := s.GetMetatable(ud)                // Nil means none
```

- The payload is **owned by Go**: the GC does not track its internals
  (official udata carries only an opaque block).
- The object is linked into the group at creation (official allocation
  convention) — it can be collected once unreferenced; `__gc` is registered
  via the metatable (checkfinalizer arm); triggering belongs to the
  collector (no public GC step; Close does not run __gc — same as official
  lua_close).
- The Lua-side `setmetatable` builtin only accepts a table (official
  convention); a userdata's metatable goes through the C API surface (here
  SetMetatable).
- Registered rejections (loud, not faked): a non-table metatable →
  `*TypeError` "table expected"; a target kind other than table/userdata/
  string → an explicit "type-global metatables are unimplemented" report
  (the official G->mt[ttype] slots are unimplemented except for string, R3
  item 8).

## Registry / Reference (R3 Item 7, lauxlib.c:663-713 verbatim)

```go
ref, err := s.Ref(v)     // nil → RefNil(-1); otherwise the free-list/new-slot convention
back := s.GetRef(ref)    // RAW: a released reference reads back the stale value left by Unref (officially nil is not set)
s.Unref(ref)             // slot returns to the free list; sentinel (ref<0) is a no-op
```

`Registry()` hands back the registry table Value — the public surface hands
out References rather than raw slots. **Use after Close → `ErrStateClosed`**
(Decision: "Refs become invalid after Close and report an error explicitly").
Anchoring discipline: Go handles are invisible to the Lua-level collector —
a host holding coroutines/objects must use a Reference or a stack anchor
(the Ref/GetRef probe in examples/coroutine).

## Coroutine Handles (R3 Items 1-4)

```go
co, err := s.CreateThread(bodyFunctionValue)  // official lua_newthread stack anchor: the thread value is pushed onto the creator's stack, popped when done
vals, st, err := s.Resume(co, args...)        // st ∈ StatusOK/StatusYield/StatusErrRun/...
err = co.Yield(args...)                       // suspension inside the coroutine body (native view); the suspension signal is forwarded as-is
s.CloseThread(co)                             // official state switch: dead/suspended → nil; running → official rejection wording
```

- Resume arguments land directly on co.L's stack (fresh: below the body;
  after yield: above the empty argument region — equivalent to the official
  xmove landing point). The arguments of the next Resume after a GoFunc
  suspension **complete that frame** (c-resume2 form, pinned by
  examples/coroutine).
- The status vocabulary = the official enum values (StatusOK=0 …
  StatusErrErr=5).
- A Go-level failure inside a resumed body is **passed through unchanged,
  with no dead marking** (the official longjmp channel has no Go-error form
  — diagnostics must not kill the thread).
- Resuming a dead coroutine: `StatusErrRun` + `*Error` carrying the official
  "cannot resume dead coroutine" object.
- Yield on an idle handle: an explicit Go error (officially UB; registered
  to prevent base-sentinel corruption); Yield on the main thread: the
  official "attempt to yield from outside a coroutine" wording.

## Hook

```go
s.SetHook(func(st *State, ar *Debug) error { ... }, lua.MaskLine, 0)
```

Event/mask constants = the official enum values (EventCall/Return/Line/Count/
TailCall, MaskCall/Return/Line/Count); a nil function disables the hook;
hook errors go through the GoFunc contract; the State parameter is a view of
the running thread; self-disabling inside the hook works (R3 item 9).