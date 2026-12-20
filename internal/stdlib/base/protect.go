// This file mirrors the official base library's error/protected-call family
// for STD-001 (lbaselib.c luaB_error:114-124, finishpcall:461-470,
// luaB_pcall:472-481, luaB_xpcall:487-501): the harness fixtures (the
// VM-009 error-level chain, the COR-003 pcall/xpcall geometry) migrate
// here into the real library. Each function cites the official source it
// mirrors; the probes pinning the geometry and the error messages are
// named in the comments. The raise channel is luaError (library.go — the
// luaL_error caliber: Where(1) caller-frame decoration + Raise), exactly
// as the official's luaL_argerror/typeerror/argexpected chain ends in
// luaL_error.
package base

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ErrorNative is the luaB_error mirror (lbaselib.c:114-124) with the
// complete official level semantics (VM-009 + the STD-001 cast probes):
//
//   - level = (int)luaL_optinteger(L, 2, 1) (lbaselib.c:115): the (int)
//     cast is the official's 32-BIT truncation of the int64 result —
//     probes: error("x", 2147483648) -> bare ("x") (cast -> -2147483648
//     <= 0, no decoration), error("x", -2147483649) -> bare (cast ->
//     2147483647, where() out of range -> ""), error("x",
//     9223372036854775807) -> bare (cast -> -1), error("x", 4294967296)
//     -> bare (cast -> 0). A positive cast level on a string object
//     prefixes luaL_where(level) (lauxlib.c:217-228: the "src:line: " of
//     the frame that many levels above the error call; C frames, the base
//     sentinel, out-of-range levels and frames without line info yield
//     "").
//   - The coercion rides the shared toIntegerReason (the official
//     luaL_checkinteger -> lua_tointegerx -> tointeger macro -> interror
//     chain, lauxlib.c:437-458 + lvm.h:62-64): missing or nil -> 1;
//     "2.7"/2.7 -> "number has no integer representation"; "abc"/true/
//     table -> "number expected, got X" with typeArgName's caliber
//     (probe: error("x", setmetatable({}, {__name="W"})) -> "number
//     expected, got W"); the hex string "0x10" converts (the official's
//     strtod hex-float path -> 16, probe: error("x", "0x10") accepted).
//   - The level is read BEFORE the object (luaB_error order): error({},
//     "abc") raises the bad-argument error, not the raw table.
//   - lua_settop(L, 1): a MISSING arg 1 is nil-filled — the object is
//     nil, never stale stack content (probe: pcall(error) -> false, nil).
//   - a STRING object with level > 0 is prefixed with luaL_where(level);
//     level <= 0 or a non-string object throws bare (L.Raise — the
//     official lua_error channel, no decoration of its own).
func ErrorNative(L *runtime.State) (int, error) {
	level, badArg := errorLevel(L)
	if badArg != "" {
		// luaL_argerror -> luaL_error (lauxlib.c:235-243): the message
		// carries the Where(1) decoration of the frame that called error.
		return 0, argError(L, 2, "error", badArg)
	}
	funcIdx := L.Ci().Func
	var obj value.Value
	if L.Top() > funcIdx+1 {
		obj = L.Get(funcIdx + 1)
	} else {
		obj = value.Nil() // lua_settop(L, 1) nil-fill
	}
	if lvl := int(int32(level)); obj.IsString() && lvl > 0 {
		obj = L.NewString(L.Where(lvl) + obj.Str())
	}
	return 0, L.Raise(obj)
}

// errorLevel mirrors the official error-level coercion chain
// (luaL_optinteger -> luaL_checkinteger -> lua_tointegerx -> tointeger
// macro -> interror): it returns the level as int64 — BEFORE the official's
// (int) 32-bit cast, which ErrorNative applies — and a non-empty
// bad-argument reason ("" = accepted). The conversion core is the shared
// toIntegerReason; the tri-state per the official: an integer result
// (accepted), a number without an integer representation (interror's first
// branch — lua_isnumber is true), or a non-number (tag_error).
func errorLevel(L *runtime.State) (int64, string) {
	v, ok := stackArg(L, 2)
	if !ok || v.IsNil() {
		return 1, "" // luaL_opt: missing or nil -> the default 1
	}
	i, reason := toIntegerReason(L, v)
	return i, reason
}

// finishPcall is the official finishpcall continuation (lbaselib.c:461-470),
// registered as the PcallK continuation of both protected calls. Both push
// 'true' before the call, so on a completed call it returns everything on the
// stack minus 'extra' values below the results; on an error status it returns
// false + the error object (pushvalue(-2) — the object PcallK's seterrorobj
// equivalent placed at funcIdx, now two slots below top after pushing false).
// On LUA_YIELD (a yield crossing the boundary) it returns the yielded values
// — finishCcall's k-branch invokes it exactly then (ldo.c:744).
func finishPcall(L *runtime.State, status runtime.ThreadStatus, ctx runtime.KContext) (int, error) {
	if status != runtime.StatusOK && status != runtime.StatusYield {
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		if err := L.Push(L.Get(L.Top() - 2)); err != nil {
			return 0, err
		}
		return 2, nil
	}
	return L.GetTop() - int(ctx), nil
}

// PcallNative mirrors luaB_pcall (lbaselib.c:472-481): checkany(1); push
// true; lua_insert(L, 1) -> <true, f, args...>; lua_pcallk(f, MULTRET, 0, 0,
// finishpcall); return finishpcall(L, status, 0). The checkany is the
// official's first step (probe: pcall() -> "bad argument #1 to 'pcall' (value
// expected)", decorated when the caller is a Lua frame). lua_insert(L, 1) is
// frame-relative — index 1 = ci->func+1 (index2stack, lapi.c:95-108) — so
// 'true' lands directly below f. The yield-crossing protection runs through
// L.PcallK (lapi.c:1043-1082): path 1 (main thread, non-yieldable) protects
// with no continuation; path 2 (coroutine) registers finishPcall as the C
// continuation so a yield crossing pcall unwinds via unroll + precover and
// re-enters finishPcall on resume (COR-003). Go-level errors (never Lua
// values — pcall.go taxonomy) propagate.
func PcallNative(L *runtime.State) (int, error) {
	if err := checkAny(L, 1, "pcall"); err != nil { // luaL_checkany(L, 1)
		return 0, err
	}
	base0 := L.Ci().Func + 1 // f slot
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	// lua_insert(L, 1): move f (and everything above it) up one slot, 'true'
	// into index 1 (frame-relative). Descending copy avoids clobbering.
	for i := L.Top() - 1; i >= base0; i-- {
		L.Set(i+1, L.Get(i))
	}
	L.Set(base0, value.Bool(true))
	funcIdx := base0 + 1 // f's new position
	st, err := L.PcallK(funcIdx, runtime.MultRet, runtime.SlotNone, 0, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 0)
}

// XcallNative mirrors luaB_xpcall (lbaselib.c:487-501): n=gettop;
// checktype(2, FUNCTION); push true; pushvalue(1) (f-copy); lua_rotate(L, 3, 2)
// -> <f, err, true, f-copy, args...>; lua_pcallk(f-copy, MULTRET, 2, 2,
// finishpcall); return finishpcall(L, status, 2). The checktype is the
// official's handler check (probes: xpcall(f, 42) -> "bad argument #2 to
// 'xpcall' (function expected, got number)"; a missing handler -> "got no
// value"). The protected call runs on the COPY — the handler stays below
// the call region, so the callee's frame registers can never overwrite it
// (calling f in place was diagnosed live as a runaway: f's R[0] clobbered
// the handler slot). The official lua_rotate moves true/f-copy BELOW the
// function's arguments so f receives them as arguments; the previous layout
// (<f, err, args, true, f-copy>) gave nargs=0 and dropped xpcall's arguments
// (discovered in COR-003). golua54 has no Rotate primitive, so the
// left-rotation by 2 is done manually. The handler is installed as the
// errfunc for the duration of the protected call (the official lua_pcallk ef
// parameter, lapi.c:1055-1073); errors pass through it at their raise site
// (applyErrfunc <- luaG_errormsg) and its single result replaces the object.
func XcallNative(L *runtime.State) (int, error) {
	if err := checkType(L, 2, value.KindFunction, "xpcall"); err != nil {
		return 0, err // luaL_checktype(L, 2, LUA_TFUNCTION)
	}
	fIdx := L.Ci().Func + 1 // f
	hIdx := fIdx + 1        // handler (errfunc)
	if err := L.Push(value.Bool(true)); err != nil {
		return 0, err
	}
	if err := L.Push(L.Get(fIdx)); err != nil {
		return 0, err
	}
	// lua_rotate(L, 3, 2) (lapi.c): index 3 = ci->func+3 = the first argument
	// (index2stack, lapi.c:95-108); rotate the segment [args..., true, f-copy]
	// left by 2 -> [true, f-copy, args...]. Manual left-rotation: save the two
	// moved values, shift the args down by 2 (descending so no slot is read
	// after being overwritten), place true/f-copy at the segment head.
	segStart := L.Ci().Func + 3
	k := L.Top() - segStart - 2 // argument count (between segStart and 'true')
	eTrue := L.Get(segStart + k)
	eFcopy := L.Get(segStart + k + 1)
	for i := k - 1; i >= 0; i-- {
		L.Set(segStart+2+i, L.Get(segStart+i))
	}
	L.Set(segStart, eTrue)
	L.Set(segStart+1, eFcopy)
	copyIdx := segStart + 1 // f-copy: the call runs on it
	st, err := L.PcallK(copyIdx, runtime.MultRet, hIdx, 2, finishPcall)
	if err != nil {
		return 0, err // Go failure or path-2 Lua error: propagate (precover above)
	}
	return finishPcall(L, st, 2)
}
