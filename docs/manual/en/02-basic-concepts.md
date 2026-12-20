# 02 — Basic Concepts

> English translation of the Chinese original: [../02-basic-concepts.md](../02-basic-concepts.md).

> Corresponds to part 2 "2 – Basic Concepts" (§2.1–2.6) of the official
> Lua 5.4 manual. Sources (extracted 2026-12-20): ADR-0002/0003/0004/0005/0008/0012,
> the export surface of the `lua` package (lua/*.go), internal/gc,
> internal/stdlib/base/collectgarbage.go,
> internal/stdlib/string/metamethods.go,
> [gc-memory.md](../../compatibility/gc-memory.md). The official manual is
> authoritative for language semantics; this chapter records the golua54
> implementation surface and points to registered divergences.

## 2.1 Values and Types

The eight official types: `nil`, `boolean`, `number`, `string`, `table`,
`function`, `userdata`, `thread`; `number` has two representations,
integer and float (in 5.4 these are distinct type subdivisions; see
official §3.4.3 and Chapter 03 of this manual for the mixed-arithmetic
rules).

**golua54 implementation surface**:

- `Value` is an explicit tagged structure (no unsafe): nil / bool / int64 /
  float64 / \*Object — see
  [ADR-0002](../../adr/ADR-0002-value-representation.md). Integers and
  floats are different kinds; `IsInteger` distinguishes them exactly.
- The type-name table matches the official `lua_type` names ("nil"
  "boolean" "number" "string" "table" "function" "userdata" "thread"); see
  [api/values.md](../../api/en/values.md) for Type/TypeName and the full
  conversion table.
- `Table` is an array+hash hybrid implementation; the Go map is only a
  component ([ADR-0003](../../adr/ADR-0003-table-implementation.md)).
- Go interop: constructors `Nil()/Bool()/Int()/Float()/Str()`; readers
  `v.Int()/Float()/Str()/Bool()/Userdata()`; the check family
  `CheckInteger/CheckNumber/CheckString` (official luaL_check\* naming
  convention; on failure they return an error rather than panicking —
  api/values.md).
- Numeric semantics details (integer division `//`, bitwise operators,
  string coercion, integer/float mixing) → Chapter 03 §3.4; the feature
  status surface follows [language.md](../../compatibility/language.md);
  corpus p10 (numeric semantics) is pinned by differential testing.

## 2.2 Environments and the Global Environment

Official semantics (manual §2.2 is authoritative): every function carries
an `_ENV` upvalue; the global environment is an ordinary table (`_G`);
loading a chunk can specify its environment.

**golua54 implementation surface**: `_ENV` is supported by the compiler
(internal/compiler); `require` is registered in the global table
(mirroring the official loadlib.c:752-754 convention —
internal/stdlib/package/package.go); construction of the CLI `arg` table
mirrors lua.c:180-190 (cmd/lua/main.go `createargtable`). The per-item
status surface of environment-related features follows language.md.

## 2.3 Error Handling

Official semantics (manual §2.3 is authoritative): error values can be of
any type; `error` raises; `pcall`/`xpcall` provide protected-call
boundaries, with the message handler adding information.

**golua54 implementation surface**
([ADR-0008](../../adr/ADR-0008-error-handling.md)):

- Lua error values + protected-call boundaries are the primary semantics;
  panic/recover is not used for the whole error semantics — a Go panic is
  only caught and converted at a protected boundary.
- Error mapping on the Go side: `*lua.Error` / `*lua.OpError` /
  `*lua.TypeError` (lua/errors.go; see [api/errors.md](../../api/en/errors.md)
  for the error-channel and traceback conventions).
- The STD-001 family — `error`/`pcall`/`xpcall`/`warn`/`print`/`tostring`
  and others — is implemented (the base library registration table mirrors
  the lbaselib.c:506-530 order).
- `debug.traceback` convention → Chapter 06 §6.10.

## 2.4 Metatables and Metamethods

Full set of metamethod names in the official 5.4.9 source (27 of them,
extracted with `grep '"__' src/*.c *.h`, 2026-12-20): `__add __sub __mul
__mod __pow __unm __div __idiv` (arithmetic), `__band __bor __bxor __bnot
__shl __shr` (bitwise), `__concat __len __eq __lt __le`, `__index
__newindex __call __close __name __gc`, plus `__tostring __pairs
__metatable __mode`.

**golua54 implementation surface** (verified portion):

- String-type metatable: the eight arithmetic metamethods
  (internal/stdlib/string/metamethods.go, mirroring
  lstrlib.c:1851-1863; the standard build does not define `LUA_NOCVTS2N`,
  so string→number coercion is in effect — `"10" + 5 == 15` is pinned by a
  probe) + `__index` → string library.
- File-object metamethods: `__index`/`__gc`/`__close`/`__tostring` (io
  library, mirroring the official liolib.c file metatable).
- `__close`: to-be-closed variables (`<close>`) are implemented — corpus
  p09 (const·close) is pinned by differential testing.
- Implementation status and registered divergences of the remaining
  metamethods → the «Registered divergence index» of
  [language.md](../../compatibility/language.md) (DOC-002 reviewed it line
  by line with evidence attached).

## 2.5 Garbage Collection

Official dual modes: incremental and generational (§2.5.1/§2.5.2); GC
metamethod `__gc` (§2.5.3); weak tables (§2.5.4).

**golua54 implementation surface**
([ADR-0004](../../adr/ADR-0004-gc-strategy.md) +
[ADR-0012](../../adr/ADR-0012-gc-billing-caliber.md)):

- Model: Lua-level reachability tracking + mark/sweep; the Go GC handles
  physical reclamation.
- Incremental engine: GC-001 (object headers + allocation bookkeeping +
  allgc chain + Root set + stop-the-world atomic mark/sweep) and
  incremental cycles (mirroring the lgc.c step granularity).
- Generational engine: GC-004 implemented — age bits
  (G_NEW/G_SURVIVAL/G_OLD0/G_OLD1/G_OLD/G_TOUCHED1/G_TOUCHED2) + write
  barrier + entergen/enterinc/changemode (mirroring lgc.c:1333-1373); mode
  switching is pinned by probe cg05b (generational↔incremental alternation
  matches the official reference implementation's behavior).
- `collectgarbage`: GC-003 — luaB_collectgarbage (mirroring
  lbaselib.c:199-251) + lua_gc mirror (all 10 options; the
  "generational"/"incremental" mode strings —
  internal/stdlib/base/collectgarbage.go).
- Finalizers: GC-006 — verification of the `__gc` finalizable-object set +
  finobj/tobefnz chains.
- Weak tables: GC-005 — weak key/value/both + kpair/kepair (ephemeron)
  semantics + the setmetatable weak-mode path (verified against ltm.c).
- Accounting convention of `collectgarbage("count")`: ADR-0012 +
  [gc-memory.md](../../compatibility/gc-memory.md) (registered as
  TD-005/KI-017).

## 2.6 Coroutines

Official library surface (lcorolib.c baseline, 8 functions):
`coroutine.create`, `coroutine.resume`, `coroutine.yield`,
`coroutine.status`, `coroutine.wrap`, `coroutine.isyieldable`,
`coroutine.close`, `coroutine.running`.

**golua54 implementation surface**:

- Model: explicit VM state suspend/resume
  ([ADR-0005](../../adr/ADR-0005-coroutine-model.md)); coroutine handles
  and the main thread belong to one State group (for lifecycle and GC
  group semantics see `lua/doc.go` «Lifecycle»).
- Library surface: the full set of 8 functions registered
  (internal/stdlib/coroutine/library.go, mirroring the official
  registration order).
- Go embedding: `CreateThread/Resume/Yield/IsYieldable/CloseThread`
  (lua/coroutine.go); yield across a Go boundary = the GoFunc contract
  ([api/calling.md](../../api/en/calling.md)).
- The coroutine comparison surface against the official C API →
  [embedding.md](../../compatibility/embedding.md) «Userdata / Registry /
  Coroutines / Hook».