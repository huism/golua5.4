# Embedding the Interpreter

> Prerequisite: [getting-started.md](getting-started.md) (build and first
> program).

## State lifecycle

`lua.NewState(opts...)` constructs an independent interpreter state;
`Close()` releases resources and is **idempotent**. After Close, mutating
operations return `lua.ErrStateClosed` (a registered contract; see
`lua/doc.go` and the post-close probes in examples/embedding).

Construction options (all via `lua.WithXxx`):

| Option | Purpose | Default |
|---|---|---|
| `WithStdin(io.Reader)` | standard input (io.read and friends) | process stdin |
| `WithStdout(io.Writer)` | standard output (print and friends) | process stdout |
| `WithStderr(io.Writer)` | standard error (warn, error output) | process stderr |
| `WithContext(ctx)` | cancellation/deadline channel (see [safety.md](safety.md)) | none |
| `WithLimits(Limits)` | resource budgets (see [safety.md](safety.md)) | all off |
| `WithCapabilities(Capabilities)` | capability trimming (see [safety.md](safety.md)) | all open |

## Opening standard libraries

```go
L.OpenLibs()                    // all ten standard libraries
L.OpenLibs("base", "table")     // a named subset only
L.OpenBaseLibs()                // base only (_G set; equals OpenLibs("_G"))
```

Scripts needing string/table/math/etc. must use the selective (or full)
form — `OpenBaseLibs` alone provides base functions only. The
ten-library function tables live in the manual (§6).

## Running code

Three entry levels (high → low):

```go
// 1. Run a source string / file directly (error only, no results)
err := L.DoString(`print("hello")`)
err  = L.DoFile("script.lua")

// 2. Call a named global function; get all return values
result, err := L.Call("add", lua.Int(10), lua.Int(20)) // result = all returns

// 3. Protected call: Lua errors never leak as panics — they come back as
//    error values
chunk, err := L.LoadString(`error("boom")`)
result, err = L.PCall(chunk) // err carries the Lua error value
```

Loading (compile into a callable Value without running):

```go
chunk, err := L.LoadString(src)                // source string
chunk, err = L.LoadFile("script.lua")          // file
chunk, err = L.LoadReader(r, "chunkname", "b") // reader; mode: "b" = bytecode /
                                               // "t" = text / "bt" = both;
                                               // ModeDefault = official default
```

## Concurrency model

- **One State per goroutine**: a single `*State` is not concurrency-safe;
  share one only with your own synchronization.
- **States are independent**: different States run in parallel (parallel
  probes in examples/embedding).
- **Cancellation**: `WithContext` lets ctx cancellation/deadlines abort a
  running evaluation (see [safety.md](safety.md)).

## Where to go next

- Runnable example: `go run ./examples/embedding` (self-verifying probes:
  lifecycle, execution entry points, stack API, error boundary, parallel
  multi-State, post-close contract).
- GoDoc: `lua/doc.go` (package overview) and the per-file comments in
  `lua/`.
- Reference docs: the implementation manual (docs/manual/04-api.md —
  official API chapter ↔ Go mirror; English translation:
  docs/manual/en/04-api.md) and the API guides (docs/api/:
  state/values/calling/limits/errors; English translation:
  docs/api/en/).