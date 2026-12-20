// This file mirrors the official base library's rendering family for
// STD-001 (lbaselib.c luaB_tostring:503-507, luaB_print:24-37,
// luaB_warn:45-55) plus luaL_tolstring (lauxlib.c:911-945) and the
// warnf composition protocol — the harness fixtures (print/tostring)
// migrate here into the real library, and warn lands for the first time
// (the GC-006 warn channel deferral closes: the protocol handlers live in
// runtime/gcfin.go). Each function cites the official source it mirrors;
// the probes pinning the behavior are named in the comments.
package base

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ToStringNative is the luaB_tostring mirror (lbaselib.c:503-507):
// luaL_checkany(L, 1) (probe: tostring() -> "bad argument #1 to 'tostring'
// (value expected)"); luaL_tolstring(L, 1, NULL); return 1 — the rendered
// string is the single result.
func ToStringNative(L *runtime.State) (int, error) {
	if err := checkAny(L, 1, "tostring"); err != nil { // luaL_checkany(L, 1)
		return 0, err
	}
	if err := to_string(L, L.Ci().Func+1); err != nil {
		return 0, err
	}
	return 1, nil
}

// to_string mirrors luaL_tolstring (lauxlib.c:911-945): the string form of
// the value at stack index idx, left on top as a string. The arms (the
// official order):
//
//   - the __tostring metafield (luaL_callmeta — the RAW getmetafield, no
//     __metatable protection: probe tostring on a __metatable-"locked"
//     value STILL calls __tostring): call whatever the field holds — no
//     function check (probe: __tostring = 42 -> "attempt to call a number
//     value") — with the value as 'self' (lua_call(L, 1, 1), callnoyield
//     per TD-002). The result must satisfy lua_isstring — string OR number
//     (a number converts through the final lua_tolstring arm: probe
//     __tostring -> 42 yields "42") — else luaError "'__tostring' must
//     return a string".
//   - the default arms: number -> NumberToString (the official's %I/%f
//     pushfstring -> tostringbuff %.14g caliber); string -> itself; bool
//     -> "true"/"false"; nil -> "nil".
//   - the reference kinds (table/userdata/lightuserdata/function/thread)
//     take the "%s: %p" arm: the __name STRING metafield (luaL_getmetafield
//     — probe: tostring(setmetatable({}, {__name="W"})) -> "W: 0x...")
//     when present, else the standard typename (luaL_typename — light
//     userdata renders "userdata", the public name). The pointer is
//     v.Object() (ADR-0002's one-object-per-Lua-object identity) — a
//     registered deviation from lua_topointer's C-pointer caliber (cg06
//     count caliber: the shape "%s: 0x..." is portable, the absolute
//     value is not comparable across implementations).
//
// The final lua_tolstring conversion (the official's return) applies to
// the __tostring arm's number result; every other arm already pushes a
// string.
func to_string(L *runtime.State, idx int) error {
	v := L.Get(idx)
	if mm := metaField(L, v, "__tostring"); !mm.IsNil() {
		// luaL_callmeta: pushvalue(obj) + lua_call(L, 1, 1). The metamethod
		// sits at the call's func slot, the value copy above it.
		if err := L.Push(mm); err != nil {
			return err
		}
		if err := L.Push(v); err != nil { // the 'self' argument
			return err
		}
		funcIdx := L.Top() - 2
		if err := L.CallNoYield(funcIdx, 1); err != nil {
			return err
		}
		res := L.Get(L.Top() - 1)
		if !res.IsString() && !res.IsNumber() {
			return luaError(L, "'__tostring' must return a string")
		}
		if res.IsNumber() {
			// lua_isstring passes numbers; the official's final lua_tolstring
			// converts the stack slot in place (the tostringbuff caliber).
			L.Pop(1)
			return L.Push(L.NewString(value.NumberToString(res))) // GC-008: lua_tolstring's conversion charges (lmem.c:212)
		}
		return nil // the string result stays on top
	}
	switch v.Kind() {
	case value.KindInt, value.KindFloat:
		return L.Push(L.NewString(value.NumberToString(v))) // GC-008: luaO_tostring number arm charges at creation
	case value.KindString:
		return L.Push(v)
	case value.KindBool:
		// GC-008: the official lua_pushstring arms intern ("true"/"false"
		// charge once, hits after) — golua54 does not intern, so every
		// creation charges (registered caliber, TD-005(3)).
		if v.Bool() {
			return L.Push(L.NewString("true"))
		}
		return L.Push(L.NewString("false"))
	case value.KindNil:
		return L.Push(L.NewString("nil"))
	default:
		// The "%s: %p" arm: the __name STRING metafield else the standard
		// typename (luaL_getmetafield's RAW resolution — metaTableOf).
		kind := v.TypeName()
		if nm := metaField(L, v, "__name"); nm.IsString() {
			kind = nm.Str()
		}
		return L.Push(L.NewString(fmt.Sprintf("%s: %p", kind, v.Object()))) // GC-008: pushfstring's creation charges
	}
}

// metaField mirrors luaL_getmetafield (lauxlib.c:880-899): the metatable's
// event field when the object has a metatable carrying one, else nil. The
// resolution is RAW — lua_getmetatable (lapi.c:903-928) has no __metatable
// protection (the protection lives in luaB_getmetatable's own step,
// lbaselib.c:126-135); the field read is lua_rawget (no __index chain —
// table.Get is the raw path).
func metaField(L *runtime.State, v value.Value, event string) value.Value {
	if mt := metaTableOf(L, v); mt != nil {
		return mt.Get(L.NewString(event))
	}
	return value.Nil()
}

// PrintNative is the luaB_print mirror (lbaselib.c:24-37): for each
// argument, the luaL_tolstring rendering (the full one — strings included:
// the string metatable's __tostring applies, probe
// debug.setmetatable("", {__tostring=f}); print(tostring("hi")) ->
// "S:S:hi"), a TAB before every argument but the first, and a final
// newline. The writes STREAM to the state's stdout channel (L.Stdout — the
// official's lua_writestring family: unchecked fwrite to stdout,
// lua_writeline's final flush; Go's os.Stdout is unbuffered so the
// per-write caliber carries, an embedder's buffered writer owns its own
// flush). Probe: print("a", raising-__tostring, "b") leaves "a" on stdout
// WITHOUT its tab — the raise happens at arg 2's tolstring, before arg 2's
// tab is written (the official renders first, then tabs, then writes).
// Write errors are IGNORED — the official's fwrite checks none.
func PrintNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	out := L.Stdout()
	n := L.Top() - funcIdx - 1 // the official's lua_gettop caliber
	for i := 1; i <= n; i++ {
		if err := to_string(L, funcIdx+i); err != nil {
			return 0, err // the official: the raise happens mid-write
		}
		s := L.Get(L.Top() - 1)
		if i > 1 {
			fmt.Fprint(out, "\t") // lua_writestring("\t", 1)
		}
		fmt.Fprint(out, s.Str()) // lua_writestring(s, l)
		L.Pop(1)                 // lua_pop(L, 1)
	}
	fmt.Fprint(out, "\n") // lua_writeline
	return 0, nil
}

// WarnNative is the luaB_warn mirror (lbaselib.c:45-55): every argument is
// checked as a string FIRST (luaL_checkstring — string passes, number
// converts through lua_tolstring, anything else tag_error "string expected,
// got X" with typeArgName's caliber; the official's order is deliberate:
// "check first for errors; otherwise an error may interrupt the
// composition, leaving it unfinished" — probe: warn("a", true) writes
// NOTHING), then the composition: lua_warning(part, tocont=1) for every
// argument but the last and tocont=0 for the final part (the warnfcont
// protocol chunks them into one line — probe: warn("a","b") -> "Lua
// warning: ab"). The parts ride the state's warn channel (State.Warn —
// the warnfoff default drops non-control messages; "@on" switches the
// handler; the protocol lives in runtime/gcfin.go). Probes: warn(1)
// passes; warn(true) -> "string expected, got boolean"; warn() -> "string
// expected, got no value" (luaL_checkstring(L, 1) runs even for n == 0 —
// "at least one argument"); warn(setmetatable({}, {__name="W"})) ->
// "string expected, got W".
func WarnNative(L *runtime.State) (int, error) {
	funcIdx := L.Ci().Func
	n := L.Top() - funcIdx - 1 // the official's lua_gettop caliber
	if err := warnCheckString(L, 1); err != nil {
		return 0, err // luaL_checkstring(L, 1): at least one argument
	}
	for i := 2; i <= n; i++ { // luaL_checkstring on the rest
		if err := warnCheckString(L, i); err != nil {
			return 0, err
		}
	}
	for i := 1; i <= n; i++ { // compose the warning (lbaselib.c:51-53)
		L.Warn(warnPart(L.Get(funcIdx+i)), i < n)
	}
	return 0, nil
}

// warnCheckString mirrors luaL_checkstring's acceptance caliber
// (lauxlib.c:405-409 -> lua_tolstring lapi.c:405-424): a string passes,
// a number converts (no observable coercion here — the check discards the
// result), anything else (including a missing argument) is the tag_error
// "string expected, got X".
func warnCheckString(L *runtime.State, arg int) error {
	v, ok := stackArg(L, arg)
	if ok {
		switch v.Kind() {
		case value.KindString, value.KindInt, value.KindFloat:
			return nil
		}
	}
	return typeError(L, arg, "warn", "string")
}

// warnPart renders one composition part: the lua_tostring the official
// applies AFTER the checkstring accepted the argument (lbaselib.c:52-53) —
// a string as-is, a number through the tostringbuff formatting.
func warnPart(v value.Value) string {
	if v.IsString() {
		return v.Str()
	}
	return value.NumberToString(v)
}
