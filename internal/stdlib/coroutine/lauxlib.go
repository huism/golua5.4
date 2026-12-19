package coroutine

// The lauxlib check/error helpers the coroutine library mirrors, with the
// STD-007 A1 name channel shared with io/os/debug: the official luaL_argerror
// (lauxlib.c:176-192) derives the function name from lua_getinfo(L, "n") —
// the A1 resolver seam (runtime.State.ArgName) answers that query from the C
// function's own frame. The coroutine functions are reached as fields of the
// global `coroutine` table, so a normal Lua call site resolves them to the
// BARE field name (probes cor_probe/cor4/cor5/cor8/cor9: "bad argument #1 to
// 'resume'", a local alias reports the alias name 'r' — luaF_getlocalname,
// lfunc.c:283-292 — and a method call takes the arg-- / "on bad self" arm);
// the NULL arm takes the qualified "coroutine.<name>" fallback — the same
// rendering the official's pushglobalfuncname (lauxlib.c:79-100) produces for
// a module field found through package.loaded (probe w6's pcall-boundary
// shape).

import (
	"fmt"

	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
)

// stackArg reads argument arg (1-based, official C-API indexing relative to
// the function slot) — ok is false for a missing argument (the official's
// lua_type == LUA_TNONE channel; getco's "no value" rendering, probe c10).
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// raiseError raises with the official luaL_error decoration (lauxlib.c:
// 226-234): luaL_where(L, 1) + message. Where(1) from the native's C frame
// resolves the caller frame — a Lua caller decorates "src:line: ", a C caller
// (the pcall boundary) leaves it bare (probes c04/cor13).
func raiseError(L *runtime.State, msg string) error {
	return L.RaiseRunError(L.Where(1) + msg)
}

// argError mirrors luaL_argerror (lauxlib.c:176-192) with the name channel:
// the A1 seam for the caller-resolved name and the method arm (arg-- /
// "calling '<name>' on bad self", lauxlib.c:183-188 — probe cor9), the
// qualified-name fallback for the NULL arm.
func argError(L *runtime.State, arg int, fallback, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'"
		if arg == 0 {
			return raiseError(L, fmt.Sprintf("calling '%s' on bad self (%s)", name, extra))
		}
	}
	if name == "" {
		name = fallback
	}
	return raiseError(L, fmt.Sprintf("bad argument #%d to '%s' (%s)", arg, name, extra))
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the metatable __name
// arm first (luaL_getmetafield — probe cor16: a table carrying __name="Weird"
// reads "thread expected, got Weird"), then the standard type name; a missing
// argument reads "no value".
func typeError(L *runtime.State, arg int, fallback, want string) error {
	v, ok := stackArg(L, arg)
	got := "no value"
	if ok {
		got = typeName(L, v)
	}
	return argError(L, arg, fallback, want+" expected, got "+got)
}

// typeName mirrors the typeerror "got X" rendering (lauxlib.c:194-205,
// official order): the value's metatable __name when a string (table,
// userdata, string — the luaL_getmetafield default arm), the light-userdata
// special case (lauxlib.c:200-201), else the standard name (luaL_typename).
func typeName(L *runtime.State, v value.Value) string {
	if v.Kind() == value.KindLightUserdata {
		return "light userdata"
	}
	var mt *table.Table
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			mt = t.Metatable()
		}
	case value.KindUserdata:
		mt = runtime.UserdataMetatable(v)
	case value.KindString:
		mt = L.StringMetatable()
	}
	if mt != nil {
		if nm := mt.Get(L.NewString("__name")); nm.IsString() {
			return nm.Str()
		}
	}
	return v.TypeName()
}
