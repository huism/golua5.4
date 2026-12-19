# Security Policy

## Scope

golua54 is a pure-Go implementation of Lua 5.4 intended for embedding and
CLI use. Security-relevant areas include:

- **Untrusted Lua code execution.** Lua scripts (and compiled bytecode chunks)
  may be supplied by untrusted sources. The VM, bytecode reader/validator,
  pattern engine, and UTF-8 handling must not panic, loop unboundedly, read
  out of bounds, or allocate without bound on malicious input.
- **Resource limits.** Optional restricted mode can bound instructions,
  execution time (via `context.Context`), stack/frame depth, coroutine count,
  Lua-managed memory, string length, table capacity, parse depth, pattern
  complexity, and chunk size. See ADR-0010.
- **Not a sandbox by itself.** Disabling some libraries does **not** make
  golua54 a complete sandbox. Strict isolation requires a separate process
  and OS-level protections. Lua-managed memory is not a hard Go-process
  memory limit.
- **C extension loading** is an explicit boundary: it always returns a clear
  error and is never emulated.

## Capability trimming and restricted mode (SEC-003)

`lua.WithCapabilities` activates an opt-in capability surface (default
compatibility mode pays nothing — without the option every gate is idle):

- **Library trimming** — `io`, `os`, `debug`, `package` can be disabled
  wholesale (`DisabledLibs`). A disabled library's global becomes a stub
  table whose every field access raises `capability disabled: <lib>`;
  disabling `package` also trims the `require` global (require is
  package-owned).
- **Function trimming** — individual entries (`DisabledFuncs`, qualified
  `"<lib>.<function>"`, e.g. `"_G.dofile"`) raise
  `capability disabled: <lib>.<function>` before the operation runs.
- **Process spawning** — `os.execute` / `io.popen` are OFF by default
  under the surface (ADR-0010's default posture); `AllowProcessSpawn`
  opts back in.
- **Environment reads** — `DisableEnvRead` trims `os.getenv`.
- **Path jail** — `FileRoots` restricts every host-path-taking operation
  (`io.open`, `io.lines`, `io.input`, `io.output`, `os.remove`,
  `os.rename`, `dofile`, `loadfile`, `require`'s file arm) to the
  configured roots. Rejection uses the fixed message
  `file access outside capability roots` — the requested path is never
  echoed. Relative paths resolve against the process cwd; unresolvable
  paths fail closed. Registered exemptions: `io.tmpfile` / `os.tmpname`
  (OS-managed temp objects) and the `loadfile`/`dofile` stdin arm.

The CLI ships a `--sandbox` flag installing a curated strict posture
(closed io/os/debug/package, trimmed FS entries, process/env gates off,
budgets per `cmd/lua/sandbox.go`). The usage block stays verbatim
official, so `--sandbox` is documented here rather than in `lua -h`; any
other `--xxx` argument keeps the official unrecognized-option rejection.

A runnable walkthrough lives in `examples/sandbox` (`go run
./examples/sandbox`); the full matrix, message registry, and exemption
list are in [docs/compatibility/security.md](docs/compatibility/security.md).

**Boundary.** These are in-process defenses, not isolation: disabling
libraries is not a complete sandbox, budgets bound Lua-managed work but
not the Go process, and Go natives / the host API are outside this
surface. Strict isolation = a separate process + OS-level protections.

## Reporting a vulnerability

Please do not open public issues for security vulnerabilities. Instead,
contact the maintainers privately (see repository owners) with:

- description and impact,
- reproduction script / bytecode / corpus seed,
- affected versions/commits,
- any known mitigations.

We will acknowledge reports, publish fixes with regression tests and corpus
entries, and credit reporters when desired.

## Fuzzing

Fuzz targets (`tests/fuzz/`) align item-by-item with the surfaces
below (FZ-001, 2026-12-19):

- Lexer — `FuzzLexer` (source-level numeral literals ride the same
  surface);
- Parser — `FuzzParser`;
- Numeric parser — `FuzzNumeric` (string→number conversion, the
  `tonumber` machinery; numeral literals themselves are lexed, covered
  by `FuzzLexer`);
- Bytecode decoder/validator — `FuzzChunkLoad` (load path only; the
  decoded chunk is never executed);
- Compiler — `FuzzCompiler` (source→bytecode pipeline + dump
  determinism);
- Pattern engine — `FuzzPattern` (find/match/gmatch/gsub under the
  SEC-002 matcher-step budget);
- Pack/unpack — `FuzzPack` (`string.pack`/`packsize`/`unpack`
  grammar);
- UTF-8 — `FuzzUTF8` (len/offset/codes/char);
- Tables — `FuzzTable`;
- VM with resource budgets — `FuzzBudget` (SEC-002 ceilings).

Every target runs its versioned seed corpus in the normal test job
(`go test ./...`); scheduled sweeps run each target for a fixed
duration (`.github/workflows/fuzz.yml`, weekly; local short sweeps:
`make fuzz`). Findings are converted into regression corpus files
under `tests/fuzz`/`testdata` and tracked in `docs/TASKS.md`.