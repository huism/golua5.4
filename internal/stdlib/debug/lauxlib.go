package debuglib

// The lauxlib check/error helpers the debug library mirrors (STD-009), with
// the STD-007 A1 name channel shared with io/os: the official luaL_argerror
// (lauxlib.c:176-192) derives the function name from lua_getinfo(L, "n") — the
// A1 resolver seam (runtime.State.ArgName) answers that query. The debug
// functions are reached as fields of the global `debug` table, so a normal Lua
// call site resolves them to the BARE field name (probe: "bad argument #1 to
// 'getupvalue'"); the NULL arm takes the qualified "debug.<name>" fallback —
// the same rendering the official's pushglobalfuncname (lauxlib.c:79-100)
// produces for a library field. The method arm (arg-- / "on bad self") is kept
// for structural fidelity even though the debug library has no method-style C
// functions.

import (
	"fmt"

	"golua54/internal/runtime"
	"golua54/internal/table"
	"golua54/internal/value"
)

// stackArg reads argument arg (1-based, official C-API indexing relative to the
// function slot) — ok is false for a missing argument (the official's
// lua_type == LUA_TNONE channel). Callers read their arguments BEFORE pushing
// working values, so the GetTop() presence check stays the argument count.
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// raiseError raises with the official luaL_error decoration (lauxlib.c:
// 226-234): luaL_where(L, 1) + message. Where(1) from the native's C frame
// resolves the caller frame — a Lua caller decorates "src:line: ", a C caller
// leaves it bare.
func raiseError(L *runtime.State, msg string) error {
	return L.RaiseRunError(L.Where(1) + msg)
}

// argError mirrors luaL_argerror (lauxlib.c:176-192) with the name channel: the
// A1 seam for the method arm (arg-- / "on bad self"), the qualified-name
// fallback for the NULL arm.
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
// arm first (luaL_getmetafield), then the standard type name; a missing
// argument reads "no value". A light-userdata actual reads "light userdata".
func typeError(L *runtime.State, arg int, fallback, want string) error {
	v, ok := stackArg(L, arg)
	got := "no value"
	if ok {
		got = typeName(L, v)
	}
	return argError(L, arg, fallback, want+" expected, got "+got)
}

// typeName mirrors the typeerror "got X" rendering: the value's metatable
// __name when present (table/userdata/string), else the standard name
// (luaL_typename). A light userdata reads "light userdata" (the official's
// special message arm, lauxlib.c:200-201).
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

// checkAny mirrors luaL_checkany (lauxlib.c): a missing argument (LUA_TNONE)
// fails with "value expected"; nil is accepted.
func checkAny(L *runtime.State, arg int, fallback string) error {
	if _, ok := stackArg(L, arg); !ok {
		return argError(L, arg, fallback, "value expected")
	}
	return nil
}

// checkType mirrors luaL_checktype (lauxlib.c): the argument must be of the
// named kind. The debug library checks FUNCTION (upvalue closures, hook
// functions) and USERDATA (getuservalue/setuservalue).
func checkType(L *runtime.State, arg int, fallback string, kind value.Kind) error {
	v, ok := stackArg(L, arg)
	if !ok || v.Kind() != kind {
		return typeError(L, arg, fallback, kindName(kind))
	}
	return nil
}

// kindName renders the standard type name for a kind (the luaL_typename
// vocabulary used by checktype/typeerror).
func kindName(k value.Kind) string {
	switch k {
	case value.KindFunction:
		return "function"
	case value.KindUserdata:
		return "userdata"
	case value.KindTable:
		return "table"
	case value.KindString:
		return "string"
	case value.KindThread:
		return "thread"
	default:
		return value.TypeName(k)
	}
}

// checkString mirrors luaL_checkstring == luaL_checklstring(L, n, NULL): a
// string passes; a number coerces through NumberToString (and replaces the
// slot); anything else is "string expected, got X". (db_sethook's smask and
// db_getinfo's options ride this.)
func checkString(L *runtime.State, arg int, fallback string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", typeError(L, arg, fallback, "string")
	}
	return checkStringVal(L, arg, fallback, v)
}

func checkStringVal(L *runtime.State, arg int, fallback string, v value.Value) (string, error) {
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		s := value.NumberToString(v)
		L.Set(L.Ci().Func+arg, L.NewString(s))
		return s, nil
	default:
		return "", typeError(L, arg, fallback, "string")
	}
}

// optString mirrors luaL_optstring (lauxlib.c:417-421): a missing or nil
// argument takes the default; otherwise checkString. (db_getinfo's options
// default to "flnSrtu".)
func optString(L *runtime.State, arg int, def, fallback string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fallback)
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445-453): integers pass,
// floats need an exact integral representation, numeric strings coerce. The
// level / nvar / upvalue-index arguments ride this.
func checkInteger(L *runtime.State, arg int, fallback string) (int, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fallback, "number")
	}
	return checkIntegerVal(L, arg, fallback, v)
}

func checkIntegerVal(L *runtime.State, arg int, fallback string, v value.Value) (int, error) {
	switch v.Kind() {
	case value.KindInt:
		return int(v.Int()), nil
	case value.KindFloat:
		if i, ok := v.ToInt(value.F2Ieq); ok {
			return int(i), nil
		}
		return 0, argError(L, arg, fallback, "number has no integer representation")
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, typeError(L, arg, fallback, "number")
		}
		return checkIntegerVal(L, arg, fallback, nv)
	default:
		return 0, typeError(L, arg, fallback, "number")
	}
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455-458): a missing or nil
// argument takes the default; otherwise checkInteger. (db_getuservalue's n and
// db_traceback's level ride this.)
func optInteger(L *runtime.State, arg int, def int, fallback string) (int, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fallback)
}

// isFunction reports whether argument arg is a function (lua_isfunction).
func isFunction(L *runtime.State, arg int) bool {
	v, ok := stackArg(L, arg)
	if !ok {
		return false
	}
	_, isFunc := runtime.AsFunction(v)
	return isFunc
}

// isNoneOrNil mirrors lua_isnoneornil (lapi.c): true for a missing argument or
// an explicit nil. (db_sethook's "no hook?" arm, db_traceback's nil msg.)
func isNoneOrNil(L *runtime.State, arg int) bool {
	v, ok := stackArg(L, arg)
	return !ok || v.IsNil()
}

// pushfail mirrors luaL_pushfail (lauxlib.h:164-166 == lua_pushnil): the
// failure value the debug library pushes for a miss (no metatable, level out
// of range, absent upvalue). Returns the push error.
func pushfail(L *runtime.State) error {
	return L.Push(value.Nil())
}
