# Getting Started

> This guide follows the Go documentation style: task-oriented,
> example-first, concise. The Chinese and English versions mirror each
> other file by file; see the [index](../README.md) for the overview.
> Every example comes from a verified source. For deep reference see the
> implementation manual ([docs/manual/](../../manual/README.md), Chinese
> with an English translation under `docs/manual/en/`; organized after the
> official Lua 5.4 documentation structure).

## What is golua54

golua54 is a **pure-Go** implementation of Lua 5.4 (baseline: Lua 5.4.9):
no CGO, no embedded C, no dependency on an existing Lua interpreter at
runtime. Two ways to use it:

- **Standalone**: the `lua` interpreter and `luac` compiler CLIs, with
  officially-compatible command lines and options.
- **Embedded**: as a Go library — the `github.com/huism/golua54/lua`
  package provides the host embedding API.

## Build

Requires Go ≥ 1.25 (see `go.mod`):

```bash
git clone <repo> && cd lua-go
CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac   # binaries land in ./
```

## Running Lua

```bash
./lua script.lua            # run a script file
./lua -e 'print(1+1)'       # run a code string
./lua                       # REPL on a TTY (same as ./lua -i)
./lua -                     # run stdin
```

The option set matches official `lua.c`: `-e stat`, `-i`, `-l mod`,
`-l name=mod`, `-v`, `-E`, `-W`, `--`, `-`. A golua54-specific extension:
`--sandbox` (installs a curated strict posture — capability trimming; see
[SECURITY.md](../../../SECURITY.md)).

## Compiling and disassembling

```bash
./luac script.lua            # compile to bytecode (default output: luac.out)
./luac -l -l script.lua      # full disassembly listing (headers + per-instruction)
./luac -s script.lua         # strip debug information
./luac -p script.lua         # parse check only, no output
```

The bytecode interoperates with official 5.4 luac (verified
byte-for-byte; CLI-003; see the
[compatibility matrices](../../compatibility/README.md)).

## Your first embedded program

The snippet below completes the README Quick start (its core is verified
runnable against the current tree):

```go
package main

import (
	"fmt"
	"log"

	"github.com/huism/golua54/lua"
)

func main() {
	L := lua.NewState()
	defer L.Close()
	if err := L.OpenLibs(); err != nil {
		log.Fatal(err)
	}
	if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
		log.Fatal(err)
	}
	result, err := L.Call("add", lua.Int(10), lua.Int(20))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result[0].Int()) // 30
}
```

## Next steps

- [Embedding the interpreter](embedding.md) — State lifecycle, standard
  libraries, execution entry points, concurrency model.
- [Go ↔ Lua interop](interop.md) — values, native functions, userdata.
- [Coroutines](coroutines.md) — the eight Lua-side functions and the
  Go-side handles.
- [Resource limits & security](safety.md) — the ten Limits fields, the
  five Capabilities fields, cancellation.
- [Tools & debugging](tools-debugging.md) — luac, bytecode loading,
  runtime hooks.
- Runnable examples (nine families, CI-verified via `go run`):
  `go run ./examples/embedding` and friends; index:
  [examples/](../../../examples/README.md).