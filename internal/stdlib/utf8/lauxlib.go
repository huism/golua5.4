package utf8

// The lauxlib.c argument/error mirrors shared by the utf8 library natives
// (STD-005). These reproduce the official luaL_error / luaL_argerror /
// luaL_typeerror / luaL_checklstring / luaL_checkinteger / luaL_optinteger /
// lua_toboolean message construction and lutf8lib.c's u_posrelat, so the
// natives report argument errors with exactly the official wording and the
// official two-channel decoration rule (verified against the reference on
// 2026-12-16, /tmp/std005p u08; call-site arms re-verified 2026-12-20,
// VM-010): a Lua caller frame yields the "file:line: " prefix (luaL_where(L,1),
// lauxlib.c:235-243) plus the call-site name (the STD-007 resolver — equal to
// the registered name for direct utf8.X calls); any other caller — a C
// boundary, the bare-state test harness, or a failed-name chain — yields the
// undecorated "utf8.<name>" package.loaded-scan fallback shape. The string,
// table and math libraries carry identical mirrors; they are factored here so
// the natives share one verified implementation.

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ---- lauxlib.c mirrors (error construction) ----

// libError mirrors luaL_error (lauxlib.c:235-243): luaL_where(L, 1) — the
// "file:line: " prefix from the immediate caller frame (empty for a C frame
// or no frame) — plus the formatted message, raised as the Lua error value.
func libError(L *runtime.State, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return L.Raise(L.NewString(L.Where(1) + msg))
}

// funcName is the NULL-arm name fallback (argError consults the STD-007
// resolver first — see the package doc): a present-but-unnamed Lua caller
// frame (the funcnamefromcode chain failed — the KI-028(6) residual topology)
// traces to the bare registered name; any other caller takes the
// package.loaded-scan fallback shape "utf8.<name>".
// The official C-boundary name comes from pushglobalfuncname/findfield
// (lauxlib.c:52-98): a scan of package.loaded comparing function values with
// lua_rawequal, joining "module.field". Every utf8 function is a distinct
// value under exactly one field, so the scan is deterministic "utf8.<name>" —
// unlike math.atan/math.atan2, which share one C function under two names
// (the official's process-nondeterministic winner, KI-028).
//
// The registered name "?" marks an unnamed closure the scan cannot find (the
// codes iterator): the official falls back to the bare "?" (lauxlib.c:186-188)
// with NO package prefix. From a Lua frame the official instead reports the
// call-site name (funcnamefromcode) — reproduced since VM-010: the resolver
// names the binding (err1 (D) segment pins 'it2', 2026-12-20); the bare "?"
// arm stays for the C boundary (n09 pin).
func funcName(L *runtime.State, registered string) string {
	if registered == "?" {
		return "?" // unnamed closure: the package.loaded scan fails (lauxlib.c:186-188)
	}
	if L.Where(1) != "" {
		return registered
	}
	return "utf8." + registered
}

// argError mirrors luaL_argerror (lauxlib.c:176-192) with the full name
// channel: the STD-007 seam (L.ArgName) for the method arm (arg-- /
// "on bad self"), the package.loaded-scan fallback (funcName) for the
// NULL arm. Raised through libError.
func argError(L *runtime.State, arg int, fname, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'" (lauxlib.c:185)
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
// The official __name-metamethod arm and light-userdata special case have no
// utf8-reachable input (the library only accepts strings/numbers/booleans);
// the standard type name is used.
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

// ---- lauxlib.c mirrors (argument checks) ----

// checkString mirrors luaL_checklstring / luaL_checkstring (lauxlib.c:493-498
// -> lua_tolstring + tag_error LUA_TSTRING): strings pass; numbers convert
// through value.NumberToString and REPLACE the stack slot (the official
// lua_tolstring pollutes the number into a string — unobservable from Lua,
// ported for fidelity; probed: utf8.len(42) -> 2, utf8.codes(42.5) iterates
// "42.5"); anything else is "string expected, got X".
func checkString(L *runtime.State, arg int, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return "", typeError(L, arg, fname, "string", "no value")
	}
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		s := value.NumberToString(v)
		L.Set(L.Ci().Func+arg, L.NewString(s)) // lua_tolstring slot replacement
		return s, nil
	default:
		// The official tag_error -> luaL_typeerror channel is __name-aware
		// (lauxlib.c:194-205; CONF-001/B2).
		return "", typeError(L, arg, fname, "string", runtime.TypeArgName(L, v))
	}
}

// toIntegerValue mirrors the tointeger macro (lvm.h) / luaV_tointegerns: an
// integer passes; a float or string goes through the exact-integral path
// (F2Ieq). Non-numeric values fail — iter_aux uses this through lua_tointeger
// semantics (a failed conversion reads 0, restarting the iteration).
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

// isNumberValue mirrors lua_isnumber (lapi.c), which coerces strings through
// the full-consumption str2num parse.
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

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445): tointeger coercion,
// else interror — lua_isnumber → "number has no integer representation"
// (probed: char(65.5), len("abc", 1.5)), otherwise tag_error "number
// expected, got X" (probed: char("x"), char(true), len("abc", nil, "x")).
// A missing argument reads "no value" (probed: utf8.offset("abc")).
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
	// (lauxlib.c:194-205; CONF-001/B2).
	return 0, typeError(L, arg, fname, "number", runtime.TypeArgName(L, v))
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455): missing or nil → the
// default; otherwise checkInteger.
func optInteger(L *runtime.State, arg int, def int64, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fname)
}

// toBoolean mirrors lua_toboolean (lapi.c): false only for a missing argument
// (LUA_TNONE) or false/nil — every other value (0, "", a string) is true.
func toBoolean(L *runtime.State, arg int) bool {
	v, ok := stackArg(L, arg)
	return ok && v.IsTrue()
}

// ---- lutf8lib.c position helper ----

// posRelat mirrors u_posrelat (lutf8lib.c:47-51, "from strlib" but NOT
// lstrlib's posrelat — the clip differs): non-negative passes through; a
// negative whose magnitude exceeds the length clips to 0 (NOT 1), so the
// caller's bounds check rejects it — probed: utf8.len("abc", 0) and
// utf8.len("abc", -10) both raise "initial position out of bounds", while
// string.sub's posrelat would clip to 1. The unsigned subtraction mirrors
// the official's 0u - (size_t)pos (mininteger-safe).
func posRelat(pos, length int64) int64 {
	if pos >= 0 {
		return pos
	}
	if uint64(0)-uint64(pos) > uint64(length) {
		return 0
	}
	return length + pos + 1
}
