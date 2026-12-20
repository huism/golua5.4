package runtime

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// pushNative pushes a native function and returns its stack index.
func pushNative(L *State, f NativeFunc) int {
	if err := L.Push(WrapFunction(&Function{Native: f})); err != nil {
		panic(err)
	}
	return L.Top() - 1
}

// --- native call result adjustment (moveresults) ------------------------------

func TestNativeCallMultRet(t *testing.T) {
	L := NewState()
	// three(): pushes 3 results, returns nres=3.
	idx := pushNative(L, func(L *State) (int, error) {
		for i := 1; i <= 3; i++ {
			if err := L.Push(value.Int(int64(i))); err != nil {
				return 0, err
			}
		}
		return 3, nil
	})
	if err := L.Call(idx, MultRet); err != nil {
		t.Fatalf("Call: %v", err)
	}
	// Results moved down onto the function slot; frame popped.
	for i := 0; i < 3; i++ {
		if got := L.Get(idx + i); got.Int() != int64(i+1) {
			t.Errorf("result %d = %v, want %d", i, got, i+1)
		}
	}
	if got := L.Top(); got != idx+3 {
		t.Errorf("top = %d, want %d", got, idx+3)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (base only)", got)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
}

func TestNativeCallResultAdjustment(t *testing.T) {
	tests := []struct {
		name   string
		nres   int           // what the function produces
		wanted int           // nresults requested
		outs   []value.Value // expected slots res..res+len-1 (nil = nil value)
	}{
		{"zero wanted discards all", 2, 0, nil},
		{"one wanted takes first", 3, 1, []value.Value{value.Int(1)}},
		{"one wanted nil-pads none", 0, 1, []value.Value{value.Nil()}},
		{"two wanted truncates", 3, 2, []value.Value{value.Int(1), value.Int(2)}},
		{"three wanted nil-pads", 2, 3, []value.Value{value.Int(1), value.Int(2), value.Nil()}},
		{"exact", 2, 2, []value.Value{value.Int(1), value.Int(2)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			L := NewState()
			n := tt.nres
			idx := pushNative(L, func(L *State) (int, error) {
				for i := 1; i <= n; i++ {
					if err := L.Push(value.Int(int64(i))); err != nil {
						return 0, err
					}
				}
				return n, nil
			})
			if err := L.Call(idx, tt.wanted); err != nil {
				t.Fatalf("Call: %v", err)
			}
			wantTop := idx + len(tt.outs)
			if tt.wanted == 0 {
				wantTop = idx // official moveresults case 0: top = res
			}
			if got := L.Top(); got != wantTop {
				t.Errorf("top = %d, want %d", got, wantTop)
			}
			for i, want := range tt.outs {
				if got := L.Get(idx + i); !value.Equal(got, want) {
					t.Errorf("slot %d = %v, want %v", i, got, want)
				}
			}
			if got := L.FrameCount(); got != 1 {
				t.Errorf("frame count = %d, want 1", got)
			}
		})
	}
}

func TestMoveResultsOverlapForward(t *testing.T) {
	// The destination region intersects the source region (res=3, results
	// at 4..6 share slots 4..5); the forward copy must stay overlap-safe
	// because each source slot is read before it is overwritten (slot 4
	// read at i=0, written at i=1) — the official moveresults relies on
	// the same direction (ldo.c:497).
	L := NewState()
	if err := L.Push(value.Str("func")); err != nil { // slot 1
		t.Fatal(err)
	}
	res := 3
	if err := L.PushMany([]value.Value{value.Int(9), value.Int(9)}); err != nil {
		t.Fatal(err)
	} // slots 2..3: padding
	results := []value.Value{value.Int(1), value.Int(2), value.Int(3)}
	if err := L.PushMany(results); err != nil {
		t.Fatal(err)
	} // slots 4..6: the results; top = 7...
	if got := L.Top(); got != 7 {
		t.Fatalf("precondition: top = %d, want 7", got)
	}
	first := L.Top() - 3 // 4
	if first != res+1 {
		t.Fatalf("precondition: firstresult = %d, want %d", first, res+1)
	}
	L.moveResults(res, 3, MultRet)
	if got := L.Top(); got != res+3 {
		t.Errorf("top = %d, want %d", got, res+3)
	}
	for i, want := range results {
		if got := L.Get(res + i); !value.Equal(got, want) {
			t.Errorf("slot %d = %v, want %v", res+i, got, want)
		}
	}
}

// --- argument visibility -------------------------------------------------------

func TestNativeCallSeesArguments(t *testing.T) {
	// Official layout: <func, arg1, arg2, ... top> — the function slot
	// comes first, arguments above it.
	L := NewState()
	var got []value.Value
	idx := pushNative(L, func(L *State) (int, error) {
		got = append([]value.Value(nil), L.Args()...)
		return 0, nil
	})
	if err := L.PushMany([]value.Value{value.Int(10), value.Int(20)}); err != nil {
		t.Fatal(err)
	}
	if err := L.Call(idx, 0); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if len(got) != 2 || !value.Equal(got[0], value.Int(10)) || !value.Equal(got[1], value.Int(20)) {
		t.Errorf("native saw args %v, want [10 20]", got)
	}
}

// --- call errors (p39 goldens) ---------------------------------------------------

func TestCallNonFunctionErrors(t *testing.T) {
	tests := []struct {
		kind value.Kind
		want string
	}{
		{value.KindNil, "attempt to call a nil value"},
		{value.KindBool, "attempt to call a boolean value"},
		{value.KindInt, "attempt to call a number value"},
		{value.KindFloat, "attempt to call a number value"},
		{value.KindString, "attempt to call a string value"},
		{value.KindTable, "attempt to call a table value"},
		{value.KindUserdata, "attempt to call a userdata value"},
		{value.KindThread, "attempt to call a thread value"},
	}
	for _, tt := range tests {
		t.Run(value.TypeName(tt.kind), func(t *testing.T) {
			L := NewState()
			idx := L.Top()
			switch tt.kind {
			case value.KindNil:
				L.Set(idx, value.Nil())
			case value.KindBool:
				L.Set(idx, value.Bool(true))
			case value.KindInt:
				L.Set(idx, value.Int(1))
			case value.KindFloat:
				L.Set(idx, value.Float(1.5))
			case value.KindString:
				L.Set(idx, value.Str("s"))
			default: // table/userdata/thread: reference objects
				L.Set(idx, value.Ref(value.NewRefObject(tt.kind, nil)))
			}
			perr := L.Pcall(func() error { return L.Call(idx, 0) })
			var e *Error
			if !errors.As(perr, &e) {
				t.Fatalf("err = %v, want *Error", perr)
			}
			// Bare from the base (C) frame context — probe p39 A-E.
			if got := e.Error(); got != tt.want {
				t.Errorf("message = %q, want %q", got, tt.want)
			}
			// Boundary restored everything.
			if got := L.Top(); got != idx {
				t.Errorf("top after boundary = %d, want %d", got, idx)
			}
			if got := L.FrameCount(); got != 1 {
				t.Errorf("frames after boundary = %d, want 1", got)
			}
			if got := L.NCCalls(); got != 0 {
				t.Errorf("nCcalls after boundary = %d, want 0", got)
			}
		})
	}
}

func TestCallErrorDecoratedFromLuaFrame(t *testing.T) {
	// Probe p39 F: "p39.lua:7: attempt to call a number value" — the
	// official prepends "src:line: " only when the erroring frame is a
	// Lua function (luaG_runerror isLua rule, ldebug.c:856). Phase 3 has
	// no VM, so the Lua frame is synthetic (closure + fake proto).
	L := NewState()
	proto := &fakeProto{src: "=p39.lua", line: 7}
	fn := WrapFunction(&Function{Closure: &Closure{Proto: proto}})
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack}) // Status 0 = Lua
	bad := L.Top()
	L.Set(bad, value.Int(1))
	err := L.Pcall(func() error { return L.Call(bad, 0) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	want := "p39.lua:7: attempt to call a number value"
	if got := e.Error(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestCallErrorDecoratesLuaFrameLineZero(t *testing.T) {
	// luaG_runerror (ldebug.c:848-860) has NO line gate: a Lua frame
	// decorates "src:line: " with the resolved line verbatim — line 0
	// included (getcurrentline renders it as-is; only a missing lineinfo
	// yields -1, luaG_getfuncline, ldebug.c:86-88). Probe 2026-12-18
	// (BC-006): a stripped chunk's runtime error decorates "?:-1: " on
	// both sides. The former arm pinned golua54's line>0 gate — a
	// luaL_where (lauxlib.c) rule the raise path never had — fixed with
	// BC-006; see also error_test.go TestRaiseRunErrorDecoration.
	L := NewState()
	proto := &fakeProto{src: "=chunk.lua", line: 0}
	fn := WrapFunction(&Function{Closure: &Closure{Proto: proto}})
	if err := L.Push(fn); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&CallInfo{Func: funcIdx, Top: L.Top() + MinStack})
	bad := L.Top()
	L.Set(bad, value.Int(1))
	err := L.Pcall(func() error { return L.Call(bad, 0) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got, want := e.Error(), "chunk.lua:0: attempt to call a number value"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// --- VM wiring seams (VM-003) ------------------------------------------------------
//
// The Phase 3 boundary tests (TestCallLuaClosureUnimplemented / the closure
// half of TestPrecallContract) asserted ErrUnimplemented on the Lua-closure
// paths. VM-003 removed that boundary: the runtime reaches the VM through
// the SetLuaFramePrep/SetLuaExecute registration seams (call.go), and the
// regression tests were rewritten (task row docs/TASKS.md VM-003: "移除
// ErrUnimplemented 边界，回归测试改写") to pin the wiring contract itself —
// stub hooks stand in for the vm package (this package cannot import vm:
// vm imports runtime, an import cycle even in tests).

// pushLuaClosure pushes a Closure-valued function (no proto needed by the
// stubs below; the real preparation resolves it inside vm).
func pushLuaClosure(L *State) int {
	if err := L.Push(WrapFunction(&Function{Closure: &Closure{}})); err != nil {
		panic(err)
	}
	return L.Top() - 1
}

// stubHooks registers stub preparation/execution hooks and returns a
// restore function. The stubs mirror the official shapes: prep pushes a
// Lua frame and returns it (the luaD_precall VLCL contract), exec "runs"
// the frame by producing results and poscalling (the luaV_execute + poscall
// contract).
func stubHooks(t *testing.T, exec func(L *State, ci *CallInfo) error) {
	t.Helper()
	savedPrep, savedExec := luaFramePrep, luaExecute
	t.Cleanup(func() { luaFramePrep, luaExecute = savedPrep, savedExec })
	SetLuaFramePrep(func(L *State, funcIdx, nresults int) (*CallInfo, error) {
		ci := &CallInfo{Func: funcIdx, Top: L.Top() + MinStack, Nresults: nresults}
		L.PushFrame(ci)
		return ci, nil
	})
	SetLuaExecute(exec)
}

func TestCallLuaClosureWired(t *testing.T) {
	// The ccall composition: nCcalls budget, Precall prepares the Lua
	// frame, the registered executor runs it, results land via poscall,
	// and the count returns to zero (official ccall, ldo.c:654-666).
	stubHooks(t, func(L *State, ci *CallInfo) error {
		if err := L.Push(value.Int(10)); err != nil {
			return err
		}
		if err := L.Push(value.Int(20)); err != nil {
			return err
		}
		L.Poscall(2) // moveresults + frame pop (ldo.c:511-521)
		return nil
	})
	L := NewState()
	idx := pushLuaClosure(L)
	if err := L.Push(value.Int(1)); err != nil { // one argument above the func slot
		t.Fatal(err)
	}
	if err := L.Call(idx, MultRet); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if got := L.Get(idx); got.Int() != 10 || L.Get(idx+1).Int() != 20 {
		t.Errorf("results = %v, %v; want 10, 20", L.Get(idx), L.Get(idx+1))
	}
	if got := L.Top(); got != idx+2 {
		t.Errorf("top = %d, want %d", got, idx+2)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (base only)", got)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
}

func TestCallLuaClosureUnwiredBoundary(t *testing.T) {
	// Without the vm package linked in, the Lua-closure path must fail
	// loudly (CLAUDE.md §6) — Go-level ErrUnimplemented, never a fake
	// success, never a Lua error value; the C-call count is restored
	// because nothing Lua-level ran.
	savedPrep, savedExec := luaFramePrep, luaExecute
	luaFramePrep, luaExecute = nil, nil
	t.Cleanup(func() { luaFramePrep, luaExecute = savedPrep, savedExec })
	L := NewState()
	idx := pushLuaClosure(L)
	err := L.Pcall(func() error { return L.Call(idx, 0) })
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if got, want := unimpl.Error(), "runtime: Lua frame preparation (VM not wired) is not implemented yet"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	var luaErr *Error
	if errors.As(err, &luaErr) {
		t.Fatal("ErrUnimplemented must not be a Lua error value")
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames = %d, want 1", got)
	}
}

func TestCallLuaClosureExecUnwiredBoundary(t *testing.T) {
	// Preparation succeeds but no executor is registered: the frame was
	// pushed and never ran — Go-level boundary error, count restored,
	// the protection boundary unwinds the stale frame (official: cannot
	// happen with the vm linked; the boundary keeps the state consistent
	// regardless).
	savedPrep, savedExec := luaFramePrep, luaExecute
	t.Cleanup(func() { luaFramePrep, luaExecute = savedPrep, savedExec })
	SetLuaFramePrep(func(L *State, funcIdx, nresults int) (*CallInfo, error) {
		ci := &CallInfo{Func: funcIdx, Top: L.Top() + MinStack, Nresults: nresults}
		L.PushFrame(ci)
		return ci, nil
	})
	luaExecute = nil
	L := NewState()
	idx := pushLuaClosure(L)
	err := L.Pcall(func() error { return L.Call(idx, 0) })
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0 (Go-level failure restores)", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames = %d, want 1 (boundary unwound)", got)
	}
}

func TestCallLuaClosureErrorAccounting(t *testing.T) {
	// The longjmp leak rule through the executor seam: a Lua error (*Error)
	// from inside the frame leaks the count up to the boundary (the count
	// restores there); a Go-level error restores it immediately (Call's
	// documented rule — nothing Lua-level in flight).
	for _, tt := range []struct {
		name       string
		execErr    error
		wantLeaked bool // count still elevated inside the boundary
	}{
		{"lua error leaks", &Error{Value: value.Str("boom")}, true},
		{"go-level error restores", &ErrUnimplemented{What: "stub"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubHooks(t, func(L *State, ci *CallInfo) error { return tt.execErr })
			L := NewState()
			idx := pushLuaClosure(L)
			var inside int
			err := L.Pcall(func() error {
				err := L.Call(idx, 0)
				inside = L.NCCalls() // observed after the failed call
				return err
			})
			if err == nil {
				t.Fatal("expected error")
			}
			if want := map[bool]int{true: 1, false: 0}[tt.wantLeaked]; inside != want {
				t.Errorf("nCcalls inside boundary = %d, want %d", inside, want)
			}
			if got := L.NCCalls(); got != 0 {
				t.Errorf("nCcalls after boundary = %d, want 0", got)
			}
		})
	}
}

func TestPrecallContract(t *testing.T) {
	L := NewState()
	// Native: runs inline, returns (nil, nil).
	nativeIdx := pushNative(L, func(L *State) (int, error) { return 0, nil })
	ci, err := L.Precall(nativeIdx, 0)
	if err != nil || ci != nil {
		t.Errorf("precall(native) = (%v, %v), want (nil, nil)", ci, err)
	}
	// Lua closure: the prepared-frame contract goes through the registered
	// prep seam (luaD_precall VLCL, ldo.c:623-636); the stub returns the
	// frame it prepared, and Precall must hand it back unchanged.
	stubHooks(t, func(L *State, ci *CallInfo) error { return nil })
	closureIdx := pushLuaClosure(L)
	ci, err = L.Precall(closureIdx, 0)
	if err != nil {
		t.Errorf("precall(closure) err = %v, want nil", err)
	}
	if ci == nil || ci.Func != closureIdx || !ci.IsLua() {
		t.Errorf("precall(closure) = %v, want the prepared Lua frame at %d", ci, closureIdx)
	}
	// Non-function: call error.
	bad := L.Top()
	L.Set(bad, value.Str("x"))
	ci, err = L.Precall(bad, 0)
	var e *Error
	if !errors.As(err, &e) {
		t.Errorf("precall(string) err = %v, want *Error", err)
	}
	if ci != nil {
		t.Errorf("precall(string) returned frame %v, want nil", ci)
	}
}

func TestCallEmptyFunctionPanicsAtBoundary(t *testing.T) {
	// A *Function with neither payload is a programming error (ADR-0008
	// case (a)): the panic is converted at the protection boundary and
	// never reaches the host.
	L := NewState()
	if err := L.Push(WrapFunction(&Function{})); err != nil {
		t.Fatal(err)
	}
	idx := L.Top() - 1
	err := L.Pcall(func() error { return L.Call(idx, 0) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames after boundary = %d, want 1", got)
	}
}

// --- C-call depth budget (p41/p41b goldens) ---------------------------------------

func TestNestedNativeCalls(t *testing.T) {
	L := NewState()
	maxSeen := 0
	// Outer calls inner; both observe nCcalls.
	inner := pushNative(L, func(L *State) (int, error) {
		if L.NCCalls() > maxSeen {
			maxSeen = L.NCCalls()
		}
		return 1, nil
	})
	outer := pushNative(L, func(L *State) (int, error) {
		if err := L.Call(inner, 1); err != nil {
			return 0, err
		}
		return 1, nil
	})
	if err := L.Pcall(func() error { return L.Call(outer, MultRet) }); err != nil {
		t.Fatalf("nested call: %v", err)
	}
	if maxSeen < 2 {
		t.Errorf("max observed nCcalls = %d, want >= 2 (outer+inner)", maxSeen)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls after = %d, want 0", got)
	}
}

func TestCStackOverflow(t *testing.T) {
	// Probe p41b: nested C calls hit LUAI_MAXCCALLS (200) and the official
	// raises the bare "C stack overflow" (C-frame context). The count leaks
	// on error (longjmp faithfulness); the boundary restores it.
	L := NewState()
	var rec NativeFunc
	rec = func(L *State) (int, error) {
		funcIdx := L.Ci().Func
		callee := L.Top()
		if err := L.Push(L.Get(funcIdx)); err != nil {
			return 0, err
		}
		if err := L.Call(callee, 1); err != nil {
			return 0, err
		}
		return 1, nil
	}
	idx := pushNative(L, rec)
	topBefore := L.Top()
	err := L.Pcall(func() error { return L.Call(idx, 1) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "C stack overflow" {
		t.Errorf("message = %q, want %q", got, "C stack overflow")
	}
	// Boundary restored the leaked accounting.
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls after = %d, want 0", got)
	}
	if got := L.Top(); got != topBefore {
		t.Errorf("top after = %d, want %d", got, topBefore)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames after = %d, want 1", got)
	}
}

// TestCcallLeakObservedByBoundary verifies the leak-then-restore discipline
// directly: inside a protected call an erroring native leaves nCcalls
// elevated (the official longjmp skips the ccall decrement); the boundary
// restores it.
func TestCcallLeakObservedByBoundary(t *testing.T) {
	L := NewState()
	boom := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("boom"))
	})
	var inside int
	err := L.Pcall(func() error {
		err := L.Call(boom, 0)
		inside = L.NCCalls() // observed after the failed call, before restore
		return err
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if inside != 1 {
		t.Errorf("nCcalls observed inside boundary = %d, want 1 (leaked, not decremented)", inside)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls after boundary = %d, want 0", got)
	}
}

func TestNativePanicConvertedAtBoundary(t *testing.T) {
	// ADR-0008 safety net: a Go panic inside a native function becomes a
	// Lua error at the protection boundary and never crosses to the host.
	L := NewState()
	panicky := pushNative(L, func(L *State) (int, error) {
		panic("native went boom")
	})
	topBefore := L.Top()
	err := L.Pcall(func() error { return L.Call(panicky, 0) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if got := e.Error(); got != "internal error: native went boom" {
		t.Errorf("message = %q, want %q", got, "internal error: native went boom")
	}
	if got := L.Top(); got != topBefore {
		t.Errorf("top after = %d, want %d", got, topBefore)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames after = %d, want 1", got)
	}
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls after = %d, want 0", got)
	}
}

func TestPanicLuaErrorPassesThroughBoundary(t *testing.T) {
	// The reader protocol's unwind (the KI-031 closure, 2026-12-18): a panic
	// that already carries an *Error — a Lua error value in flight — passes
	// through protectedRun with its object intact (the official's lua_call
	// inside luaZ_fill longjmps straight to the protected parser,
	// lbaselib.c:376 -> ldo.c:1009-1052; wrapping would stringify the
	// object). A string panic still converts (the test above) — the safety
	// net is unchanged for everything that is not a Lua value.
	L := NewState()
	topBefore := L.Top()
	boom := &Error{Value: value.Str("late")}
	err := L.Pcall(func() error { panic(boom) })
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if e != boom {
		t.Errorf("boundary returned %p, want the panicked *Error %p unchanged", e, boom)
	}
	if e.Value.Str() != "late" {
		t.Errorf("object = %q, want %q", e.Value.Str(), "late")
	}
	if got := L.Top(); got != topBefore {
		t.Errorf("top after = %d, want %d", got, topBefore)
	}
}

// --- success-path accounting ------------------------------------------------------

func TestCallSuccessDecrements(t *testing.T) {
	L := NewState()
	idx := pushNative(L, func(L *State) (int, error) { return 0, nil })
	for i := 0; i < 5; i++ {
		if err := L.Call(idx, 0); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if got := L.NCCalls(); got != 0 {
			t.Fatalf("nCcalls after call %d = %d, want 0", i, got)
		}
	}
}
