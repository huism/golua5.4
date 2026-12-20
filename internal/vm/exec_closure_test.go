package vm

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-003 closure/upvalue opcode tests (docs/TASKS.md VM-003 acceptance:
// "call mechanism tests (multret/tailcall/vararg/upvalue/closure)").
//
// Golden discipline: the streams mirror the official compiler's output —
// verified with luac -l on 2026-12-14 against the 5.4.9 reference
// (/tmp/probe_e2.lua: counter closure `local x = 10 return function()
// x = x + 1 return x end`), and every expected observable is derived from
// the cited official source (pushclosure lvm.c:801-816, OP_CLOSURE
// 1877-1883, OP_GETUPVAL 1244-1249, OP_SETUPVAL 1250-1256, OP_CLOSE
// 1596-1600, luaF_findupval lfunc.c:87-99, luaF_closeupval lfunc.c:
// 193-207).

// callClosure runs the closure at stack index idx with nresults results and
// returns the index holding the first result. The call runs from a FRESH
// slot holding a copy of the closure — exactly what the compiler does when
// the result must survive (`MOVE Rtmp, Rc; CALL Rtmp ...`, probe_e2 main):
// Poscall moves the result onto the call slot, so calling from the callee's
// own slot would overwrite it. The original closure at idx stays intact for
// further calls.
func callClosure(t *testing.T, L *runtime.State, idx, nresults int) int {
	t.Helper()
	if err := L.Push(L.Get(idx)); err != nil { // the MOVE
		t.Fatal(err)
	}
	callIdx := L.Top() - 1
	ci, err := PrecallLua(L, callIdx, nresults)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("closure call: %v", err)
	}
	return callIdx
}

func TestClosureCaptureAndCall(t *testing.T) {
	// probe_e2 verbatim shape: make() { local x = 10; return function()
	// x = x + 1; return x end }. The CLOSURE captures x through an OPEN
	// upvalue on make's R0 slot (Upvaldesc instack=1, idx=0 — pushclosure
	// luaF_findupval, lvm.c:808-815); make's RETURN carries k=1 (the
	// compiler sets it when a local is captured — probe_e2 'RETURN 1 2 0k')
	// and luaF_close moves x=10 out of the dead slot into the upvalue.
	// Calling the closure twice increments the shared counter: 11, then 12.
	inner := makeProto(0, 2, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0),           // R0 = x
		bytecode.NewABC(bytecode.OpAddi, 0, 0, encSC(1), 0),        // R0 = x + 1
		bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsAdd, 0), // __add
		bytecode.NewABC(bytecode.OpSetupval, 0, 0, 0, 0),           // x = R0
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0),           // R0 = x
		bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0),            // return R0
	)
	inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
	maker := makeProto(0, 2, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 10),      // x = 10
		bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = the closure (P[0])
		bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 1), // return R1, k=1 (close x)
	)
	maker.P = []*bytecode.Proto{inner}

	L := runtime.NewState()
	idx := runExec(t, L, maker, nil, 1)
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (k=1 RETURN closed x)", got)
	}
	f, ok := runtime.AsFunction(L.Get(idx))
	if !ok {
		t.Fatalf("result = %v, want the closure", L.Get(idx))
	}
	if f.Closure.Proto.(*bytecode.Proto) != inner {
		t.Error("result closure proto != inner proto")
	}
	if uv := f.Closure.Upvalues[0]; uv.Value.Int() != 10 {
		t.Errorf("closed upvalue x = %v, want 10 (captured at make's return)", uv.Value)
	}

	res1 := callClosure(t, L, idx, 1)
	wantInt(t, L, res1, 11) // x = 10 + 1
	res2 := callClosure(t, L, idx, 1)
	wantInt(t, L, res2, 12) // the closed upvalue is shared and mutated
	if uv := f.Closure.Upvalues[0]; uv.Value.Int() != 12 {
		t.Errorf("closed upvalue x = %v, want 12", uv.Value)
	}
}

func TestClosureSelfReference(t *testing.T) {
	// `local f = function() return f end`: the closure's upvalue
	// (instack=1, idx=0) points at its OWN register slot. golua54 anchors
	// the closure after resolving upvalues (execClosureInstr doc): the open
	// upvalue references the slot lazily, so the anchor lands inside it —
	// the official achieves the same with setclLvalue2s before pushclosure
	// (lvm.c:807). Calling f returns f itself.
	inner := makeProto(0, 1, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = f
		bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0),  // return f
	)
	inner.Upvalues = []bytecode.Upvaldesc{{Name: "f", InStack: true, Idx: 0}}
	outer := makeProto(0, 1, 0,
		bytecode.NewABx(bytecode.OpClosure, 0, 0),      // R0 = f (P[0])
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 1), // return f, k=1
	)
	outer.P = []*bytecode.Proto{inner}

	L := runtime.NewState()
	idx := runExec(t, L, outer, nil, 1)
	f1, ok := runtime.AsFunction(L.Get(idx))
	if !ok {
		t.Fatalf("result = %v, want f", L.Get(idx))
	}
	if f1.Closure.Proto.(*bytecode.Proto) != inner {
		t.Error("result proto != inner proto")
	}
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (k=1 closed the self upvalue)", got)
	}
	// The closed self upvalue owns the very closure value.
	if uv := f1.Closure.Upvalues[0]; uv.Value.Kind() != value.KindFunction {
		t.Errorf("self upvalue = %v, want a function", uv.Value)
	}
	res := callClosure(t, L, idx, 1) // f() -> f
	f2, ok := runtime.AsFunction(L.Get(res))
	if !ok {
		t.Fatalf("f() = %v, want f", L.Get(res))
	}
	if f2.Closure != f1.Closure {
		t.Error("f() returned a different closure object")
	}
}

func TestClosureUpvalueIdentity(t *testing.T) {
	// Two closures capturing the SAME local share ONE UpVal (luaF_findupval
	// reuses by level — lfunc.c:93-97; the open list is sorted descending
	// and matched on the exact slot). setter writes x=42, getter reads it:
	// the write is visible through the sibling closure.
	setter := makeProto(0, 2, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 42),        // R0 = 42
		bytecode.NewABC(bytecode.OpSetupval, 0, 0, 0, 0), // x = R0
		bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),  // bare return
	)
	setter.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
	getter := makeProto(0, 1, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = x
		bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0),  // return x
	)
	getter.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
	outer := makeProto(0, 4, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),       // x = 5
		bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = setter (P[0])
		bytecode.NewABx(bytecode.OpClosure, 2, 1),      // R2 = getter (P[1])
		bytecode.NewABC(bytecode.OpReturn, 1, 3, 0, 1), // return R1, R2; k=1
	)
	outer.P = []*bytecode.Proto{setter, getter}

	L := runtime.NewState()
	idx := runExec(t, L, outer, nil, 2) // two results: setter, getter
	setFn, ok := runtime.AsFunction(L.Get(idx))
	if !ok {
		t.Fatalf("result[0] = %v, want setter", L.Get(idx))
	}
	getFn, ok := runtime.AsFunction(L.Get(idx + 1))
	if !ok {
		t.Fatalf("result[1] = %v, want getter", L.Get(idx+1))
	}
	if setFn.Closure.Upvalues[0] != getFn.Closure.Upvalues[0] {
		t.Error("the two closures do not share one UpVal")
	}
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (k=1 closed x)", got)
	}

	callClosure(t, L, idx, 0)          // setter: x = 42
	res := callClosure(t, L, idx+1, 1) // getter: return x
	wantInt(t, L, res, 42)             // visible through the shared upvalue
}

func TestClosureInheritanceChain(t *testing.T) {
	// instack=0 descriptors inherit the ENCLOSING closure's upvalue
	// (pushclosure: encup[idx], lvm.c:811-814) — the three-level chain
	// outer { x=7; return mid } -> mid { return inner } -> inner { return x }.
	// inner's upvalue 0 IS outer's x upvalue (same object). x's upvalue is
	// closed with 7 by outer's k=1 RETURN (outer captures its OWN local x);
	// mid and inner capture no locals of their own frames, so the compiler
	// emits their RETURNs with k=0 — no close runs there (needclose only
	// tracks frame-local captures, lcode.c; probe_e2 shows the k=1/k=0
	// split). The inheritance chain is observable: inner reads 7 through
	// the upvalue object mid inherited.
	innermost := makeProto(0, 1, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = inherited x
		bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0),  // return x
	)
	innermost.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: false, Idx: 0}}
	mid := makeProto(0, 2, 0,
		bytecode.NewABx(bytecode.OpClosure, 0, 0),      // R0 = inner (P[0])
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0), // return R0, k=0
	)
	mid.P = []*bytecode.Proto{innermost}
	outer := makeProto(0, 2, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 7),       // x = 7
		bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = mid (P[0])
		bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 1), // return R1, k=1
	)
	outer.P = []*bytecode.Proto{mid}
	mid.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}

	L := runtime.NewState()
	idx := runExec(t, L, outer, nil, 1)
	midFn, ok := runtime.AsFunction(L.Get(idx))
	if !ok {
		t.Fatalf("result = %v, want mid", L.Get(idx))
	}
	inherited := midFn.Closure.Upvalues[0] // mid's upvalue 0 = outer's x upvalue
	res := callClosure(t, L, idx, 1)       // mid() -> inner
	inFn, ok := runtime.AsFunction(L.Get(res))
	if !ok {
		t.Fatalf("mid() = %v, want inner", L.Get(res))
	}
	if inFn.Closure.Upvalues[0] != inherited {
		t.Error("inner's upvalue is not the inherited one (chain broken)")
	}
	if inherited.Value.Int() != 7 {
		t.Errorf("inherited upvalue = %v, want 7 (closed by outer's k=1)", inherited.Value)
	}
	res2 := callClosure(t, L, res, 1) // inner() -> x
	wantInt(t, L, res2, 7)
}

func TestCloseOpcode(t *testing.T) {
	// OP_CLOSE A (lvm.c:1596-1600): close every open upvalue at or above
	// R[A] NOW — a later overwrite of the slot is invisible to the closure.
	// x=5, capture, CLOSE, x=99: the closure still reads 5.
	inner := makeProto(0, 1, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = x
		bytecode.NewABC(bytecode.OpReturn1, 0, 2, 0, 0),  // return x
	)
	inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
	outer := makeProto(0, 3, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),       // x = 5
		bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = inner (P[0])
		bytecode.NewABC(bytecode.OpClose, 0, 0, 0, 0),  // CLOSE R0.. (x upvalue)
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 99),      // x = 99 (slot only)
		bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 1), // return R1, k=1
	)
	outer.P = []*bytecode.Proto{inner}

	L := runtime.NewState()
	idx := runExec(t, L, outer, nil, 1)
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (CLOSE + k=1)", got)
	}
	res := callClosure(t, L, idx, 1)
	wantInt(t, L, res, 5) // closed before the overwrite
}

func TestClosureBoundsViolations(t *testing.T) {
	// Hand-built violations of the compiler invariants (the official
	// release build trusts Upvaldesc/Bx — lua_assert only): each is a
	// reported *ErrIllegalInstruction at the offending pc, never a
	// reinterpretation (package doc boundary policy).
	t.Run("GETUPVAL index outside upvalue set", func(t *testing.T) {
		proto := makeProto(0, 1, 0,
			bytecode.NewABC(bytecode.OpGetupval, 0, 3, 0, 0), // no upvalue 3
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 0, "upvalue index 3 outside upvalue set [0,0)")
	})

	t.Run("SETUPVAL index outside upvalue set", func(t *testing.T) {
		proto := makeProto(0, 2, 0,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),         // R0 = 1
			bytecode.NewABC(bytecode.OpSetupval, 0, 1, 0, 0), // no upvalue 1
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1) // no upvalues at all
		wantIllegal(t, err, 1, "upvalue index 1 outside upvalue set [0,0)")
	})

	t.Run("CLOSURE prototype index out of range", func(t *testing.T) {
		proto := makeProto(0, 1, 0,
			bytecode.NewABx(bytecode.OpClosure, 0, 2), // no P at all
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 0, "prototype index 2 outside nested prototypes [0,0)")
	})

	t.Run("captured local outside frame window", func(t *testing.T) {
		inner := makeProto(0, 1, 0,
			bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
		)
		inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 5}}
		outer := makeProto(0, 3, 0, // 3-slot frame: R5 does not exist
			bytecode.NewABx(bytecode.OpClosure, 0, 0),
		)
		outer.P = []*bytecode.Proto{inner}
		L := runtime.NewState()
		err := runExecErr(t, L, outer, nil, 1)
		wantIllegal(t, err, 0, "captured local index 5 outside frame window [0,3)")
	})

	t.Run("CLOSE A outside frame window", func(t *testing.T) {
		proto := makeProto(0, 2, 0,
			bytecode.NewABC(bytecode.OpClose, 4, 0, 0, 0), // A=4 >= fsize=2
		)
		L := runtime.NewState()
		err := runExecErr(t, L, proto, nil, 1)
		wantIllegal(t, err, 0, "register A=4 outside frame window [0,2)")
	})

	t.Run("inheritance index outside upvalue set", func(t *testing.T) {
		inner := makeProto(0, 1, 0,
			bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0),
		)
		inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: false, Idx: 1}}
		outer := makeProto(0, 1, 0,
			bytecode.NewABx(bytecode.OpClosure, 0, 0),
		)
		outer.P = []*bytecode.Proto{inner}
		L := runtime.NewState()
		// outer has ONE upvalue (index 0); inner inherits index 1 — outside.
		err := runExecErr(t, L, outer,
			[]*runtime.Upvalue{runtime.NewClosedUpvalue(value.Nil())}, 1)
		wantIllegal(t, err, 0, "upvalue index 1 outside upvalue set [0,1)")
	})
}
