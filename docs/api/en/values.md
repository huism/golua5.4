# Value Types and Go Conversion Rules

> English translation of the Chinese original: [../values.md](../values.md).

> Part 2 of the embedding API guide. Convention baseline: ADR-0006 R1
> items 2/7 (the curated Value wrapper + official conventions for the
> Is*/to* families); every conversion chain is pinned by Lua 5.4.9
> reference-build probes (2026-12-18). Runnable example:
> `examples/native_function`.

## Value Is a Curated Wrapper, Not an Embedded Type (R1 Item 2)

`lua.Value` does not expose internal types; reference types
(table/function/userdata/thread) stay opaque at the public layer — only
type checks and Check* validation take part. Host-side handles land with
API-002/003 (the userdata payload accessor, Registry References, coroutine
handles).

## The Type Enum = the Official LUA_T* Numbering

```go
TypeNone = -1  // LUA_TNONE: the type of a missing/invalid slot
TypeNil, TypeBoolean, TypeLightUserData, TypeNumber,
TypeString, TypeTable, TypeFunction, TypeUserData, TypeThread
```

- **Integers and floats are two internal kinds but both are `TypeNumber`
  publicly** (the official 5.4 integer/float subtype distinction is kept in
  the runtime; `Value.Int()`/`Value.Float()` convert along the official
  chains).
- `TypeName()` = the official lua_typename wording: int/float both render
  `"number"`; both userdata labels render `"userdata"` (ltm.h:69 — the
  "light userdata" spelling exists only on the error channel,
  lauxlib.c:199-201); `TypeNone` renders `"no value"`.

## Constructors

```go
lua.Nil() / lua.Bool(b) / lua.Int(int64) / lua.Float(float64) / lua.Str(string)
```

## Accessors = the Official lua_to* Chains (R1 Item 7, Including the Official Failure Defaults)

| Accessor | Official counterpart | Rule |
|---|---|---|
| `Int() int64` | lua_tointeger (lvm.h:62-65) | integers pass through; a float converts only if it is **exactly an integer value** (F2Ieq, LUA_FLOORN2I default); strings go through l_strton first; everything else (including floats without an integer representation, values beyond the int64 range) = **0** |
| `Float() float64` | lua_tonumber (lvm.h:48-50) | floats pass through (NaN/Inf preserved as-is); integers convert to float; numeric strings convert; everything else = **0** |
| `Str() string` | lua_tostring (cvt2str=ttisnumber, lvm.h:17) | strings pass through; numbers follow the official tostringbuff rules (integer decimal, float `%.14g` + the ".0" suffix rule); everything else = **""** (the official NULL arm) |
| `Bool() bool` | lua_toboolean (!l_isfalse) | only nil and false are false — **0, "" and NaN are all true** |
| `Userdata() (any, bool)` | lua_touserdata/getudatamem convention | hands back the Go payload stored by NewUserdata; a non-userdata or light userdata = `(nil, false)` |

## The Is* Families Keep the Per-Function Official Conventions (R1 Item 7)

- `IsNumber()`: **numeric strings count** (the l_strton arm of the tonumber
  macro, lapi.c:309-313 — `"42"` is true);
- `IsString()`: strings **and numbers** count (cvt2str = ttisnumber);
- `IsUserData()`: full + light count (lapi.c:322-325);
- the rest = tag equality (lua.h:384-391).

## Boundary-Value Conventions

- **Large integers**: `Int` is an int64 — an out-of-range float/string fails
  F2Ieq and becomes 0 (the official lua_tointegerx uses the same convention:
  conversion failure has a separate error channel; the public accessor
  mirrors the official **default value** rather than the error).
- **NUL strings**: a Go string carries its own length — embedded NUL bytes
  are preserved as-is (the pure-Go value layer has no concept of a C string
  terminator; the official lua_pushstring length convention is the same).
- **NaN/Inf**: `Float` round-trips as-is; `Int` is 0 for NaN (F2Ieq fails);
  comparison semantics follow the VM (NaN ~= NaN is the official
  invariant).
- **Error value types**: a Lua error object can be a string/table/thread —
  it is wrapped in `*lua.Error` preserving the original value
  (`Error.Value`); `Error()` renders a string object verbatim and reports
  the type name for other objects ("error object of type table"); see
  [errors.md](errors.md) for details.

## The Check* Validation Families (TypeError Host Form, R1 Item 3)

`CheckInteger/CheckNumber/CheckString(i)` validate a stack slot and
convert; on failure they return `*TypeError{Index, Msg}` — Msg is the
official message body verbatim (the lauxlib.c wording), with the
`"lua: index N: "` prefix replacing the official "bad argument #N to
'func'" wrapper (a host-level call has no C function context to name).