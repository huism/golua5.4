package runtime

// COR-003 — unit tests for the C continuation machinery (cont.go). These pin
// the primitives in isolation (hand-built frames, native callees); the full
// yield-crosses-protected-call flows are pinned end-to-end in
// tests/integration with the official goldens (probes /tmp/cor003 p01-p12).
//
// Coverage map:
//
//	findpcall      the YPCALL walk + base-sentinel termination (the regression
//	               that hung TestResumeDepthInheritance: the sentinel's Prev is
//	               the Go zero value, so the walk must bound at frame 0 like the
//	               official's `ci != L->base_ci`, ldo.c:782)
//	adjustresults  the MULTRET ci->top lift (lapi.h:26-28)
//	PcallK         path 1 (caught error -> errcodeOf status (ErrRun/ErrErr) +
//	               seterrorobj at funcIdx; success -> StatusOK) and path 2
//	               (yield -> (0, *YieldError) with YPCALL+k+ctx saved;
//	               success -> YPCALL cleared)
//	finishpcallk   RecvErr==nil -> StatusYield; RecvErr!=nil -> close + error
//	               object at FuncIdx + errcodeOf status (ErrRun/ErrErr); both
//	               clear YPCALL
//	finishCcall    CLSRET arm (redo poscall with Nres), k arm (run k with the
//	               suspension status), no-k boundary

import (
	"errors"
	"testing"
	"time"

	"github.com/huism/golua54/internal/value"
)

// --- findpcall (ldo.c:780-787) ------------------------------------------------

func TestFindpcallWalksAndStopsAtSentinel(t *testing.T) {
	// Three frames above the sentinel; the YPCALL mark is on the MIDDLE one.
	// findpcall walks from the current frame down and returns the nearest
	// YPCALL frame; with no mark it returns -1. The walk must terminate at the
	// base sentinel (frame 0) — the sentinel's Prev is the Go zero value and is
	// never read (the regression that hung the depth-inheritance test).
	L := NewThread(NewState())
	L.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Prev: 0, Status: CistC}) // frame 1
	L.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Prev: 1, Status: CistC}) // frame 2
	L.PushFrame(&CallInfo{Func: 3, Top: 3 + MinStack, Prev: 2, Status: CistC}) // frame 3 (current)

	if got := L.findpcall(); got != -1 {
		t.Errorf("findpcall with no mark = %d, want -1", got)
	}
	// Mark the middle frame (index 2).
	L.frames[2].Status |= CistYpcall
	if got := L.findpcall(); got != 2 {
		t.Errorf("findpcall = %d, want 2 (the marked frame)", got)
	}
	// The current frame marked wins (nearest from the top).
	L.frames[2].Status &^= CistYpcall
	L.frames[3].Status |= CistYpcall
	if got := L.findpcall(); got != 3 {
		t.Errorf("findpcall = %d, want 3 (the current frame marked)", got)
	}
	// A mark BELOW the walk start is not found (findpcall walks from L.ci down,
	// but here every frame is reachable; mark frame 1 with current at 3).
	L.frames[3].Status &^= CistYpcall
	L.frames[1].Status |= CistYpcall
	if got := L.findpcall(); got != 1 {
		t.Errorf("findpcall = %d, want 1", got)
	}
}

func TestFindpcallTerminatesAtBaseSentinel(t *testing.T) {
	// The base sentinel (frame 0) holds no YPCALL mark and its Prev is the Go
	// zero value (0). A walk that used `idx >= 0` with Prev as the terminator
	// would loop forever at frame 0; the `idx > 0` bound stops at the sentinel.
	L := NewThread(NewState())
	L.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Prev: 0, Status: CistC})
	done := make(chan int)
	go func() { done <- L.findpcall() }()
	select {
	case got := <-done:
		if got != -1 {
			t.Errorf("findpcall = %d, want -1", got)
		}
	case <-time.After(2 * time.Second): // a hang fails loudly, never silently
		t.Fatal("findpcall did not terminate (base-sentinel bound regression)")
	}
}

// --- adjustresults (lapi.h:26-28) ---------------------------------------------

func TestAdjustresultsLiftsOnMultRet(t *testing.T) {
	L := NewThread(NewState())
	L.PushFrame(&CallInfo{Func: 1, Top: 5, Prev: 0, Status: CistC})
	ci := L.Ci()
	if ci.Top != 5 {
		t.Fatalf("initial ci.Top = %d, want 5", ci.Top)
	}
	// Results grew past the stale frame top: MULTRET lifts ci.Top to the live top.
	if err := L.SetTopUnfilled(9); err != nil {
		t.Fatal(err)
	}
	L.adjustresults(MultRet)
	if ci.Top != 9 {
		t.Errorf("ci.Top after MULTRET lift = %d, want 9", ci.Top)
	}
	// A fixed result count does NOT lift (nres > MultRet).
	ci.Top = 5
	L.adjustresults(2)
	if ci.Top != 5 {
		t.Errorf("ci.Top after fixed-nres = %d, want 5 (no lift)", ci.Top)
	}
	// Lifting is one-way: a ci.Top already above the live top stays.
	ci.Top = 20
	L.adjustresults(MultRet)
	if ci.Top != 20 {
		t.Errorf("ci.Top = %d, want 20 (never lowered)", ci.Top)
	}
}

// --- PcallK path 1 (lapi.c:1063-1066, main thread / no continuation) ----------

func TestPcallKPath1CaughtError(t *testing.T) {
	// A Lua error in a path-1 protected call is caught here: StatusErrRun with
	// no Go error, and the error object placed at funcIdx (the luaD_seterrorobj
	// equivalent, ldo.c:91-109) where the caller's finishpcall reads it back.
	L := NewState() // main thread: non-yieldable -> path 1 even with k set
	fnIdx := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("boom"))
	})
	kCalled := false
	k := func(L *State, status ThreadStatus, ctx KContext) (int, error) {
		kCalled = true
		return 0, nil
	}
	st, err := L.PcallK(fnIdx, MultRet, SlotNone, 0, k)
	if err != nil {
		t.Fatalf("PcallK err = %v, want nil (caught Lua error)", err)
	}
	if st != StatusErrRun {
		t.Errorf("status = %d, want StatusErrRun", st)
	}
	if kCalled {
		t.Error("path 1 must not run the continuation k")
	}
	if got := L.Get(fnIdx); !got.IsString() || got.Str() != "boom" {
		t.Errorf("object at funcIdx = %v, want \"boom\" (seterrorobj placement)", got)
	}
	if got := L.Top(); got != fnIdx+1 {
		t.Errorf("top = %d, want %d", got, fnIdx+1)
	}
}

func TestPcallKPath1ErrErrStatus(t *testing.T) {
	// lua_pcallk path 1 returns the status luaD_pcall produced (lapi.c:1058-1060
	// + ldo.c:976-995): the handler-recursion ceiling raises luaD_errerr
	// (ldo.c:200-211) with errcode LUA_ERRERR, and luaD_pcall returns it
	// verbatim — NOT LUA_ERRRUN. Same shape as TestErrfuncRecursionBounded
	// (probe p43 C), through the PcallK boundary: an always-erroring handler
	// recurses until MaxCCalls raises "C stack overflow", the overflow
	// handling leaks past MaxCCalls/10*11, and the ceiling error reaches the
	// boundary as ErrErrHandling -> StatusErrErr.
	L := NewState()
	body := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("orig"))
	})
	handler := pushNative(L, func(L *State) (int, error) {
		return 0, L.Raise(value.Str("handler-failed"))
	})
	st, err := L.PcallK(body, MultRet, handler, 0, nil) // k == nil -> path 1
	if err != nil {
		t.Fatalf("PcallK err = %v, want nil (caught Lua error)", err)
	}
	if st != StatusErrErr {
		t.Errorf("status = %d, want StatusErrErr (LUA_ERRERR, ldo.c:987)", st)
	}
	// The error object sits at funcIdx (luaD_seterrorobj, ldo.c:988) — the
	// bare message luaD_errerr pushed (ldo.c:202), undecorated.
	if got := L.Get(body); !got.IsString() || got.Str() != "error in error handling" {
		t.Errorf("object at funcIdx = %v, want \"error in error handling\"", got)
	}
	// The boundary unwound every leaked frame and count (ldo.c:145).
	if got := L.NCCalls(); got != 0 {
		t.Errorf("nCcalls = %d, want 0", got)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frames = %d, want 1", got)
	}
}

func TestPcallKPath1Success(t *testing.T) {
	L := NewState()
	fnIdx := pushNative(L, func(L *State) (int, error) {
		if err := L.Push(value.Int(42)); err != nil {
			return 0, err
		}
		return 1, nil
	})
	st, err := L.PcallK(fnIdx, 1, SlotNone, 0, nil)
	if err != nil {
		t.Fatalf("PcallK err = %v, want nil", err)
	}
	if st != StatusOK {
		t.Errorf("status = %d, want StatusOK", st)
	}
	if got := L.Get(fnIdx); got.Int() != 42 {
		t.Errorf("result = %v, want 42", got)
	}
}

func TestPcallKPath1GoError(t *testing.T) {
	// Path 1 with a Go-level failure (not a Lua *Error): the protected call
	// boundary restores the frame chain, PcallK returns (0, err) — status is
	// meaningless when err != nil. No official counterpart (the official has no
	// Go errors); the propagation is the documented divergence.
	L := NewState()
	sentinel := errors.New("go-level failure")
	fnIdx := pushNative(L, func(L *State) (int, error) { return 0, sentinel })
	st, err := L.PcallK(fnIdx, MultRet, SlotNone, 0, nil)
	if st != 0 || !errors.Is(err, sentinel) {
		t.Fatalf("PcallK = (%d, %v), want (0, %v)", st, err, sentinel)
	}
	if got := L.Top(); got != fnIdx+1 {
		t.Errorf("top = %d, want %d (Pcall boundary restore)", got, fnIdx+1)
	}
}

// --- PcallK path 2 (lapi.c:1068-1079, yieldable + continuation) ---------------

func TestPcallKPath2YieldSavesContinuation(t *testing.T) {
	// A yield inside a path-2 call passes through WITHOUT cleanup (the official
	// longjmp skips lapi.c:1078-1080): PcallK returns (0, *YieldError) and the
	// caller frame keeps CIST_YPCALL + k + ctx + funcidx for precover/finishCcall.
	co := NewThread(NewState()) // yieldable -> path 2
	fnIdx := pushNative(co, func(L *State) (int, error) {
		if err := L.Push(value.Str("sus")); err != nil {
			return 0, err
		}
		return 0, L.Yield(1)
	})
	co.PushFrame(&CallInfo{Func: fnIdx, Top: co.Top() + MinStack, Status: CistC})
	caller := co.Ci()
	var gotStatus ThreadStatus
	var gotCtx KContext
	k := func(L *State, status ThreadStatus, ctx KContext) (int, error) {
		gotStatus, gotCtx = status, ctx
		return 1, nil
	}
	st, err := co.PcallK(fnIdx, MultRet, SlotNone, 7, k)
	var ye *YieldError
	if err == nil || !errors.As(err, &ye) {
		t.Fatalf("err = %v (%T), want *YieldError", err, err)
	}
	if st != 0 {
		t.Errorf("status = %d, want 0 (meaningless when err != nil)", st)
	}
	if caller.Status&CistYpcall == 0 {
		t.Error("CIST_YPCALL not set on the caller frame (must survive the yield)")
	}
	if caller.K == nil {
		t.Error("continuation k not saved on the caller frame")
	}
	if caller.Ctx != 7 {
		t.Errorf("ctx = %d, want 7", caller.Ctx)
	}
	if caller.FuncIdx != fnIdx {
		t.Errorf("funcidx = %d, want %d", caller.FuncIdx, fnIdx)
	}
	// The saved continuation is the one finishCcall will run on resume#2.
	if caller.K != nil {
		if _, cerr := caller.K(co, StatusYield, caller.Ctx); cerr != nil {
			t.Errorf("saved k: %v", cerr)
		}
		if gotStatus != StatusYield || gotCtx != 7 {
			t.Errorf("k saw (status=%d, ctx=%d), want (StatusYield, 7)", gotStatus, gotCtx)
		}
	}
}

func TestPcallKPath2SuccessClearsMark(t *testing.T) {
	// Normal completion runs the lapi.c:1078-1080 cleanup the yield/error path
	// skips: CIST_YPCALL cleared, errfunc restored, adjustresults, StatusOK.
	co := NewThread(NewState())
	fnIdx := pushNative(co, func(L *State) (int, error) {
		if err := L.Push(value.Int(42)); err != nil {
			return 0, err
		}
		return 1, nil
	})
	co.PushFrame(&CallInfo{Func: fnIdx, Top: co.Top() + MinStack, Status: CistC})
	caller := co.Ci()
	k := func(L *State, status ThreadStatus, ctx KContext) (int, error) { return 1, nil }
	st, err := co.PcallK(fnIdx, 1, SlotNone, 7, k)
	if err != nil {
		t.Fatalf("PcallK err = %v, want nil", err)
	}
	if st != StatusOK {
		t.Errorf("status = %d, want StatusOK", st)
	}
	if caller.Status&CistYpcall != 0 {
		t.Error("CIST_YPCALL not cleared on success")
	}
	if got := co.Get(fnIdx); got.Int() != 42 {
		t.Errorf("result = %v, want 42", got)
	}
}

// --- finishpcallk (ldo.c:701-718) ---------------------------------------------

func TestFinishpcallkYield(t *testing.T) {
	// RecvErr == nil: the frame was interrupted by a yield — status LUA_YIELD,
	// no stack change; YPCALL cleared, errfunc restored.
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
	}
	L.PushFrame(ci)
	st, err := L.finishpcallk(ci)
	if err != nil {
		t.Fatalf("finishpcallk err = %v, want nil", err)
	}
	if st != StatusYield {
		t.Errorf("status = %d, want StatusYield", st)
	}
	if ci.Status&CistYpcall != 0 {
		t.Error("CIST_YPCALL not cleared")
	}
	if ci.RecvErr != nil {
		t.Error("RecvErr should stay nil on the yield path")
	}
}

func TestFinishpcallkError(t *testing.T) {
	// RecvErr != nil: a protected error is in flight — close the region, place
	// the error object at FuncIdx (luaD_seterrorobj), status LUA_ERRRUN, clear
	// RecvErr (setcistrecst(ci, LUA_OK)) and YPCALL.
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
		RecvErr: &Error{Value: value.Str("boom")},
	}
	L.PushFrame(ci)
	st, err := L.finishpcallk(ci)
	if err != nil {
		t.Fatalf("finishpcallk err = %v, want nil", err)
	}
	if st != StatusErrRun {
		t.Errorf("status = %d, want StatusErrRun", st)
	}
	if ci.RecvErr != nil {
		t.Error("RecvErr not cleared (setcistrecst(ci, LUA_OK))")
	}
	if got := L.Get(ci.FuncIdx); !got.IsString() || got.Str() != "boom" {
		t.Errorf("object at FuncIdx = %v, want \"boom\"", got)
	}
	if ci.Status&CistYpcall != 0 {
		t.Error("CIST_YPCALL not cleared")
	}
}

func TestFinishpcallkErrErrStatus(t *testing.T) {
	// The official finishpcallk returns getcistrecst(ci) — the ORIGINAL
	// errcode (ldo.c:702/717), not a hardcoded LUA_ERRRUN: a protected error
	// that hit the handler-recursion ceiling recovers the YPCALL frame with
	// LUA_ERRERR. RecvErr carries the in-flight error whole (its TYPE is the
	// errcode channel — full fidelity), so errcodeOf classifies it the way
	// the official's recst bits carry the code. The xpcall continuation
	// (finishpcall, lbaselib.c:461-470) treats both codes identically — this
	// is the status fidelity a host continuation (Phase 10) receives.
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
		RecvErr: &ErrErrHandling{Err: Error{Value: value.Str("error in error handling")}},
	}
	L.PushFrame(ci)
	st, err := L.finishpcallk(ci)
	if err != nil {
		t.Fatalf("finishpcallk err = %v, want nil", err)
	}
	if st != StatusErrErr {
		t.Errorf("status = %d, want StatusErrErr (LUA_ERRERR, ldo.c:702)", st)
	}
	if ci.RecvErr != nil {
		t.Error("RecvErr not cleared (setcistrecst(ci, LUA_OK))")
	}
	if got := L.Get(ci.FuncIdx); !got.IsString() || got.Str() != "error in error handling" {
		t.Errorf("object at FuncIdx = %v, want \"error in error handling\"", got)
	}
}

// --- finishCcall (ldo.c:734-754) ----------------------------------------------

func TestFinishCcallClsretArm(t *testing.T) {
	// CIST_CLSRET set: redo the poscall with the saved result count (Nres). The
	// bit is NOT reset here (the official leaves it for the next moveresults).
	// No producer exists until Phase 10 (lua_toclose), so the frame is
	// hand-built — the arm is pinned in that shape.
	L := NewThread(NewState())
	L.Push(value.Nil())   // slot 1: function slot (destination)
	L.Push(value.Int(10)) // slot 2: result 0
	L.Push(value.Int(20)) // slot 3: result 1
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0, Nresults: 2,
		Status: CistC | CistClsret, Nres: 2,
	}
	L.PushFrame(ci)
	if err := L.finishCcall(ci); err != nil {
		t.Fatalf("finishCcall err = %v, want nil", err)
	}
	// Poscall(2) moved the two results onto the function slot and popped.
	if got := L.Get(1); got.Int() != 10 {
		t.Errorf("result[0] = %v, want 10", got)
	}
	if got := L.Get(2); got.Int() != 20 {
		t.Errorf("result[1] = %v, want 20", got)
	}
	if got := L.Top(); got != 3 {
		t.Errorf("top = %d, want 3", got)
	}
	if L.ci != 0 {
		t.Errorf("L.ci = %d, want 0 (frame popped)", L.ci)
	}
	if ci.Status&CistClsret == 0 {
		t.Error("CIST_CLSRET must NOT be reset by finishCcall (ldo.c:737)")
	}
}

func TestFinishCcallKArm(t *testing.T) {
	// No CLSRET, a saved k: status starts LUA_YIELD; adjustresults(MULTRET)
	// lifts the frame top; k runs with the status and its result count replaces
	// n; Poscall(n) delivers. (The YPCALL sub-arm — finishpcallk first — is
	// pinned by TestFinishpcallkError and the integration tests.)
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1: function slot (destination)
	var gotStatus ThreadStatus
	var gotCtx KContext
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0, Nresults: 1,
		Status: CistC,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			gotStatus, gotCtx = status, ctx
			if err := L.Push(value.Int(99)); err != nil {
				return 0, err
			}
			return 1, nil
		},
		Ctx: 5,
	}
	L.PushFrame(ci)
	if err := L.finishCcall(ci); err != nil {
		t.Fatalf("finishCcall err = %v, want nil", err)
	}
	if gotStatus != StatusYield {
		t.Errorf("k status = %d, want StatusYield", gotStatus)
	}
	if gotCtx != 5 {
		t.Errorf("k ctx = %d, want 5", gotCtx)
	}
	if got := L.Get(1); got.Int() != 99 {
		t.Errorf("result = %v, want 99 (k's result count delivered)", got)
	}
	if L.ci != 0 {
		t.Errorf("L.ci = %d, want 0 (frame popped)", L.ci)
	}
}

func TestFinishCcallKArmError(t *testing.T) {
	// k fails (a Go-level failure — the official continuation cannot fail
	// except by longjmp): finishCcall returns the error BEFORE Poscall, so the
	// frame is not popped and the results are not delivered (ldo.c:749 has no
	// error channel — the documented divergence). The enclosing unroll ->
	// precover boundary owns the error from there.
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1: function slot (destination)
	sentinel := errors.New("continuation failed")
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0, Nresults: 1,
		Status: CistC,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			return 0, sentinel
		},
		Ctx: 5,
	}
	L.PushFrame(ci)
	err := L.finishCcall(ci)
	if !errors.Is(err, sentinel) {
		t.Fatalf("finishCcall err = %v, want %v", err, sentinel)
	}
	if L.ci != 1 {
		t.Errorf("L.ci = %d, want 1 (frame NOT popped — poscall never ran)", L.ci)
	}
}

func TestFinishCcallYpcallArm(t *testing.T) {
	// finishCcall's YPCALL arm (ldo.c:743-747): a yieldable protected call's
	// C frame reached by unroll runs finishpcallk FIRST — on the suspension
	// shape (RecvErr == nil) it returns LUA_YIELD with no stack change — then
	// adjustresults(MULTRET) lifts the frame top and the saved continuation k
	// runs with that status. (The error shape — RecvErr != nil, status upgraded
	// — is pinned by TestFinishpcallkError and TestPrecoverRecoveryBody.)
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	var gotStatus ThreadStatus
	var gotCtx KContext
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0, Nresults: 1,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			gotStatus, gotCtx = status, ctx
			if err := L.Push(value.Int(66)); err != nil {
				return 0, err
			}
			return 1, nil
		},
		Ctx: 4,
	}
	L.PushFrame(ci)
	if err := L.finishCcall(ci); err != nil {
		t.Fatalf("finishCcall err = %v, want nil", err)
	}
	if gotStatus != StatusYield || gotCtx != 4 {
		t.Errorf("k saw (status=%d, ctx=%d), want (StatusYield, 4) (finishpcallk suspension shape)", gotStatus, gotCtx)
	}
	if ci.Status&CistYpcall != 0 {
		t.Error("CIST_YPCALL not cleared (finishpcallk, ldo.c:714)")
	}
	if got := L.Get(1); got.Int() != 66 {
		t.Errorf("slot 1 = %v, want 66 (k's result delivered)", got)
	}
	if L.ci != 0 {
		t.Errorf("L.ci = %d, want 0 (frame popped)", L.ci)
	}
}

func TestPrecoverRecoveryBody(t *testing.T) {
	// precover's recovery body (ldo.c:853-855): a Lua error in flight with a
	// yieldable protected call in the chain — ci jumps to the YPCALL frame, the
	// error is stored (setcistrecst) and unroll retries from there:
	// finishCcall -> finishpcallk sees RecvErr != nil, closes the region,
	// places the error object at FuncIdx and upgrades the status to
	// LUA_ERRRUN; k runs with it. The retry completes without a new error, so
	// the loop's next test (errors.As) fails and precover returns nil — the
	// recovery is done. (TestCrossPrecoverErrorRecovery pins the same walk
	// end-to-end through the real compiler/VM; this pins the unit shape.)
	L := NewThread(NewState())
	L.Push(value.Nil()) // slot 1 (FuncIdx target)
	var gotStatus ThreadStatus
	// Nresults 0 + k returning 0: the poscall writes nothing (moveResults
	// wanted=0 only resets top), so the error object finishpcallk placed at
	// FuncIdx stays observable — the shape the caller's finishpcall reads back
	// with pushvalue(-2) (lbaselib.c:461-469).
	ci := &CallInfo{
		Func: 1, Top: L.Top() + MinStack, Prev: 0, Nresults: 0,
		Status: CistC | CistYpcall, FuncIdx: 1, OldErrfunc: SlotNone,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			gotStatus = status
			return 0, nil
		},
	}
	L.PushFrame(ci)
	err := L.precover(&Error{Value: value.Str("boom")})
	if err != nil {
		t.Fatalf("precover err = %v, want nil (recovered)", err)
	}
	if gotStatus != StatusErrRun {
		t.Errorf("k status = %d, want StatusErrRun (the recovered error)", gotStatus)
	}
	if got := L.Get(1); !got.IsString() || got.Str() != "boom" {
		t.Errorf("slot 1 = %v, want \"boom\" (seterrorobj placement, ldo.c:91-109)", got)
	}
	if ci.Status&CistYpcall != 0 {
		t.Error("CIST_YPCALL not cleared")
	}
	if ci.RecvErr != nil {
		t.Error("RecvErr not consumed (setcistrecst ci, LUA_OK, ldo.c:711)")
	}
	if L.ci != 0 {
		t.Errorf("L.ci = %d, want 0 (the recovered frame popped)", L.ci)
	}
}

func TestFinishCcallNoKBoundary(t *testing.T) {
	// A C frame with no saved k and no CLSRET is the lua_callk yieldable-call
	// path (lapi.c:1015-1018, Phase 10 C API) — the loud boundary, never a
	// guessed completion.
	L := NewThread(NewState())
	ci := &CallInfo{Func: 1, Top: 1 + MinStack, Prev: 0, Status: CistC}
	L.PushFrame(ci)
	err := L.finishCcall(ci)
	var unimpl *ErrUnimplemented
	if err == nil || !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
}
