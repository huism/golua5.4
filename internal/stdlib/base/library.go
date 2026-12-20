// This file mirrors the official base library (lbaselib.c) for STD-001:
// the complete base_funcs surface — the pure value/iterator/raw-accessor
// globals (this file), the chunk loaders (load.go, STD-006), the
// error/protected-call family (protect.go) and the rendering family
// (render.go: print/tostring/warn). Each function cites the official
// source it mirrors; error messages follow the official luaL_* chain
// (lauxlib.c: luaL_argerror "bad argument #N to 'f' (...)",
// luaL_typeerror "%s expected, got %s", luaL_checkany "value expected")
// raised through luaError — the luaL_error caliber (Where(1) caller-frame
// decoration + Raise).
//
// Function names in messages: the STD-007 seam (L.ArgName — vm/argname.go
// mirrors the official getfuncname → funcnamefromcall → funcnamefromcode →
// getobjname chain) resolves the call-site name from a Lua caller frame (a
// local alias reports the alias name; VM-010 closed KI-028(2) — the argname
// battery n01-n10 pins the arm matrix); the NULL arm takes the registered
// global name literal — the official pushglobalfuncname scan finds base
// globals under loaded._G and strips the "_G." prefix to the same string
// (single-registration values, deterministic).
//
// Registered deviations:
//   - tostring's reference-kind pointer arm renders v.Object() (ADR-0002's
//     one-object-per-Lua-object identity) instead of lua_topointer's
//     C-pointer value — the "%s: 0x..." shape is portable, the absolute
//     value is not comparable across implementations (cg06 count caliber).
//
// Remaining notes:
//   - load / loadfile / dofile: landed with STD-006 (load.go — the chunk
//     loader is internal/loader; see that package's streamed-reader note,
//     the ZIO mirror).
//   - registry: the registry (l_registry) landed with STD-006 — the State
//     owns it (runtime.initRegistry, GC-joined root). No base function here
//     consumes it yet (package.loaded / package.preload do, via the package
//     library).
package base

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// luaVersion is the official LUA_VERSION literal (lua.h: "Lua 5.4"), the
// value of the _VERSION global (luaopen_base, lbaselib.c:545-546).
const luaVersion = "Lua 5.4"

// ---- generic argument-check helpers (lauxlib.c mirrors) ----

// luaError mirrors luaL_error's raise core (lauxlib.c:235-243): the message
// with the official luaL_where(L, 1) decoration — the position of the frame
// that called the C function ("" for C callers, "src:line: " for Lua ones;
// probes p38/e04/e07) — thrown through the lua_error channel (L.Raise ->
// applyErrfunc). Every library error below funnels through here, exactly as
// the official's luaL_argerror/typeerror/argexpected chain ends in
// luaL_error. (The VM's own luaG_runerror family keeps its own decoration
// rule — runtime.RaiseRunError — a different official channel.)
func luaError(L *runtime.State, msg string) error {
	return L.Raise(L.NewString(L.Where(1) + msg))
}

// argError mirrors luaL_argerror (lauxlib.c:176-192) with the full name
// channel: the STD-007 seam (L.ArgName) resolves the caller-frame name —
// the "method" kind drives the official arg-- adjustment ("do not count
// 'self'", lauxlib.c:184-188) and an adjusted index of 0 becomes the
// distinct "calling '<name>' on bad self" message; the NULL arm (a C-frame
// caller chain — probe e07 ran through pcall, whose identity scan reports
// the registered name — or a tail call) takes the registered name, the
// official pushglobalfuncname shape. Raised through luaError's luaL_where(1)
// decoration: the caught object carries it when the caller is a Lua frame
// (probe: pcall(function() collectgarbage(42) end) -> "(command line):1:
// bad argument #1 to 'collectgarbage' (invalid option '42')"); a direct
// C-call caller (pcall(f, ...) at the boundary) yields "" — the bare object
// the corpus conventions pin (cg09/m01).
func argError(L *runtime.State, arg int, fname, extra string) error {
	name, kind := L.ArgName()
	if kind == "method" {
		arg-- // "do not count 'self'" (lauxlib.c:185)
		if arg == 0 {
			return luaError(L, fmt.Sprintf("calling '%s' on bad self (%s)", name, extra))
		}
	}
	if name == "" {
		name = fname
	}
	return luaError(L, fmt.Sprintf("bad argument #%d to '%s' (%s)", arg, name, extra))
}

// typeError mirrors luaL_typeerror (lauxlib.c:194-205): the "%s expected,
// got %s" body with the wanted type name and the actual argument's type
// name (typeArgName below), wrapped in the argerror shape. A missing
// argument reads "no value" (lua_typename's LUA_TNONE arm — probe b07).
func typeError(L *runtime.State, arg int, fname, want string) error {
	v, ok := stackArg(L, arg)
	got := "no value"
	if ok {
		got = typeArgName(L, v)
	}
	return argError(L, arg, fname, want+" expected, got "+got)
}

// typeArgName delegates to runtime.TypeArgName (STD-011 — the single
// source for the official luaL_typeerror's "got X" rendering, lauxlib.c:
// 194-205: the metatable __name STRING arm first (luaL_getmetafield —
// probe: warn(setmetatable({}, {__name="W"})) -> "string expected, got
// W"), then the light-userdata special case (lauxlib.c:199-200 — the
// error channel's spelling; the public type() name stays "userdata",
// ltm.h:69), then the standard name). The package replica was removed to
// eliminate the word-list drift surface; behavior unchanged — the replica's
// metaTableOf resolved the same three kinds (Table/Userdata/String), so the
// arm order (replica: __name first, as TypeArgName) was already equivalent.
func typeArgName(L *runtime.State, v value.Value) string {
	return runtime.TypeArgName(L, v)
}

// metaTableOf mirrors lua_getmetatable's metatable resolution (lapi.c:
// 903-928): tables carry per-object metatables, userdata the per-object
// Udata.metatable slot (STD-007 — the io file handles), strings the per-type
// default slot G(L)->mt[LUA_TSTRING] (the string library's createmetatable,
// lstrlib.c:1851-1863 — STD-002); every other type has no installed default
// (the official NULL arm — debug.setmetatable's per-type installs for
// number/bool/function/thread raise here instead, KI-042). The resolution is
// RAW: no __metatable protection — the protection is luaB_getmetatable's own
// __metatable-field step (lbaselib.c:126-135), not the C API's.
func metaTableOf(L *runtime.State, v value.Value) *table.Table {
	switch v.Kind() {
	case value.KindTable:
		if t, ok := table.AsTable(v); ok {
			return t.Metatable()
		}
	case value.KindUserdata:
		return runtime.UserdataMetatable(v)
	case value.KindString:
		return L.StringMetatable()
	}
	return nil
}

// stackArg reads argument #arg (1-based, frame-relative) and reports whether
// it exists. A missing argument is the official LUA_TNONE: callers render it
// as "no value" (lua_typename(LUA_TNONE)) rather than reading a stale slot.
func stackArg(L *runtime.State, arg int) (value.Value, bool) {
	if arg > L.GetTop() {
		return value.Nil(), false
	}
	return L.Get(L.Ci().Func + arg), true
}

// checkAny mirrors luaL_checkany (lauxlib.h: the NONE check -> luaL_argerror
// "value expected"): it fails ONLY for a missing argument (LUA_TNONE), never
// for nil (nil is "any").
func checkAny(L *runtime.State, arg int, fname string) error {
	if _, ok := stackArg(L, arg); !ok {
		return argError(L, arg, fname, "value expected")
	}
	return nil
}

// checkType mirrors luaL_checktype (lauxlib.c:208-211 -> tag_error ->
// luaL_typeerror): the argument must exist and be of the wanted kind, else
// "%s expected, got %s" (typeError's rendering — a missing argument reads
// "no value", probe: xpcall(print) -> "function expected, got no value").
func checkType(L *runtime.State, arg int, want value.Kind, fname string) error {
	v, ok := stackArg(L, arg)
	if !ok || v.Kind() != want {
		return typeError(L, arg, fname, wantName(want))
	}
	return nil
}

// wantName maps a wanted kind onto the official lua_typename string used in
// "X expected" messages.
func wantName(k value.Kind) string {
	switch k {
	case value.KindString:
		return "string"
	case value.KindInt, value.KindFloat:
		return "number"
	case value.KindBool:
		return "boolean"
	case value.KindNil:
		return "nil"
	default:
		return value.TypeName(k)
	}
}

// ---- luaB_type (lbaselib.c:259-264) ----

// TypeNative is the luaB_type mirror: the type name of the first argument.
// A missing argument is "value expected" (the official luaL_argcheck against
// LUA_TNONE). value.TypeName maps golua54 kinds onto the official names.
func TypeNative(L *runtime.State) (int, error) {
	if err := checkAny(L, 1, "type"); err != nil {
		return 0, err
	}
	v, _ := stackArg(L, 1)
	return 1, L.Push(L.NewString(v.TypeName()))
}

// ---- luaB_tonumber (lbaselib.c:81-111) ----

// NumberNative is the luaB_tonumber mirror. Two modes (the official's
// lua_isnoneornil(L, 2) branch):
//
//   - standard conversion (no usable arg 2): an already-number argument is
//     returned unchanged (lua_settop(L, 1)); a STRING is converted only when
//     the WHOLE string is a number (lua_stringtonumber consuming l+1 —
//     golua54's value.Str2Num rejects trailing text, "123abc" -> nil); a
//     missing argument 1 fails luaL_checkany ("value expected"); anything
//     else (nil/bool/table/function) falls through to the pushfail nil.
//   - base conversion (arg 2 present): arg 1 must be a STRING (the official
//     luaL_checktype LUA_TSTRING — "no numbers as strings"), the base must be
//     in [2, 36] (luaL_argcheck "base out of range"), and b_str2int must
//     consume the whole string; success pushes the integer.
//
// Failure in either mode is the luaL_pushfail nil (not an error).
func NumberNative(L *runtime.State) (int, error) {
	const fname = "tonumber"
	funcIdx := L.Ci().Func
	std := L.GetTop() < 2 || L.Get(funcIdx+2).IsNil() // lua_isnoneornil(L, 2)
	if std {
		v1, ok := stackArg(L, 1)
		if !ok {
			return 0, checkAny(L, 1, fname) // luaL_checkany: value expected
		}
		if v1.IsNumber() { // lua_type(L, 1) == LUA_TNUMBER
			// lua_settop(L, 1): keep ONLY the first argument. In the frame
			// geometry the function sits at funcIdx and arg 1 at funcIdx+1,
			// so "keep arg 1 as the top value" is top = funcIdx+2 — this also
			// drops an explicit nil arg 2 (tonumber(10, nil) -> 10, the
			// lua_isnoneornil(L, 2) standard branch). probe b02 pinned the
			// funcIdx+1 off-by-one (it surfaced the function at funcIdx).
			if err := L.SetTop(funcIdx + 2); err != nil {
				return 0, err
			}
			return 1, nil
		}
		if v1.IsString() {
			// lua_tolstring returns the string for a string argument;
			// lua_stringtonumber == l+1 means the whole string converted.
			if n, ok := value.Str2Num(v1.Str()); ok {
				return 1, L.Push(n)
			}
		}
		// luaL_checkany(L, 1) passes (v1 exists); fall through to pushfail.
		return pushFail(L)
	}
	// base conversion
	base, err := checkInteger(L, 2, fname) // luaL_checkinteger(L, 2)
	if err != nil {
		return 0, err
	}
	if err := checkType(L, 1, value.KindString, fname); err != nil {
		return 0, err // luaL_checktype(L, 1, LUA_TSTRING)
	}
	if base < 2 || base > 36 { // luaL_argcheck(2 <= base && base <= 36, ...)
		return 0, argError(L, 2, fname, "base out of range")
	}
	v1, _ := stackArg(L, 1)
	if n, ok := bStr2Int(v1.Str(), int(base)); ok {
		return 1, L.Push(value.Int(n))
	}
	return pushFail(L)
}

// bStr2Int mirrors b_str2int (lbaselib.c:60-78): parse an integer in the
// given base from the whole string (spaces allowed around an optional sign
// and the digit run); ok is false unless the ENTIRE string is consumed and
// every digit is valid for the base. The official accumulates with unsigned
// wraparound and applies the sign as 0u - n on negative (two's complement).
func bStr2Int(s string, base int) (int64, bool) {
	i := 0
	for i < len(s) && isSpace(s[i]) {
		i++ // strspn(s, SPACECHARS)
	}
	neg := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		neg = s[i] == '-'
		i++
	}
	if i >= len(s) || !isAlnum(s[i]) {
		return 0, false // no digit?
	}
	var n uint64
	for i < len(s) && isAlnum(s[i]) {
		d := digitVal(s[i])
		if d >= base {
			return 0, false // invalid numeral
		}
		n = n*uint64(base) + uint64(d)
		i++
	}
	for i < len(s) && isSpace(s[i]) {
		i++ // skip trailing spaces
	}
	if i != len(s) {
		return 0, false // the official requires b_str2int to return s + l
	}
	if neg {
		return int64(0 - n), true // (lua_Integer)(0u - n)
	}
	return int64(n), true
}

// SPACECHARS " \f\n\r\t\v" (lbaselib.c:58) plus the isAlnum/isDigit helpers
// b_str2int needs (the official uses the C isspace/isalnum/isdigit/toupper).
func isSpace(c byte) bool {
	return c == ' ' || c == '\f' || c == '\n' || c == '\r' || c == '\t' || c == '\v'
}

func isAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func digitVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	default:
		u := c | 0x20 // tolower
		return int(u-'a') + 10
	}
}

// checkInteger mirrors luaL_checkinteger's conversion chain for tonumber's
// base argument (lauxlib.c:445-451 + intererror 436-442): integers pass,
// floats need an exact integral value, strings coerce via l_strton, anything
// else is "number expected, got X". The conversion core is the shared
// toIntegerReason (collectgarbage.go — the same official chain); the raise
// shapes the message with this caller's registered name.
func checkInteger(L *runtime.State, arg int, fname string) (int64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number")
	}
	i, reason := toIntegerReason(L, v)
	if reason != "" {
		return 0, argError(L, arg, fname, reason)
	}
	return i, nil
}

// ---- luaB_select (lbaselib.c:438-451) ----

// SelectNative is the luaB_select mirror. With '#' as the first argument it
// returns the count of the remaining arguments (n-1); with an integer index
// it returns the trailing values from that index (the negative-index and
// clamp-then-argcheck rules). The trailing values are already on the stack
// as the function's arguments, so returning the count selects them (the VM's
// moveResults takes the top nres values — precallC/Poscall, ldo.c:511-562).
func SelectNative(L *runtime.State) (int, error) {
	const fname = "select"
	n := L.GetTop()
	v1, ok := stackArg(L, 1)
	if ok && v1.IsString() && len(v1.Str()) > 0 && v1.Str()[0] == '#' {
		return 1, L.Push(value.Int(int64(n - 1)))
	}
	i, err := checkInteger(L, 1, fname)
	if err != nil {
		return 0, err
	}
	ni := int64(n)
	if i < 0 {
		i = ni + i
	} else if i > ni {
		i = ni
	}
	if i < 1 { // luaL_argcheck(1 <= i, ...)
		return 0, argError(L, 1, fname, "index out of range")
	}
	return n - int(i), nil
}

// ---- luaB_assert (lbaselib.c:425-435) ----

// AssertNative is the luaB_assert mirror. A truthy condition returns all
// arguments; a falsy/missing condition raises through luaB_error's shape:
// the condition is removed, "assertion failed!" becomes the message unless a
// second argument was supplied (which then becomes it), and error is invoked
// with level semantics (a string message gains the luaL_where decoration).
func AssertNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	v1, ok := stackArg(L, 1)
	if ok && v1.IsTrue() { // lua_toboolean(L, 1)
		return L.GetTop(), nil // return all arguments
	}
	if !ok {
		return 0, argError(L, 1, "assert", "value expected") // luaL_checkany
	}
	// lua_remove(L, 1): drop the falsy condition, shifting the rest down.
	// The last valid value sits at L.Top()-1, so the shift reads at most
	// Get(L.Top()-1) and never the first-free slot.
	for i := funcIdx + 1; i < L.Top()-1; i++ {
		L.Set(i, L.Get(i+1))
	}
	L.SetTop(L.Top() - 1)
	// lua_pushliteral "assertion failed!"; lua_settop(L, 1): keep only the
	// message (the default when no other argument was supplied).
	if L.GetTop() < 1 {
		if err := L.Push(L.NewString("assertion failed!")); err != nil {
			return 0, err
		}
	}
	if err := L.SetTop(funcIdx + 2); err != nil { // keep exactly 1 value
		return 0, err
	}
	return errorRaise(L, funcIdx+1) // tail into luaB_error's body
}

// errorRaise is the luaB_error body (lbaselib.c:114-123) reading the message
// object at msgIdx with the default level 1: a string message gains the
// luaL_where(level) decoration, a non-string is thrown bare. Shared by
// assert's failure path (which calls luaB_error).
func errorRaise(L *runtime.State, msgIdx int) (int, error) {
	obj := L.Get(msgIdx)
	if obj.IsString() {
		obj = L.NewString(L.Where(1) + obj.Str()) // luaL_where(L, 1) + concat
	}
	return 0, L.Raise(obj)
}

// ---- luaB_getmetatable / luaB_setmetatable (lbaselib.c:126-146) ----

// GetmetatableNative is the luaB_getmetatable mirror: the object's
// metatable, or its __metatable field when the metatable protects it.
// lua_getmetatable (lapi.c:903-928) dispatches by type: tables carry
// per-object metatables; userdata the per-object Udata.metatable slot
// (STD-007 — the io library's file handles); strings read the per-type
// default slot G(L)->mt[LUA_TSTRING] (the string library's createmetatable,
// lstrlib.c: 1851-1863 — STD-002 closes KI-020); every other type reports
// nil, matching the official NULL arm for types without a metatable.
func GetmetatableNative(L *runtime.State) (int, error) {
	if err := checkAny(L, 1, "getmetatable"); err != nil {
		return 0, err
	}
	v, _ := stackArg(L, 1)
	var mt *table.Table
	if v.IsString() {
		mt = L.StringMetatable() // lua_getmetatable default arm (STD-002)
	} else if v.Kind() == value.KindUserdata {
		mt = runtime.UserdataMetatable(v) // Udata.metatable arm (STD-007)
	} else if tbl, ok := table.AsTable(v); ok {
		mt = tbl.Metatable()
	}
	if mt == nil { // lua_getmetatable -> NULL
		return 1, L.Push(value.Nil())
	}
	prot := mt.Get(L.NewString("__metatable")) // luaL_getmetafield "__metatable"
	if !prot.IsNil() {
		return 1, L.Push(prot)
	}
	return 1, L.Push(mt.Wrap())
}

// SetmetatableNative is the luaB_setmetatable mirror (closes the f08/TD-005
// harness-message deferral): arg 1 must be a table, arg 2 nil or a table,
// and a __metatable-protected metatable cannot be changed. The install runs
// lua_setmetatable's GC seams exactly where the harness fixture did — the
// forward object barrier (luaC_objbarrier, lapi.c:944) and the finalizer
// registration (luaC_checkfinalizer, lapi.c:947, non-nil mt only).
func SetmetatableNative(L *runtime.State) (int, error) {
	const fname = "setmetatable"
	obj, okObj := stackArg(L, 1)
	if !okObj {
		return 0, typeError(L, 1, fname, "table")
	}
	tbl, isTable := table.AsTable(obj)
	if !isTable { // luaL_checktype(L, 1, LUA_TTABLE)
		return 0, typeError(L, 1, fname, "table")
	}
	mtv, okMt := stackArg(L, 2)
	if !okMt {
		// A missing arg 2 is LUA_TNONE (lua_type computed BEFORE the check):
		// neither nil nor table, so luaL_argexpected fails with "got no
		// value" (probe b07: setmetatable({}) -> "nil or table expected, got
		// no value"). Only an EXPLICIT nil removes the metatable.
		return 0, typeError(L, 2, fname, "nil or table")
	}
	if !mtv.IsNil() {
		if _, isMtTable := table.AsTable(mtv); !isMtTable {
			// luaL_argexpected(L, t == NIL || t == TABLE, 2, "nil or table")
			return 0, typeError(L, 2, fname, "nil or table")
		}
	}
	// __metatable protection (luaL_getmetafield != LUA_TNIL).
	if mt := tbl.Metatable(); mt != nil {
		if prot := mt.Get(L.NewString("__metatable")); !prot.IsNil() {
			return 0, luaError(L, "cannot change a protected metatable")
		}
	}
	if mtv.IsNil() {
		tbl.SetMetatable(nil) // removal
	} else {
		mt, _ := table.AsTable(mtv)
		tbl.SetMetatable(mt)
		L.ObjBarrier(obj, mtv)    // luaC_objbarrier (lapi.c:944)
		L.CheckFinalizer(obj, mt) // luaC_checkfinalizer (lapi.c:947)
	}
	if err := L.Push(obj); err != nil { // return 1: the table itself
		return 0, err
	}
	return 1, nil
}

// ---- luaB_rawequal/rawlen/rawget/rawset (lbaselib.c:149-181) ----

// RawequalNative is the luaB_rawequal mirror: value.Equal compares without
// metamethods (numbers by value across int/float, references by object
// identity — the official lua_rawequal). Both arguments must exist.
func RawequalNative(L *runtime.State) (int, error) {
	const fname = "rawequal"
	if err := checkAny(L, 1, fname); err != nil {
		return 0, err
	}
	if err := checkAny(L, 2, fname); err != nil {
		return 0, err
	}
	a, _ := stackArg(L, 1)
	b, _ := stackArg(L, 2)
	return 1, L.Push(value.Bool(value.Equal(a, b)))
}

// RawlenNative is the luaB_rawlen mirror: the length of a table or string
// (luaL_argexpected "table or string"); no metamethods (__len is bypassed).
func RawlenNative(L *runtime.State) (int, error) {
	const fname = "rawlen"
	v, ok := stackArg(L, 1)
	if !ok {
		return 0, typeError(L, 1, fname, "table or string")
	}
	switch v.Kind() {
	case value.KindString:
		return 1, L.Push(value.Int(int64(len(v.Str()))))
	default:
		if tbl, isTable := table.AsTable(v); isTable {
			return 1, L.Push(value.Int(tbl.Len()))
		}
		return 0, typeError(L, 1, fname, "table or string")
	}
}

// RawgetNative is the luaB_rawget mirror: the raw value of table[key] (no
// __index). Arg 1 must be a table; arg 2 any existing value.
func RawgetNative(L *runtime.State) (int, error) {
	const fname = "rawget"
	v1, ok := stackArg(L, 1)
	if !ok {
		return 0, typeError(L, 1, fname, "table")
	}
	tbl, isTable := table.AsTable(v1)
	if !isTable { // luaL_checktype(L, 1, LUA_TTABLE)
		return 0, typeError(L, 1, fname, "table")
	}
	if err := checkAny(L, 2, fname); err != nil {
		return 0, err
	}
	k, _ := stackArg(L, 2)
	return 1, L.Push(tbl.Get(k))
}

// RawsetNative is the luaB_rawset mirror: the raw assignment table[key]=value
// (no __newindex); returns the table. Arg 1 a table, args 2 and 3 existing.
// A nil/NaN key raises the official "table index is nil"/"... is NaN" as a LUA
// error: the official lua_rawset -> luaH_newkey -> luaG_runerror (ltable.c)
// throws a catchable Lua value, so this converts table.Set's *table.Error
// through RaiseRunError — the same channel the VM's OP_SETTABLE rawSet takes.
// rawset is a C frame, so RaiseRunError leaves the message bare (the official
// decorates only a Lua erroring frame): pcall(rawset, {}, nil, 1) yields
// "table index is nil" with no "src:line:" prefix, even from a Lua caller
// (regression: TestRawsetNativeKeyErrors below).
func RawsetNative(L *runtime.State) (int, error) {
	const fname = "rawset"
	v1, ok := stackArg(L, 1)
	if !ok {
		return 0, typeError(L, 1, fname, "table")
	}
	tbl, isTable := table.AsTable(v1)
	if !isTable { // luaL_checktype(L, 1, LUA_TTABLE)
		return 0, typeError(L, 1, fname, "table")
	}
	if err := checkAny(L, 2, fname); err != nil {
		return 0, err
	}
	if err := checkAny(L, 3, fname); err != nil {
		return 0, err
	}
	k, _ := stackArg(L, 2)
	val, _ := stackArg(L, 3)
	if err := tbl.Set(k, val); err != nil {
		// The official raises the key error as a Lua value (luaH_newkey ->
		// luaG_runerror), so pcall catches it; a bare *table.Error would
		// otherwise escape the protection boundary as a Go error.
		return 0, L.RaiseRunError(err.Error())
	}
	L.RegisterTableStore(tbl, k, val) // GC-005 eager child registration seam
	return 1, L.Push(v1)              // return the table
}

// ---- luaB_next (lbaselib.c:267-276) ----

// NextNative is the luaB_next mirror: the table traversal step. Arg 1 must
// be a table; arg 2 (the current key, nil-filled when missing) selects where
// to resume — a missing/nil key yields the FIRST pair (table.Next's nil arm).
// An invalid (absent) key raises "invalid key to 'next'" (the official
// lua_next's check). On success the next key and value are pushed (2 results);
// at exhaustion a single nil is pushed (1 result).
func NextNative(L *runtime.State) (int, error) {
	const fname = "next"
	v1, ok := stackArg(L, 1)
	if !ok {
		return 0, typeError(L, 1, fname, "table")
	}
	tbl, isTable := table.AsTable(v1)
	if !isTable { // luaL_checktype(L, 1, LUA_TTABLE)
		return 0, typeError(L, 1, fname, "table")
	}
	// lua_settop(L, 2) nil-fills a missing arg 2; golua54 reads the key slot
	// directly (an absent arg 2 stays nil), so table.Next's nil arm yields the
	// FIRST pair — the official next(t) / next(t, nil) behavior.
	k := value.Nil()
	if L.GetTop() >= 2 {
		k = L.Get(L.Ci().Func + 2)
	}
	nk, nv, more, err := tbl.Next(k)
	if err != nil {
		// The official raises "invalid key to 'next'" through luaG_runerror
		// (ltable.c) — a LUA error a protecting pcall catches (probe b08).
		// table.Next surfaces it as *table.Error; cross it into the Lua error
		// channel here (the bare message: the uncaught "file:line: " decoration
		// is the CLI msghandler's, Phase 10).
		return 0, L.RaiseRunError(err.Error())
	}
	if more {
		if err := L.PushMany([]value.Value{nk, nv}); err != nil {
			return 0, err
		}
		return 2, nil
	}
	return 1, L.Push(value.Nil())
}

// ---- luaB_pairs (lbaselib.c:279-297) ----

// pairsCont mirrors pairscont (lbaselib.c:280-283): the lua_callk
// continuation of the __pairs metamethod call. All three arguments are
// unused in the official — it simply returns 3, the generic-for's
// (iterator, state, control) triple. It runs from finishCcall (ldo.c:749)
// with LUA_YIELD when a yield inside __pairs unrolls through the pairs
// frame, completing the interrupted luaD_call.
func pairsCont(L *runtime.State, status runtime.ThreadStatus, ctx runtime.KContext) (int, error) {
	return 3, nil
}

// PairsNative is the luaB_pairs mirror. Without a __pairs metamethod it
// returns the default traversal (next, table, nil); with one it calls the
// metamethod with the table as its single argument (via the lua_callk
// shape below) and returns its 3 results.
func PairsNative(L *runtime.State) (int, error) {
	const fname = "pairs"
	if err := checkAny(L, 1, fname); err != nil {
		return 0, err
	}
	v1, _ := stackArg(L, 1)
	if tbl, ok := table.AsTable(v1); ok && tbl.Metatable() != nil {
		if pm := tbl.Metatable().Get(L.NewString("__pairs")); !pm.IsNil() {
			// luaL_getmetafield found __pairs: call it with the table.
			funcIdx := L.Top()
			if err := L.Push(pm); err != nil { // the metamethod
				return 0, err
			}
			if err := L.Push(v1); err != nil { // 'self' argument
				return 0, err
			}
			// The official calls the metamethod with lua_callk (lbaselib.c:
			// 293: lua_callk(L, 1, 3, 0, pairscont)) — lapi.c:1013-1019:
			// with a continuation AND the thread yieldable, the
			// continuation is saved on the CURRENT C frame (this pairs
			// frame: ci->u.c.k / ci->u.c.ctx) and the call runs through
			// the yieldable luaD_call; otherwise luaD_callnoyield. The
			// continuation is what carries a yield across the frame:
			// coroutine.yield() inside __pairs unrolls through this pairs
			// frame, where finishCcall (ldo.c:734-754) runs it with
			// LUA_YIELD and the generic-for still receives its
			// (iterator, state, control) triple (nextvar.lua:805-821
			// "testing yield inside __pairs"). CONF-001/B9.
			if L.Yieldable() {
				ci := L.Ci()
				ci.K = pairsCont
				ci.Ctx = 0
				if err := L.Call(funcIdx, 3); err != nil { // luaD_call (lapi.c:1016)
					return 0, err
				}
			} else {
				if err := L.CallNoYield(funcIdx, 3); err != nil { // lapi.c:1018
					return 0, err
				}
			}
			return 3, nil
		}
	}
	// No __pairs: return (next, table, nil). The official pushes the
	// REGISTERED luaB_next itself (lbaselib.c:287: lua_pushcfunction) —
	// light C function values compare by function pointer, so
	// select(1, pairs(t)) == next holds. golua54 function identity is
	// ref-object pointer identity: the group-cached canonical value
	// (the same object the global registration and this push use —
	// runtime.State.LibValue, STD-012) mirrors the pointer sharing.
	// CONF-001/B6 family.
	if err := L.PushMany([]value.Value{L.LibValue(libKeyNext, canonicalNext), v1, value.Nil()}); err != nil {
		return 0, err
	}
	return 3, nil
}

// ---- luaB_ipairs / ipairsaux (lbaselib.c:302-320) ----

// IpairsAuxNative is the ipairsaux mirror — the iteration function ipairs
// returns. It advances the control integer by one and reads t[i] through
// lua_geti (State.GetIndexed), which respects __index (luaV_finishget).
// Official fidelity points (probe /tmp/ipairsp/p2.lua, 2026-12-16):
//   - the increment is luaL_intop(+, i, 1) (lauxlib.h:158-161): an unsigned
//     wrap-around, so maxinteger + 1 becomes mininteger with NO overflow
//     error (Go's two's-complement int64 addition wraps identically);
//   - the official pushes i, then lua_geti leaves t[i] on top and returns
//     its type; golua54's GetIndexed restores top, so the result is pushed
//     explicitly — two results (i, t[i]) while t[i] is non-nil, one result
//     (the nil) once it is: the generic for stops on a nil first result;
//   - a non-indexable state (number, nil, ...) raises the official
//     "attempt to index a X value" through the same finishGet/typeerror
//     path the VM opcodes take — ipairs(42) itself succeeds, the first
//     iterator call raises;
//   - the checkinteger name is the official '?' (lauxlib.c:186-190:
//     ipairsaux is an unnamed C function, so getinfo "n" yields nothing and
//     the pushglobalfuncname scan fails — probe: "bad argument #2 to '?'").
func IpairsAuxNative(L *runtime.State) (int, error) {
	i, err := checkInteger(L, 2, "?") // luaL_checkinteger(L, 2)
	if err != nil {
		return 0, err
	}
	i = i + 1                                    // luaL_intop(+, i, 1): unsigned wrap-around (no overflow error)
	if err := L.Push(value.Int(i)); err != nil { // lua_pushinteger(L, i)
		return 0, err
	}
	v, err := L.GetIndexed(1, value.Int(i)) // lua_geti(L, 1, i): frame-relative
	if err != nil {
		return 0, err
	}
	if err := L.Push(v); err != nil { // mirror lua_geti leaving the result on top
		return 0, err
	}
	if v.IsNil() {
		return 1, nil // lua_geti == LUA_TNIL: one result (the nil stops the for)
	}
	return 2, nil // two results: the index and the value
}

// Canonical light-C-function values (STD-012): the official pushes
// ipairsaux on every ipairs call (lbaselib.c:316) and the registered
// luaB_next from luaB_pairs (lbaselib.c:287) as VALUES rather than only
// registering them as globals — lua_pushcfunction = lua_pushcclosure(L, f,
// 0) (lua.h:382), the VLCF light-C-function variant: a bare C pointer
// with no GC object, compared by fvalue (lvm.c:597), so ipairs{} ==
// ipairs{} and select(1, pairs(t)) == next hold (official nextvar.lua:72,
// CONF-001/B6).
//
// golua54 represents functions as ref objects, so each canonical value
// is ONE ref object per lua_State group, cached in the group-private
// libValues seam (runtime.State.LibValue — coroutines of a group see the
// same value, the VLCF one-pointer-per-function caliber). Process-level
// sharing (the pre-STD-012 form) put the same GC header into two groups'
// mark traversals and raced them: the GC ownership invariant is one
// object per group.
const (
	libKeyIpairsAux = "base:ipairsaux"
	libKeyNext      = "base:next"
)

// canonicalIpairsAux / canonicalNext are the LibValue makers (run at
// most once per group per key).
func canonicalIpairsAux() value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: IpairsAuxNative})
}

func canonicalNext() value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: NextNative})
}

// IpairsNative is the luaB_ipairs mirror: checkany(1) — nil passes (probe),
// a missing argument is "value expected" — then the three results
// (ipairsaux, t, 0): the iteration function, the state, and the initial
// control value (an INTEGER 0, not nil). The iteration function is the
// group-cached canonical value (the official pushes the same light C
// function pointer every time — STD-012).
func IpairsNative(L *runtime.State) (int, error) {
	const fname = "ipairs"
	if err := checkAny(L, 1, fname); err != nil {
		return 0, err
	}
	v1, _ := stackArg(L, 1)
	return 3, L.PushMany([]value.Value{L.LibValue(libKeyIpairsAux, canonicalIpairsAux), v1, value.Int(0)})
}

// ---- luaopen_base (lbaselib.c:537-548) ----

// openBaseRegs mirrors base_funcs[] (lbaselib.c:506-530) in the official
// registration order — the complete surface: the pure globals, the loaders
// (STD-006), collectgarbage (GC-003) and the STD-001 family (error/pcall/
// print/warn/tostring/xpcall). The official's trailing placeholders (_G,
// _VERSION, NULL) are handled by OpenBase itself.
var openBaseRegs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"assert", AssertNative},
	{"collectgarbage", CollectgarbageNative},
	{"dofile", DofileNative}, // STD-006, lbaselib.c:509 order
	{"error", ErrorNative},   // lbaselib.c:510 (STD-001)
	{"getmetatable", GetmetatableNative},
	{"ipairs", IpairsNative},     // lbaselib.c:512, between getmetatable and next
	{"loadfile", LoadfileNative}, // STD-006, lbaselib.c:513-514 (loadfile, load)
	{"load", LoadNative},
	{"next", NextNative},
	{"pairs", PairsNative},
	{"pcall", PcallNative}, // lbaselib.c:517 (STD-001)
	{"print", PrintNative}, // lbaselib.c:518 (STD-001)
	{"warn", WarnNative},   // lbaselib.c:519 (STD-001)
	{"rawequal", RawequalNative},
	{"rawlen", RawlenNative},
	{"rawget", RawgetNative},
	{"rawset", RawsetNative},
	{"select", SelectNative},
	{"setmetatable", SetmetatableNative},
	{"tonumber", NumberNative},
	{"tostring", ToStringNative}, // lbaselib.c:527 (STD-001)
	{"type", TypeNative},
	{"xpcall", XcallNative}, // lbaselib.c:529 (STD-001)
}

// OpenBase is the luaopen_base mirror (lbaselib.c:537-548): register the
// base globals into the environment table, then set _G to the table itself
// and _VERSION to the official version literal. The complete base_funcs
// surface (lbaselib.c:506-530 order) is registered here: the loaders
// (dofile/load/loadfile, STD-006 — load.go), the error/protected-call
// family (protect.go, STD-001) and the rendering family (render.go,
// STD-001) are in. ipairs landed with the STD-003 table-access seams
// (runtime.GetIndexed), which expose the metamethod-aware get the iterator
// needs. The State parameter is the GC-010 charge channel: the registration
// keys go through L.NewString (the official lua_pushstring bills on intern
// miss, lauxlib.c:344-352).
func OpenBase(L *runtime.State, env *table.Table) error {
	for _, r := range openBaseRegs {
		v := runtime.WrapFunction(&runtime.Function{Native: r.fn})
		if r.name == "next" {
			// The official luaB_pairs pushes the registered luaB_next
			// itself (lbaselib.c:287) — one canonical value per group
			// shared with PairsNative so select(1, pairs(t)) == next
			// holds under golua54's ref-object function identity
			// (CONF-001/B6, STD-012).
			v = L.LibValue(libKeyNext, canonicalNext)
		}
		if err := env.Set(L.NewString(r.name), v); err != nil {
			return err
		}
	}
	// lua_setfield(L, -2, LUA_GNAME): _G = the global table itself.
	if err := env.Set(L.NewString("_G"), env.Wrap()); err != nil {
		return err
	}
	// lua_setfield(L, -2, "_VERSION").
	return env.Set(L.NewString("_VERSION"), L.NewString(luaVersion))
}
