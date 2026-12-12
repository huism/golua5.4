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

Fuzz targets exist for the Lexer, Parser, numeric parser, bytecode
decoder/validator, compiler, pattern engine, pack/unpack, UTF-8, tables, and
the VM (with resource budgets). Findings are converted into regression corpus
files under `tests/fuzz`/`testdata` and tracked in `docs/TASKS.md`.