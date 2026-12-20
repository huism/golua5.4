package vm

import (
	"fmt"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// PrecallLua prepares the call of the Lua closure at stack index funcIdx —
// the official luaD_precall LUA_VLCL branch (ldo.c:623-636) line by line:
//
//	narg = top - func - 1            number of real arguments (ldo.c:626)
//	nfixparams = p->numparams        (ldo.c:627)
//	fsize = p->maxstacksize          frame size (ldo.c:628)
//	checkstackGCp(L, fsize, func)    (ldo.c:629 -> runtime.CheckStack;
//	                                 golua54 checks from top like precallC
//	                                 (ldo.c:545): a conservative superset
//	                                 that may grow up to narg+1 slots
//	                                 earlier than the official near the
//	                                 MaxStack budget — documented
//	                                 approximation, never under-allocates)
//	ci = prepCallInfo(func, nresults, mask 0, func+1+fsize)   (ldo.c:630,
//	                                 ldo.c:528; mask 0 = Lua frame, isLua)
//	ci->u.l.savedpc = p->code        starting point (ldo.c:631; SavedPc=0,
//	                                 the first code index)
//	nil-pad missing fixed params     (ldo.c:632-633, Push is bound-checked)
//
// Frame layout (the register file, ADR-0001): the frame's registers are the
// contiguous stack window [func+1, func+1+fsize) — base = ci.Func+1, frames
// isolated by base offset, no separate register array. ci.Top records the
// window end; the official asserts ci->top <= stack_last (ldo.c:634) —
// CheckStack above establishes the golua54 equivalent invariant.
//
// Vararg layout (verified against ldo.c/lvm.c/ltm.c; the instruction
// execution arrives with VM-003): precall leaves extra arguments above the
// fixed params at [func+1+nfix, top) and does NOT set NextraArgs (they may
// legitimately sit above ci.Top until VARARGPREP fixes the geometry). The
// first instruction of a vararg function is VARARGPREP (A = numparams),
// which runs luaT_adjustvarargs (ltm.c:238-255, called from lvm.c:1890):
//
//	nextra = actual - nfixparams     ci->u.l.nextraargs (ltm.c:242-243)
//	copy func + the nfixparams fixed params to [old top, old top+1+nfix)
//	                                 — they land on the new func slot and
//	                                 the new R[0..nfix-1]; the official
//	                                 nils the originals (C-GC bookkeeping
//	                                 only — Go's GC traces the whole stack
//	                                 slice, so no nil-ing is needed)
//	ci->func += actual+1; ci->top += actual+1   (ltm.c:250-251, the
//	                                 "virtual func": vararg values then sit
//	                                 at [func-nextra, func), read by
//	                                 OP_VARARG via luaT_getvarargs,
//	                                 ltm.c:258-271)
//
// RETURN with C = numparams+1 restores the original func slot
// (ci->func -= nextraargs + C, lvm.c:1739-1740) before poscall, so results
// land at the original function position.
//
// The CIST_FRESH bit the official ccall sets before luaV_execute (ldo.c:
// 668) belongs to yield/resume (Phase 6).
//
// Contract: funcIdx must hold a Lua closure whose Proto is a
// *bytecode.Proto (an official LClosure always carries ->p, and
// luaD_precall's switch dispatched before the LUA_VLCL case). Violations
// are programming errors (ADR-0008 case (a)): panic — protection boundaries
// convert them (runtime.Pcall).
func PrecallLua(L *runtime.State, funcIdx, nresults int) (*runtime.CallInfo, error) {
	proto := frameProto(L, funcIdx)
	narg := L.Top() - funcIdx - 1 // number of real arguments (ldo.c:626)
	nfixparams := proto.NumParams // p->numparams (ldo.c:627)
	fsize := proto.MaxStacksize   // p->maxstacksize (ldo.c:628)
	if err := L.CheckStack(fsize); err != nil {
		return nil, err // "stack overflow" beyond the budget (ldo.c:629)
	}
	ci := &runtime.CallInfo{
		Func:     funcIdx,
		Top:      funcIdx + 1 + fsize, // func+1+fsize (ldo.c:630)
		Nresults: nresults,
		// Status 0 = Lua frame (official prepCallInfo mask 0, ldo.c:528-535;
		// isLua = the CIST_C bit clear, lstate.h:236).
	}
	L.PushFrame(ci)
	ci.SavedPc = 0 // ci->u.l.savedpc = p->code (ldo.c:631)
	for ; narg < nfixparams; narg++ {
		if err := L.Push(value.Nil()); err != nil {
			return nil, err // complete missing arguments (ldo.c:632-633)
		}
	}
	return ci, nil
}

// frameClosure resolves the function value and its executable prototype at
// stack index funcIdx (official ci_func(ci), lstate.h). Panics on contract
// violations (ADR-0008 case (a)): the slot must hold a Lua closure whose
// Proto is a *bytecode.Proto — the runtime keeps the ProtoInfo interface
// (function.go) for dependency direction and error decoration; execution
// needs the full prototype plus the closure's upvalue set (execCtx.ups).
func frameClosure(L *runtime.State, funcIdx int) (*runtime.Function, *bytecode.Proto) {
	v := L.Get(funcIdx)
	f, ok := runtime.AsFunction(v)
	if !ok || f.Closure == nil {
		panic("vm: frame function slot holds no Lua closure")
	}
	proto, ok := f.Closure.Proto.(*bytecode.Proto)
	if !ok {
		panic("vm: closure proto is not *bytecode.Proto: " + fmt.Sprintf("%T", f.Closure.Proto))
	}
	return f, proto
}

// frameProto resolves the executable prototype of the function value at
// stack index funcIdx (frameClosure's proto half; PrecallLua needs only the
// prototype).
func frameProto(L *runtime.State, funcIdx int) *bytecode.Proto {
	_, proto := frameClosure(L, funcIdx)
	return proto
}
