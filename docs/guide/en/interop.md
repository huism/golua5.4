# Go ↔ Lua Interop

## Values

The Lua ↔ Go boundary carries `lua.Value` — an explicit tagged value
(nil/bool/int64/float64/*Object; no unsafe; ADR-0002).

Constructing (Go → Lua):

```go
lua.Nil()
lua.Bool(true)
lua.Int(42)      // int64
lua.Float(3.14)  // float64
lua.Str("text")  // string
```

Reading and type checks (Lua → Go):

```go
v.Type()      // lua.Type constant; v.TypeName() gives the official type() string
v.Int()       // int64 (number→integer conversion follows Lua 5.4 rules)
v.Float()     // float64
v.Str()       // string
v.Bool()
v.Userdata()  // (any, bool) — the payload back
// type checks: v.IsNil() / IsBoolean() / IsInteger() / IsNumber() / IsString() /
//              IsTable() / IsFunction() / IsUserData() / IsThread() /
//              IsTrue() / IsFalse()
```

The State side offers the same vocabulary over the stack (`L.IsString(i)`
and friends, mirroring the official `lua_is*`) plus type queries
(`L.Type(i)`); stack API: `Push`/`Get`/`Set`/`Insert`/`Remove`/`Pop`/
`Top`/`SetTop`.

## Calling Go from Lua: native functions

```go
err := L.Register("double", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
	return []lua.Value{lua.Int(args[0].Int() * 2)}, nil
})
```

Signature (`GoFunc`): `func(s *lua.State, args ...lua.Value) ([]lua.Value, error)`
— arguments arrive as a `Value` slice; the returned slice becomes the Lua
return values; a non-nil error surfaces on the Lua side as a Lua error
(catchable by pcall).

`NewFunction(fn)` wraps a `GoFunc` into a first-class function Value
(storable in tables, returnable); `Register(name, fn)` writes it straight
into the globals.

## Calling Lua from Go

```go
result, err := L.Call("add", lua.Int(1), lua.Int(2)) // named function
result, err = L.PCall(chunk, lua.Int(1))              // function value (protected)
```

`Call`/`PCall` return `[]Value` — **all** return values; when the Lua side
needs to adjust the count, use `select("#", ...)` / `table.pack` (official
rules).

## Globals

```go
err := L.Sets("answer", lua.Int(42))
v, err := L.Gets("answer")
```

## Userdata: Go structs into Lua

```go
ud, err := L.NewUserdata(myStruct) // any Go value as payload
err = L.SetMetatable(ud, mt)       // mt is a table or function value
mt := L.GetMetatable(ud)
```

- Payload round-trip identity: `v.Userdata()` returns the same Go value
  (probes in examples/userdata).
- Metamethod rules (`__index`/`__gc` and friends): the manual's basic-
  concepts chapter; the file-object method family: manual §6.9.
- Keeping Lua values long-term: `L.Registry()` / `L.Ref(v)` /
  `L.GetRef(ref)` / `L.Unref(ref)` (registry rules; handle type
  `RegistryRef`).

## Tables (registered boundary)

The public surface **does not** expose table-field accessors
(`GetIndexed`/`SetIndexed` are internal seams). Registered rule: Lua
tables are operated on by Lua-side code; when the host must pass
structured data, wrap a Go struct in userdata. Surface-registration
details: docs/compatibility/embedding.md (Chinese).

## Where to go next

- `go run ./examples/native_function` — Register/NewFunction/multiple
  returns/varargs/error channel (self-verifying).
- `go run ./examples/userdata` — payload round-trip/metatable/identity/
  registration rejection (self-verifying).
- Reference docs: docs/api/values.md, docs/api/calling.md (English
  translations: docs/api/en/); the manual's basic-concepts chapter
  (English: docs/manual/en/02-basic-concepts.md).