package vm

// VM-002 execution context, shared operand helpers, and dispatch routing.
//
// The official luaV_execute (lvm.c:1159) runs as one C function with a giant
// switch; golua54 keeps the same dispatch shape (a Go switch, ADR-0001) but
// factors the per-frame state into execCtx and each opcode family into its
// own file. The register window is the stack slice [base, ci.Top): base =
// ci.Func+1 (lvm.c:1174), fsize = ci.Top - base. Operand access mirrors the
// official RA/RB/RC/KB/KC/RKC macros (lvm.c:1072-1079); golua54 adds the
// window bounds the official release build leaves to lua_assert.
//
// Error anchoring: every structural violation returns *ErrIllegalInstruction
// at x.pc (the current instruction). The official currentpc points one past
// the current instruction and decoration subtracts one (ldebug.h:14);
// golua54's SavedPc is the current instruction itself (package doc), so
// errors anchor at x.pc directly.

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// execCtx is the per-frame execution state (official luaV_execute locals:
// cl, k, pc, base, ci). L/ci/proto/ups/base/fsize/code are fixed for the
// frame; pc/next/done track the dispatch.
type execCtx struct {
	L     *runtime.State
	ci    *runtime.CallInfo
	proto *bytecode.Proto
	ups   []*runtime.Upvalue // closure upvalues (official cl->upvals, lvm.c:1163)
	base  int                // register-window base = ci.Func+1 (lvm.c:1174)
	fsize int                // window size = ci.Top - base
	code  []bytecode.Instruction

	pc   int  // current instruction index (x.pc; errors anchor here)
	next int  // next instruction index (default pc+1; handlers override)
	done bool // frame returned (official 'goto ret')

	// trap mirrors the official luaV_execute local 'trap' (lvm.c:1166):
	// the fetch gate that decides whether luaG_traceexec runs before the
	// next instruction (vmfetch, lvm.c:1146-1152). Armed at frame entry
	// (startfunc: trap = L->hookmask + tracecall), re-synced from the
	// frame's Trap bit at the official's updatetrap points (syncTrap), and
	// re-armed from the live mask at the recursive-Execute seam (the
	// official's 'returning:' carry-over). STD-009.
	trap bool
}

// syncTrap mirrors updatetrap (lvm.c:1083): re-read the frame's trap bit
// into the fetch-gate local. The official's sync points are dojump
// (lvm.c:1096: JMP and the conditional-jump tails), the Protect wrappers
// around call-capable operations (lvm.c:1127 — the metamethod seams in
// tmmeta.go, concat, objlen, TFORCALL, VARARG, the RETURN close path),
// the post-C-call arm (lvm.c:1691) and FORLOOP (lvm.c:1808). The
// signal-safety rationale (lvm.c:1093-1095: "Without it, the local copy of
// 'trap' could never change") carries over: a mid-frame lua_sethook
// (settraps, ldebug.c:142) or a traceexec self-clear only reaches this
// frame at a sync point. The Lua-callee seam is the one official point
// WITHOUT a sync — the recursive Execute mirrors 'goto startfunc'/
// 'returning:', where the caller resumes with the callee's last trap
// value; that value equals a fresh (LINE|COUNT) mask read (the seam
// re-arms from the mask), so no per-instruction cost is paid here.
func (x *execCtx) syncTrap() { x.trap = x.ci.Trap }

// maxTagLoop caps the __index/__newindex chain walks (official MAXTAGLOOP,
// lvm.h:49). Exceeding it means a cycle ('__index'/'__newindex' pointing at
// themselves). The '__call' cap is separate: runtime.maxCallChain (call.go)
// — the official tryfuncTM retry runs in the call machinery (ldo.c), not in
// the VM loop.
const maxTagLoop = 2000

// Metamethod event numbers — the official TMS enum (lobject.h), matching the
// bytecode.EventNames order. The tests pin the same numbering independently
// with their own tms* literals (exec_test.go).
const (
	tmIndex = iota
	tmNewindex
	tmGC
	tmMode
	tmLen
	tmEq
	tmAdd
	tmSub
	tmMul
	tmMod
	tmPow
	tmDiv
	tmIDiv
	tmBand
	tmBor
	tmBxor
	tmShl
	tmShr
	tmUnm
	tmBnot
	tmLt
	tmLe
	tmConcat
	tmCall
	tmClose
	numTMEvents
)

// --- operand access (official RA/RB/RC/KB/KC/RKC macros, lvm.c:1072-1079) ---

// regIdx resolves register reg to an absolute stack index, bounds-checking
// the frame window [0, fsize). field names the operand in the diagnostic
// ("A", "B", "C", "A+1", "A+B").
func (x *execCtx) regIdx(reg int, field string) (int, error) {
	if reg < 0 || reg >= x.fsize {
		return 0, x.illegal("register " + field + "=" + strconv.Itoa(reg) +
			" outside frame window [0," + strconv.Itoa(x.fsize) + ")")
	}
	return x.base + reg, nil
}

// getReg reads register reg (window-checked).
func (x *execCtx) getReg(reg int, field string) (value.Value, error) {
	idx, err := x.regIdx(reg, field)
	if err != nil {
		return value.Nil(), err
	}
	return x.L.Get(idx), nil
}

// getK reads constant-pool entry index, bounds-checked at the current pc.
func (x *execCtx) getK(index int) (value.Value, error) {
	return x.getKAt(index, x.pc)
}

// getKAt is getK anchored at an explicit pc. OP_LOADKX carries its constant
// index in the following OP_EXTRAARG word, so an invalid index blames that
// word (the official reads GETARG_Ax(*++pc), lvm.c:1216-1222).
func (x *execCtx) getKAt(index, pc int) (value.Value, error) {
	n := len(x.proto.K)
	if index < 0 || index >= n {
		return value.Nil(), &ErrIllegalInstruction{
			Pc: pc,
			Reason: "constant index " + strconv.Itoa(index) +
				" outside constant pool [0," + strconv.Itoa(n) + ")",
		}
	}
	return x.proto.K[index], nil
}

// stringKey reads constant c and requires a string — the string-key forms
// (GETFIELD/SETFIELD/GETTABUP/SETTABUP). The official tsvalue(KC(i)) assumes
// the compiler placed a string there; golua54 reports instead.
func (x *execCtx) stringKey(c int) (value.Value, error) {
	v, err := x.getK(c)
	if err != nil {
		return value.Nil(), err
	}
	if !v.IsString() {
		return value.Nil(), x.illegal("constant index " + strconv.Itoa(c) + " is not a string")
	}
	return v, nil
}

// getKNumber reads constant c and requires a number — the K-operand
// arithmetic forms (official lua_assert(ttisnumber(v2)), lvm.c:955/985).
func (x *execCtx) getKNumber(c int) (value.Value, error) {
	v, err := x.getK(c)
	if err != nil {
		return value.Nil(), err
	}
	if !v.IsNumber() {
		return value.Nil(), x.illegal("constant index " + strconv.Itoa(c) + " is not a number")
	}
	return v, nil
}

// getKInteger reads constant c and requires an integer — the bitwise
// K-forms. op_bitwiseK does i2 = ivalue(v2) without conversion (lvm.c:997):
// the compiler only places integer constants there.
func (x *execCtx) getKInteger(c int) (value.Value, error) {
	v, err := x.getK(c)
	if err != nil {
		return value.Nil(), err
	}
	if v.Kind() != value.KindInt {
		return value.Nil(), x.illegal("constant index " + strconv.Itoa(c) + " is not an integer")
	}
	return v, nil
}

// rkValue resolves an RK operand (official RKC(i), lvm.c:1079): k=1 reads
// the constant pool at index c, k=0 reads register c.
func (x *execCtx) rkValue(c, k int) (value.Value, error) {
	if k != 0 {
		return x.getK(c)
	}
	return x.getReg(c, "C")
}

// upvalueValue resolves upvalue b (official cl->upvals[b]->v.p, lvm.c:1257):
// bounds-checked (upvalueAt, exec_closure.go) then dereferenced (open
// upvalues read their stack slot — runtime.UpvalueValue).
func (x *execCtx) upvalueValue(b int) (value.Value, error) {
	uv, err := x.upvalueAt(b)
	if err != nil {
		return value.Nil(), err
	}
	return x.L.UpvalueValue(uv), nil
}

// illegal builds an *ErrIllegalInstruction at the current pc (golua54
// boundary policy: structural violations are Go-level diagnostics, never
// panics, never Lua error values — package doc).
func (x *execCtx) illegal(reason string) error {
	return &ErrIllegalInstruction{Pc: x.pc, Reason: reason}
}

// illegalAt builds an *ErrIllegalInstruction at an explicit pc.
func (x *execCtx) illegalAt(pc int, reason string) error {
	return &ErrIllegalInstruction{Pc: pc, Reason: reason}
}

// raiseRunError raises a Lua error value with the official message and
// decoration rule (runtime.RaiseRunError <- luaG_runerror, ldebug.c:848).
func (x *execCtx) raiseRunError(msg string) error {
	return x.L.RaiseRunError(msg)
}

// isArithOpcode reports whether op is one of the register-form binary
// arithmetic opcodes OP_ADD..OP_SHR (the official MMBIN pairing asserts
// OP_ADD <= GET_OPCODE(pi) <= OP_SHR, lvm.c:1524).
func isArithOpcode(op bytecode.OpCode) bool {
	return op >= bytecode.OpAdd && op <= bytecode.OpShr
}

// dispatch routes the current instruction to its opcode family (vmdispatch,
// ADR-0001: Go switch). VM-008 completed the official opcode enum — every
// value below NumOpcodes has a handler; the default branch only sees a
// MALFORMED code word (hand-built or untrusted bytecode) and reports it as
// *ErrIllegalInstruction (the default-branch comment below carries the
// rationale).
func (x *execCtx) dispatch(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpMove, bytecode.OpLoadi, bytecode.OpLoadf, bytecode.OpLoadk,
		bytecode.OpLoadkx, bytecode.OpLoadfalse, bytecode.OpLfalseSkip,
		bytecode.OpLoadtrue, bytecode.OpLoadnil:
		return x.execLoad(op, i)

	case bytecode.OpGettabup, bytecode.OpGettable, bytecode.OpGeti,
		bytecode.OpGetfield, bytecode.OpSettabup, bytecode.OpSettable,
		bytecode.OpSeti, bytecode.OpSetfield, bytecode.OpNewtable, bytecode.OpSelf:
		return x.execTable(op, i)

	case bytecode.OpAddi, bytecode.OpShri, bytecode.OpShli,
		bytecode.OpAddk, bytecode.OpSubk, bytecode.OpMulk, bytecode.OpModk,
		bytecode.OpIdivk, bytecode.OpPowk, bytecode.OpDivk,
		bytecode.OpBandk, bytecode.OpBork, bytecode.OpBxork,
		bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpMod,
		bytecode.OpPow, bytecode.OpDiv, bytecode.OpIdiv,
		bytecode.OpBand, bytecode.OpBor, bytecode.OpBxor, bytecode.OpShl, bytecode.OpShr,
		bytecode.OpMmBin, bytecode.OpMmBinI, bytecode.OpMmBinK,
		bytecode.OpUnm, bytecode.OpBnot, bytecode.OpNot, bytecode.OpLen:
		return x.execArith(op, i)

	case bytecode.OpJmp, bytecode.OpEq, bytecode.OpEqk, bytecode.OpEqi,
		bytecode.OpLt, bytecode.OpLe, bytecode.OpLti, bytecode.OpLei,
		bytecode.OpGti, bytecode.OpGei, bytecode.OpTest, bytecode.OpTestset:
		return x.execCompare(op, i)

	case bytecode.OpConcat:
		return x.execConcat(i)

	case bytecode.OpReturn, bytecode.OpReturn0, bytecode.OpReturn1:
		return x.execReturn(i)

	case bytecode.OpCall, bytecode.OpTailcall:
		return x.execCall(op, i)

	case bytecode.OpForprep, bytecode.OpForloop, bytecode.OpTforprep,
		bytecode.OpTforcall, bytecode.OpTforloop:
		return x.execFor(op, i)

	case bytecode.OpClosure, bytecode.OpGetupval, bytecode.OpSetupval,
		bytecode.OpClose:
		return x.execClosure(op, i)

	case bytecode.OpTbc:
		return x.execTbc(i)

	case bytecode.OpVararg, bytecode.OpVarargprep:
		return x.execVararg(op, i)

	case bytecode.OpSetlist:
		return x.execSetlist(i)

	case bytecode.OpExtraarg:
		// The official lua_assert(0) (lvm.c:1900-1901): OP_EXTRAARG is
		// consumed by its preceding instruction (OP_NEWTABLE, OP_LOADKX,
		// OP_SETLIST); a standalone one is malformed code.
		return x.illegal("OP_EXTRAARG is consumed by its preceding instruction")

	default:
		// VM-008 completed the official opcode enum: every value below
		// NumOpcodes has a handler, so this branch only sees a MALFORMED
		// code word (a proto built by hand or by untrusted bytecode —
		// Phase 9 will validate those before execution). The package
		// boundary policy classifies structural violations as
		// *ErrIllegalInstruction (pc range, register window); the opcode
		// is named numerically because OpCode.String() panics out of
		// range. Fail loudly — never pretend to run (CLAUDE.md §6).
		return x.illegal("opcode " + strconv.Itoa(int(op)) +
			" is outside the official enum [0," + strconv.Itoa(int(bytecode.NumOpcodes)) + ")")
	}
}

// execReturn runs the return family: OP_RETURN (lvm.c:1724-1744) plus the
// single-result specializations OP_RETURN0 (bare 'return') and OP_RETURN1
// ('return R[A]', lvm.c:1746-1783). The official gives RETURN0/1 inlined
// poscall fast paths (hookmask aside — no return hook exists yet): RETURN0
// pops the frame, sets top = base-1 = ci->func and nil-fills ci->nresults
// slots (lvm.c:1754-1760); RETURN1 moves R[A] to the func slot, top = base,
// then nil-pads to nresults (lvm.c:1771-1783). Both shapes are exactly
// runtime.State.moveResults/Poscall (moveresults, ldo.c:459-504), so this
// shared implementation covers all three: luaK_ret emits B = nret+1 for
// every form (lcode.c:215), hence n = B-1 is 0 / 1 / nret; and luaK_finish
// promotes RETURN0/1 to OP_RETURN whenever the function is vararg or needs
// close (lcode.c:1854-1859), so compiled code always arrives here with
// C = 0 and k = 0 for the two specializations. A hand-built proto that
// violates that gets the OP_RETURN treatment (vararg func restore / close
// boundary) — a documented superset; the official ignores C/k for these
// two opcodes. The window check, vararg func restore, raw top set, and
// poscall mirror the official OP_RETURN case; k=1 (top lift + the
// upvalue/__close chain, VM-008) is implemented inline below. The window
// check yields to the freereg bound for the zero-result form: the official
// emits A = freereg for bare returns and never validates it (RA(i) is
// unchecked arithmetic; freereg ≤ maxstack) — see the n == 0 arm.
func (x *execCtx) execReturn(i bytecode.Instruction) error {
	n := i.B() - 1 // number of results (lvm.c:1726)
	var aIdx int
	if n == 0 {
		// Zero-result form (B == 1): A is the freereg slot, not a live
		// register. luaK_ret emits A = freereg at body end (lparser.c:760)
		// and luaK_finish promotes RETURN0/1 to OP_RETURN in place
		// (lcode.c:1854-1859) keeping that A — freereg ≤ maxstack, so the
		// legitimate form places A at [0, fsize], exactly ONE PAST the
		// register window when the body's last local fills the top slot:
		// the official disassembly of "local x = 1 / local y = 2 / local z = 3"
		// is "RETURN 3 1 1" over a 3-slot window (probe 2026-12-19,
		// reference build), and the reference runs it clean. The official
		// never validates A here: RA(i) is unchecked pointer arithmetic
		// (lvm.c:1725) and its only use — "L->top.p = ra + n" (lvm.c:1741) —
		// is overwritten by poscall. golua54 keeps the freereg slot but
		// rejects anything beyond the proto's maxstack: no official compiler
		// emits it (freereg ≤ maxstack), so it is a hand-built or corrupted
		// proto — report, never trust (the package's structural-violation
		// policy).
		if a := i.A(); a < 0 || a > x.fsize {
			return x.illegal("register A=" + strconv.Itoa(a) +
				" beyond the bare-return freereg bound [0," + strconv.Itoa(x.fsize) + "]")
		}
		aIdx = x.base + i.A()
	} else {
		// Result-reading forms (fixed n >= 1 or the B == 0 variable form): A
		// names real registers — window-check.
		var err error
		aIdx, err = x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
	}
	if n < 0 { // B=0: not fixed — take what is available (lvm.c:1728-1729)
		n = x.L.Top() - aIdx
		if n < 0 {
			// Malformed frame geometry (ra above top): the official release
			// would corrupt the caller area; golua54 reports instead.
			return x.illegal("negative result count (ra above top)")
		}
	}
	if i.K() != 0 {
		// k=1: open upvalues and to-be-closed variables may exist at the
		// return point (VM-008, official lvm.c:1724-1744 verbatim):
		//   ci->u2.nres = n      yield accounting (lvm.c:1731) — the RETURN
		//                        finishOp arm (lvm.c:873-879) restores
		//                        top = ra+nres when a yield inside the __close
		//                        chain is resumed (probe t08);
		//   top lift             raise top to ci->top so the __close call
		//                        area (CLOSEKTOP placement: at L->top) pushes
		//                        above the frame;
		//   luaF_close(base, CLOSEKTOP, 1)
		//                        close upvalues + run the __close chain
		//                        (runtime.Close CloseTop: errobj forced nil —
		//                        probe t01 "err=nil"). The official Protect
		//                        wrapper converges with golua54's boundary: a
		//                        failing __close unwinds Execute to the
		//                        protection boundary, which owns the retry
		//                        (luaD_closeprotected, ldo.c:954-972).
		x.ci.Nres = n // ci->u2.nres = n (lvm.c:1731)
		if x.L.Top() < x.ci.Top {
			if err := x.L.SetTopUnfilled(x.ci.Top); err != nil {
				return err
			}
		}
		if err := x.L.Close(x.base, runtime.CloseTop, nil, true); err != nil {
			return err
		}
		// updatetrap (lvm.c:1736): the __close chain can run arbitrary code
		// (including sethook); the official's updatestack after it re-reads
		// ra because Close may move the stack — golua54's aIdx is an index
		// (frame.go), so the trap sync is the whole mirror.
		x.syncTrap()
	}
	if c := i.C(); c != 0 {
		// Vararg function: restore 'func' over the vararg region so results
		// land on the original function slot (ci->func -= nextraargs +
		// nparams1, lvm.c:1739-1740; C = numparams+1, layout in frame.go).
		x.ci.Func -= x.ci.NextraArgs + c
	}
	if err := x.L.SetTopUnfilled(aIdx + n); err != nil {
		return err // L->top = ra+n, raw set (lvm.c:1741)
	}
	if err := x.L.Poscall(n); err != nil { // luaD_poscall: results + frame pop (lvm.c:1742)
		return err // the return hook threw: frame leaks to the boundary
	}
	// The official's updatetrap (lvm.c:1743) feeds the 'goto ret' carry-
	// over only — the frame dies here (x.done), and the caller's seam
	// re-arms the gate (exec_call.go).
	x.done = true // frame returned: official 'goto ret' (lvm.c:1744)
	return nil
}
