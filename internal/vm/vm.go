// Package vm implements the Lua 5.4 register VM (Phase 4, ADR-0001): it
// executes compiled Protos on the runtime.State stack — the register file is
// the contiguous stack window [base, ci.Top) with base = ci.Func+1, frames
// isolated by base offset, no separate register array — dispatched with a Go
// switch (no reflect, no code generation; ADR-0001 Decision).
//
// The skeleton (VM-001) covers the execution loop, Lua frame preparation,
// OP_RETURN frame restoration, and the instruction boundary policy; VM-002
// lands the load/arithmetic/comparison/jump/table/concat families (dispatch
// routes to the per-family files exec_load/exec_arith/exec_compare/
// exec_table/exec_concat, with the metamethod layer in tmmeta.go and the
// error-name resolution in objname.go). VM-003 adds the call and upvalue
// families plus the runtime wiring; error decoration with VM-004; the
// end-to-end harness with VM-005. VM-007 turns the metamethod boundary into
// execution: the lookup/invocation layer (tmmeta.go, official ltm.c) calls
// found metamethods through the callTMres/callTM push protocol, the
// tryfuncTM retry chain lives in runtime.ResolveCallChain (official ldo.c),
// and call-error naming mirrors funcnamefromcode (callerr.go, ldebug.c).
//
// Official structure mapping (line numbers against the 5.4.9 reference):
//
//	official                        golua54                 notes
//	luaV_execute (lvm.c:1159)       Execute                 dispatch loop
//	luaD_precall LUA_VLCL (ldo.c:623) PrecallLua            frame preparation
//	ccall (ldo.c:654)               PrecallLua + Execute    composition (VM-003 wires it)
//	base = ci->func.p + 1 (lvm.c:1176) base                 register-window base
//	ci->u.l.savedpc                 CallInfo.SavedPc        current instruction index
//	OP_RETURN (lvm.c:1724)          execReturn (exec.go)    frame restoration
//	luaD_poscall (ldo.c:511)        runtime.Poscall         results + frame pop
//	checkstackGCp (ldo.c:629)       runtime.CheckStack      frame window reservation
//	L->top.p = ra+n (lvm.c:1741)    runtime.SetTopUnfilled  raw top set (no nil-fill)
//	getcurrentline (ldebug.c:101)   Proto.LineAt(SavedPc)   error decoration (VM-004)
//	savestate (lvm.c:1120)          savestate (tmmeta.go)   top = ci->top before a TM call
//	luaT_callTMres (ltm.c:119)      callTMres (tmmeta.go)   metamethod invocation (VM-007)
//	luaD_tryfuncTM (ldo.c:438)      runtime.ResolveCallChain  __call retry chain (VM-007)
//	funcnamefromcode (ldebug.c:620) callExtraNamer (callerr.go)  call-error naming
//
// SavedPc policy: golua54 advances ci.SavedPc to the index of the current
// instruction on every fetch. The official savedpc points one past the
// current instruction and decoration subtracts one (getcurrentline =
// luaG_getfuncline(p, pcRel(savedpc)), ldebug.c:101-103 + ldebug.h:14),
// saving it only where errors or hooks can occur (savepc/Protect/savestate,
// lvm.c:1113-1140) — observationally equivalent for decoration, and safer
// in Go: every abort path sees the exact offending instruction.
//
// Boundary policy (VM-001): the fetch pc and register operands are
// validated; violations return *ErrIllegalInstruction (Go-level: never an
// out-of-bounds access, never a panic — the official release build checks
// nothing here, lua_assert only). VM-008 completed the official opcode
// enum — every value below NumOpcodes has a handler, so a code word outside
// [0, NumOpcodes) is a malformed-code structural violation reported as
// *ErrIllegalInstruction (CLAUDE.md §6: fail loudly, never pretend to run).
// Hooks/trap (the 'ret:' label tail, lvm.c; Phase 5/8) and the nCcalls
// accounting (runtime.Call's job — the official luaV_execute never touches
// it; VM-003 wiring) are outside the loop's scope. Metamethod dispatch IS in the loop's scope since VM-007: lookups
// and invocations run through tmmeta.go, the __call retry chain through
// runtime.ResolveCallChain (luaD_tryfuncTM, ldo.c:438-450), and dead-end
// call errors name themselves through the namer (funcnamefromcode mirror).
package vm

import (
	"strconv"

	"github.com/huism/golua54/internal/runtime"
)

// Execute runs the Lua frame at ci — the official luaV_execute skeleton
// (lvm.c:1159-1180: cl = ci_func(ci); k = cl->p->k; pc = ci->u.l.savedpc;
// base = ci->func.p + 1; fetch/dispatch main loop). ci must be the current
// frame holding a Lua closure with a *bytecode.Proto (the PrecallLua
// contract; ccall only calls luaV_execute for prepared Lua frames,
// ldo.c:661-664); violations panic (ADR-0008 case (a)).
//
// The per-frame state lives in execCtx (exec.go): the loop fetches, stamps
// ci.SavedPc/x.pc with the current instruction, defaults x.next to pc+1 and
// lets dispatch (the opcode families) override it. Execute returns nil when
// the frame returned (x.done — the official 'goto ret'; the trap/hook tail
// at lvm.c's 'ret:' label belongs to Phase 5/8), or the boundary/abortion
// error.
func Execute(L *runtime.State, ci *runtime.CallInfo) error {
	if L.Ci() != ci {
		panic("vm: Execute requires the current frame")
	}
	f, proto := frameClosure(L, ci.Func)
	x := &execCtx{
		L:     L,
		ci:    ci,
		proto: proto,
		ups:   f.Closure.Upvalues,     // official cl->upvals (lvm.c:1163)
		base:  ci.Func + 1,            // register-window base (lvm.c:1176)
		fsize: ci.Top - (ci.Func + 1), // window: registers are [base, ci.Top)
		code:  proto.Code,
	}
	pc := ci.SavedPc // official: pc = ci->u.l.savedpc (lvm.c:1173)
	// startfunc trap arming (lvm.c:1168-1176): trap = L->hookmask, then
	// tracecall for the frame entry (the call hook fires at instruction 0
	// for non-vararg frames; vararg frames defer to OP_VARARGPREP).
	x.trap = L.GetHookMask() != 0
	if x.trap {
		keep, err := L.TraceCall(ci)
		if err != nil {
			return err
		}
		x.trap = keep
	}
	for {
		x.pc = pc // the current instruction: errors anchor here
		if pc < 0 || pc >= len(x.code) {
			return x.illegal("pc outside code range [0," + strconv.Itoa(len(x.code)) + ")")
		}
		ci.SavedPc = pc // current instruction: decoration reads LineAt(SavedPc)
		// API-003 cancellation check (ADR-0010's instruction-boundary
		// budget): after the bounds check and before the trap gate — a
		// cancelled run surfaces before dispatching the hook for an
		// instruction that never executes. The hoisted SavedPc anchors
		// raiseInterrupt's current-frame decoration to the interrupted
		// instruction (TraceExec re-stores the same value; the fetch-time
		// store moved here so the check sees the current line).
		if err := L.CheckInterrupt(); err != nil {
			return err
		}
		// SEC-001 budget gate (ADR-0010's instruction-count mechanism): the
		// same instruction-boundary point. The HasBudget test is the
		// inlinable form — default mode (no budget cell) pays one
		// perfectly-predicted branch per dispatch and never enters the
		// countdown call; restricted mode decrements the shared cell here.
		if L.HasBudget() {
			if err := L.CheckBudget(); err != nil {
				return err
			}
		}
		// vmfetch trap gate (lvm.c:1146-1152): the hook check runs before
		// the fetch. isIT (lopcodes.h:396: the 'IT' opmode flag && B == 0)
		// tells TraceExec whether the instruction reads top — a top-
		// reading instruction keeps the top its producer set (ldebug.c:
		// 951-952). The official's updatebase after traceexec is a no-op
		// here: base = ci.Func+1 is the frame invariant (only teardown and
		// the tail-call reload move Func, and both re-derive base).
		if x.trap {
			cur := x.code[pc]
			keep, err := L.TraceExec(ci, pc, cur.Opcode().IsITMode() && cur.B() == 0)
			if err != nil {
				return err
			}
			x.trap = keep
		}
		i := x.code[pc] // vmfetch (lvm.c:1146-1152): i = *(pc++)
		x.next = pc + 1 // default advance; handlers override (MMBIN skip, jumps)
		if err := x.dispatch(i.Opcode(), i); err != nil {
			return err // vmdispatch (ADR-0001: Go switch, exec.go)
		}
		if x.done {
			return nil // frame returned: official 'goto ret' (lvm.c:1744)
		}
		pc = x.next
	}
}
