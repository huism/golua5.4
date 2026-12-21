# golua54
```
All code in this project was written by AI — solely to test model
capabilities, and just for fun:

Environment: Windows 11 + RTX 5090 D v2 GPU + WSL2 Claude Code

Models:
    Strata  :  Qwen4-35B-A3B-Balanced
    Basalt  :  Qwen4-35B-A3B-STQ-3.000bpw-16GB.basalt
Context was set to 256K throughout; the models and the runtime
framework were switched midway. Basalt is the faster one (~420 tok/s).
Development was interrupted midway; the only input was the prompt
"continue development until everything is complete" — or claude --continue

The prompts were generated with ChatGPT 6.3 Astra; see
[claude_go_lua5.4.md](./claude_go_lua5.4.md) for the master prompt.

The prompt given to ChatGPT: `Give me a complete prompt: implement a
Lua 5.4 replica in Go, including everything required for engineering
development: git, test cases, documentation, etc.`
```

A from-scratch implementation of **Lua 5.4** in pure Go — no CGO, no
embedded C, no dependency on an existing Lua interpreter at runtime.

> **Status: feature-complete; final acceptance in progress (Phase 12).**
> Phases 0–11 (lexer → parser → VM → GC → stdlib → API/CLI → bytecode
> interop → compatibility) are DONE and signed off; the release batch
> (profiling, acceptance audit, docs/API review, build verification, RC,
> final acceptance) is running. Nothing is declared released or
> production-ready before acceptance. See [docs/ROADMAP.md](docs/ROADMAP.md)
> and [docs/PROGRESS.md](docs/PROGRESS.md) for the real, evidence-backed state.
> The implementation manual — organized after the official Lua 5.4
> documentation structure — lives in [docs/manual/](docs/manual/).

## Goals

- A runnable, maintainable, extensible, embeddable Lua 5.4 implementation:
  Lexer, Parser, AST, semantic analysis, Compiler, Lua 5.4 bytecode, register
  VM, runtime, Value/Table/metatable/closure/upvalue/coroutine/GC, the full
  standard library, a Go embedding SDK, `lua`/`luac` CLIs, REPL, debugging,
  tests, docs, and automated release.
- Compatibility targets: source language, semantics, standard library,
  bytecode, CLI, and debugging semantics. Baseline: **Lua 5.4.9**
  (verified against lua.org; see [docs/compatibility/upstream.md](docs/compatibility/upstream.md)).
- Pure Go, `CGO_ENABLED=0`, no `unsafe` (unless formally approved via ADR).
  Six targets: Linux/macOS/Windows × amd64/arm64.

## Explicit non-goals / boundaries

- **No Lua C ABI binary compatibility.** Native C extension loading
  (`package.loadlib` / C shared objects) is a hard boundary: it returns a
  clear, documented error. It is never faked.
- Go-native embedding does not require C ABI; a high-level Go API plus a
  low-level stack API are provided instead.
- "Disabling a few libraries" is **not** advertised as a complete sandbox;
  the optional resource-limit and capability-trimming modes (SEC-001/002/003,
  including the CLI `--sandbox` flag) are documented separately
  ([SECURITY.md](SECURITY.md),
  [docs/adr/ADR-0010](docs/adr/ADR-0010-security-resource-limits.md)).

## Installation

Requires Go ≥ 1.25 (see `go.mod`).

```bash
git clone <this repo> && cd lua-go
CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac   # binaries land in ./
```

## Quick start

The embedding API is implemented (GoDoc overview: `lua/doc.go`; guides:
[docs/api/](docs/api/)). The snippet below is verified runnable against
the current tree:

```go
L := lua.NewState()
defer L.Close()
if err := L.OpenLibs(); err != nil {
    log.Fatal(err)
}
if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
    log.Fatal(err)
}
result, err := L.Call("add", lua.Int(10), lua.Int(20))
if err != nil { log.Fatal(err) }
fmt.Println(result[0].Int()) // 30
```

Runnable walkthroughs live in [examples/](examples/): embedding,
native_function, userdata, coroutine, sandbox, limits, context, hook,
loading (each `go run`-verified in CI).

CLI usage (official-compatible): `lua script.lua`, `lua -e 'print(1+1)'`,
REPL via `lua -i` (or `lua` alone on a TTY); `luac -l -l script.lua` to
compile/disassemble. The golua54 extension `--sandbox` installs a
curated strict posture ([SECURITY.md](SECURITY.md)).

## Documentation

- **User guide** (Go-style, task-oriented): [English](docs/guide/en/) ·
  [中文](docs/guide/zh-CN/) — getting started, embedding, Go↔Lua interop,
  coroutines, resource limits & security, tools & debugging.
- **Implementation manual** (mirrors the official Lua 5.4 documentation
  structure; Chinese, English translation under `docs/manual/en/`):
  [docs/manual/](docs/manual/)
- **Embedding API guides** (Chinese; English translation under
  `docs/api/en/`): [docs/api/](docs/api/)
- **Runnable examples** (nine families, CI-verified): [examples/](examples/)
- **Compatibility matrices & known issues**:
  [docs/compatibility/](docs/compatibility/README.md),
  [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md)

## Testing

```bash
go test ./...                                  # unit/integration/regression
go test -race ./...                            # race (CGO allowed for tooling)
go test -coverprofile=coverage.out ./...       # coverage (targets in CLAUDE.md §7)
make test-conformance test-differential        # official suite + differential
```

Differential and conformance testing use the official Lua 5.4.9 reference
built **outside** this repository (dev-only, per project rules):
`./scripts/setup-reference.sh`.

Native Windows conformance runs in its **registered shape**: exit 1 with
`unexpected FAIL: 0` as the health criterion (suite host-dependency
registrations KI-055/KI-061 — the official build fails identically; the
helper cells need gcc/make, carried by the CI ubuntu job) — environment,
usage and differences:
[guide/tools-debugging.md](docs/guide/en/tools-debugging.md), "Official
test suite & differential testing".

## Performance

Measured (every record states Go version, OS, CPU and the exact command;
no official-C performance levels are promised without verification):

- Restricted-mode overhead regression band + the 4×4 benchmark matrix
  (default / SEC-001 / SEC-002 / SEC-003 × fib/loop/table/strwork):
  [docs/compatibility/security.md](docs/compatibility/security.md)
  «性能记录» (FIN-001, count=3).
- CPU/alloc profiling of the representative workloads (pprof attribution):
  [docs/development/profiling.md](docs/development/profiling.md) (FIN-002).

Run: `go test ./tests/benchmark -bench . -benchmem`.

## Limitations (current)

- The language, standard library, bytecode interop, and API/CLI are
  complete; conformance/differential batteries run against official
  Lua 5.4.9. Registered deviations live in
  [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md) and
  [docs/compatibility/](docs/compatibility/).
- No C extension loading (by design — a clear registered error, never
  faked). Resource limits and capability trimming are in-process
  defenses, not isolation ([SECURITY.md](SECURITY.md)).
- Open engineering-gate items (e.g. the coverage-gate gap VM-011) are
  tracked in [docs/TASKS.md](docs/TASKS.md); final acceptance (FIN-007)
  closes them or records them as registered deviations.

## License

MIT — see [LICENSE](LICENSE). Upstream Lua reference material (C) 1994-2026
Lua.org, PUC-Rio, under the Lua license; see
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

中文文档见 [README.zh-CN.md](README.zh-CN.md)。