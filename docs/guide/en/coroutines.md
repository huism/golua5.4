# Coroutines

## The Lua side

The `coroutine` standard library provides eight functions (official
lcorolib rules): `create` / `resume` / `yield` / `status` / `running` /
`wrap` / `isyieldable` / `close`. Concept: manual §2.6; function table:
§6.2.

## The Go side

A coroutine handle is also a `*State` — the same type as the main thread:

```go
co, err := L.CreateThread(body) // body = function Value; returns the handle

vals, status, err := L.Resume(co, lua.Int(41)) // drive it
// status is a ThreadStatus (mirror of the official lua.h):
//   StatusOK(0)      finished
//   StatusYield(1)   suspended by yield
//   StatusErrRun(2)  runtime error / StatusErrSyntax(3) syntax error /
//   StatusErrMem(4)  memory error / StatusErrErr(5) error object
// vals: on finish = return values; while suspended = the yielded values

err = L.CloseThread(co) // close the handle (registered deviation: official
                        // use-after-close is undefined; golua54 returns a
                        // clear error)
```

Yield (legal only inside a coroutine):

```go
ok := L.IsYieldable()      // false on the main thread
err := L.Yield(lua.Int(1)) // on the main thread → the official "attempt to
                           // yield from outside a coroutine" error, wrapped
                           // as *Error
```

**The GoFunc yield contract**: the error returned by `Yield` *is* the
suspension signal — return it as-is from the GoFunc (`return nil, err`) so
the runtime's yield machinery can complete the suspension; swallowing it
turns the suspension into a normal return. The values passed to
`Yield(args...)` become the **resumer's Resume results**; the next
Resume's arguments become this yield call's return values (source of the
rules: the comments in `lua/coroutine.go` and the golden probes in
examples/coroutine).

## Limits and cancellation

- The `MaxCoroutines` budget gates **creation** (not loop resumes) — see
  [safety.md](safety.md).
- ctx cancellation propagates into coroutines (`WithContext` composition;
  probes in examples/context).
- Instruction/memory budgets are shared per group (a coroutine and the
  main thread belong to one group).

## Where to go next

- `go run ./examples/coroutine` — stack anchoring, Reference anchoring,
  StatusYield rules, the GoFunc yield contract (self-verifying).
- Reference docs: docs/api/calling.md; manual §2.6 and §6.2 (English
  translations: docs/api/en/, docs/manual/en/).