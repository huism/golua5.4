# 05 — The Auxiliary Library
> English translation of the Chinese original: [../05-auxiliary-library.md](../05-auxiliary-library.md).

> Corresponds to Part 5, "5 – The Auxiliary Library", of the official Lua 5.4
> manual (the luaL_\* family; official §5.1 Functions and Types). golua54 has
> no single "auxiliary library package" — the equivalents of the official
> luaL_\* categories are spread across files of the `lua` package and internal
> seams; this chapter maps the official categories onto their Go equivalent
> surfaces and states the boundary explicitly where no equivalent exists. The
> item-by-item registry of official non-public/differently-named surfaces is in
> [embedding.md](../../compatibility/embedding.md) «Registry of non-public
> surfaces»; this chapter does not list them item by item.
> Basis (extracted 2026-12-20): the export surfaces of lua/{library,ref,value,
> userdata,load,errors,api}.go,
> [ADR-0006](../../adr/ADR-0006-embedding-api.md), and the five guides in
> [docs/api/](../../api/README.md).

## 5.1 Opening Libraries (official luaL_openlibs / luaL_requiref)

- golua54: `OpenLibs(names ...string) error` (lua/library.go:287),
  `OpenBaseLibs() error` (:366) — mirrors the official luaL_openlibs
  (linit.c:57, the ten-library loadedlibs table and registration order);
  semantics pinned: TestOpenLibsFull/TestOpenLibsOfficialOrder/TestOpenLibsSubset/
  TestOpenLibsUnknownName/TestOpenLibsTwice (library_test.go).
- The ten library names (official LUA\_\*LIBNAME, compared against the linit.c
  loadedlibs table): `base`, `package`, `coroutine`, `table`, `io`, `os`,
  `string`, `math`, `utf8`, `debug` — the function surface of each library is
  in Chapter 06.
- The require mechanism and the package surface → Chapter 06 §6.3.

## 5.2 Global and Field Access (official lua_getglobal/setglobal, luaL_getmetafield family)

- `Gets(name string) (Value, error)` / `Sets(name string, v Value)
  error` (library.go:72/94) — the official getglobal/setglobal convention plus
  metamethod semantics (calling.md «Global metamethod convention»; the raise
  convention and the metamethod golden are pinned).
- `GetMetatable(v Value) Value` / `SetMetatable(v Value, mt Value)
  error` (userdata.go:48/94).
- Table-access seam: the metamethod-aware `GetIndexed`/`SetIndexed` (mirrors
  the official lua_geti/lua_seti, lapi.c:695-709/877-893; library.go
  `tableAccess` — wrapped in protectedCall; the convention where a metamethod
  raise unwinds the frame to the protected boundary matches the official
  longjmp).

## 5.3 Registration (official lua_register / luaL_setfuncs / luaL_register)

- `Register(name string, fn GoFunc) error` (library.go:187) — the registration
  naming and overwrite conventions are pinned (TestRegisterNaming/
  TestRegisterOverwrite).
- `NewFunction(fn GoFunc) (Value, error)` (library.go:210) — turns a GoFunc
  into a value (contract: see calling.md).

## 5.4 Argument Validation (official luaL_check\* / luaL_argcheck family)

- `CheckInteger` / `CheckNumber` / `CheckString` (api.go:257/288/
  321) — the official luaL_checkinteger/checknumber/checkstring semantics;
  failures return an error (error shape `*TypeError`, errors.go:42; pinned by
  TestTypeErrorShape).
- The vocabulary and boundary-value conventions (NaN/Infinity/large
  integers/NUL/negative indices) →
  [values.md](../../api/en/values.md) «Check\* family»; pinned by
  TestCheckNaNAndInfinity/TestCheckNegativeIndex.

## 5.5 References and Registry (official luaL_ref / luaL_unref)

- `Ref(v Value) (RegistryRef, error)` (ref.go:68),
  `Unref(ref RegistryRef) error` (:119), `GetRef(ref) Value`
  (:142), `Registry() Value` (:39).

## 5.6 Loading and Execution (official luaL_loadfile / luaL_loadstring / luaL_dofile family)

- Loading: `LoadString` / `LoadFile` / `LoadReader(r, chunkname,
  mode)` (load.go:31-65).
- Execution: `DoString(src) error` / `DoFile(filename) error`
  (execute.go:115/132); calls with protection semantics via `PCall`/`Call`
  (execute.go:66/43).
- Bytecode mode (text/precompiled chunks) and luac artifact interop →
  Chapter 07, [ADR-0007](../../adr/ADR-0007-bytecode-format.md).

## 5.7 Errors and Diagnostics (official luaL_error / luaL_traceback family)

- Raising inside a GoFunc: return an error, or convert through the panic
  boundary (ADR-0008) — for the error-channel mapping see
  [errors.md](../../api/en/errors.md).
- Error types: `*Error` (Lua error value + cause chain, `Unwrap` unwraps
  through), `*OpError`, `*TypeError`, `ErrStateClosed` (errors.go).
- Traceback convention: the debug library (Chapter 06 §6.10) + errors.md.

## 5.8 Items Without Equivalents (Registered Boundaries)

- **luaL_Buffer (string buffers)**: Go strings are immutable and GC-managed,
  so there is no buffer-API counterpart; string assembly on the host side is
  done with Go semantics.
- **The string-pointer family (the lua_tolstring temporary-pointer
  convention)**: no Go counterpart; go through `Value.Str()` (Chapter 04
  §4.1).
- **The C dynamic-library surface (the official loadlib dlopen/LoadLibrary
  paths)**: a hard boundary — `package.loadlib` returns an explicit error and
  never fakes success (Chapter 01 §1.3; Chapter 06 §6.3;
  [package.md](../../compatibility/package.md)).
- For the equivalent/registered status of the remaining official auxiliary
  surfaces (constructor helpers, the where family, etc.),
  [embedding.md](../../compatibility/embedding.md) «Registry of non-public
  surfaces» is authoritative.