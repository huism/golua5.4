package vm

// VM-003 vararg execution: OP_VARARG (lvm.c:1884-1889 + luaT_getvarargs
// ltm.c:258-271), OP_VARARGPREP (lvm.c:1890-1898 + luaT_adjustvarargs
// ltm.c:238-255). The frame geometry is documented in frame.go; the two
// opcodes are the runtime half of it — VARARGPREP runs as the FIRST
// instruction of every vararg function and shifts the frame so the fixed
// parameters sit on the new base with the extra arguments below the virtual
// func slot, and VARARG reads that region back out.
//
// The official Protect/ProtectNT wrappers around the two helpers exist for
// stack-growth errors and hooks; golua54 propagates the growth error
// directly (SetTopUnfilled/CheckStack) and mirrors the wrappers' updatetrap
// sync (STD-009) — plus VARARGPREP's call-hook block (lvm.c:1893-1894).

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// execVararg runs the vararg family.
func (x *execCtx) execVararg(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpVararg:
		return x.execVarargInstr(i)
	case bytecode.OpVarargprep:
		return x.execVarargprep(i)
	default:
		return x.illegal("opcode " + op.String() + " in vararg family")
	}
}

// execVarargInstr runs OP_VARARG (lvm.c:1884-1889): copy the extra
// arguments to R[A].., wanted count C-1 (C=0 -> MultRet: all of them).
//
// luaT_getvarargs (ltm.c:258-271): the vararg region sits at
// [ci.Func-nextra, ci.Func) below the virtual func slot; min(wanted,
// nextra) values are copied there and the remainder nil-padded. With
// wanted < 0 the official also sets top = where+nextra so the NEXT
// instruction counts arguments from top — that is the OP_CALL B=0 case
// (vararg forwarding `f(...)`: lvm.c:1687 "previous instruction set top").
func (x *execCtx) execVarargInstr(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	wanted := i.C() - 1 // required results (C=0 -> MultRet)
	nextra := x.ci.NextraArgs
	if wanted < 0 {
		wanted = nextra // get all extra arguments available (ltm.c:262)
		// The official Protect (lvm.c:1887) wraps luaT_getvarargs with
		// savestate (lvm.c:1120,1127): L->top = ci->top — the frame bound —
		// BEFORE the call. The raise must precede the checkstackGCp step
		// inside (ltm.c:263 -> ldo.h:48-52: growStack runs luaC_checkGC
		// ahead of the growth, with top not yet advanced): a step that
		// reaches the finalizer phase pushes the __gc call at L->top
		// (lgc.c:924-925: setobj2s(L, L->top.p++, tm/v)), and the atomic
		// dead-slice clearing wipes [top, stack_last) (traversethread,
		// lgc.c:649-650). The frame window [base, ci->top) is live while
		// L->top sits at base+nfix after OP_VARARGPREP — every register the
		// current expression already wrote above top would be destroyed.
		// The same raise pattern guards the OP_CLOSURE/OP_CONCAT/OP_NEWTABLE
		// step sites (exec_closure.go, exec_concat.go, exec_table.go).
		// Regression: official files.lua bug-in-5.3.1 block — testerr's
		// select("#", ...) under GC pressure lost 'select' to a finalizer
		// push at the stale top; pinned by tests/integration/vararg_gc_raise_test.go.
		if x.ci.Top > x.L.Top() {
			if err := x.L.SetTopUnfilled(x.ci.Top); err != nil {
				return err
			}
		}
		// checkstackGCp + L->top = where+nextra (ltm.c:263-264): the next
		// instruction (OP_CALL B=0) counts arguments from top. SetTopUnfilled
		// grows bound-checked; "stack overflow" beyond the budget propagates.
		if err := x.L.SetTopUnfilled(ra + nextra); err != nil {
			return err
		}
	}
	// Window guard for the fixed-count writes: the compiler reserves the
	// C-1 destination registers (adjustlocalvars); hand-built violations
	// are reported. The MultRet path above is exempt — its destinations are
	// the call area, which may legitimately sit above ci.Top (top-driven,
	// like the official checkstackGCp).
	if i.C() > 0 && ra+wanted > x.base+x.fsize {
		return x.illegal("vararg destinations exceed frame window [0," +
			strconv.Itoa(x.fsize) + ")")
	}
	// The two official loops verbatim (ltm.c:265-268): copy min(wanted,
	// nextra) values from the vararg region, then COMPLETE the required
	// results with nil up to the full requested count — `local a, b = ...`
	// with one extra argument must leave b nil, not the register's old
	// content.
	for j := 0; j < wanted; j++ {
		if j < nextra {
			x.L.Set(ra+j, x.L.Get(x.ci.Func-nextra+j))
		} else {
			x.L.Set(ra+j, value.Nil())
		}
	}
	// Protect sync (lvm.c:1887: Protect(luaT_getvarargs)): the wrapper's
	// updatetrap runs after the expression.
	x.syncTrap()
	return nil
}

// execVarargprep runs OP_VARARGPREP (lvm.c:1890-1898): luaT_adjustvarargs
// (ltm.c:238-255) then updatebase (lvm.c:1896). The frame shift:
//
//	actual = top - func - 1           number of arguments (ltm.c:241)
//	nextra = actual - nfixparams      extra arguments (ltm.c:242-243)
//	ci.NextraArgs = nextra
//	copy func + the nfix fixed params to [top, top+1+nfix)
//	                                   — they land on the new func slot and
//	                                   the new R[0..nfix-1] after the shift
//	                                   (the official nils the originals;
//	                                   C-GC bookkeeping only — Go's GC
//	                                   traces the whole stack slice, frame.go)
//	ci.Func += actual+1; ci.Top += actual+1   the "virtual func" shift
//	                                   (ltm.c:250-251; the vararg values then
//	                                   sit at [func-nextra, func))
//	base = func+1                     updatebase: the frame has a new base
//
// fsize is unchanged: ci.Top and base shift by the same amount. At
// VARARGPREP time top = func+1+max(narg, nfix) (precall nil-pads the fixed
// params), so nextra = max(0, narg-nfix) — exactly the official. The
// luaD_checkstack(maxstacksize+1) covers the 1+nfix copy writes under the
// compiler invariant nfix <= maxstacksize; hand-built protos get the wider
// guarantee (ltm.c:244).
func (x *execCtx) execVarargprep(i bytecode.Instruction) error {
	if i.A() < 0 || i.A() >= x.fsize {
		// A = numparams (the official passes GETARG_A(i) as nfixparams and
		// reads the params from the frame); a hand-built proto whose A is
		// outside its own window cannot have its parameters addressed.
		return x.illegal("OP_VARARGPREP A=" + strconv.Itoa(i.A()) +
			" outside frame window [0," + strconv.Itoa(x.fsize) + ")")
	}
	ci := x.ci
	nfix := i.A()
	actual := x.L.Top() - ci.Func - 1 // number of arguments (ltm.c:241)
	if actual < 0 {
		// Malformed frame geometry (top below the func slot): the official
		// would compute a negative nextra and corrupt; golua54 reports.
		return x.illegal("negative argument count (top below func slot)")
	}
	nextra := actual - nfix // number of extra arguments (ltm.c:242-243)
	ci.NextraArgs = nextra
	// luaD_checkstack(L, p->maxstacksize + 1) (ltm.c:244): the copy writes
	// 1+nfix values above top.
	ensure := x.proto.MaxStacksize + 1
	if nfix+1 > ensure {
		ensure = nfix + 1
	}
	if err := x.L.CheckStack(ensure); err != nil {
		return err // "stack overflow" beyond the budget
	}
	// Copy the func slot and the fixed params up to [top, top+1+nfix):
	// they land on the new func slot and the new R[0..nfix-1] after the
	// shift. The official advances top by 1+nfix during the copy (the
	// setobjs2s target is top.p++ each time); golua54 sets it once after.
	top := x.L.Top()
	for k := 0; k <= nfix; k++ {
		x.L.Set(top+k, x.L.Get(ci.Func+k))
	}
	ci.Func += actual + 1 // the "virtual func" shift (ltm.c:250)
	ci.Top += actual + 1
	if err := x.L.SetTopUnfilled(top + nfix + 1); err != nil {
		return err
	}
	// ProtectNT sync (lvm.c:1891) + the vararg call-hook block (lvm.c:1893-
	// 1894): vararg functions defer their CALL event to HERE — tracecall
	// returned the trap on but fired nothing for them ("otherwise, they
	// could call a line/count hook before the call hook", ldebug.c:908),
	// and the hook call happens AFTER the frame shift so the callee's
	// parameters are in place. oldpc = 1: "next opcode will be seen as a
	// 'new' line" — the frame's first real instruction follows the shift.
	x.syncTrap()
	if x.trap {
		if err := x.L.HookCall(ci); err != nil {
			return err // the hook threw: frame leaks to the boundary
		}
		x.L.SetOldPc(1)
	}
	// updatebase (lvm.c:1896): the function has a new base after
	// adjustment. fsize (= ci.Top - base) is unchanged.
	x.base = ci.Func + 1
	return nil
}
