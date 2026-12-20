package vm

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// VM-003 call opcode tests (docs/TASKS.md VM-003 acceptance: "call
// mechanism tests (multret/tailcall/vararg/upvalue/closure)").
//
// Golden discipline: every instruction stream mirrors the official
// compiler's own output — verified with luac -l on 2026-12-14 against the
// 5.4.9 reference (probes /tmp/probe_vm003_{a..f}.lua), and every expected
// observable is derived from the cited official source (lvm.c OP_CALL
// 1681-1697 / OP_TAILCALL 1698-1723, ldo.c luaD_pretailcall 569-603) or
// was produced by the official interpreter itself.

// --- OP_CALL -------------------------------------------------------------------

func TestCallNativeFixedAndMultret(t *testing.T) {
	// g(a, b) records its arguments and returns the fixed triple (30, 40,
	// 50). OP_CALL (lvm.c:1681-1697): B = number of arguments + 1, C-1
	// results (C=0 -> MultRet); the native runs inline through precallC.
	var gotArgs []value.Value
	g := fnValue(func(L *runtime.State) (int, error) {
		gotArgs = append([]value.Value(nil), L.Args()...)
		L.Push(value.Int(30))
		L.Push(value.Int(40))
		L.Push(value.Int(50))
		return 3, nil
	})
	closed := runtime.NewClosedUpvalue(g)

	// proto: R0=g, R1=10, R2=20; CALL R0 3 C; RETURN.
	mk := func(c int) *bytecode.Proto {
		return makeProto(0, 4, 0,
			bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = g
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 10),        // R1 = 10
			bytecode.NewAsBx(bytecode.OpLoadi, 2, 20),        // R2 = 20
			bytecode.NewABC(bytecode.OpCall, 0, 3, c, 0),     // g(10, 20), C-1 results
			// B = nret+1 (lcode.c:215): fixed count -> B == C; MultRet
			// (C=0) -> B=0, n = top-ra (lvm.c:1728-1729).
			bytecode.NewABC(bytecode.OpReturn, 0, c, 0, 0),
		)
	}

	t.Run("fixed count truncates", func(t *testing.T) {
		// C=3 -> 2 results: moveresults keeps (30, 40), drops 50
		// (ldo.c:459-504 generic case).
		L := runtime.NewState()
		idx := runExec(t, L, mk(3), []*runtime.Upvalue{closed}, 2)
		wantInt(t, L, idx, 30)
		wantInt(t, L, idx+1, 40)
		if len(gotArgs) != 2 || gotArgs[0].Int() != 10 || gotArgs[1].Int() != 20 {
			t.Errorf("g args = %v, want [10 20]", gotArgs)
		}
		if got := L.FrameCount(); got != 1 {
			t.Errorf("FrameCount = %d, want 1 (frame popped by poscall)", got)
		}
	})

	t.Run("multret keeps all results", func(t *testing.T) {
		// C=0 -> MultRet: all three results move down to R0.. (official
		// '0 in all out', probe_vm003_f CALL 3 1 0).
		L := runtime.NewState()
		idx := runExec(t, L, mk(0), []*runtime.Upvalue{closed}, 3)
		wantInt(t, L, idx, 30)
		wantInt(t, L, idx+1, 40)
		wantInt(t, L, idx+2, 50)
	})
}

func TestCallLuaClosure(t *testing.T) {
	// Lua callee: runtime.Precall routes through the registered VM seam
	// (wire.go) to PrecallLua, and OP_CALL runs the frame with a recursive
	// Execute (official 'ci = newci; goto startfunc', lvm.c:1692-1694).
	// The callee's registers are its own window (base offset); the caller's
	// live registers survive; the frame pops on RETURN (x.done).
	//
	// inner(n) = n + 1 (ADDI fast path skips the paired MMBINI, lvm.c:913-
	// 925 'pc++;' — the compiler emits the pair, probe_vm003_e).
	inner := makeProto(1, 3, 0,
		bytecode.NewABC(bytecode.OpAddi, 0, 0, encSC(1), 0),        // R0 = n+1
		bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsAdd, 0), // __add fallback
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
	)
	// outer: R0=inner, R1=41 (arg), R2=7 (live caller register);
	// CALL R0 2 2 -> 1 result; RETURN R2 is NOT what we return — we
	// return the call result in R0 and assert R2 survived.
	outer := makeProto(0, 3, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = inner
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 41),        // R1 = 41
		bytecode.NewAsBx(bytecode.OpLoadi, 2, 7),         // R2 = 7
		bytecode.NewABC(bytecode.OpCall, 0, 2, 2, 0),     // inner(41) -> 1 result
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // return R0 = 42
	)
	L := runtime.NewState()
	idx := runExec(t, L, outer, []*runtime.Upvalue{runtime.NewClosedUpvalue(
		runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: inner}}))}, 1)
	wantInt(t, L, idx, 42)
	base := baseOf(idx)
	if got := L.Get(base + 2); got.Int() != 7 {
		t.Errorf("caller R2 = %v, want 7 (callee frame must not clobber it)", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (callee frame popped)", got)
	}
}

func TestCallLuaMultret(t *testing.T) {
	// Lua callee with MULTRET (C=0): inner returns n+1, n+2; the results
	// move to the caller's R0.. and top counts them (official RETURN B=0:
	// 'n = top - ra', lvm.c:1728-1729 — probe_vm003_b main 'RETURN 1 0 1k
	// ; all out' shape).
	inner := makeProto(1, 3, 0,
		bytecode.NewABC(bytecode.OpAddi, 1, 0, encSC(1), 0),        // R1 = n+1
		bytecode.NewABC(bytecode.OpMmBinI, 1, encSB(1), tmsAdd, 0), // fallback
		bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(2), 0),        // R2 = n+2
		bytecode.NewABC(bytecode.OpMmBinI, 2, encSB(2), tmsAdd, 0), // fallback
		bytecode.NewABC(bytecode.OpReturn, 1, 3, 0, 0),             // return R1, R2 (B = nret+1)
	)
	outer := makeProto(0, 3, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = inner
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 10),        // R1 = 10
		bytecode.NewABC(bytecode.OpCall, 0, 2, 0, 0),     // inner(10), all results
		bytecode.NewABC(bytecode.OpReturn, 0, 0, 0, 0),   // B=0: n = top-ra = 2
	)
	L := runtime.NewState()
	idx := runExec(t, L, outer, []*runtime.Upvalue{runtime.NewClosedUpvalue(
		runtime.WrapFunction(&runtime.Function{Closure: &runtime.Closure{Proto: inner}}))}, 2)
	wantInt(t, L, idx, 11)
	wantInt(t, L, idx+1, 12)
}

func TestCallNonFunction(t *testing.T) {
	// runtime.Precall's non-function branch: tryfuncTM (__call) is the
	// Phase 5 boundary; the no-metamethod outcome is luaG_callerror
	// (ldebug.c:772-777): "attempt to call a %s value".
	proto := makeProto(0, 1, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),       // R0 = 5
		bytecode.NewABC(bytecode.OpCall, 0, 1, 1, 0),   // call it
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0), // unreachable
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantLuaErr(t, err, "[string \"\"]:-1: attempt to call a number value")
}

func TestCallB0CountsFromTop(t *testing.T) {
	// B=0: "previous instruction set top" (lvm.c:1687) — a nested MULTRET
	// call's results are exactly the arguments: g() -> (7, 8, 9) leaves
	// top = R1+3; CALL R0 0 counts narg = top-R0-1 = 3.
	var gotNargs int
	f := fnValue(func(L *runtime.State) (int, error) {
		gotNargs = len(L.Args())
		L.Push(value.Int(33))
		return 1, nil
	})
	g := fnValue(func(L *runtime.State) (int, error) {
		L.Push(value.Int(7))
		L.Push(value.Int(8))
		L.Push(value.Int(9))
		return 3, nil
	})
	proto := makeProto(0, 5, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = f
		bytecode.NewABC(bytecode.OpGetupval, 1, 1, 0, 0), // R1 = g
		bytecode.NewABC(bytecode.OpCall, 1, 1, 0, 0),     // g() MULTRET -> R1..R3
		bytecode.NewABC(bytecode.OpCall, 0, 0, 2, 0),     // f(<top-counted args>), 1 result
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto,
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(f), runtime.NewClosedUpvalue(g)}, 1)
	wantInt(t, L, idx, 33)
	if gotNargs != 3 {
		t.Errorf("f received %d args, want 3 (top from the MULTRET call)", gotNargs)
	}
}

func TestCallStackOverflow(t *testing.T) {
	// Deep non-tail recursion is bounded by the stack budget, not
	// LUAI_MAXCCALLS (VM-003 task line): each level reserves its window
	// with CheckStack(fsize) (ldo.c:629), and beyond MaxStack the official
	// luaD_growstack raises "stack overflow" (ldo.c:289-294).
	//
	// Self-recursive proto with a 990000-slot window: top advances ~1 slot
	// per level, so the budget runs out after ~10000 levels — deep enough
	// to prove the boundary, shallow enough to keep the Go stack tiny.
	// The closure captures its own slot through an open upvalue (the
	// self-reference `local function f() return f() end` compiles to).
	L := runtime.NewState()
	if err := L.Push(value.Nil()); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	uv := L.FindUpvalue(idx)
	proto := makeProto(0, 990000, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = self
		bytecode.NewABC(bytecode.OpCall, 0, 1, 1, 0),     // self() — 1 result
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // unreachable
	)
	L.Set(idx, runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto, Upvalues: []*runtime.Upvalue{uv}},
	}))
	err := L.Pcall(func() error {
		ci, err := PrecallLua(L, idx, 0)
		if err != nil {
			return err
		}
		return Execute(L, ci)
	})
	wantLuaErr(t, err, "[string \"\"]:-1: stack overflow")
	// The protection boundary restores the state (ldo.c:976-995).
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (boundary restored the frame chain)", got)
	}
}

// --- OP_TAILCALL ----------------------------------------------------------------

func TestTailcallNativeCistTail(t *testing.T) {
	// OP_TAILCALL's C branch (lvm.c:1718-1722): precallC runs the native
	// inline, then 'ci->func -= delta; luaD_poscall; goto ret' — the
	// caller's frame finishes and Execute returns. The C-call count is NOT
	// touched (the official tail path never goes through ccall).
	//
	// The Lua->Lua rewrite sets CIST_TAIL on the rewritten frame (ldo.c:
	// 592); this test observes the bit from inside a Lua frame that was
	// entered by tail call: protoA tail-calls protoB, and B's native
	// callee inspects its caller frame (Frame(FrameCount()-2)).
	sawTail := false
	g := fnValue(func(L *runtime.State) (int, error) {
		// frames = [sentinel, tail-called Lua frame, g's C frame]
		// (L.Ci() is the C frame itself): the Lua frame that tail-called
		// into B sits at Frame(FrameCount()-2).
		lua := L.Frame(L.FrameCount() - 2)
		sawTail = lua.Status&runtime.CistTail != 0
		L.Push(value.Int(7))
		return 1, nil
	})
	bProto := makeProto(0, 2, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = g
		bytecode.NewABC(bytecode.OpCall, 0, 1, 2, 0),     // g() -> 1 result (C=2)
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
	)
	bClosure := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: bProto, Upvalues: []*runtime.Upvalue{runtime.NewClosedUpvalue(g)}},
	})
	// protoA: R0 = b; TAILCALL R0 (0 args) — rewrites A's frame into B.
	aProto := makeProto(0, 2, 0,
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0), // R0 = b
		bytecode.NewABC(bytecode.OpTailcall, 0, 1, 0, 0), // return b()
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // unreachable
	)
	L := runtime.NewState()
	idx := runExec(t, L, aProto,
		[]*runtime.Upvalue{runtime.NewClosedUpvalue(bClosure)}, 1)
	if !sawTail {
		t.Error("tail-called frame lacks CIST_TAIL (ldo.c:592)")
	}
	wantInt(t, L, idx, 7) // result propagated through the rewritten frame
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (no frame growth for tail calls)", got)
	}
}

func TestTailcallLuaMovesArgsAndNilPads(t *testing.T) {
	// The Lua rewrite (ldo.c:577-594): move the function and arguments
	// down to the restored func slot, nil-pad the missing fixed params,
	// reset top — no frame is pushed. b(a, b) returns both params; the
	// tail call passes one argument, so the second lands nil.
	bProto := makeProto(2, 3, 0,
		bytecode.NewABC(bytecode.OpReturn, 0, 3, 0, 0), // return R0, R1
	)
	bClosure := runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: bProto},
	})
	// a(n): R0 = n (param), R1 = b, R2 = n (move); TAILCALL R1 (1 arg).
	aProto := makeProto(1, 3, 0,
		bytecode.NewABC(bytecode.OpGetupval, 1, 0, 0, 0), // R1 = b
		bytecode.NewABC(bytecode.OpMove, 2, 0, 0, 0),     // R2 = R0 = n
		bytecode.NewABC(bytecode.OpTailcall, 1, 2, 0, 0), // return b(n)
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // unreachable
	)
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: aProto,
			Upvalues: []*runtime.Upvalue{runtime.NewClosedUpvalue(bClosure)}},
	})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	if err := L.Push(value.Int(42)); err != nil { // the argument n = 42
		t.Fatal(err)
	}
	ci, err := PrecallLua(L, idx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatal(err)
	}
	wantInt(t, L, idx, 42)    // moved argument
	wantNilValue(t, L, idx+1) // nil-padded missing param
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (in-place rewrite, no growth)", got)
	}
}

func TestTailcallVarargDelta(t *testing.T) {
	// Tail call from a vararg frame (probe_vm003_d g, exact encoding):
	//   VARARGPREP 0; GETUPVAL 0 0 (h); VARARG 1 0 (all out);
	//   TAILCALL 0 0 1 (C = numparams+1); RETURN 0 0 1.
	// delta = nextraargs + C undoes the VARARGPREP shift (lvm.c:1703),
	// B=0 counts the arguments from the top VARARG set, and the C branch
	// restores 'func' before poscall (lvm.c:1719-1720).
	var gotArgs []value.Value
	h := fnValue(func(L *runtime.State) (int, error) {
		gotArgs = append([]value.Value(nil), L.Args()...)
		sum := int64(0)
		for _, a := range gotArgs {
			sum += a.Int()
		}
		L.Push(value.Int(sum))
		return 1, nil
	})
	gProto := makeProto(0, 4, 1, // numparams=0, is_vararg=1
		bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0), // adjust the frame
		bytecode.NewABC(bytecode.OpGetupval, 0, 0, 0, 0),   // R0 = h
		bytecode.NewABC(bytecode.OpVararg, 1, 0, 0, 0),     // copy all varargs, set top
		bytecode.NewABC(bytecode.OpTailcall, 0, 0, 1, 0),   // return h(...)
		bytecode.NewABC(bytecode.OpReturn, 0, 0, 1, 0),     // unreachable
	)
	L := runtime.NewState()
	if err := L.Push(runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: gProto,
			Upvalues: []*runtime.Upvalue{runtime.NewClosedUpvalue(h)}},
	})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	for _, n := range []int64{1, 2, 3} { // g(1, 2, 3)
		if err := L.Push(value.Int(n)); err != nil {
			t.Fatal(err)
		}
	}
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatal(err)
	}
	if len(gotArgs) != 3 || gotArgs[0].Int() != 1 || gotArgs[2].Int() != 3 {
		t.Errorf("h args = %v, want [1 2 3]", gotArgs)
	}
	wantInt(t, L, idx, 6) // the sum, restored onto the original func slot
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1", got)
	}
}

func TestTailcallK1ClosesUpvalues(t *testing.T) {
	// k=1 (lvm.c:1711-1715): close the current frame's open upvalues
	// BEFORE the frame is rewritten — a closure surviving the tail call
	// observes the captured value, not the dead slot. (The official also
	// lua_asserts no pending tbc variables below base — Phase 5.)
	g := fnValue(func(L *runtime.State) (int, error) {
		L.Push(value.Int(99))
		return 1, nil
	})
	proto := makeProto(0, 3, 0,
		bytecode.NewABC(bytecode.OpGetupval, 2, 1, 0, 0), // R2 = g (upvalue 1)
		bytecode.NewABC(bytecode.OpTailcall, 2, 1, 0, 1), // return g(), k=1
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),   // unreachable
	)
	L := runtime.NewState()
	if err := L.Push(value.Nil()); err != nil { // closure placeholder slot
		t.Fatal(err)
	}
	idx := L.Top() - 1
	base := baseOf(idx)
	L.Push(value.Nil()) // argument-area dummy: keeps base below top (the
	// upvalue stays OPEN — Push writes AT top, so this must come
	// before the captured value is stored below)
	L.Set(base, value.Int(42)) // x: the captured local
	uvX := L.FindUpvalue(base) // open upvalue on the captured local
	L.Set(idx, runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto,
			Upvalues: []*runtime.Upvalue{uvX, runtime.NewClosedUpvalue(g)}},
	}))
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatal(err)
	}
	if got := L.OpenUpvalues(); got != 0 {
		t.Errorf("OpenUpvalues = %d, want 0 (k=1 closed the upvalue)", got)
	}
	if uvX.Value.Int() != 42 {
		t.Errorf("closed upvalue Value = %v, want 42", uvX.Value)
	}
	wantInt(t, L, idx, 99)
}

func TestTailcallNonFunction(t *testing.T) {
	// Not a function: the official default branch tries __call (tryfuncTM,
	// ldo.c:597-601) — Phase 5; the no-metamethod outcome is the official
	// call error, raised here through runtime.Precall (callError).
	proto := makeProto(0, 1, 0,
		bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),         // R0 = 5
		bytecode.NewABC(bytecode.OpTailcall, 0, 1, 0, 0), // tail-call it
	)
	L := runtime.NewState()
	err := runExecErr(t, L, proto, nil, 1)
	wantLuaErr(t, err, "[string \"\"]:-1: attempt to call a number value")
}

func TestTailcallTwoMillion(t *testing.T) {
	// KI-015 recheck (VM-003 task line): OP_TAILCALL must not grow frames —
	// 2M tail calls execute in ONE frame. The official handles
	// `local function f(n) if n==0 then return 0 end return f(n-1) end`
	// without stack growth; a nested (non-tail) implementation would need
	// 2M frames and die with "stack overflow" long before.
	//
	// Instruction stream = probe_vm003_b's function body verbatim (luac
	// 5.4.9, 2026-12-14): EQI/JMP/LOADI/RETURN1 base case, GETUPVAL/ADDI/
	// MMBINI/TAILCALL recursion (C=0: non-vararg -> delta=0).
	proto := makeProto(1, 3, 0,
		bytecode.NewABC(bytecode.OpEqi, 0, encSB(0), 0, 0),         // n==0: skip JMP
		bytecode.NewSJ(bytecode.OpJmp, 2),                          // -> GETUPVAL
		bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),                   // R1 = 0
		bytecode.NewABC(bytecode.OpReturn1, 1, 2, 0, 0),            // return R1 (B = nret+1, lcode.c:215)
		bytecode.NewABC(bytecode.OpGetupval, 1, 0, 0, 0),           // R1 = self
		bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(-1), 0),       // R2 = n-1
		bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsSub, 0), // __sub fallback
		bytecode.NewABC(bytecode.OpTailcall, 1, 2, 0, 0),           // return self(n-1)
		bytecode.NewABC(bytecode.OpReturn, 1, 0, 0, 0),             // unreachable
		bytecode.NewABC(bytecode.OpReturn0, 0, 0, 0, 0),            // unreachable
	)
	L := runtime.NewState()
	if err := L.Push(value.Nil()); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	uv := L.FindUpvalue(idx) // self-reference through an open upvalue
	L.Set(idx, runtime.WrapFunction(&runtime.Function{
		Closure: &runtime.Closure{Proto: proto, Upvalues: []*runtime.Upvalue{uv}},
	}))
	const iterations = 2000000
	if err := L.Push(value.Int(iterations)); err != nil {
		t.Fatal(err)
	}
	ci, err := PrecallLua(L, idx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Execute(L, ci); err != nil {
		t.Fatalf("2M tail calls: %v", err)
	}
	wantInt(t, L, idx, 0) // f(2M) = 0
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (KI-015: tail calls never grow frames)", got)
	}
	// The self upvalue stays open: it targets the caller-side slot idx
	// (still live below top) — exactly like the official f, whose upvalue
	// is the main chunk's local f, not a local of f's own frame. No k=1
	// return ever closes it (probe_vm003_b: f captures no locals of its
	// own, so luac emits RETURN1 with k=0).
	if got := L.OpenUpvalues(); got != 1 {
		t.Errorf("OpenUpvalues = %d, want 1 (self upvalue on the live caller slot stays open)", got)
	}
}

func TestCallCallChain(t *testing.T) {
	// runtime.Precall's non-function branch chains through __call
	// (tryfuncTM, ldo.c:438-450): the metamethod value replaces the call
	// target and receives the ORIGINAL value as its first argument —
	// __call(f, arg1, arg2) (probe p09: fn receives (f, 1, 2)). The chain's
	// result is the call's result; the shift happens inside the same
	// Precall, so no extra frame is created.
	var gotF, gotA1, gotA2 value.Value
	itFn := func(L *runtime.State) (int, error) {
		fIdx := L.Ci().Func
		gotF, gotA1, gotA2 = L.Get(fIdx+1), L.Get(fIdx+2), L.Get(fIdx+3)
		L.Push(value.Int(99))
		return 1, nil
	}
	tv, tbl := newTable()
	setMTFn(t, tbl, "__call", itFn)
	k := []value.Value{}
	i0 := loadK(&k, 0, tv)
	i1 := bytecode.NewAsBx(bytecode.OpLoadi, 1, 1)
	i2 := bytecode.NewAsBx(bytecode.OpLoadi, 2, 2)
	proto := execProtoK(3, k, i0, i1, i2,
		bytecode.NewABC(bytecode.OpCall, 0, 3, 2, 0),   // t(1, 2), 1 result
		bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0), // return the chain result
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	wantInt(t, L, idx, 99)
	if !value.Equal(gotF, tv) || !value.Equal(gotA1, value.Int(1)) ||
		!value.Equal(gotA2, value.Int(2)) {
		t.Errorf("__call received (%v, %v, %v), want (f, 1, 2) (probe p09)",
			gotF, gotA1, gotA2)
	}
}

func TestTailcallCallChain(t *testing.T) {
	// OP_TAILCALL's non-function branch (ldo.c:596-601): the chain runs
	// through ResolveCallChain and the argument count is RE-DERIVED from
	// top after the shift (b = L->top - ra) — the metamethod receives the
	// original value as its first argument (probe p09 chain args). The
	// frame count stays 1: the tail rewrite does not grow frames.
	var gotF, gotA1 value.Value
	itFn := func(L *runtime.State) (int, error) {
		fIdx := L.Ci().Func
		gotF, gotA1 = L.Get(fIdx+1), L.Get(fIdx+2)
		L.Push(value.Int(99))
		return 1, nil
	}
	tv, tbl := newTable()
	setMTFn(t, tbl, "__call", itFn)
	k := []value.Value{}
	i0 := loadK(&k, 0, tv)
	i1 := bytecode.NewAsBx(bytecode.OpLoadi, 1, 1)
	proto := execProtoK(2, k, i0, i1,
		bytecode.NewABC(bytecode.OpTailcall, 0, 2, 0, 0), // tail-call t(1)
	)
	L := runtime.NewState()
	idx := runExec(t, L, proto, nil, 1)
	wantInt(t, L, idx, 99)
	if !value.Equal(gotF, tv) || !value.Equal(gotA1, value.Int(1)) {
		t.Errorf("__call received (%v, %v), want (f, 1) (probe p09)", gotF, gotA1)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("FrameCount = %d, want 1 (no frame growth for the chain)", got)
	}
}
