package vm

// STD-003: the VM-side implementations of the C-API table-access seams
// (runtime/tableapi.go declares them; wire.go registers them here). The
// official counterparts run with L->ci pointing at the C function's own
// frame — luaV_finishget/finishset/objlen/equalobj/lessthan are the very
// same machinery the VM opcodes reach, and the metamethods they invoke see
// a C caller. golua54 reproduces that with a synthetic execCtx whose CallInfo
// carries CistC and Top = L.Top() (apiCtx below): the frame's register
// window is irrelevant at this layer, savestate degenerates to a no-op
// (the official luaV_finishget has NO internal Protect — lvm.c:289-322; the
// Protect sites live at the VM opcodes, and the C-API path pushes TM
// arguments at the current top), and callTMres's isLuacode branch reads the
// REAL frame (L.Ci()) — a native caller takes the CallNoYield arm, matching
// the official lua_call = luaD_callnoyield (lapi.c:1004-1023; probe tb06:
// a yield inside a sort comparator dies with "attempt to yield across a
// C-call boundary").
//
// The varInfo isLua gate (objname.go) is the companion piece: from a C
// frame the official varinfo returns no description (ldebug.c:736), so the
// synthetic ctx must not scan registers or dereference a prototype it does
// not have — "attempt to get length of a number value" stays bare (probe
// tb05: table.unpack(42)).

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// apiCtx builds the stack-level execution context for the C-API seams. The
// synthetic frame is detached (never pushed onto L's frame chain): L.Ci()
// keeps resolving to the caller's real frame, and the ctx lives only for
// the duration of one hook call.
func apiCtx(L *runtime.State) *execCtx {
	return &execCtx{
		L:  L,
		ci: &runtime.CallInfo{Status: runtime.CistC, Top: L.Top()},
	}
}

// tableGetImpl is lua_geti (lapi.c:695-709): the official checks the raw
// slot FIRST (luaV_fastgeti, lvm.h:85-90 — "!ttistable(t) ? slot=NULL :
// (slot = get(...), !ttisnil(slot))"): a table whose raw get yields non-nil
// hands the value over directly and the __index chain is NOT consulted (the
// same hit-before-metamethod contract the VM GETTABLE opcodes honor,
// exec_table.go). Only a miss (or a non-table object) reaches luaV_finishget.
// The result slot is reserved at top (the official finishget writes to
// L->top.p, then api_incr_top), and the value-level API returns it and
// restores top (runtime/tableapi.go file doc). objIdx is ABSOLUTE.
func tableGetImpl(L *runtime.State, objIdx int, key value.Value) (value.Value, error) {
	obj := L.Get(objIdx)
	if tbl, ok := table.AsTable(obj); ok {
		if v := tbl.Get(key); !v.IsNil() {
			return v, nil // fastgeti hit: setobj2s(L, top, slot)
		}
	}
	resIdx := L.Top()
	if err := L.Push(value.Nil()); err != nil { // reserve + api_incr_top
		return value.Nil(), err
	}
	x := apiCtx(L) // ci.Top = resIdx+1: savestate inside is a no-op
	// C-API seam: no upvalue-cell entry object (uvIdx -1), no blamed register
	// (reg -1); the varInfo isLua gate suppresses descriptions under the
	// synthetic CistC ctx.
	if err := x.finishGet(obj, key, resIdx, -1, -1); err != nil {
		return value.Nil(), err
	}
	res := L.Get(resIdx)
	if err := L.SetTopUnfilled(resIdx); err != nil { // pop the reservation
		return value.Nil(), err
	}
	return res, nil
}

// tableSetImpl is lua_seti (lapi.c:877-893): the official raw-hit path
// first — luaV_fastgeti hit -> luaV_finishfastset (setobj2t: the RAW store,
// __newindex NOT consulted; the same contract as the VM SETTABLE opcodes).
// A miss reaches luaV_finishset; its __newindex metamethod path pushes four
// slots above top and consumes them via poscall (callTM, zero results). No
// result slot is needed either way — the write lands in the table itself.
// objIdx is ABSOLUTE.
func tableSetImpl(L *runtime.State, objIdx int, key, val value.Value) error {
	obj := L.Get(objIdx)
	x := apiCtx(L)
	if tbl, ok := table.AsTable(obj); ok {
		if v := tbl.Get(key); !v.IsNil() {
			return x.rawSet(obj, key, val) // finishfastset: raw store
		}
	}
	// C-API seam: no cell entry object (uvIdx -1), no blamed register (reg
	// -1) — the official isLua gate yields the bare form for a C frame.
	return x.finishSet(obj, key, val, -1, -1)
}

// tableLenImpl is lua_len (lapi.c:1300-1307): luaV_objlen writes the length
// (raw — the integer conversion is luaL_len's own layer, runtime/tableapi.go
// ObjLen) into a slot reserved at top, then api_incr_top. The value-level
// API returns it and restores top. objIdx is ABSOLUTE.
func tableLenImpl(L *runtime.State, objIdx int) (value.Value, error) {
	obj := L.Get(objIdx)
	resIdx := L.Top()
	if err := L.Push(value.Nil()); err != nil { // reserve + api_incr_top
		return value.Nil(), err
	}
	x := apiCtx(L)
	if err := x.execLen(obj, resIdx, -1); err != nil {
		return value.Nil(), err
	}
	res := L.Get(resIdx)
	if err := L.SetTopUnfilled(resIdx); err != nil { // pop the reservation
		return value.Nil(), err
	}
	return res, nil
}

// compareImpl is lua_compare (lapi.c:351-369): the operands are read from
// their absolute slots, then the official dispatch runs — OPEQ
// luaV_equalobj, OPLT luaV_lessthan, OPLE luaV_lessequal. An unknown op
// matches the official release behavior: api_check (lapi.c:365) is a
// no-op under NDEBUG, 'i' stays 0 and the function returns false (the
// debug-build abort has no golua54 counterpart; the only callers pass
// CmpEq/CmpLt/CmpLe, so the arm is unreachable in practice).
func compareImpl(L *runtime.State, i1, i2, op int) (bool, error) {
	a, b := L.Get(i1), L.Get(i2)
	x := apiCtx(L)
	switch op {
	case runtime.CmpEq:
		return x.equalObj(a, b)
	case runtime.CmpLt:
		return x.apiLess(a, b)
	case runtime.CmpLe:
		return x.apiLessEqual(a, b)
	default:
		return false, nil
	}
}

// apiLess mirrors luaV_lessthan (lvm.c:544-548) + lessthanothers
// (lvm.c:532-538): both numbers compare numerically (LTnum), both strings
// byte-wise (l_strcmp), everything else dispatches __lt through
// callorderTM. value.Less owns the first two arms and yields OpNoOrder for
// the rest — the sentinel is exactly lessthanothers' boundary.
func (x *execCtx) apiLess(a, b value.Value) (bool, error) {
	if res, err := value.Less(a, b); err == nil {
		return res, nil
	}
	return x.callOrderTM(a, b, tmLt)
}

// apiLessEqual mirrors luaV_lessequal (lvm.c:566-570) + lessequalothers
// (lvm.c:554-561), with callOrderTM's TM_LE arm carrying the LUA_COMPAT_LT_LE
// '__lt' fallback and its CIST_LEQ yield mark (ltm.c:210-213).
func (x *execCtx) apiLessEqual(a, b value.Value) (bool, error) {
	if res, err := value.LessEqual(a, b); err == nil {
		return res, nil
	}
	return x.callOrderTM(a, b, tmLe)
}
