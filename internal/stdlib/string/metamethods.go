package string

// stringmetamethods (lstrlib.c:253-341): the metatable createmetatable
// (lstrlib.c:1851-1863) installs on the string type — the eight arithmetic
// natives plus the __index chain to the library. This is the KI-020 closure:
// numeric strings coerce through the arith natives ("10" + 5 == 15, probed
// goldens t08), non-numeric operands fall to trymt's "attempt to <op> a
// '<t1>' with a '<t2>'" message (the operand type ORDER is preserved —
// ("s")+1 vs 1+("s")), and string indexing chains __index into the library
// (("abc").upper == string.upper).

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// tonum mirrors tonum (lstrlib.c:265-276): an operand that is already a
// number is pushed as a copy (lua_pushvalue); a string converts through
// value.Str2Num — the full-consumption lua_stringtonumber == len+1 test
// (probed: " 10 " -> 10, "0x10" -> 16, "10\n" -> 10; "10abc" fails).
// Everything else fails WITHOUT pushing: the official lua_tolstring converts
// only numbers (cvt2str, lapi.c) and returns NULL for a table even when it
// carries __tostring (probed: ("1") + setmetatable({}, {__tostring =
// function() return "5" end}) -> "attempt to add a 'string' with a 'table'",
// so no metamethod coercion happens here).
func tonum(L *runtime.State, arg int) (bool, error) {
	v := L.Get(L.Ci().Func + arg)
	if v.IsNumber() { // already a number?
		return true, L.Push(v) // lua_pushvalue(L, arg)
	}
	if !v.IsString() {
		return false, nil // lua_tolstring -> NULL (cvt2str fails)
	}
	n, ok := value.Str2Num(v.Str())
	if !ok {
		return false, nil // lua_stringtonumber consumed less than len+1
	}
	return true, L.Push(n)
}

// trymt mirrors trymt (lstrlib.c:277-285): the fallback when an operand is
// not a number or numeric string. lua_settop(L, 2) drops tonum's partial
// push ("back to the original arguments"); a string SECOND operand errors
// directly (a string operand's own metatable __add was this call's entry
// point, so re-dispatch cannot help — the official's lua_type check);
// otherwise luaL_getmetafield looks for the second operand's metamethod.
// Found: lua_insert puts it before the arguments and lua_call runs it with
// BOTH original operands (callnoyield, TD-002) — a non-function field then
// fails inside the call machinery ("attempt to call a boolean value",
// probed). Absent: "attempt to <op> a '<t1>' with a '<t2>'" through
// luaL_error (the where(1) decoration — the t08 goldens carry the Lua
// caller's file:line).
//
// Stack geometry (CONF-001/events.lua:160): golua54's top is the FIRST
// FREE slot, so the official's absolute lua_settop(L, 2) — which keeps
// both arguments — is L.SetTop(base+3) here, and the metamethod call needs
// top = base+4 BEFORE the rotation writes: CallNoYield derives nargs from
// top (base+4 - (base+1) - 1 = 2), so the metamethod sees the two original
// operands ('5' + b re-dispatches to b's __add with select("#", ...) == 2
// and the returned value becomes the native's result). The extension runs
// before the writes because SetTop nil-fills the slots it opens.
func trymt(L *runtime.State, mtname string) (int, error) {
	base := L.Ci().Func
	if err := L.SetTop(base + 3); err != nil { // lua_settop(L, 2)
		return 0, err
	}
	op1 := L.Get(base + 1)
	op2 := L.Get(base + 2)
	// lua_type(L, 2) == LUA_TSTRING || !luaL_getmetafield(L, 2, mtname)
	if op2.Kind() != value.KindString {
		if field := getMetaField(L, op2, mtname); !field.IsNil() {
			if err := L.SetTop(base + 4); err != nil { // open the arg slots
				return 0, err
			}
			// lua_insert(L, -3): [op1, op2, field] -> [field, op1, op2].
			L.Set(base+1, field)
			L.Set(base+2, op1)
			L.Set(base+3, op2)
			// lua_call(L, 2, 1): the official lua_call is callnoyield
			// (lapi.c:1020, TD-002) — a metamethod cannot yield.
			if err := L.CallNoYield(base+1, 1); err != nil {
				return 0, err
			}
			// After the call the single result sits at base+1 with
			// top = base+2 (callTMres geometry) — exactly this native's
			// one return value.
			return 1, nil
		}
	}
	return 0, libError(L, "attempt to %s a '%s' with a '%s'", mtname[2:],
		op1.TypeName(), op2.TypeName())
}

// getMetaField mirrors luaL_getmetafield (lauxlib.c:873-886): the metatable
// of obj (string -> the type-default slot, table -> per-object; every other
// type has none in the bare core — lua_getmetatable's dispatch, lapi.c:
// 781-791), then a RAW get of the event field. The official uses
// lua_rawget, so the metatable's own __index never dispatches. Returns the
// field's value, or nil when absent (the official pops the metatable and
// the nil field and returns LUA_TNIL). A non-nil field — including false or
// a number — is returned for the caller to invoke; the official lua_call
// then fails on it inside the call machinery.
func getMetaField(L *runtime.State, obj value.Value, event string) value.Value {
	var mt *table.Table
	switch {
	case obj.IsString():
		mt = L.StringMetatable() // lua_getmetatable default arm
	case obj.Kind() == value.KindTable:
		if tbl, ok := table.AsTable(obj); ok {
			mt = tbl.Metatable()
		}
	}
	if mt == nil {
		return value.Nil()
	}
	field := mt.Get(L.NewString(event)) // GC-010: the official lua_pushstring bills (lauxlib.c getmetafield)
	if field.Kind() == value.KindNil {
		return value.Nil()
	}
	return field
}

// arith mirrors arith (lstrlib.c:291-297): both operands through tonum;
// success runs the official lua_arith engine (luaO_arith, lobject.c:126 —
// the value package's Add/Sub/Mul/Div/IDiv/Mod/Pow mirror it operation for
// operation, integer-first with float fallback), failure delegates to
// trymt. Stack geometry: tonum leaves [op1, op2, n1, n2]; lua_arith writes
// the result over top-2 (n1's slot) and top-- drops n2's slot, so the
// result is the native's single return value.
func arith(L *runtime.State, compute func(a, b value.Value) (value.Value, error), mtname string) (int, error) {
	ok1, err := tonum(L, 1)
	if err != nil {
		return 0, err
	}
	ok2 := false
	if ok1 { // C's && short-circuits: tonum(2) runs only when tonum(1) pushed
		ok2, err = tonum(L, 2)
		if err != nil {
			return 0, err
		}
	}
	if !ok1 || !ok2 {
		return trymt(L, mtname)
	}
	n1, n2 := L.Get(L.Top()-2), L.Get(L.Top()-1)
	res, err := compute(n1, n2)
	if err != nil {
		// Zero divisor: luaV_idiv/luaV_mod raise through luaG_runerror
		// (lvm.c:736/756) — from this C frame isLua(ci) is false, so the
		// message arrives BARE (ldebug.c:854-858; probe: ("9") % 0 ->
		// "attempt to perform 'n%0'", ("9") // 0 -> "attempt to divide
		// by zero"). RaiseRunError applies the same rule.
		return 0, L.RaiseRunError(err.Error())
	}
	L.Set(L.Top()-2, res) // luaO_arith writes the result at top-2
	return 1, L.SetTop(L.Top() - 1)
}

// arithUnm mirrors arith_unm (lstrlib.c:333-335) through lua_arith's unary
// arm (lapi.c:337-345): the VM passes the operand TWICE (lvm.c:1560
// trybinTM(rb, rb) — probed: __unm sees select("#", ...) == 2), so
// tonum(1) && tonum(2) both convert the same value; lua_arith then
// duplicates the top as a fake second operand, luaO_arith writes the unary
// result over top-2 (the duplicate's slot) and top-- drops it.
func arithUnm(L *runtime.State) (int, error) {
	ok1, err := tonum(L, 1)
	if err != nil {
		return 0, err
	}
	ok2 := false
	if ok1 {
		ok2, err = tonum(L, 2)
		if err != nil {
			return 0, err
		}
	}
	if !ok1 || !ok2 {
		return trymt(L, "__unm")
	}
	t := L.Top()                   // [.., n1, n2]; n2 == n1's value (same operand, two conversions)
	L.Set(t, L.Get(t-1))           // setobjs2s: the fake second operand
	res := value.Unm(L.Get(t - 1)) // rawarith UNM: p1 = the duplicated top
	L.Set(t-1, res)                // result overwrites the n2 slot
	return 1, L.SetTop(t)          // L->top.p--: drop the duplicate
}

// plain adapts the panicking value arithmetic functions (Add/Sub/Mul/Div/
// Pow guard on numbers — tonum already did) to the (Value, error)
// signature. The vm package's noErr is the same adapter for its opcodes.
func plain(f func(a, b value.Value) value.Value) func(a, b value.Value) (value.Value, error) {
	return func(a, b value.Value) (value.Value, error) { return f(a, b), nil }
}

// arithAdd..arithIdiv mirror arith_add..arith_idiv (lstrlib.c:300-331):
// each names its metamethod event for trymt's error message ("__add" ->
// "add", mtname[2:]).
func arithAdd(L *runtime.State) (int, error)  { return arith(L, plain(value.Add), "__add") }
func arithSub(L *runtime.State) (int, error)  { return arith(L, plain(value.Sub), "__sub") }
func arithMul(L *runtime.State) (int, error)  { return arith(L, plain(value.Mul), "__mul") }
func arithMod(L *runtime.State) (int, error)  { return arith(L, value.Mod, "__mod") }
func arithPow(L *runtime.State) (int, error)  { return arith(L, plain(value.Pow), "__pow") }
func arithDiv(L *runtime.State) (int, error)  { return arith(L, plain(value.Div), "__div") }
func arithIdiv(L *runtime.State) (int, error) { return arith(L, value.IDiv, "__idiv") }

// stringmetamethodsRegs mirrors stringmetamethods[] (lstrlib.c:337-345) in
// official order. The official's {"__index", NULL} placeholder is pushed
// nil by luaL_setfuncs and immediately overwritten by createmetatable's
// __index = string-library assignment — unobservable, so the Go mirror
// registers the eight natives and NewLib chains __index afterwards.
var stringmetamethodsRegs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"__add", arithAdd},
	{"__sub", arithSub},
	{"__mul", arithMul},
	{"__mod", arithMod},
	{"__pow", arithPow},
	{"__div", arithDiv},
	{"__idiv", arithIdiv},
	{"__unm", arithUnm},
}

// createMetatable mirrors createmetatable (lstrlib.c:1851-1863): build the
// metamethod table from stringmetamethods[], install it as the string type's
// default metatable, then chain __index to the string library (the
// method-sugar dispatch: ("abc").upper -> the library function; the official
// reaches the type-global slot through lua_setmetatable on a dummy string —
// golua54 strings carry no per-object metatable, so the mirror writes the
// slot directly, SetStringMetatable). Returns the metatable.
func createMetatable(L *runtime.State, lib *table.Table) (*table.Table, error) {
	mt := table.New()
	for _, r := range stringmetamethodsRegs {
		if err := mt.Set(L.NewString(r.name),
			runtime.WrapFunction(&runtime.Function{Native: r.fn})); err != nil {
			return nil, err
		}
	}
	L.SetStringMetatable(mt)                                           // lua_setmetatable(dummy string, mt): default arm
	if err := mt.Set(L.NewString("__index"), lib.Wrap()); err != nil { // GC-010
		return nil, err
	}
	return mt, nil
}
