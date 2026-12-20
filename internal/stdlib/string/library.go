// Package string implements the Lua 5.4 string library (lstrlib.c) as a
// function-by-function port: len, sub, reverse, lower, upper, rep, byte,
// char, dump, find, match, gmatch, gsub, format, pack, packsize, unpack
// (STD-002 commits A-D; dump serializes through BC-002's luaU_dump
// mirror — BC-005).
//
// Pattern matching goes through internal/pattern — the verbatim port of the
// lstrlib.c pattern core. The Go regexp package is deliberately NOT used:
// Lua patterns are a different language and the observable behavior
// (captures, position captures, %b/%f, backreferences, the exact error
// vocabulary) must match the official engine (主提示词 §17: no Go-regexp
// stand-ins).
//
// Error decoration follows the official two-channel rule (ADR-0008):
//
//   - libError mirrors luaL_error (lauxlib.c): luaL_where(L, 1) + message +
//     lua_error. The "file:line: " prefix comes from the IMMEDIATE CALLER
//     frame; a C caller (e.g. pcall-direct) yields the bare message. L.Where
//     replicates the lua_getstack geometry exactly, so the goldens'
//     decorated/bare split (t04 "t04.lua:27: ..." vs t01 "bad argument #1 to
//     'string.char' ...") falls out of the same frame walk.
//   - argError mirrors luaL_argerror (lauxlib.c:176-191): "bad argument #N
//     to 'name' (extra)" through libError. The official reads the name from
//     lua_getinfo "n" (instruction tracing, funcnamefromcode) with a
//     package.loaded scan fallback (pushglobalfuncname) and a method
//     arg-- adjustment. The STD-007 seam (L.ArgName) resolves the
//     caller-frame name: a Lua caller yields the call-site name (field/
//     global/local/upvalue arms — equal to the registered name for direct
//     calls), the NULL arm falls back to funcName ("string."+registered —
//     the loaded-scan shape). VM-010 (2026-12-20) closed KI-028(1)(2): the
//     method arg-- index and from-Lua local aliases now match (n05/n06
//     battery; probe ("abc"):sub(1.5) → #1 'sub' both sides).
//
// Registered deviations of this increment (docs/KNOWN_ISSUES.md):
//
//   - (Closed 2026-12-20, VM-010) Method-call arg--: ("abc"):sub(1.5) once
//     reported #2 (no namewhat channel); the STD-007 seam reproduces the
//     official #1 (n06 battery; probe verified both sides).
//   - gsub table replacement uses a raw table Get (the official lua_gettable
//     would dispatch the replacement table's __index; a metamethod-aware get
//     is VM/runtime machinery the stdlib layer has no API for yet).
//   - tonum skips __tostring coercion for non-string operands (the official
//     lua_tolstring converts only numbers — cvt2str, lapi.c; probed: a table
//     with __tostring returning "5" still fails tonum, so the deviation is
//     faithful, not a gap).
//   - (Closed) The base library's argError once stayed bare while this
//     package was faithful — the base goldens (b01-b09) pinned the bare
//     shapes. Reconciled: base now consumes the STD-007 seam like every
//     other library (base/library.go argError).
package string

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- lauxlib.c mirrors (error construction) ----

// libError mirrors luaL_error (lauxlib.c:235-243): the where(1) "file:line: "
// prefix from the immediate caller frame plus the message, raised as the Lua
// error value. A C or absent caller frame yields the bare message (the
// goldens' pcall-direct shapes).
func libError(L *runtime.State, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return L.Raise(L.NewString(L.Where(1) + msg)) // GC-008
}

// funcName is the NULL-arm name fallback (argError consults the STD-007
// resolver first — see the package doc): a present-but-unnamed Lua caller
// frame (the funcnamefromcode chain failed — the KI-028(6) residual
// topology) traces to the bare registered name; anything else (C frame,
// pcall boundary, bare state) takes the package.loaded-scan fallback shape
// "string.<name>".
func funcName(L *runtime.State, registered string) string {
	if L.Where(1) != "" {
		return registered
	}
	return "string." + registered
}

// argError mirrors luaL_argerror (lauxlib.c:176-191) with the full name
// channel: the STD-007 seam (L.ArgName) resolves the caller-frame name —
// the "method" kind drives the official arg-- adjustment ("do not count
// 'self'", lauxlib.c:181-186) and an adjusted index of 0 becomes the
// distinct "calling '<name>' on bad self" message; the NULL arm (a C-frame
// caller chain, a tail call) takes the package.loaded-scan fallback
// (funcName). Raised through libError (the official where(1) decoration).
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

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the "%s expected,
// got %s" body inside the argerror shape. A missing argument reads "no
// value" (lua_typename(LUA_TNONE)).
func typeError(L *runtime.State, arg int, fname, want, got string) error {
	return argError(L, arg, fname, want+" expected, got "+got)
}

// stackArg reads argument #arg (1-based, frame-relative) and reports whether
// it exists. A missing argument is the official LUA_TNONE: callers render it
// as "no value" rather than reading a stale slot.
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// ---- lauxlib.c mirrors (argument checks) ----

// checkString mirrors luaL_checklstring (lauxlib.c:405-409 -> lua_tolstring
// + tag_error LUA_TSTRING): strings pass; numbers convert through
// value.NumberToString and REPLACE the stack slot (the official lua_tolstring
// pollutes the number into a string — unobservable from Lua, ported for
// fidelity); anything else is "string expected, got X".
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
		// lua_tolstring slot replacement — GC-008: the official cvt2str ->
		// luaO_tostring creation charges (lmem.c:212).
		L.Set(L.Ci().Func+arg, L.NewString(s))
		return s, nil
	default:
		// The official tag_error -> luaL_typeerror channel is __name-aware
		// (lauxlib.c:194-205; CONF-001/B2).
		return "", typeError(L, arg, fname, "string", runtime.TypeArgName(L, v))
	}
}

// optString mirrors luaL_optlstring (lauxlib.c:412-420): a missing or nil
// argument takes the default; otherwise checkString.
func optString(L *runtime.State, arg int, def, fname string) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkString(L, arg, fname)
}

// checkInteger mirrors luaL_checkinteger (lauxlib.c:445-452 -> interror):
// integers pass, floats need an exact integral value ("number has no integer
// representation"), numeric strings coerce through the full-consumption
// Str2Num (probed: string.sub("abc", "2") -> "bc"), anything else is
// "number expected, got X".
func checkInteger(L *runtime.State, arg int, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number", "no value")
	}
	return checkIntegerVal(L, arg, fname, v)
}

func checkIntegerVal(L *runtime.State, arg int, fname string, v value.Value) (int64, error) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), nil
	case value.KindFloat:
		if i, ok := v.ToInt(value.F2Ieq); ok {
			return i, nil
		}
		return 0, argError(L, arg, fname, "number has no integer representation")
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, typeError(L, arg, fname, "number", "string")
		}
		return checkIntegerVal(L, arg, fname, nv)
	default:
		// The official tag_error -> luaL_typeerror channel is __name-aware
		// (lauxlib.c:194-205; CONF-001/B2).
		return 0, typeError(L, arg, fname, "number", runtime.TypeArgName(L, v))
	}
}

// optInteger mirrors luaL_optinteger (lauxlib.c:455-458): a missing or nil
// argument takes the default; otherwise checkInteger.
func optInteger(L *runtime.State, arg int, def int64, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok || v.IsNil() {
		return def, nil
	}
	return checkInteger(L, arg, fname)
}

// toBoolean mirrors lua_toboolean for a stack argument: false for a missing
// argument (LUA_TNONE) or a false/nil value, true otherwise (find's plain
// flag, dump's strip flag).
func toBoolean(L *runtime.State, arg int) bool {
	v, ok := stackArg(L, arg)
	return ok && v.IsTrue()
}

// ---- lstrlib.c position helpers ----

// posrelatI mirrors lstrlib.c's posrelatI (the "translate a relative initial
// string position" helper): positive passes through, zero means 1, anything
// below -len clips to 1, otherwise len+pos+1 (the inverted comparison avoids
// the '-pos' overflow the C comment calls out). 1-based result.
func posrelatI(pos int64, length int) int {
	if pos > 0 {
		return int(pos)
	} else if pos == 0 {
		return 1
	} else if pos < -int64(length) {
		return 1 // clip to 1
	}
	return length + int(pos) + 1
}

// getendpos mirrors lstrlib.c's getendpos: the optional ending position with
// default def, clipped to [0, length] for negatives ("Negative means back
// from end: clip result to [0, len]"). The argument is read through
// optInteger, exactly as the C helper does.
func getendpos(L *runtime.State, arg int, def int64, length int, fname string) (int, error) {
	pos, err := optInteger(L, arg, def, fname)
	if err != nil {
		return 0, err
	}
	if pos > int64(length) {
		return length, nil
	} else if pos >= 0 {
		return int(pos), nil
	} else if pos < -int64(length) {
		return 0, nil
	}
	return length + int(pos) + 1, nil
}

// ---- luaopen_string (lstrlib.c:1868-1872) ----

// strlibRegs is the official strlib[] registration table (lstrlib.c:1829-1848)
// in official order — the complete set (pack/packsize/unpack landed in
// STD-002 commit D, appended after "upper" exactly as the official does; the
// table is NOT alphabetical). dump serializes through BC-002's luaU_dump
// mirror (BC-005).
var strlibRegs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"byte", ByteNative},
	{"char", CharNative},
	{"dump", DumpNative},
	{"find", FindNative},
	{"format", FormatNative},
	{"gmatch", GmatchNative},
	{"gsub", GsubNative},
	{"len", LenNative},
	{"lower", LowerNative},
	{"match", MatchNative},
	{"rep", RepNative},
	{"reverse", ReverseNative},
	{"sub", SubNative},
	{"upper", UpperNative},
	{"pack", PackNative},
	{"packsize", PacksizeNative},
	{"unpack", UnpackNative},
}

// NewLib mirrors luaopen_string (lstrlib.c:1868-1872): luaL_newlib(strlib)
// builds the library table and registers the functions, then
// createmetatable installs the string type's metatable (the arithmetic
// natives + __index = this library — the KI-020 closure). The State carries
// the type-default metatable slot (G(L)->mt[LUA_TSTRING]); the natives
// themselves are state-free and read it at call time.
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := table.New()
	for _, r := range strlibRegs {
		if err := tbl.Set(L.NewString(r.name),
			runtime.WrapFunction(&runtime.Function{Native: r.fn})); err != nil {
			return value.Nil(), err
		}
	}
	if _, err := createMetatable(L, tbl); err != nil {
		return value.Nil(), err
	}
	return tbl.Wrap(), nil
}
