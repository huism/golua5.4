package vm

// VM-003 closure and upvalue opcodes: OP_CLOSURE (lvm.c:1877-1883 +
// pushclosure lvm.c:801-816), OP_GETUPVAL (lvm.c:1244-1249), OP_SETUPVAL
// (lvm.c:1250-1256), OP_CLOSE (lvm.c:1596-1600).
//
// Upvalue resolution follows the official Upvaldesc split (lobject.h
// Upvaldesc: instack/idx): a descriptor with instack=1 captures a LOCAL of
// the frame running the CLOSURE — luaF_findupval on base+idx creates (or
// reuses, by identity) an OPEN upvalue on that stack slot; a descriptor
// with instack=0 inherits the upvalue at index idx of the ENCLOSING closure
// (cl->upvals), building the upvalue chain. The open-upvalue machinery
// itself lives in runtime (upvalue.go); this file is its VM consumer.
// OP_TBC (lvm.c:1601-1606) stays Phase 5: the to-be-closed machinery is
// the same tbc layer OP_TFORPREP defers.

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
)

// execClosure runs the closure/upvalue family.
func (x *execCtx) execClosure(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpClosure:
		return x.execClosureInstr(i)
	case bytecode.OpGetupval:
		return x.execGetupval(i)
	case bytecode.OpSetupval:
		return x.execSetupval(i)
	case bytecode.OpClose:
		return x.execClose(i)
	default:
		return x.illegal("opcode " + op.String() + " in closure family")
	}
}

// upvalueAt resolves upvalue index b of the current closure (official
// cl->upvals[b], lvm.c:1247/1253), bounds-checked.
func (x *execCtx) upvalueAt(b int) (*runtime.Upvalue, error) {
	m := len(x.ups)
	if b < 0 || b >= m {
		return nil, x.illegal("upvalue index " + strconv.Itoa(b) +
			" outside upvalue set [0," + strconv.Itoa(m) + ")")
	}
	return x.ups[b], nil
}

// execClosureInstr runs OP_CLOSURE (lvm.c:1877-1883): create the closure
// of nested prototype P[Bx] with its upvalues resolved (pushclosure).
//
// Anchor order: the official stores the half-built closure into R[A] FIRST
// (setclLvalue2s, lvm.c:807) and then fills the upvalues, with a defensive
// objbarrier(ncl, upvals[i]) per upvalue (pushclosure, lvm.c:814) — inert,
// because the fresh closure is white and the allocator never steps inside
// the fill loop. GC-002 verified the complete official step-site matrix:
// the instruction endings (OP_NEWTABLE lvm.c:1385, OP_CONCAT lvm.c:1593,
// OP_CLOSURE lvm.c:1881), checkstackGC after stack growth (ldo.h), and
// the C-API entry points — nothing runs between pushclosure's fill steps.
// golua54 resolves everything first and anchors last: the bounds checks
// below make resolution failure-free, FindUpvalue/Link allocate nothing
// Lua-visible mid-fill (no step site can interleave), and the Go GC roots
// the stack slice — the anchor moment is not observable. Self-reference
// (`local f = function() return f end`) works either way: the open
// upvalue references the SLOT, which receives the closure when anchored.
func (x *execCtx) execClosureInstr(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	bx := i.Bx()
	n := len(x.proto.P)
	if bx < 0 || bx >= n {
		return x.illegal("prototype index " + strconv.Itoa(bx) +
			" outside nested prototypes [0," + strconv.Itoa(n) + ")")
	}
	p := x.proto.P[bx] // cl->p->p[GETARG_Bx(i)]
	// SEC-002 closure-creation memory probe: the closure object charges
	// lazily (its Link runs at the next marking traversal — this probe is
	// the only gate at creation time), and the open upvalues charge at
	// birth inside the fill loop (FindUpvalue links immediately). The
	// estimate covers both calibers (ClosureMemoryEstimate); the instack
	// descriptors that would ADD an open upvalue are counted through the
	// search-only predicate (FindUpvalue reuses by register identity).
	// Firing leaves the frame untouched — the rejection precedes any
	// mutation (the table-ceiling caliber).
	if x.L.MemoryCeiling() > 0 {
		nNew := 0
		for _, ud := range p.Upvalues {
			if ud.InStack && !x.L.HasOpenUpvalue(x.base+ud.Idx) {
				nNew++
			}
		}
		if err := x.L.CheckMemory(runtime.ClosureMemoryEstimate(len(p.Upvalues), nNew)); err != nil {
			return err
		}
	}
	// Fill in the upvalues (pushclosure lvm.c:808-815).
	ups := make([]*runtime.Upvalue, len(p.Upvalues))
	for idx, ud := range p.Upvalues {
		if ud.InStack {
			// Upvalue refers to a local of the CURRENT frame: an open
			// upvalue on the register at base+idx (luaF_findupval,
			// lfunc.c:87-99; identity: repeated captures of one local
			// share the single UpVal). The compiler only ever points
			// instack descriptors at registers of this frame; hand-built
			// violations are reported instead of creating an upvalue past
			// the window that would corrupt on close.
			if ud.Idx < 0 || ud.Idx >= x.fsize {
				return x.illegal("captured local index " + strconv.Itoa(ud.Idx) +
					" outside frame window [0," + strconv.Itoa(x.fsize) + ")")
			}
			ups[idx] = x.L.FindUpvalue(x.base + ud.Idx)
		} else {
			// Get the upvalue from the enclosing function (encup[idx]).
			enc, err := x.upvalueAt(ud.Idx)
			if err != nil {
				return err
			}
			ups[idx] = enc
		}
	}
	// Anchor the new closure in its register (setclLvalue2s).
	ncl := &runtime.Closure{Proto: p, Upvalues: ups}
	x.L.Set(ra, runtime.WrapFunction(&runtime.Function{Closure: ncl}))
	// The official checkGC pre-hook raises top to the live boundary before
	// stepping (lvm.c:1140: `L->top.p = (c)` with c = ra+1, lvm.c:1881):
	// the closure's register is the highest live slot at this point — the
	// compiler fills an OP_CLOSURE's captured locals from registers BELOW
	// ra, and everything above ra holds stale values from earlier
	// instructions (the luac-verified constructor ordering: NEWTABLE/CLOSURE
	// anchor first, expression temporaries are written after). The GC's
	// atomic dead-slice clearing (traversethread, lgc.c:649-650) wipes
	// [top, stack_last) — without this raise, top stays at the caller's
	// boundary and the clearing would wipe the frame's live registers.
	if err := x.L.SetTopUnfilled(ra + 1); err != nil {
		return err
	}
	x.L.CheckGC() // lvm.c:1881: the OP_CLOSURE step site (checkGC ra+1)
	return nil
}

// execGetupval runs OP_GETUPVAL (lvm.c:1244-1249): R[A] := UpValue[B]
// (setobj2s through the upvalue's live location — an open upvalue reads its
// stack slot, a closed one its stored value; runtime.UpvalueValue).
func (x *execCtx) execGetupval(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	uv, err := x.upvalueAt(i.B())
	if err != nil {
		return err
	}
	x.L.Set(ra, x.L.UpvalueValue(uv))
	return nil
}

// execSetupval runs OP_SETUPVAL (lvm.c:1250-1256): UpValue[B] := R[A]
// (setobj through uv->v.p — an open upvalue writes its stack slot, a closed
// one its stored value; runtime.WriteUpvalue). The write barrier
// (luaC_barrier, lvm.c:1255) is Phase 7.
func (x *execCtx) execSetupval(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	uv, err := x.upvalueAt(i.B())
	if err != nil {
		return err
	}
	x.L.WriteUpvalue(uv, x.L.Get(ra))
	return nil
}

// execClose runs OP_CLOSE (lvm.c:1596-1600): Protect(luaF_close(L, ra,
// LUA_OK, 1)) — close every open upvalue at or above R[A] AND run the
// __close methods of the to-be-closed variables registered at or above it,
// LIFO (runtime.Close; lfunc.c:226-237). An error raised by a __close
// method propagates out of Execute to the protection boundary, which
// retries the remaining entries (luaD_closeprotected, ldo.c:954-972 — the
// official Protect wrapper here catches the same error and unwinds; the
// two converge because golua54's boundary owns the retry). yy=1 (COR-005,
// lvm.c:1598): the method calls are yieldable — a __close at a normal block
// exit may suspend (probe c09).
func (x *execCtx) execClose(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	if err := x.L.Close(ra, runtime.CloseOK, nil, true); err != nil {
		return err
	}
	// Protect sync (lvm.c:1598): the __close chain can run arbitrary code
	// (including sethook).
	x.syncTrap()
	return nil
}

// execTbc runs OP_TBC (lvm.c:1601-1605): halfProtect(luaF_newtbcupval(L,
// ra)) — register the variable at R[A] on the to-be-closed list when its
// value is non-false and carries __close (runtime.NewTbcUpvalue;
// lfunc.c:169-179). The halfProtect savestate (savepc + top = ci->top) is
// unobservable in golua54: SavedPc is already stamped per instruction and
// no trap/hook reads top between instructions. An error (non-closable
// value) propagates to the boundary like any other raise (probe r05: the
// "(for state)" message at the generic-for slot).
func (x *execCtx) execTbc(i bytecode.Instruction) error {
	ra, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	return x.L.NewTbcUpvalue(ra)
}
