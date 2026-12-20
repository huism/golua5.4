# Error Model: Types, Traceback, Panic Boundaries

> English translation of the Chinese original: [../errors.md](../errors.md).

> Part 5 of the embedding API guide. Convention baseline: ADR-0008 (error
> handling), ADR-0006 R1 items 1/3 and R2 items 3-8. Every fallible API
> returns an error — the official longjmp channel becomes a Go error;
> **panic is not the whole error semantics**.

## Host Error Type Families (lua package)

| Type | Origin | Shape |
|---|---|---|
| `ErrStateClosed` | use after close (mutating operations / Ref / Resume etc.) | sentinel error; detected via `errors.Is` |
| `OpError` | out-of-range stack-operation arguments (index 0 / out of range, invalid new stack top etc.) | struct (the host-report form of the official api_check arm) |
| `TypeError` | Check* families and entry-point type validation | `{Index, Msg}` — Msg is the official message body verbatim (the "X expected, got Y" wording); the `"lua: index N: "` prefix replaces the official "bad argument #N to 'func'" wrapper (R1 item 3: a host-level call has no C function context to name) |
| `*Error` | a **Lua error value** surfacing during evaluation | `{Value, Traceback}` + `Unwrap` |

## *Error: the Lua Error Object

```go
err := s.DoString(`error({code = 42})`)
var le *lua.Error
if errors.As(err, &le) {
    le.Value        // the original object (any string/table/thread value — a table round-trips unchanged)
    le.Error()      // a string object renders verbatim; others report the type name "error object of type X"
    le.Traceback    // frame-chain snapshot at the error point (debug.traceback convention, level 0, no message prefix)
}
```

- **Decoration convention** (official rule): runtime error messages carry
  chunk:line decoration (addInfo via frame state); a load-phase error has an
  empty Traceback (R2 items 5/7).
- **Traceback capture timing** (R2 item 7): on the error-return path (frame
  intact) or during Go panic unwinding; if the object was replaced by a
  failing `__close` and no longer matches the captured raise → the
  Traceback stays empty (official replacement rule, ldo.c:954-972).
- **Presentation is host policy**: the official CLI's msghandler
  (lua.c:161-170) renders the traceback and the message side by side —
  `Error()` itself does not attach a traceback.
- **Unwrap chain**: exposes the underlying runtime error; `errors.As`/
  `errors.Is` can classify through the chain (a nil guard avoids the
  typed-nil trap).

## GoFunc / Boundary Error-Channel Mapping (R2 Item 3)

A registered function raises through the official lua_error convention
(luaG_errormsg — the errfunc mechanism runs at the raise site; the xpcall
handler receives its single result in place of the object):

- A **plain error** returned by a GoFunc → Lua error value
  `Str(err.Error())` — catchable by scripts (pcall/xpcall), same channel as
  the panic path;
- An error chain carrying a runtime Lua error (including a nested `*Error`)
  → **the object propagates unchanged**;
- A suspension signal (Yield) → forwarded as-is, classified at the Resume
  boundary;
- A **Go panic** → the protected boundary recovers and converts it into a
  Lua error carrying the panic summary (rendered as `internal error:
  <summary>`, ADR-0008 (b)); the traceback snapshot is captured at the
  unwinding point — **it never pierces the API surface**.

## Cause Channels for Cancellation and Budgets (ADR-0010)

- `WithContext` cancellation: a run error carries the cause through
  `Unwrap`, so `errors.Is(err, context.Canceled)` penetrates the public
  boundary (group-shared interruption unit, R3 item 6).
- Budget exhaustion: a typed `*runtime.BudgetError{Kind, Limit}` travels on
  the cause channel (errors.As reaches the kind and the limit value);
  **the table-growth channel carries only the message** (registered
  divergence — the rawSet boundary drops the typed cause).
- Capability trimming: a typed `*runtime.CapabilityError{Kind, Name}` on
  the same channel; the Lua-visible message follows the official decoration
  branch (a native C frame takes the caller's Lua frame line, the
  luaL_where(1) convention; bare form when there is no frame state).

## Coroutine Error Conventions (R3 Items 2-4)

- A Go-level failure inside Resume: **passed through unchanged, with no dead
  marking** (officially there is no Go-error channel — diagnostics must not
  kill the thread); a runtime error is carried as *Error after the stack
  top is restored.
- Resuming a dead coroutine: `StatusErrRun` + `*Error` carrying the official
  "cannot resume dead coroutine" object.
- CloseThread close-channel failure: the official false+xmove arm maps to
  an *Error carrying the object (the runtime error is the Go-level cause;
  errors.Is/As penetrates); a Go-level failure is passed through unchanged
  (registered divergence: officially there is no such channel).

## Invariants

- No API path panics on a Lua error (protected boundaries convert it);
- Operations after close return deterministic values (ErrStateClosed /
  empty-stack semantics) and never read stale data;
- Unimplemented features **report an error explicitly** — never silently,
  never faking success (CLAUDE.md §6 — registered items such as the
  SetMetatable type-global slots and native C extension loading follow the
  same discipline).