// Package base holds golua54's mirror of the official base library
// (lbaselib.c). GC-003 lands the first base global — collectgarbage — on
// top of the runtime's lua_gc mirror (internal/runtime/gcapi.go). The
// remaining base globals (print, type, tostring, error, pcall, xpcall,
// setmetatable, ...) are test-harness fixtures today; Phase 8 moves them
// into this package as the luaopen_base surface (base_funcs, lbaselib.c:
// 506+: assert, collectgarbage, ... in the official registration order).
package base

import (
	"fmt"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// gcFuncName is the registered global name. The official derives it from
// the call frame (luaL_argerror's lua_getinfo "n" name resolution);
// golua54's native has no frame-name channel, so the parameterized
// literal reproduces the registered name exactly (same policy as the
// coroutine library's cocreate/getco name parameters).
const gcFuncName = "collectgarbage"

// gcOpts/gcOptsNum are the official option table verbatim (lbaselib.c:
// 200-203): names in registration order, codes from the LUA_GC enum
// (lua.h:330-340). luaL_checkoption returns the ZERO-BASED match index
// (lauxlib.c:363-374), which indexes optsnum directly.
var gcOpts = [...]string{
	"stop", "restart", "collect", "count", "step",
	"setpause", "setstepmul", "isrunning", "generational", "incremental",
}
var gcOptsNum = [...]int{
	runtime.GCStop, runtime.GCRestart, runtime.GCCollect, runtime.GCCount,
	runtime.GCStep, runtime.GCSetPause, runtime.GCSetStepMul,
	runtime.GCIsRunning, runtime.GCGen, runtime.GCInc,
}

// CollectgarbageNative is the luaB_collectgarbage mirror (lbaselib.c:
// 199-256, read verbatim 2026-12-15). The option name resolves through
// luaL_checkoption's default "collect"; each arm reads its numeric
// arguments with the official optinteger chain BEFORE touching the
// collector (an argument error precedes the mode operation), calls the
// runtime's lua_gc mirror, applies checkvalres (res == -1 -> the final
// luaL_pushfail nil — "invalid call (inside a finalizer)"), and pushes
// the official result shape:
//
//	count          -> number  k + b/1024       (lua_pushnumber, the KB float)
//	step           -> boolean cycle-end signal (lua_pushboolean)
//	setpause/      -> integer previous value   (lua_pushinteger)
//	setstepmul
//	isrunning      -> boolean                  (lua_pushboolean)
//	generational/  -> mode NAME string         (pushmode: the mode BEFORE
//	incremental        the switch; -1 -> nil)
//	stop/restart/  -> integer res (0)          (the default arm)
//	collect
//
// Probe goldens (/tmp/gc003, official 5.4.9 binary, captured 2026-12-15
// BEFORE this implementation): cg01 (no-arg default + stop/restart/collect
// all integer 0; collect works while stopped), cg02 (isrunning
// true/false/true), cg03 (the setpause/setstepmul previous-value
// choreography INCLUDING the lu_byte truncation 5000 -> 904 and the (int)
// 32-bit cast 4294967596 -> 300), cg04 (step booleans; a stopped
// collector still steps and isrunning stays false), cg05/cg05b (mode
// names are the mode BEFORE the switch), cg06 (count is the KB float),
// cg07 family (the invalid-option / optstring / intererror message
// vocabulary), cg09 (the caught error object is BARE — the "file:line: "
// decoration on the official's uncaught output comes from the CLI
// msghandler, lua.c:135 — landed with CLI-001, 2026-12-19; KI-026 family).
func CollectgarbageNative(L *runtime.State) (int, error) {
	i, err := checkOption(L, 1, "collect", gcOpts[:])
	if err != nil {
		return 0, err
	}
	o := gcOptsNum[i]
	switch o {
	case runtime.GCCount:
		k, err := L.GC(runtime.GCCount)
		if err != nil {
			return 0, err
		}
		if k == -1 {
			return pushFail(L) // checkvalres(k) -> the final pushfail
		}
		b, err := L.GC(runtime.GCCountB)
		if err != nil {
			return 0, err
		}
		// lua_pushnumber(L, (lua_Number)k + ((lua_Number)b/1024))
		// (lbaselib.c:216): the KB float split.
		return 1, L.Push(value.Float(float64(k) + float64(b)/1024.0))
	case runtime.GCStep:
		step, err := optInteger(L, 2)
		if err != nil {
			return 0, err
		}
		res, err := L.GC(runtime.GCStep, step)
		if err != nil {
			return 0, err
		}
		if res == -1 {
			return pushFail(L)
		}
		return 1, L.Push(value.Bool(res != 0)) // lua_pushboolean(L, res)
	case runtime.GCSetPause, runtime.GCSetStepMul:
		// The official shares one case body (lbaselib.c:222-231): the
		// no-argument call passes optinteger's default 0 — which SETS
		// the parameter to 0 and returns the previous value (probe cg03).
		p, err := optInteger(L, 2)
		if err != nil {
			return 0, err
		}
		previous, err := L.GC(o, p)
		if err != nil {
			return 0, err
		}
		if previous == -1 {
			return pushFail(L)
		}
		return 1, L.Push(value.Int(int64(previous)))
	case runtime.GCIsRunning:
		res, err := L.GC(o)
		if err != nil {
			return 0, err
		}
		if res == -1 {
			return pushFail(L)
		}
		return 1, L.Push(value.Bool(res != 0))
	case runtime.GCGen:
		// The generational switch (GC-004 live): the two optinteger
		// arguments are read first exactly where the official reads them
		// (lbaselib.c:238-243 — an argument error precedes anything else);
		// then the runtime's lua_gc GCGEN arm takes minormul RAW and
		// majormul ÷4'd and runs luaC_changemode(L, KGC_GEN) (lapi.c:
		// 1200-1207). The GCSTPGC gate still takes precedence inside the
		// runtime call: res == -1 flows to pushmode's nil arm, mirroring
		// the official ordering (lapi.c:1140 gate before the GCGEN case).
		minormul, err := optInteger(L, 2)
		if err != nil {
			return 0, err
		}
		majormul, err := optInteger(L, 3)
		if err != nil {
			return 0, err
		}
		res, err := L.GC(runtime.GCGen, minormul, majormul)
		if err != nil {
			return 0, err
		}
		return pushMode(L, res)
	case runtime.GCInc:
		pause, err := optInteger(L, 2)
		if err != nil {
			return 0, err
		}
		stepmul, err := optInteger(L, 3)
		if err != nil {
			return 0, err
		}
		stepsize, err := optInteger(L, 4)
		if err != nil {
			return 0, err
		}
		res, err := L.GC(runtime.GCInc, pause, stepmul, stepsize)
		if err != nil {
			return 0, err
		}
		return pushMode(L, res) // pushmode handles the -1 (nil) arm itself
	default: // stop, restart, collect — the official default arm
		res, err := L.GC(o)
		if err != nil {
			return 0, err
		}
		if res == -1 {
			return pushFail(L)
		}
		return 1, L.Push(value.Int(int64(res)))
	}
}

// pushFail mirrors the luaL_pushfail tail (lauxlib.h:166: lua_pushnil —
// the official's "invalid call (inside a finalizer)" nil): every
// checkvalres break lands here, and pushmode's -1 arm too.
func pushFail(L *runtime.State) (int, error) {
	return 1, L.Push(value.Nil())
}

// pushMode mirrors pushmode (lbaselib.c:184-192, verbatim): -1 -> the
// pushfail nil; LUA_GCINC -> "incremental"; anything else (LUA_GCGEN) ->
// "generational". The official passes the mode lua_gc reported — the mode
// BEFORE the switch (lapi.c:1203/1215: isdecGCmodegen evaluated at call
// time). Probe cg05b: the alternation "generational" -> "incremental" ->
// "generational" ... on the official CLI (which starts generational,
// lua.c:645-646 — a Phase 10 registration).
func pushMode(L *runtime.State, oldmode int) (int, error) {
	if oldmode == -1 {
		return pushFail(L)
	}
	if oldmode == runtime.GCInc {
		return 1, L.Push(L.NewString("incremental"))
	}
	return 1, L.Push(L.NewString("generational"))
}

// checkOption mirrors luaL_checkoption (lauxlib.c:363-374, verbatim): the
// name via luaL_optstring (none/nil -> the default; else lua_tolstring
// coercion — strings pass, numbers format through tostringbuff, anything
// else -> tag_error "string expected, got X"), then the strcmp scan
// returning the ZERO-BASED match index; no match -> luaL_argerror
// "invalid option '<name>'". Probe cg07b: collectgarbage(42) reports
// "invalid option '42'" — the number coercion happens BEFORE the scan,
// so a number is never a type error here. The official caller (gcollect,
// lbaselib.c:206) passes def "collect", so a missing/nil option runs the
// default collect (probe: pcall(collectgarbage) -> true 0).
func checkOption(L *runtime.State, arg int, def string, lst []string) (int, error) {
	name, err := optString(L, arg, def)
	if err != nil {
		return 0, err
	}
	for i, s := range lst {
		if s == name {
			return i, nil
		}
	}
	return 0, argError(L, arg, gcFuncName, fmt.Sprintf("invalid option '%s'", name))
}

// optString mirrors the luaL_optstring chain (lauxlib.h:140 ->
// luaL_optlstring lauxlib.c:412-420 + luaL_checklstring 405-409 +
// lua_tolstring lapi.c:405-424): none/nil -> def; string -> itself;
// number -> tostringbuff formatting (NumberToString — the official's
// cvt2str arm); anything else -> tag_error (lauxlib.c:206-208), which is
// luaL_typeerror's caliber: the __name string metafield first (reachable
// here for tables/userdata/strings with one), the "light userdata"
// special name, then the standard typename. Probe cg07e:
// collectgarbage(true) -> "string expected, got boolean".
func optString(L *runtime.State, arg int, def string) (string, error) {
	if L.GetTop() < arg {
		return def, nil // LUA_TNONE (lua_isnoneornil)
	}
	v := L.Get(L.Ci().Func + arg)
	if v.IsNil() {
		return def, nil
	}
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v), nil // lua_tolstring's cvt2str arm
	default:
		return "", typeError(L, arg, gcFuncName, "string")
	}
}

// optInteger mirrors the official numeric-argument chain for
// collectgarbage's parameters:
//
//	int p = (int)luaL_optinteger(L, 2, 0);  -- lbaselib.c:225/234/239-241/246-248
//
// i.e. luaL_optinteger (lauxlib.c:455-458: none/nil -> def 0, else
// luaL_checkinteger), luaL_checkinteger (445-451: lua_tointegerx; failure
// -> intererror), intererror (436-442, verbatim: lua_isnumber -> "number
// has no integer representation"; else tag_error LUA_TNUMBER -> "number
// expected, got X"), and the tointeger conversion (lvm.h:62-64: integers
// pass; floats need an exact integral value — LUA_FLOORN2I defaults to
// F2Ieq, lvm.h:35-36; strings coerce via l_strton first, lvm.c's
// luaV_tointeger). The explicit (int) cast is the 32-bit truncation —
// probe cg03: setpause(4294967596) stores 300.
func optInteger(L *runtime.State, arg int) (int, error) {
	if L.GetTop() < arg {
		return 0, nil // luaL_opt's none/nil arm -> def 0
	}
	v := L.Get(L.Ci().Func + arg)
	if v.IsNil() {
		return 0, nil
	}
	i, err := toInteger(L, arg, v)
	if err != nil {
		return 0, err
	}
	return int(int32(i)), nil // the official's (int) cast: 32-bit truncation
}

// toInteger is the tointeger macro's conversion (lvm.h:62-64 + lvm.c's
// luaV_tointeger/luaV_tointegerns) with intererror's error arms
// (lauxlib.c:437-442). The official branches on lua_isnumber —
// convertibility, not the raw type (lapi.c:309-313: tonumber coerces
// strings) — so the split is: convertible-but-not-integral ("10.5", 2.5)
// -> "number has no integer representation"; not a number at all (true,
// "abc") -> "number expected, got <type>". Probes cg07c/f/g/i/l pin all
// four arms. The conversion core is the shared toIntegerReason; this
// wrapper raises through interError.
func toInteger(L *runtime.State, arg int, v value.Value) (int64, error) {
	i, reason := toIntegerReason(L, v)
	if reason != "" {
		return interError(L, arg, reason)
	}
	return i, nil
}

// toIntegerReason is the conversion core shared with base's checkInteger
// (library.go — luaL_checkinteger's chain): it returns the converted
// integer, or the intererror message body for the failure. The "got <type>"
// name rides typeArgName (luaL_typeerror's caliber: __name metafield, the
// "light userdata" special name, then the standard typename).
func toIntegerReason(L *runtime.State, v value.Value) (int64, string) {
	switch v.Kind() {
	case value.KindInt:
		return v.Int(), ""
	case value.KindFloat:
		if i, ok := v.ToInt(value.F2Ieq); ok {
			return i, ""
		}
		return 0, "number has no integer representation"
	case value.KindString:
		nv, ok := value.Str2Num(v.Str()) // l_strton (lvm.c's luaV_tointeger)
		if !ok {
			return 0, "number expected, got string"
		}
		i, reason := toIntegerReason(L, nv) // the coerced value follows the same rules
		return i, reason
	default:
		return 0, "number expected, got " + typeArgName(L, v)
	}
}

// interError mirrors intererror's message construction (lauxlib.c:
// 437-442) for the two arms toInteger already resolved: the message body
// goes through the same luaL_argerror shape ("bad argument #N to
// 'collectgarbage' (...)"). The raise rides the luaL_error channel
// (luaError — Where(1) caller-frame decoration + Raise), matching the
// official: from a Lua caller the caught object carries the "file:line: "
// prefix (probe: collectgarbage(42) at command line:1); a C-frame caller
// (pcall direct, host invocation) yields the bare message.
func interError(L *runtime.State, arg int, extra string) (int64, error) {
	return 0, argError(L, arg, gcFuncName, extra)
}
