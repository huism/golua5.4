package vm

// VM-003 call opcodes: OP_CALL (lvm.c:1681-1697) and OP_TAILCALL
// (lvm.c:1698-1723) plus the Lua frame rewrite of luaD_pretailcall
// (ldo.c:569-603).
//
// Frame switching (recursive Execute): the official OP_CALL prepares the
// callee frame with luaD_precall and runs it inside the SAME C loop
// ('ci = newci; goto startfunc', lvm.c:1692-1694); OP_TAILCALL's Lua branch
// rewrites the current frame in place ('goto startfunc', lvm.c:1716-1717).
// golua54 mirrors the first with a recursive Execute — the callee's RETURN
// (x.done) makes Execute return and the caller's loop resumes right after
// the CALL instruction — which is observationally identical to the official
// startfunc/'returning:' pair and subsumes the CIST_FRESH test at 'ret:'
// (lvm.c:1785): every Execute stops at its own frame boundary and the Go
// caller resumes. The tail call instead rewrites the frame in place and
// RELOADS the execCtx (no Go-stack growth at all): a chain of 2M tail calls
// runs in a single Go frame (KI-015 recheck, task VM-003).
//
// nCcalls discipline (VM-003 task line): luaV_execute never touches nCcalls
// — OP_CALL routes through runtime.Precall (frame preparation only, no
// budget), OP_TAILCALL's C branch through runtime.PrecallC (precallC, no
// budget), matching the official link edges exactly. Only C-entry calls
// (TFORCALL's luaD_call, the host API, and VM-007's metamethod invocations —
// callTMres/callTM route through runtime.Call exactly like the official
// luaD_call, ldo.c:672; probe p12: a self-recursive __add dies with "C stack
// overflow") consume the LUAI_MAXCCALLS budget. Deep Lua recursion is bounded
// by the stack budget instead: PrecallLua's CheckStack(fsize) raises "stack
// overflow" at the same point the official luaD_growstack does (ldo.c:289-294).

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// execCall runs the call family: OP_CALL and OP_TAILCALL.
func (x *execCtx) execCall(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpCall:
		return x.execCallInstr(i)
	case bytecode.OpTailcall:
		return x.execTailcall(i)
	default:
		return x.illegal("opcode " + op.String() + " in call family")
	}
}

// execCallInstr runs OP_CALL (lvm.c:1681-1697): prepare the call of the
// function at R[A] with its arguments at R[A+1..], then run a Lua callee in
// a recursive Execute (official 'goto startfunc') or let precallC run a
// native callee inline (official 'updatetrap; vmbreak'). The savepc hook
// around precall is Phase 5/8.
func (x *execCtx) execCallInstr(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	b := i.B()
	nresults := i.C() - 1 // C=0 -> MultRet (LUA_MULTRET, lvm.c:1684)
	if b != 0 {
		// top signals the number of arguments (lvm.c:1685-1686).
		if err := x.L.SetTopUnfilled(ra + b); err != nil {
			return err
		}
	}
	// b == 0: the previous instruction set top — OP_VARARG C=0 (vararg
	// forwarding, ltm.c:258-271) or a nested MULTRET call whose results are
	// exactly the arguments (lvm.c:1687 comment).
	ci, err := x.L.Precall(ra, nresults)
	if err != nil {
		// Non-function value: runtime.Precall runs the official tryfuncTM
		// retry chain (ldo.c:640-642) and raises the call error on a dead
		// end (or the KI-019 chain cap on a cycle).
		return err
	}
	if ci != nil {
		// Lua callee: official 'ci = newci; goto startfunc' — the recursive
		// Execute runs the frame to its RETURN (x.done), then this loop
		// resumes at the next instruction (x.next default pc+1).
		if err := Execute(x.L, ci); err != nil {
			return err
		}
		// The official's frame switch carries the callee's last trap value
		// into the caller's continuation ('returning:' /* trap already
		// set*/, lvm.c:1178/1787-1790) — no updatetrap on this path. That
		// value equals a fresh (LINE|COUNT) mask read: the callee's frame
		// bit is 1 exactly while a line/count hook is armed (tracecall/
		// traceexec/settraps keep it in step, and the callee's own fetch
		// gate clears it the moment the mask drops), so re-arm the gate
		// from the live mask. STD-009.
		x.trap = x.L.GetHookMask()&(runtime.MaskLine|runtime.MaskCount) != 0
		return nil
	}
	// Native ran inline (precallC + poscall): updatetrap (lvm.c:1691:
	// "C call; nothing else to be done") — the native may have re-armed
	// hooks (settraps marked this frame).
	x.syncTrap()
	return nil
}

// execTailcall runs OP_TAILCALL (lvm.c:1698-1723): a 'return f(...)' in
// tail position replaces the current frame instead of nesting. Operand
// semantics (lopcodes.h:296): B = number of arguments + 1 (counting the
// function), C = number of parameters + 1 (0 for a non-vararg callee... the
// compiler emits C = numparams+1 so 'delta' can undo the vararg shift),
// k=1 closes the current frame's open upvalues first.
func (x *execCtx) execTailcall(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	b := i.B() // number of arguments + 1 (function included) (lvm.c:1700)
	nparams1 := i.C()
	// delta: virtual 'func' - real 'func' (vararg functions) (lvm.c:1703).
	// C = numparams+1 and nextraargs = actual - numparams, so
	// delta = actual + 1 = the VARARGPREP shift (ltm.c:250).
	delta := 0
	if nparams1 != 0 {
		delta = x.ci.NextraArgs + nparams1
	}
	if b != 0 {
		if err := x.L.SetTopUnfilled(ra + b); err != nil {
			return err
		}
	} else {
		// Previous instruction (OP_VARARG C=0) set top: the arguments are
		// [ra+1, top) (lvm.c:1706-1708; the official lua_assert on the
		// preceding OP_VARARG is structural — golua54 validates the frame
		// geometry instead: b >= 1 because top > ra holds for any call).
		b = x.L.Top() - ra
		if b < 1 {
			return x.illegal("negative tail-call argument count (ra at or above top)")
		}
	}
	if i.K() != 0 {
		// k=1: close the current frame's open upvalues before the frame is
		// rewritten (luaF_closeupval, lvm.c:1712-1715). The official also
		// asserts no pending to-be-closed variables AT OR ABOVE base
		// (lvm.c:1714, lua_assert(tbclist.p < base)): the compiler suppresses
		// tbc entries at tail-call points (retstat close handling,
		// lparser.c:1826), so the assertion holds for compiled code — and a
		// hand-built proto that violates it would rewrite the frame over a
		// live tbc slot (release-build corruption). golua54 reports instead.
		x.L.CloseUpvalues(x.base)
		if head, ok := x.L.TbcHead(); ok && head >= x.base {
			return x.illegal("pending to-be-closed variable at or above the tail-call base")
		}
	}
	v := x.L.Get(ra)
	f, ok := runtime.AsFunction(v)
	if !ok {
		// Official default branch (luaD_pretailcall, ldo.c:596-601):
		// 'func = tryfuncTM(L, func); narg1++; goto retry' — the __call
		// chain walk. ResolveCallChain installs each metamethod AT ra (shifting
		// [ra, top) up one slot per hop — probe p09: each hop's value becomes
		// a leading argument), so the terminal function's argument count is
		// re-derived from top: the official narg1++ per hop is equivalent to
		// top-ra after the shifts.
		v, _, err := x.L.ResolveCallChain(ra)
		if err != nil {
			return err // dead end: the official call error; cycle: KI-019 cap
		}
		f, _ = runtime.AsFunction(v) // ResolveCallChain contract: function on success
		b = x.L.Top() - ra           // narg1 after the chain shift (ldo.c:599)
	}
	switch {
	case f.Closure != nil:
		return x.preallTailcallLua(ra, b, delta)
	case f.Native != nil:
		return x.preallTailcallC(ra, delta, f.Native)
	default:
		// A *Function carrying neither payload is a programming error, not
		// a Lua value (ADR-0008 case (a)): panic; protection boundaries
		// convert it to a Lua error (same rule as runtime.Precall).
		panic("vm: Function value with neither native nor closure payload")
	}
}

// preallTailcallLua rewrites the current frame in place for the Lua closure
// at ra — the official luaD_pretailcall LUA_VLCL branch (ldo.c:577-594)
// line by line, then the 'goto startfunc' reload (lvm.c:1716-1717 +
// lvm.c:1168-1177: cl/k/pc/base re-derived from the rewritten ci):
//
//	checkstackGCp(L, fsize - delta, func)   guarantee the new window fits
//	                                        (ldo.c:581; the official macro
//	                                        grows when fewer than fsize-
//	                                        delta slots are free above top;
//	                                        with func+1 <= top the new
//	                                        frame end func+1+fsize then
//	                                        lands within the stack)
//	ci->func -= delta                       restore 'func' (vararg shift)
//	for i < narg1: move func+i <- ra+i      function and arguments down
//	                                        (forward copy, overlap-safe:
//	                                        dest <= src, same direction as
//	                                        the official setobjs2s loop)
//	nil-pad func+b.. up to nfixparams       complete missing arguments
//	ci->top = func + 1 + fsize              new frame window end
//	ci->savedpc = 0                         start at instruction 0
//	ci->callstatus |= CIST_TAIL             official CIST_TAIL (ldo.c:592)
//	L->top = func + narg1                   top for the new frame
//
// No frame is pushed and no Go frame is entered: the loop reloads this
// execCtx from the rewritten frame and continues at instruction 0 — deep
// tail-call recursion executes in constant Go-stack space (KI-015).
func (x *execCtx) preallTailcallLua(ra, b, delta int) error {
	proto := frameProto(x.L, ra) // contract-checked (*bytecode.Proto)
	fsize := proto.MaxStacksize
	nfixparams := proto.NumParams
	if err := x.L.CheckStack(fsize - delta); err != nil {
		return err // "stack overflow" beyond the budget (ldo.c:581)
	}
	x.ci.Func -= delta // restore 'func' (if vararg) (ldo.c:582)
	for i := 0; i < b; i++ {
		x.L.Set(x.ci.Func+i, x.L.Get(ra+i)) // move down function and arguments
	}
	for ; b <= nfixparams; b++ {
		x.L.Set(x.ci.Func+b, value.Nil()) // complete missing arguments (ldo.c:585-586)
	}
	x.ci.Top = x.ci.Func + 1 + fsize // top for the new function (ldo.c:587)
	x.ci.SavedPc = 0                 // ci->u.l.savedpc = p->code (ldo.c:589)
	x.ci.Status |= runtime.CistTail  // official CIST_TAIL (ldo.c:592)
	if err := x.L.SetTopUnfilled(x.ci.Func + b); err != nil {
		return err // L->top = func+narg1 (ldo.c:593)
	}
	// 'goto startfunc' (lvm.c:1168-1177): reload the execution context from
	// the rewritten frame. The closure now sits at the restored func slot.
	f2, proto2 := frameClosure(x.L, x.ci.Func)
	x.proto = proto2
	x.ups = f2.Closure.Upvalues
	x.base = x.ci.Func + 1               // new register-window base
	x.fsize = x.ci.Top - (x.ci.Func + 1) // window size = ci.Top - base
	x.code = proto2.Code
	x.next = 0 // loop fetches code[0]; SavedPc re-stamped there
	// startfunc trap re-arm (lvm.c:1177-1183): the reloaded frame re-reads
	// hookmask and re-runs tracecall — the tail callee gets its own
	// CALL/TAILCALL hook at instruction 0 (CIST_TAIL steers the event,
	// ldo.c:400). SavedPc was just rewritten to 0, so tracecall's
	// first-instruction test passes.
	x.trap = x.L.GetHookMask() != 0
	if x.trap {
		keep, err := x.L.TraceCall(x.ci)
		if err != nil {
			return err
		}
		x.trap = keep
	}
	return nil
}

// preallTailcallC runs the native callee at ra inline and finishes the
// caller — the official OP_TAILCALL's C branches (lvm.c:1718-1722 +
// ldo.c:572-575): precallC with MULTRET, then 'ci->func -= delta;
// luaD_poscall; goto ret'. The caller's frame completes here: x.done makes
// Execute return to whoever invoked it (the official 'ret:' leaves
// luaV_execute through the CIST_FRESH boundary — golua54's Go call stack).
// The C-call count is NOT touched (the official tail-call path never goes
// through ccall; deep native tail recursion is bounded by the stack budget,
// not LUAI_MAXCCALLS).
func (x *execCtx) preallTailcallC(ra, delta int, f runtime.NativeFunc) error {
	n, err := x.L.PrecallC(ra, runtime.MultRet, f)
	if err != nil {
		return err // frame + count leak to the boundary (precallC contract)
	}
	x.ci.Func -= delta                     // restore 'func' (if vararg) (lvm.c:1719)
	if err := x.L.Poscall(n); err != nil { // luaD_poscall: finish caller (lvm.c:1720)
		return err // the return hook threw: frame leaks to the boundary
	}
	// The official's updatetrap (lvm.c:1721) feeds the 'goto ret' frame
	// teardown only — the caller's frame dies here, so golua54's x.done
	// return needs no sync (the caller's caller re-arms at its own seams).
	x.done = true // official 'goto ret' (lvm.c:1722)
	return nil
}
