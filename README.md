# golua54

A from-scratch implementation of **Lua 5.4** in pure Go — no CGO, no
embedded C, no dependency on an existing Lua interpreter at runtime.

> **Status: early development (Phase 0/1).** The project skeleton, engineering
> standards, and upstream verification are in place; the Lexer is being built.
> Nothing is production-ready yet. See [docs/ROADMAP.md](docs/ROADMAP.md) and
> [docs/PROGRESS.md](docs/PROGRESS.md) for the real, evidence-backed state.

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

## Quick start (planned API — not yet functional)

The embedding API shape is fixed by ADR; implementation lands in later phases:

```go
L := lua.NewState()
defer L.Close()
L.OpenLibs()
if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
    log.Fatal(err)
}
result, err := L.Call("add", 10, 20)
if err != nil { log.Fatal(err) }
fmt.Println(result) // 30
```

CLI usage (planned): `lua script.lua`, `lua -e 'print(1+1)'`, REPL via
`lua -i`; `luac -l -l script.lua` to compile/disassemble.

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

## Performance

NOT MEASURED yet. Benchmarks land with the VM phase; results will record Go
version, OS, CPU, and scripts, and will not promise official-C performance
levels without verification.

## Limitations (current)

- Early phase: most of the language is not implemented yet. Unimplemented
  features fail loudly and are tracked in [docs/TASKS.md](docs/TASKS.md).
- No C extension loading (by design). See [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md).

## License

MIT — see [LICENSE](LICENSE). Upstream Lua reference material (C) 1994-2026
Lua.org, PUC-Rio, under the Lua license; see
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

中文文档见 [README.zh-CN.md](README.zh-CN.md)。