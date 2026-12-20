package mathlib

// The lauxlib.c argument/error mirrors shared by the math library natives and
// the RNG engine (STD-004). These reproduce the official luaL_error /
// luaL_argerror / luaL_typeerror / luaL_checknumber / luaL_checkinteger /
// luaL_opt* message construction and the lvm.h tonumber/tointeger coercion
// macros, so the natives and rand.go report argument errors with exactly the
// official wording and the official two-channel decoration rule (a Lua caller
// frame yields "file:line: " + the call-site name the STD-007 resolver
// derives — equal to the registered name for direct calls; any other caller —
// a C boundary, the bare-state test harness, or a failed-name chain — yields
// the undecorated "math.<name>" package.loaded-scan fallback shape). The
// string and table libraries carry identical mirrors; they are factored here
// so the RNG engine (rand.go) and the natives (library.go) share one verified
// implementation.

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ---- lauxlib.c mirrors (error construction) ----

// libError mirrors luaL_error (lauxlib.c:235-243): the where(1) "file:line: "
// prefix from the immediate caller frame plus the message, raised as the Lua
// error value. A C or absent caller frame yields the bare message.
func libError(L *runtime.State, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return L.Raise(L.NewString(L.Where(1) + msg))
}

// funcName is the NULL-arm name fallback (argError consults the STD-007
// resolver first — see the package doc): a present-but-unnamed Lua caller
// frame (the funcnamefromcode chain failed — the KI-028(6) residual topology)
// traces to the bare registered name; any other caller takes the
// package.loaded-scan fallback shape "math.<name>".
func funcName(L *runtime.State, registered string) string {
	if L.Where(1) != "" {
		return registered
	}
	return "math." + registered
}

// argError mirrors luaL_argerror (lauxlib.c:176-191) with the full name
// channel: the STD-007 seam (L.ArgName) for the method arm (arg-- /
// "on bad self"), the package.loaded-scan fallback (funcName) for the
// NULL arm. Raised through libError.
func argError(L *runtime.State, arg int, fname, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'" (lauxlib.c:182)
		if arg == 0 {
			return libError(L, "calling '%s' on bad self (%s)", name, extra)
		}
	}
	if name == "" {
		name = funcName(L, fname)
	}
	return libError(L, "bad argument #%d to '%s' (%s)", arg, name, extra)
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the "%s expected, got
// %s" body inside the argerror shape. A missing argument reads "no value".
func typeError(L *runtime.State, arg int, fname, want, got string) error {
	return argError(L, arg, fname, want+" expected, got "+got)
}

// stackArg reads argument #arg (1-based, frame-relative) and reports whether it
// exists. A missing argument is the official LUA_TNONE: callers render it as
// "no value" rather than reading a stale slot.
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// checkAny mirrors luaL_checkany (lauxlib.c:399): it errors only when the
// argument is missing (LUA_TNONE); an explicit nil is a value and passes.
func checkAny(L *runtime.State, arg int, fname string) error {
	if _, ok := stackArg(L, arg); !ok {
		return argError(L, arg, fname, "value expected")
	}
	return nil
}

// ---- lauxlib.c mirrors (argument checks) ----

// toNumberValue mirrors the tonumber macro (lvm.h:51) / luaV_tonumber_: an
// integer casts, a float passes, a string parses full-string (luaO_str2num);
// anything else is not a number.
func toNumberValue(v value.Value) (float64, bool) {
	switch v.Kind() {
	case value.KindInt:
		return float64(v.Int()), true
	case value.KindFloat:
		return v.Float(), true
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, false
		}
		if nv.Kind() == value.KindInt {
			return float64(nv.Int()), true
		}
		return nv.Float(), true
	default:
		return 0, false
	}
}

// toIntegerValue mirrors the tointeger macro (lvm.h:62) / luaV_tointeger: an
// integer passes; a float or string goes through luaV_tointegerns with
// LUA_FLOORN2I (F2Ieq — exact integral values only, after floor).
func toIntegerValue(v value.Value) (int64, bool) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), true
	case value.KindFloat:
		return value.FltToInt(v.Float(), value.F2Ieq)
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, false
		}
		if nv.Kind() == value.KindInt {
			return nv.Int(), true
		}
		return value.FltToInt(nv.Float(), value.F2Ieq)
	default:
		return 0, false
	}
}

// isNumberValue mirrors lua_isnumber (lapi.c:309), which coerces strings.
func isNumberValue(v value.Value) bool {
	switch v.Kind() {
	case value.KindInt, value.KindFloat:
		return true
	case value.KindString:
		_, ok := value.Str2Num(v.Str())
		return ok
	default:
		return false
	}
}

// checkNumber mirrors luaL_checknumber (lauxlib.c:423): tonumber coercion, else
// tag_error "number expected, got X".
func checkNumber(L *runtime.State, arg int, fname string) (float64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number", "no value")
	}
	if n, ok2 := toNumberValue(v); ok2 {
		return n, nil
	}
	// The official tag_error -> luaL_typeerror channel is __name-aware
	// (lauxlib.c:194-205): a FILE* argument reads "FILE*", not "userdata"
	// (errors.lua:245, CONF-001/B2).
	return 0, typeError(L, arg, fname, "number", runtime.TypeArgName(L, v))
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445): tointeger coercion,
// else interror (lauxlib.c:437) — lua_isnumber → "number has no integer
// representation", otherwise tag_error "number expected, got X".
func checkInteger(L *runtime.State, arg int, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number", "no value")
	}
	if n, ok2 := toIntegerValue(v); ok2 {
		return n, nil
	}
	if isNumberValue(v) {
		return 0, argError(L, arg, fname, "number has no integer representation")
	}
	// The official tag_error -> luaL_typeerror channel is __name-aware
	// (lauxlib.c:194-205): a FILE* argument reads "FILE*", not "userdata"
	// (errors.lua:245, CONF-001/B2).
	return 0, typeError(L, arg, fname, "number", runtime.TypeArgName(L, v))
}

// optNumber mirrors luaL_optnumber (lauxlib.c:432): none or nil → the default.
func optNumber(L *runtime.State, arg int, def float64, fname string) (float64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkNumber(L, arg, fname)
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455): none or nil → the default.
func optInteger(L *runtime.State, arg int, def int64, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fname)
}

// pushNumInt mirrors pushnumint (lmathlib.c:86): lua_numbertointeger — push d
// as an integer when it is exact and in range, else as a float. golua54's
// value.FltToInt(F2Ieq) is the verified equivalent (floor + range check give the
// same accept/reject decision as the official's truncate-then-roundtrip).
func pushNumInt(L *runtime.State, d float64) error {
	if n, ok := value.FltToInt(d, value.F2Ieq); ok {
		return L.Push(value.Int(n))
	}
	return L.Push(value.Float(d))
}
