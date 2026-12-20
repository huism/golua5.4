package vm

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
)

// COR-002/COR-003 — the yield re-entry instruction completion (official
// luaV_finishOp, lvm.c:822-885): the unroll loop's per-frame step
// (ldo.c:768-770 — finishOp + execute for each remaining Lua frame).
// Registered as runtime's luaFinishOp seam (wire.go); runtime.unroll
// consults it when resuming into a Lua frame.
//
// SavedPc translation rule (the one conversion every arm depends on): the
// official savedpc points ONE PAST the interrupted instruction (it reads the
// instruction at savedpc-1); golua54's SavedPc policy stores the CURRENT
// instruction index (vm.go header). So golua54 SavedPc = official savedpc - 1
// throughout: an arm the official leaves "unchanged" (savedpc = op+1) becomes
// golua54 SavedPc = pc+1, and an arm the official decrements (CLOSE/RETURN,
// savedpc = op) leaves golua54 SavedPc = pc untouched.
//
// The arms (each cites lvm.c):
//
//	MMBIN/MMBINI/MMBINK  (828-831)  move the metamethod result (top-1) into
//	                              the paired arithmetic's destination register
//	                              base+A(Code[pc-1]); top--; continue at pc+1.
//	UNM/BNOT/LEN/GETTABUP/GETTABLE/
//	GETI/GETFIELD/SELF   (833-840)  move the metamethod/finishget result
//	                              (top-1) into base+A(inst); top--; pc+1.
//	LT/LE/LTI/LEI/GTI/GEI/EQ (842-857)  res = !isfalse(top-1); top--; clear +
//	                              negate CIST_LEQ (the '<=' via '<' fallback);
//	                              the next instruction is the JMP — skip it
//	                              (pc+2) when res != k, run it (pc+1) otherwise.
//	CONCAT               (855-863)  reposition the __concat result (top) into
//	                              top-2 (the first operand slot), shrink top,
//	                              re-run luaV_concat over the remainder (may
//	                              yield again).
//	CLOSE                (864-867)  repeat: SavedPc unchanged (the yielded
//	                              __close already popped its tbc entry, so the
//	                              re-run closes the remaining variables).
//	RETURN               (868-876)  top = ra + Nres (the count OP_RETURN k=1
//	                              saved, lvm.c:1731); repeat: SavedPc unchanged.
//	CALL/TFORCALL and the
//	TAILCALL/SETTABUP/SETTABLE/SETI/SETFIELD default
//	                     (877-883)  no stack action; continue at pc+1 (the
//	                              official savedpc already points past).
//
// EQK/EQI never appear: "cannot yield" (lvm.c:844 — basic-type equality has no
// metamethod). A metamethod yield interrupts the op WITH the metamethod path
// (LT/LE/.../EQ via __lt/__le/__eq, the GET family via __index, MMBIN via the
// arithmetic __op, CONCAT via __concat, CLOSE/RETURN via __close).
func finishOp(L *runtime.State, ci *runtime.CallInfo) error {
	f, proto := frameClosure(L, ci.Func)
	pc := ci.SavedPc
	if pc < 0 || pc >= len(proto.Code) {
		// golua54 boundary policy (vm.go header): structural violations
		// are Go-level diagnostics, never out-of-bounds accesses, never
		// Lua error values. The official reads *(savedpc-1) unchecked in
		// release builds; well-formed frames never violate this (a yield
		// interrupts an EXECUTING instruction).
		return &ErrIllegalInstruction{
			Pc: pc,
			Reason: "resume re-entry pc outside code range [0," +
				strconv.Itoa(len(proto.Code)) + ")",
		}
	}
	inst := proto.Code[pc]
	base := ci.Func + 1
	switch inst.Opcode() {
	case bytecode.OpMmBin, bytecode.OpMmBinI, bytecode.OpMmBinK:
		// lvm.c:828-831: setobjs2s(base + GETARG_A(*(savedpc-2)), --top).
		// The paired arithmetic is at pc-1 (SavedPc = the MMBIN index); its A
		// is the destination register the metamethod result belongs in.
		if pc == 0 {
			return &ErrIllegalInstruction{
				Pc:     pc,
				Reason: "MMBIN without the paired arithmetic instruction",
			}
		}
		pi := proto.Code[pc-1]
		slot := base + pi.A()
		L.Set(slot, L.Get(L.Top()-1))
		if err := L.SetTopUnfilled(L.Top() - 1); err != nil {
			return err
		}
		ci.SavedPc = pc + 1
		return nil

	case bytecode.OpUnm, bytecode.OpBnot, bytecode.OpLen,
		bytecode.OpGettabup, bytecode.OpGettable, bytecode.OpGeti,
		bytecode.OpGetfield, bytecode.OpSelf:
		// lvm.c:833-840: setobjs2s(base + GETARG_A(inst), --top). The
		// metamethod / finishget result sits at top-1; the destination is the
		// instruction's own A. (Probe y03/t09: a yield inside __index resumes
		// the GET with the metamethod result moved into R[A].)
		slot := base + inst.A()
		L.Set(slot, L.Get(L.Top()-1))
		if err := L.SetTopUnfilled(L.Top() - 1); err != nil {
			return err
		}
		ci.SavedPc = pc + 1
		return nil

	case bytecode.OpLt, bytecode.OpLe, bytecode.OpLti, bytecode.OpLei,
		bytecode.OpGti, bytecode.OpGei, bytecode.OpEq:
		// lvm.c:842-857: res = !isfalse(top-1); --top; CIST_LEQ clear+negate;
		// the following instruction is the JMP — skip it (savedpc++) when the
		// condition disagrees with k, run it otherwise. (Probe t03: the LE via
		// LT fallback negates; t04: EQ.)
		res := !L.Get(L.Top() - 1).IsFalse()
		if err := L.SetTopUnfilled(L.Top() - 1); err != nil {
			return err
		}
		if ci.Status&runtime.CistLeq != 0 { // lvm.c:845-848
			ci.Status &^= runtime.CistLeq // clear mark
			res = !res                    // negate ('<=' via '<')
		}
		// lvm.c:850 lua_assert(GET_OPCODE(*savedpc) == OP_JMP): the compiler
		// always follows a comparison with its jump. golua54 bounds-checks the
		// structural invariant instead of asserting (vm.go boundary policy).
		if pc+1 >= len(proto.Code) || proto.Code[pc+1].Opcode() != bytecode.OpJmp {
			return &ErrIllegalInstruction{
				Pc:     pc + 1,
				Reason: "comparison instruction not followed by OP_JMP",
			}
		}
		if res != (inst.K() != 0) { // lvm.c:852: condition failed?
			ci.SavedPc = pc + 2 // skip the jump instruction
		} else {
			ci.SavedPc = pc + 1 // run the jump
		}
		return nil

	case bytecode.OpConcat:
		// lvm.c:855-863: top = L->top-1 (the top when tryconcatTM was called);
		// total = top-1-(base+a); setobjs2s(top-2, top) puts the __concat
		// result in the first operand's slot; L->top = top-1; luaV_concat(total)
		// re-joins the remainder (may yield again). (Probe t05.)
		top := L.Top() - 1
		a := inst.A()
		total := (top - 1) - (base + a)
		L.Set(top-2, L.Get(top))
		if err := L.SetTopUnfilled(top - 1); err != nil {
			return err
		}
		// luaV_concat is an execCtx method (it reaches tryConcatTM/tostring);
		// build the frame's context exactly as Execute does. A re-yield inside
		// the re-concat travels the *YieldError back up through unroll.
		x := &execCtx{
			L:     L,
			ci:    ci,
			proto: proto,
			ups:   f.Closure.Upvalues,
			base:  base,
			fsize: ci.Top - base,
			code:  proto.Code,
			pc:    pc,
		}
		if err := x.luaVConcat(total); err != nil {
			return err
		}
		ci.SavedPc = pc + 1
		return nil

	case bytecode.OpClose:
		// lvm.c:864-867: savedpc-- (repeat). golua54: SavedPc unchanged — the
		// yielded __close already popped its tbc entry (VM-008 pop-before-call),
		// so re-running OP_CLOSE closes the remaining to-be-closed variables and
		// falls through. (Probe t07: LIFO close2 then close1 yields; resume
		// re-runs CLOSE with nothing left to close.)
		return nil

	case bytecode.OpReturn:
		// lvm.c:868-876: ra = base+A; L->top = ra + ci->u2.nres (the count
		// OP_RETURN k=1 saved, lvm.c:1731 — "in case the return is up to top");
		// savedpc-- (repeat). golua54: top = ra+Nres, SavedPc unchanged — the
		// re-run closes the remaining variables and completes the return.
		// (Probe t08.)
		ra := base + inst.A()
		if err := L.SetTopUnfilled(ra + ci.Nres); err != nil {
			return err
		}
		return nil

	case bytecode.OpCall, bytecode.OpTforcall:
		// lvm.c:877-883 default arm (no action): the official savedpc already
		// points past the call. golua54 advances explicitly — poscall placed
		// the results, so execution simply continues. (COR-002 arm.)
		ci.SavedPc = pc + 1
		return nil

	default:
		// lvm.c:881-883: the only other opcodes that can yield are TAILCALL,
		// SETTABUP, SETTABLE, SETI, SETFIELD — no stack action, continue at
		// pc+1. The SET family's metamethod (__newindex) already performed the
		// store inside the TM call (a raw-value TM cannot yield); TAILCALL's
		// yield-interaction shape is suppressed by the compiler (lparser.c:1826)
		// and the __close-during-tailcall boundary is COR-005.
		ci.SavedPc = pc + 1
		return nil
	}
}
