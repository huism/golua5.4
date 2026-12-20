package runtime

import (
	"errors"
	"reflect"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// COR-002 — yield/resume core tests (task line docs/TASKS.md «Phase 6»:
// "*YieldError sentinel; Yield (lua_yieldk ldo.c:901-929); Resume (lua_resume
// ldo.c:861-893 + worker ldo.c:811-839); yield value passing; nested resume
// basis (ADR-0005)").
//
// These are stub-seam unit tests: the runtime package cannot import vm (an
// import cycle even in tests), so the Lua-frame side of the resume path is
// exercised through the registered seams (luaFramePrep/luaExecute, the same
// stubs call_test.go uses; luaFinishOp is stubbed here as well). The real
// opcode-level completion (luaV_finishOp's call-family arm) is pinned
// end-to-end in internal/vm/resume_vm_test.go.
//
// Goldens: every message and geometry below is verbatim from the official
// 5.4.9 source (citations inline) and probe-pinned where observable
// (/tmp/cor001 s01: dead-coroutine messages for any nargs; y03: main thread
// never yieldable; y01/y04: yield's value returns from resume#2).

// --- the yieldable guard (lua_yieldk, ldo.c:905-913) -------------------------

func TestYieldFromMainNotYieldable(t *testing.T) {
	// The main thread is permanently marked non-yieldable at creation
	// (incnny, lstate.c:382 — pinned by TestMainThreadNonYieldable), so
	// yield on main always takes the "outside a coroutine" branch
	// (ldo.c:908-909). Probe y03: coroutine.isyieldable() == false on main.
	L := NewState()
	err := L.Yield(1)
	luaErr, ok := asLuaError(err)
	if !ok {
		t.Fatalf("err = %v (%T), want a Lua error value", err, err)
	}
	if got, want := luaErr.Value.Str(), "attempt to yield from outside a coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	// The guard fires BEFORE the status change (ldo.c:905-915 order).
	if L.status != StatusOK {
		t.Errorf("status = %d, want StatusOK (guard precedes the status write)", L.status)
	}
}

func TestYieldAcrossCCallBoundary(t *testing.T) {
	// A coroutine inside a non-yieldable C call raises the boundary error
	// (ldo.c:906-907) — the TD-002 discipline: lua_call is callnoyield
	// (lapi.c:1020), so a native->Lua callback chain cannot yield.
	co := NewThread(NewState())
	suspended := false
	idx := pushNative(co, func(L *State) (int, error) {
		err := L.Yield(1)
		var ye *YieldError
		suspended = errors.As(err, &ye)
		return 0, err
	})
	// CallNoYield marks the call (nyci increment): Yieldable false inside.
	err := co.Pcall(func() error { return co.CallNoYield(idx, 0) })
	if suspended {
		t.Error("a yield inside a noyield call must not suspend")
	}
	luaErr, ok := asLuaError(err)
	if !ok {
		t.Fatalf("err = %v (%T), want a Lua error value", err, err)
	}
	if got, want := luaErr.Value.Str(), "attempt to yield across a C-call boundary"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	// The leaked count (the longjmp rule: *Error leaks to the boundary)
	// is restored by Pcall.
	if got := co.NCCalls(); got != 0 {
		t.Errorf("NCCalls after boundary = %d, want 0 (restored)", got)
	}
	if !co.Yieldable() {
		t.Error("coroutine must be yieldable again after the boundary")
	}
}

func TestYieldLuaFrameHookBoundary(t *testing.T) {
	// lua_yieldk's isLua branch (ldo.c:918-922) is hook-only: a yield
	// inside a hook returns to luaD_hook WITHOUT throwing (the official
	// returns 0; the throw happens at luaG_traceexec's status check,
	// ldebug.c:966-971 — VM-side, pinned by the vm package's hook tests).
	// STD-009 implements both arms of the branch.
	L := NewThread(NewState())
	// (a) hooked frame (CIST_HOOKED): no throw — the status stays LUA_YIELD
	// and Nyield is written BEFORE the branch (ldo.c:915-916).
	L.PushFrame(&CallInfo{Func: 0, Top: 1 + MinStack, Status: CistHooked})
	if err := L.Yield(0); err != nil {
		t.Fatalf("Yield inside a hooked frame = %v, want nil (ldo.c:918-922)", err)
	}
	if L.status != StatusYield {
		t.Errorf("status = %d, want StatusYield (ldo.c:915)", L.status)
	}
	if got := L.Ci().Nyield; got != 0 {
		t.Errorf("Nyield = %d, want 0 (ldo.c:916)", got)
	}
	// (b) unhooked Lua frame: unreachable from the VM (yields ride native
	// frames or hook dispatch) — the official's api_check is debug-only;
	// golua54 reports the invariant violation loudly (CLAUDE.md §6).
	L2 := NewThread(NewState())
	L2.PushFrame(&CallInfo{Func: 0, Top: 1 + MinStack}) // Lua frame (Status 0)
	err := L2.Yield(0)
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if want := "Lua-frame yield outside a hook (internal invariant)"; unimpl.What != want {
		t.Errorf("What = %q, want %q", unimpl.What, want)
	}
	if L2.status != StatusYield {
		t.Errorf("status = %d, want StatusYield (written before the isLua branch)", L2.status)
	}
}

// --- suspension geometry (lua_yieldk, ldo.c:915-927) -------------------------

func TestYieldSuspendsWithGeometry(t *testing.T) {
	// A yieldable yield from a native called through the yieldable path
	// (Call, inc=1): status LUA_YIELD, ci->u2.nyield saved, *YieldError
	// returned; the native frame leaks (the official luaD_throw skips the
	// precallC pop — faithful longjmp shape) and Pcall passes the sentinel
	// through WITHOUT restoring (the suspended geometry must survive).
	co := NewThread(NewState())
	idx := pushNative(co, func(L *State) (int, error) {
		return 0, L.Yield(3)
	})
	err := co.Pcall(func() error { return co.Call(idx, 0) })
	var ye *YieldError
	if !errors.As(err, &ye) {
		t.Fatalf("err = %v (%T), want *YieldError", err, err)
	}
	if ye.Nresults != 3 {
		t.Errorf("YieldError.Nresults = %d, want 3", ye.Nresults)
	}
	if got, want := ye.Error(), "coroutine yield (3 results)"; got != want {
		t.Errorf("YieldError.Error() = %q, want %q", got, want)
	}
	if co.status != StatusYield {
		t.Errorf("status = %d, want StatusYield", co.status)
	}
	if got := co.Ci().Nyield; got != 3 {
		t.Errorf("ci.Nyield = %d, want 3 (ldo.c:916)", got)
	}
	// The native frame leaked on purpose (suspended shape): base + native.
	if got := co.FrameCount(); got != 2 {
		t.Errorf("frame count = %d, want 2 (native frame survives the suspension)", got)
	}
	// inc=1 was restored by ccall's Go-level rule (documented equivalence:
	// the official longjmp skips the decrement but lua_resume overwrites
	// nCcalls on every resume, ldo.c:873).
	if got := co.NCCalls(); got != 0 {
		t.Errorf("NCCalls = %d, want 0", got)
	}
	if !co.Yieldable() {
		t.Error("a yielded coroutine must stay yieldable")
	}
}

// --- pre-checks (lua_resume, ldo.c:864-871; resume_error, ldo.c:795-801) -----

func TestResumePrecheckNonSuspended(t *testing.T) {
	// status OK + frames above the base -> "cannot resume non-suspended
	// coroutine" (ldo.c:865-866). resume_error pops the resume arguments and
	// pushes the message ON THE COROUTINE's stack; the status is NOT changed.
	co := NewThread(NewState())
	if err := co.Push(value.Int(42)); err != nil { // the would-be resume argument
		t.Fatal(err)
	}
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 0}) // "running" frame
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrRun || n != 0 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, nil)", st, n, err)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume non-suspended coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	// Geometry: argument popped, message pushed (top back to 2).
	if got := co.Top(); got != 2 {
		t.Errorf("top = %d, want 2 (narg popped, msg pushed)", got)
	}
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK (resume_error does not touch it)", co.status)
	}
}

func TestResumePrecheckDead(t *testing.T) {
	// The completed shape: status OK, no frames, gettop == nargs ("no
	// function?", ldo.c:867-869) -> "cannot resume dead coroutine" for ANY
	// nargs. Probe s01 pinned both (nargs 0 and 1); the equality is literally
	// GetTop() == nargs (the COR-001 relative-top unlock).
	for _, nargs := range []int{0, 1, 2} {
		t.Run("", func(t *testing.T) {
			co := NewThread(NewState()) // [nil@0], top=1 — completed shape
			for i := range nargs {
				if err := co.Push(value.Int(int64(i))); err != nil {
					t.Fatal(err)
				}
			}
			st, n, err := co.Resume(nil, nargs)
			if st != StatusErrRun || n != 0 || err != nil {
				t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, nil)", st, n, err)
			}
			if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
				t.Errorf("nargs=%d: message = %q, want %q", nargs, got, want)
			}
			if got := co.Top(); got != 2 {
				t.Errorf("nargs=%d: top = %d, want 2", nargs, got)
			}
		})
	}
}

func TestResumePrecheckErroredStatus(t *testing.T) {
	// "ended with errors?" (ldo.c:870-871): any status that is neither OK
	// nor YIELD -> dead. The status is set by hand here to pin the pre-check
	// branch directly; COR-004's dead marking (ldo.c:883-888) produces this
	// status through the real path — pinned by TestResumeBodyErrorBoundary.
	co := NewThread(NewState())
	co.status = StatusErrRun
	if err := co.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrRun || n != 0 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, nil)", st, n, err)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// --- depth inheritance and the C-call budget (ldo.c:873-877) -----------------

func TestResumeDepthInheritance(t *testing.T) {
	// L->nCcalls = (from) ? getCcalls(from) : 0 (ldo.c:873): only the MASKED
	// depth propagates — the noyield half never crosses threads (a coroutine
	// resumed from inside a noyield region is itself yieldable). Then the
	// budget check (ldo.c:875-876) and the ++ that persists until the next
	// resume overwrites it (rawrunprotected restores the saved value,
	// ldo.c:145).
	stubHooks(t, func(L *State, ci *CallInfo) error {
		if err := L.Push(value.Int(1)); err != nil {
			return err
		}
		L.Poscall(1)
		return nil
	})

	t.Run("from nil starts at zero", func(t *testing.T) {
		co := NewThread(NewState())
		pushLuaClosure(co)
		if err := co.Push(value.Int(9)); err != nil {
			t.Fatal(err)
		}
		st, _, err := co.Resume(nil, 1)
		if st != StatusOK || err != nil {
			t.Fatalf("Resume = (%d, %v), want (StatusOK, nil)", st, err)
		}
		// 0 + 1 (ldo.c:876), restored by rawrunprotected (ldo.c:145).
		if got := co.NCCalls(); got != 1 {
			t.Errorf("NCCalls = %d, want 1", got)
		}
	})

	t.Run("masked depth from main", func(t *testing.T) {
		main := NewState()
		main.nCCalls = (1 << 16) | 7 // in-flight noyield + depth 7
		co := NewThread(main)
		pushLuaClosure(co)
		if err := co.Push(value.Int(9)); err != nil {
			t.Fatal(err)
		}
		st, _, err := co.Resume(main, 1)
		if st != StatusOK || err != nil {
			t.Fatalf("Resume = (%d, %v), want (StatusOK, nil)", st, err)
		}
		if got := co.NCCalls(); got != 8 {
			t.Errorf("NCCalls = %d, want 8 (masked 7 + 1)", got)
		}
		// The noyield half never propagates (getCcalls masks, lstate.h:107).
		if !co.Yieldable() {
			t.Error("the resumed coroutine must be yieldable (noyield half not inherited)")
		}
	})

	t.Run("budget resume_error", func(t *testing.T) {
		// getCcalls(from) >= LUAI_MAXCCALLS -> resume_error "C stack
		// overflow" (ldo.c:875-876) — before the ++, status untouched.
		main := NewState()
		main.nCCalls = MaxCCalls
		co := NewThread(main)
		pushLuaClosure(co)
		if err := co.Push(value.Int(9)); err != nil {
			t.Fatal(err)
		}
		st, n, err := co.Resume(main, 1)
		if st != StatusErrRun || n != 0 || err != nil {
			t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, nil)", st, n, err)
		}
		if got, want := co.Get(co.Top()-1).Str(), "C stack overflow"; got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
		if got := co.NCCalls(); got != MaxCCalls {
			t.Errorf("NCCalls = %d, want %d (no ++ on this path)", got, MaxCCalls)
		}
	})

	t.Run("budget inside worker ccall", func(t *testing.T) {
		// Depth 199 passes the resume pre-check; the ++ (ldo.c:876) brings
		// it to 200, and the worker's ccall (inc=0, ldo.c:816) runs the same
		// masked budget check (ldo.c:656-659) -> checkCStack raises "C stack
		// overflow" as a Lua error BEFORE any frame is prepared — the throw
		// lands with ci at the base sentinel, and COR-004's dead marking then
		// kills the thread (ldo.c:883-888).
		main := NewState()
		main.nCCalls = MaxCCalls - 1
		co := NewThread(main)
		pushLuaClosure(co)
		if err := co.Push(value.Int(9)); err != nil {
			t.Fatal(err)
		}
		st, n, err := co.Resume(main, 1)
		if st != StatusErrRun {
			t.Fatalf("Resume status = %d, want StatusErrRun (dead marking)", st)
		}
		// n = top - (ci->func+1) (ldo.c:891) with ci at the sentinel
		// (func=0): the throw preceded precall, so no frame was pushed;
		// seterrorobj placed the message at top=4 -> 4-1 = 3.
		if n != 3 {
			t.Fatalf("Resume n = %d, want 3 (the sentinel geometry)", n)
		}
		luaErr, ok := asLuaError(err)
		if !ok {
			t.Fatalf("err = %v (%T), want a Lua error value", err, err)
		}
		if got, want := luaErr.Value.Str(), "C stack overflow"; got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
		if got := co.NCCalls(); got != MaxCCalls {
			t.Errorf("NCCalls = %d, want %d (the checkCStack error leaks the count; rawrunprotected restores it to inherited+1)", got, MaxCCalls)
		}
		// Dead marking (ldo.c:884-886): the status is the errcode, the object
		// sits at the top, and ANY re-resume takes the status branch.
		if co.status != StatusErrRun {
			t.Errorf("status = %d, want StatusErrRun (dead)", co.status)
		}
		if got, want := co.Get(co.Top()-1).Str(), "C stack overflow"; got != want {
			t.Errorf("object at top = %q, want %q (seterrorobj)", got, want)
		}
		st2, _, err2 := co.Resume(nil, 0)
		if st2 != StatusErrRun || err2 != nil {
			t.Fatalf("re-Resume = (%d, %v), want (StatusErrRun, nil)", st2, err2)
		}
		if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
			t.Errorf("re-resume message = %q, want %q", got, want)
		}
	})
}

// --- the worker's first call (ldo.c:811-816) ----------------------------------

func TestResumeFirstCallGeometry(t *testing.T) {
	// ccall(L, firstArg - 1, LUA_MULTRET, 0): the body's function slot, all
	// results, and increment 0 — lua_resume already did the ++ (ldo.c:876),
	// so the depth DURING the body call is the inherited value + 1 (a yield
	// from the body suspends with that depth in flight). Completion places
	// the results and *nresults = top - (ci->func+1) (ldo.c:891).
	var gotFuncIdx, gotNresults, gotDepth int
	stubHooks(t, func(L *State, ci *CallInfo) error {
		gotFuncIdx = ci.Func
		gotNresults = ci.Nresults
		gotDepth = L.NCCalls()
		if err := L.Push(value.Int(11)); err != nil {
			return err
		}
		if err := L.Push(value.Int(22)); err != nil {
			return err
		}
		L.Poscall(2)
		return nil
	})
	co := NewThread(NewState())
	fnIdx := pushLuaClosure(co)
	if err := co.Push(value.Int(9)); err != nil { // one resume argument
		t.Fatal(err)
	}
	st, n, err := co.Resume(nil, 1)
	if st != StatusOK || n != 2 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusOK, 2, nil)", st, n, err)
	}
	if gotFuncIdx != fnIdx {
		t.Errorf("body funcIdx = %d, want %d (firstArg-1)", gotFuncIdx, fnIdx)
	}
	if gotNresults != MultRet {
		t.Errorf("body nresults = %d, want MultRet (%d)", gotNresults, MultRet)
	}
	if gotDepth != 1 {
		t.Errorf("depth during body call = %d, want 1 (inc=0 worker call)", gotDepth)
	}
	if got := co.Get(fnIdx); got.Int() != 11 || co.Get(fnIdx+1).Int() != 22 {
		t.Errorf("results = %v, %v; want 11, 22", co.Get(fnIdx), co.Get(fnIdx+1))
	}
	if got := co.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (base only after completion)", got)
	}
}

// --- re-entry: poscall value passing + unroll (ldo.c:818-838, 762-773) --------

func TestResumeReentryPoscall(t *testing.T) {
	// The common re-entry shape: ci is the yielding NATIVE frame; k == NULL
	// (luaB_yield passes no continuation, lcorolib.c:110-112), so n stays
	// nargs and poscall delivers the resume ARGUMENTS as the yield's return
	// values (moveresults onto the frame's function slot — the y01/y04 pin).
	// Then unroll walks the remaining chain: the Lua frame's interrupted
	// instruction completes through the finishOp seam and executes.
	co := NewThread(NewState())
	pushLuaClosure(co)                                            // body fn @1
	pushNative(co, func(L *State) (int, error) { return 0, nil }) // yield native @2
	if err := co.Push(value.Int(99)); err != nil {                // resume arg @3
		t.Fatal(err)
	}
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 1})                // body frame
	co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 1, Status: CistC}) // yield frame
	co.status = StatusYield
	co.frames[1].SavedPc = 7 // the interrupted OP_CALL index

	var finishedPc, executedPc int
	savedFinish := luaFinishOp
	t.Cleanup(func() { luaFinishOp = savedFinish })
	luaFinishOp = func(L *State, ci *CallInfo) error {
		finishedPc = ci.SavedPc
		ci.SavedPc++ // mirror the vm arm: past the interrupted call
		return nil
	}
	stubHooks(t, func(L *State, ci *CallInfo) error {
		executedPc = ci.SavedPc
		L.PopFrameTo(ci.Prev) // the frame returns: pop and continue
		return nil
	})

	st, n, err := co.Resume(nil, 1)
	if st != StatusOK || n != 2 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusOK, 2, nil)", st, n, err)
	}
	// The resume argument landed on the yield frame's function slot (the
	// call's result site) — moveresults, ldo.c:459-504.
	if got := co.Get(2); got.Int() != 99 {
		t.Errorf("slot 2 = %v, want 99 (poscall delivered the resume argument)", got)
	}
	if finishedPc != 7 {
		t.Errorf("finishOp saw pc = %d, want 7 (the interrupted instruction)", finishedPc)
	}
	if executedPc != 8 {
		t.Errorf("executed from pc = %d, want 8 (finishOp advanced past the call)", executedPc)
	}
	if got := co.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (unroll completed the chain)", got)
	}
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK (worker marks running, ldo.c:820)", co.status)
	}
}

func TestResumeReentryContinuationK(t *testing.T) {
	// The worker's common-yield k branch (ldo.c:829-833): the yielding frame
	// carries a saved continuation k — k runs with LUA_YIELD + ctx and its
	// result count replaces n before the poscall (the resume arguments are
	// consumed by k, not delivered as the yield's values). The producer of a
	// k-bearing suspension is the lua_yieldk/lua_callk C API (Phase 10); the
	// frame is hand-built — the branch contract is pinned here exactly as
	// TestFinishCcallKArm pins finishCcall's k arm.
	co := NewThread(NewState())
	if err := co.Push(value.Int(42)); err != nil { // resume arg @1
		t.Fatal(err)
	}
	var gotStatus ThreadStatus
	var gotCtx KContext
	co.PushFrame(&CallInfo{
		Func: 1, Top: co.Top() + MinStack, Nresults: 1, Status: CistC,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			gotStatus, gotCtx = status, ctx
			if err := L.Push(value.Int(77)); err != nil { // k's result @2
				return 0, err
			}
			return 1, nil
		},
		Ctx: 9,
	})
	co.status = StatusYield

	st, n, err := co.Resume(nil, 1)
	if st != StatusOK || n != 1 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusOK, 1, nil)", st, n, err)
	}
	if gotStatus != StatusYield || gotCtx != 9 {
		t.Errorf("k saw (status=%d, ctx=%d), want (StatusYield, 9)", gotStatus, gotCtx)
	}
	if got := co.Get(1); got.Int() != 77 {
		t.Errorf("slot 1 = %v, want 77 (k's result delivered, replacing the resume arg)", got)
	}
	if got := co.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (the yielding frame popped; nothing below)", got)
	}
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK (worker marks running, ldo.c:820)", co.status)
	}
}

func TestResumeReentryContinuationKError(t *testing.T) {
	// k fails (a Go-level failure — the official continuation cannot fail
	// except by longjmp): the worker returns the error (ldo.c:830-831 has no
	// error channel — the documented divergence), precover passes it through
	// (not a Lua error), and Resume surfaces it on the error channel.
	co := NewThread(NewState())
	if err := co.Push(value.Int(42)); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("continuation failed")
	co.PushFrame(&CallInfo{
		Func: 1, Top: co.Top() + MinStack, Nresults: 1, Status: CistC,
		K: func(L *State, status ThreadStatus, ctx KContext) (int, error) {
			return 0, sentinel
		},
		Ctx: 9,
	})
	co.status = StatusYield
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrRun || n != 0 || !errors.Is(err, sentinel) {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, %v)", st, n, err, sentinel)
	}
}

func TestResumeUnrollContinuesBelowCFrame(t *testing.T) {
	// The C-arm `continue` (resume.go unroll; ldo.c:762-773): the official
	// while RE-READS L->ci each iteration — a C frame that finishCcall
	// completes pops itself and the walk continues into the frame BELOW it.
	// This is the p02/p03/p08 shape (a yield crossing a pcall frame) with
	// hand-built frames: the early-`return` variant of this arm left the body
	// frame unresumed (the COR-003 diagnosis — the p03 trace showed the body's
	// print/"done" never running).
	co := NewThread(NewState())
	pushLuaClosure(co)                                            // body fn @1
	pushNative(co, func(L *State) (int, error) { return 0, nil }) // pcall/yield fn @2
	if err := co.Push(value.Int(99)); err != nil {                // resume arg @3
		t.Fatal(err)
	}
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 1})                // body frame (Lua)
	co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 1, Status: CistC}) // pcall frame
	co.PushFrame(&CallInfo{Func: 2, Top: 3 + MinStack, Nresults: 1, Status: CistC}) // yield frame
	co.status = StatusYield
	var kStatus ThreadStatus
	var kCtx KContext
	pcall := co.frames[2] // the C frame between the yield frame and the body
	pcall.K = func(L *State, status ThreadStatus, ctx KContext) (int, error) {
		kStatus, kCtx = status, ctx
		if err := L.Push(value.Int(77)); err != nil { // k's result
			return 0, err
		}
		return 1, nil
	}
	pcall.Ctx = 3

	var finishedPc, executedPc int
	savedFinish := luaFinishOp
	t.Cleanup(func() { luaFinishOp = savedFinish })
	luaFinishOp = func(L *State, ci *CallInfo) error {
		finishedPc = ci.SavedPc
		ci.SavedPc++
		return nil
	}
	stubHooks(t, func(L *State, ci *CallInfo) error {
		executedPc = ci.SavedPc
		L.PopFrameTo(ci.Prev) // the body returns: pop and the walk ends
		return nil
	})

	st, n, err := co.Resume(nil, 1)
	if st != StatusOK || n != 2 || err != nil {
		t.Fatalf("Resume = (%d, %d, %v), want (StatusOK, 2, nil)", st, n, err)
	}
	if kStatus != StatusYield || kCtx != 3 {
		t.Errorf("k saw (status=%d, ctx=%d), want (StatusYield, 3)", kStatus, kCtx)
	}
	if got := co.Get(2); got.Int() != 77 {
		t.Errorf("slot 2 = %v, want 77 (k's result delivered by the pcall frame's poscall)", got)
	}
	if finishedPc != 0 || executedPc != 1 {
		t.Errorf("finishOp/execute saw (pc=%d, pc=%d), want (0, 1) — the walk reached the body frame below", finishedPc, executedPc)
	}
	if got := co.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1 (the whole chain completed)", got)
	}
}

func TestResumeUnrollSeamErrors(t *testing.T) {
	// unroll's seam error returns (ldo.c:768-770): a finishOp or execute
	// failure leaves unroll at once — the official longjmps past unroll to
	// the rawrunprotected boundary, and precover/Resume's classification own
	// the error from there. A Go-level failure (no Lua error object) passes
	// precover through untouched and surfaces on Resume's error channel (the
	// documented divergence: the official has no Go errors).
	newCo := func(t *testing.T) *State {
		t.Helper()
		co := NewThread(NewState())
		pushLuaClosure(co)                                                              // body fn @1
		pushNative(co, func(L *State) (int, error) { return 0, nil })                   // yield native @2
		co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 1})                // body frame
		co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 0, Status: CistC}) // yield frame
		co.status = StatusYield
		co.frames[1].SavedPc = 3 // the interrupted instruction index
		return co
	}
	t.Run("finishop error", func(t *testing.T) {
		co := newCo(t)
		sentinel := errors.New("finishop failed")
		savedFinish := luaFinishOp
		t.Cleanup(func() { luaFinishOp = savedFinish })
		luaFinishOp = func(L *State, ci *CallInfo) error { return sentinel }
		stubHooks(t, func(L *State, ci *CallInfo) error {
			t.Error("execute must not run when finishOp failed")
			return nil
		})
		st, n, err := co.Resume(nil, 0)
		if st != StatusErrRun || n != 0 || !errors.Is(err, sentinel) {
			t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, %v)", st, n, err, sentinel)
		}
	})
	t.Run("execute error", func(t *testing.T) {
		co := newCo(t)
		sentinel := errors.New("execute failed")
		savedFinish := luaFinishOp
		t.Cleanup(func() { luaFinishOp = savedFinish })
		luaFinishOp = func(L *State, ci *CallInfo) error {
			ci.SavedPc++ // mirror the vm arm: past the interrupted call
			return nil
		}
		stubHooks(t, func(L *State, ci *CallInfo) error { return sentinel })
		st, n, err := co.Resume(nil, 0)
		if st != StatusErrRun || n != 0 || !errors.Is(err, sentinel) {
			t.Fatalf("Resume = (%d, %d, %v), want (StatusErrRun, 0, %v)", st, n, err, sentinel)
		}
	})
}

func TestYieldKContinuationSave(t *testing.T) {
	// YieldK's continuation save (ldo.c:923-925): k is stored unconditionally
	// (ci->u.c.k = k) and ctx ONLY when k != NULL — the official's
	// `if ((ci->u.c.k = k) != NULL) ci->u.c.ctx = ctx;` shape. The producer
	// is the Phase 10 C API (lua_yieldk with a continuation); the save
	// contract is pinned here — the resume worker's k branch consumes it
	// (TestResumeReentryContinuationK).
	co := NewThread(NewState())
	co.PushFrame(&CallInfo{Func: 1, Top: co.Top() + MinStack, Nresults: 0, Status: CistC})
	called := func(L *State, status ThreadStatus, ctx KContext) (int, error) { return 0, nil }
	err := co.YieldK(2, 5, called)
	var ye *YieldError
	if err == nil || !errors.As(err, &ye) || ye.Nresults != 2 {
		t.Fatalf("YieldK err = %v, want *YieldError{Nresults:2}", err)
	}
	ci := co.Ci()
	// funcs are not comparable in Go (only to nil) — identity via the code
	// pointer is the only faithful check.
	if reflect.ValueOf(ci.K).Pointer() != reflect.ValueOf(called).Pointer() {
		t.Error("ci.K not saved (ldo.c:923)")
	}
	if ci.Ctx != 5 {
		t.Errorf("ci.Ctx = %d, want 5 (ldo.c:924)", ci.Ctx)
	}
	if ci.Nyield != 2 {
		t.Errorf("Nyield = %d, want 2 (ldo.c:916)", ci.Nyield)
	}
	if co.status != StatusYield {
		t.Errorf("status = %d, want StatusYield (ldo.c:915)", co.status)
	}
	// k == NULL: ctx is NOT written (the conditional half of ldo.c:924) — a
	// pre-existing value survives.
	co2 := NewThread(NewState())
	co2.PushFrame(&CallInfo{Func: 1, Top: co2.Top() + MinStack, Nresults: 0, Status: CistC})
	co2.Ci().Ctx = 77
	if err := co2.YieldK(1, 5, nil); err == nil {
		t.Fatal("YieldK(k=nil) err = nil, want *YieldError")
	}
	if co2.Ci().Ctx != 77 {
		t.Errorf("ctx = %d, want 77 (k==NULL must not write ctx, ldo.c:924)", co2.Ci().Ctx)
	}
	if co2.Ci().K != nil {
		t.Error("ci.K = non-nil, want nil (k==NULL, ldo.c:923)")
	}
}

func TestResumeReentryHookYieldBoundary(t *testing.T) {
	// The worker's isLua re-entry branch (ldo.c:821-827): a coroutine
	// suspended inside a hook continues the Lua frame in place (the official
	// asserts CIST_HOOKYIELD — structural, since TraceExec's status arm sets
	// the mark before the suspending throw and golua54's YieldK only
	// suspends Lua frames via the hook path). STD-009 implements the arm:
	// the resume arguments are discarded (top = firstArg, ldo.c:824) and the
	// frame re-enters the VM. This package's tests have no VM linked (the
	// vm package wires luaExecute), so the re-entry hits the documented
	// luaExecute boundary — the same loud shape TestResumeUnrollExecuteUnwired
	// pins on the unroll side.
	co := NewThread(NewState())
	if err := co.Push(value.Int(5)); err != nil {
		t.Fatal(err)
	}
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 0}) // Lua frame
	co.status = StatusYield
	_, _, err := co.Resume(nil, 1)
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if want := "Lua frame execution (VM not wired)"; unimpl.What != want {
		t.Errorf("What = %q, want %q", unimpl.What, want)
	}
	// The worker set status=OK before the branch (ldo.c:820) — the boundary
	// fires inside the branch.
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK", co.status)
	}
	// L->top.p = firstArg discarded the resume argument (ldo.c:824). The
	// thread starts at top=1 (the base sentinel's func slot, newState), so
	// with one argument pushed firstArg = 2-1 = 1: the argument is gone,
	// the base slot stays.
	if got := co.Top(); got != 1 {
		t.Errorf("top = %d, want 1 (resume argument discarded, ldo.c:824)", got)
	}
}

func TestResumeUnrollCFrameBoundary(t *testing.T) {
	// A C frame below the yielding native frame, reached by unroll. COR-003
	// wires finishCcall (ldo.c:734-754); the shape it handles is a C frame
	// WITH a saved continuation k (a yieldable lua_callk/lua_pcallk call). A C
	// frame with NO saved k is the lua_callk yieldable-call path (lapi.c:
	// 1015-1018), which is Phase 10 C API — golua54 reports the loud boundary
	// rather than guessing a completion. The yielding frame here is C (the
	// yield comes from a native); the frame below carries no k, so finishCcall
	// stops at its no-k boundary.
	co := NewThread(NewState())
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Status: CistC})              // outer C frame (no k)
	co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 0, Status: CistC}) // yielding native frame
	co.status = StatusYield
	_, _, err := co.Resume(nil, 0)
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if want := "C-frame continuation without saved k (lua_callk yieldable-call path, Phase 10 C API)"; unimpl.What != want {
		t.Errorf("What = %q, want %q", unimpl.What, want)
	}
}

func TestResumeUnrollExecuteUnwired(t *testing.T) {
	// finishOp registered but no executor: the loud boundary (CLAUDE.md
	// §6) — the same pattern as the frame-prep/execute boundaries
	// (call_test.go). In practice both seams register together (vm/wire.go);
	// the split shape pins each boundary independently.
	co := NewThread(NewState())
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 0})                // Lua frame
	co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 0, Status: CistC}) // yielding native frame
	co.status = StatusYield
	savedFinish := luaFinishOp
	t.Cleanup(func() { luaFinishOp = savedFinish })
	luaFinishOp = func(L *State, ci *CallInfo) error { return nil }
	// luaExecute stays nil (no vm linked in this package's tests).
	_, _, err := co.Resume(nil, 0)
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if want := "Lua frame execution (VM not wired)"; unimpl.What != want {
		t.Errorf("What = %q, want %q", unimpl.What, want)
	}
}

func TestResumeUnrollFinishOpUnwired(t *testing.T) {
	// Without the vm package linked in, resuming INTO a Lua frame fails
	// loudly (CLAUDE.md §6) — the same pattern as the frame-prep/execute
	// boundaries (call_test.go).
	co := NewThread(NewState())
	co.PushFrame(&CallInfo{Func: 1, Top: 1 + MinStack, Nresults: 0})                // Lua frame below
	co.PushFrame(&CallInfo{Func: 2, Top: 2 + MinStack, Nresults: 0, Status: CistC}) // yielding native frame
	co.status = StatusYield
	_, _, err := co.Resume(nil, 0)
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	if want := "yield re-entry instruction completion (VM not wired)"; unimpl.What != want {
		t.Errorf("What = %q, want %q", unimpl.What, want)
	}
}

// --- Pcall interaction (the yield sentinel is not an error) -------------------

func TestYieldErrorPassthroughPcall(t *testing.T) {
	// A *YieldError in flight is neither a Lua error value nor a Go-level
	// failure (ADR-0008's third category): Pcall must pass it through WITHOUT
	// restoring — the suspended geometry (frames, ci, top, depth) has to
	// survive for resume#2. The official has no intermediate protection
	// boundary to restore at either: luaD_throw(LUA_YIELD) unwinds straight
	// to lua_resume's rawrunprotected.
	L := NewState()
	L.Push(value.Int(1)) // top = 2
	savedNCCalls := L.nCCalls
	ye := &YieldError{Nresults: 2}
	err := L.Pcall(func() error {
		if err := L.Push(value.Int(2)); err != nil { // top = 3
			return err
		}
		L.nCCalls += 3 // simulate in-flight depth
		return ye
	})
	var got *YieldError
	if !errors.As(err, &got) || got != ye {
		t.Fatalf("err = %v (%T), want the same *YieldError", err, err)
	}
	// Passthrough, not restore: the boundary left the mutated state alone.
	if got := L.Top(); got != 3 {
		t.Errorf("top = %d, want 3 (no restore on the yield path)", got)
	}
	if L.nCCalls != savedNCCalls+3 {
		t.Errorf("nCCalls = %#x, want %#x (no restore)", L.nCCalls, savedNCCalls+3)
	}
	if got := L.FrameCount(); got != 1 {
		t.Errorf("frame count = %d, want 1", got)
	}
}

// --- error surfacing (the COR-004 boundary) -----------------------------------

func TestResumeBodyErrorBoundary(t *testing.T) {
	// A body error marks the thread DEAD (COR-004, ldo.c:883-888): after
	// precover walks the chain (ldo.c:850-858) and finds no recovery point,
	// the official assigns status = errcode, places the error object at the
	// top (luaD_seterrorobj, ldo.c:91-109) and pins ci->top; *nresults is
	// set on this path too (ldo.c:889-891 runs after the branch). The frame
	// chain keeps the post-throw shape (the rawrunprotected boundary restores
	// NOTHING but nCcalls, ldo.c:145).
	stubHooks(t, func(L *State, ci *CallInfo) error {
		return &Error{Value: value.Str("boom")}
	})
	co := NewThread(NewState())
	pushLuaClosure(co) // [nil@0, body@1], top=2
	if err := co.Push(value.Int(9)); err != nil {
		t.Fatal(err)
	}
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrRun {
		t.Fatalf("Resume status = %d, want StatusErrRun (the dead marking)", st)
	}
	// n = top - (ci->func+1) (ldo.c:891): the body frame (func=1) survived
	// the throw and seterrorobj pushed the object at top=4 -> 4-2 = 2. The
	// official's nresults is one higher in this geometry (its raise site
	// pushed the message before the throw and seterrorobj copies it up one
	// slot, leaving a duplicate — ldo.c:104-107); the library never reads it
	// on the error path (the hardcoded one-value xmove, lcorolib.c:50).
	if n != 2 {
		t.Fatalf("Resume n = %d, want 2 (top - (ci->func+1))", n)
	}
	luaErr, ok := asLuaError(err)
	if !ok {
		t.Fatalf("err = %v (%T), want a Lua error value", err, err)
	}
	if got, want := luaErr.Value.Str(), "boom"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	// The dead marking state (ldo.c:884-886): the status is the errcode, the
	// object sits at the top, and the frame top pins to it.
	if co.status != StatusErrRun {
		t.Errorf("status = %d, want StatusErrRun (dead)", co.status)
	}
	if got, want := co.Get(co.Top()-1).Str(), "boom"; got != want {
		t.Errorf("object at top = %q, want %q (seterrorobj)", got, want)
	}
	if got := co.Ci().Top; got != co.Top() {
		t.Errorf("ci->top = %d, want %d (ldo.c:886)", got, co.Top())
	}
	// The leaked frame chain survived the boundary (faithful shape).
	if got := co.FrameCount(); got != 2 {
		t.Errorf("frame count = %d, want 2 (post-throw shape)", got)
	}
	// A re-resume takes the status branch: "cannot resume dead coroutine"
	// (ldo.c:870-871) for ANY nargs — the dead marking, not the geometry.
	st2, _, err2 := co.Resume(nil, 0)
	if st2 != StatusErrRun || err2 != nil {
		t.Fatalf("re-Resume = (%d, %v), want (StatusErrRun, nil)", st2, err2)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("re-resume message = %q, want %q", got, want)
	}
}

func TestResumeGoErrorBoundary(t *testing.T) {
	// A Go-level failure (not a Lua value) has NO official counterpart — the
	// official has no Go errors. NO dead marking (COR-004's documented
	// divergence): a diagnostic must not kill the thread. The frame chain
	// survives for the enclosing boundary and a later resume reports
	// "non-suspended" (status still OK), not "dead". The caller classifies
	// via the error channel (ADR-0008 taxonomy).
	stubHooks(t, func(L *State, ci *CallInfo) error {
		return &ErrUnimplemented{What: "test go failure"}
	})
	co := NewThread(NewState())
	pushLuaClosure(co)
	if err := co.Push(value.Int(9)); err != nil {
		t.Fatal(err)
	}
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrRun || n != 0 {
		t.Fatalf("Resume = (%d, %d), want (StatusErrRun, 0) — the Go-level contract", st, n)
	}
	var unimpl *ErrUnimplemented
	if !errors.As(err, &unimpl) {
		t.Fatalf("err = %v (%T), want *ErrUnimplemented", err, err)
	}
	var luaErr *Error
	if errors.As(err, &luaErr) {
		t.Error("a Go-level failure must not classify as a Lua error value")
	}
	// NO dead marking: the status stays OK and the post-throw frame chain
	// survives — a re-resume reports "non-suspended", not "dead".
	if co.status != StatusOK {
		t.Errorf("status = %d, want StatusOK (no dead marking for Go-level failures)", co.status)
	}
	if got := co.FrameCount(); got != 2 {
		t.Errorf("frame count = %d, want 2 (the chain survives)", got)
	}
	st2, _, err2 := co.Resume(nil, 0)
	if st2 != StatusErrRun || err2 != nil {
		t.Fatalf("re-Resume = (%d, %v), want (StatusErrRun, nil)", st2, err2)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume non-suspended coroutine"; got != want {
		t.Errorf("re-resume message = %q, want %q (status still OK + frames)", got, want)
	}
}

func TestResumeDeadMarkingErrErr(t *testing.T) {
	// The errcode rides the TYPE (COR-004): an *ErrErrHandling in flight
	// classifies to StatusErrErr (errcodeOf <- luaD_errerr's LUA_ERRERR,
	// ldo.c:200-211) and the dead marking assigns THAT to the status —
	// "error in error handling" is pushed bare/undecorated at the raise site
	// (ldo.c:202) and the object passes through as-is. The Unwrap keeps the
	// *Error classifications (asLuaError, the ccall count-leak rule) matching.
	stubHooks(t, func(L *State, ci *CallInfo) error {
		return L.raiseErrErr()
	})
	co := NewThread(NewState())
	pushLuaClosure(co)
	if err := co.Push(value.Int(9)); err != nil {
		t.Fatal(err)
	}
	st, n, err := co.Resume(nil, 1)
	if st != StatusErrErr {
		t.Fatalf("Resume status = %d, want StatusErrErr (the classified errcode)", st)
	}
	if n != 2 {
		t.Fatalf("Resume n = %d, want 2 (the body-frame geometry)", n)
	}
	var eeh *ErrErrHandling
	if !errors.As(err, &eeh) {
		t.Fatalf("err = %v (%T), want *ErrErrHandling", err, err)
	}
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v, want it to unwrap to a Lua error value (Unwrap)", err)
	}
	if got, want := luaErr.Value.Str(), "error in error handling"; got != want {
		t.Errorf("message = %q, want %q (bare, ldo.c:202)", got, want)
	}
	// The explicit Error() delegation (a named field does not promote
	// methods) renders the wrapped message.
	if got, want := eeh.Error(), "error in error handling"; got != want {
		t.Errorf("ErrErrHandling.Error() = %q, want %q", got, want)
	}
	if co.status != StatusErrErr {
		t.Errorf("status = %d, want StatusErrErr (dead)", co.status)
	}
	if got, want := co.Get(co.Top()-1).Str(), "error in error handling"; got != want {
		t.Errorf("object at top = %q, want %q (seterrorobj)", got, want)
	}
	// The status branch kills any re-resume (StatusErrErr is neither OK nor
	// YIELD, ldo.c:870-871) — and the resume_error path itself reports
	// LUA_ERRRUN regardless of the dead status.
	st2, _, err2 := co.Resume(nil, 0)
	if st2 != StatusErrRun || err2 != nil {
		t.Fatalf("re-Resume = (%d, %v), want (StatusErrRun, nil)", st2, err2)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("re-resume message = %q, want %q", got, want)
	}
}

func TestResumeDeadMarkingIdentity(t *testing.T) {
	// The error object passes through AS-IS (probe e02, captured 2026-12-14:
	// table/boolean/number error objects reach the resumer unchanged — no
	// stringification): the dead marking places the very value the raise site
	// carried (value.Value is comparable — == is object identity for the
	// reference kinds), and the Go channel carries the same *Error.
	for _, tt := range []struct {
		name string
		obj  value.Value
	}{
		{"string", value.Str("boom")},
		{"int", value.Int(42)},
		{"bool", value.Bool(true)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stubHooks(t, func(L *State, ci *CallInfo) error {
				return &Error{Value: tt.obj}
			})
			co := NewThread(NewState())
			pushLuaClosure(co)
			if err := co.Push(value.Int(9)); err != nil {
				t.Fatal(err)
			}
			st, _, err := co.Resume(nil, 1)
			if st != StatusErrRun {
				t.Fatalf("status = %d, want StatusErrRun", st)
			}
			luaErr, ok := asLuaError(err)
			if !ok {
				t.Fatalf("err = %v (%T), want a Lua error value", err, err)
			}
			if luaErr.Value != tt.obj {
				t.Errorf("channel object = %v, want the raised value (identity)", luaErr.Value)
			}
			if placed := co.Get(co.Top() - 1); placed != tt.obj {
				t.Errorf("object at top = %v, want the raised value (identity)", placed)
			}
		})
	}
}

func TestResumeSelfResumeWhileRunning(t *testing.T) {
	// "not in base level?" (ldo.c:866-867) through the REAL running shape —
	// the probe e05 golden (a body resuming ITSELF prints `false\tcannot
	// resume non-suspended coroutine`). No library needed: the stub runs
	// inside the body frame and issues the nested resume from the running
	// state (the coresume from=L shape, lcorolib.c:59). The pre-check fires
	// before any depth/worker effect; TestResumePrecheckNonSuspended pins
	// the same branch through a hand-built frame.
	var gotSt ThreadStatus
	var gotN int
	var gotErr error
	var gotMsg value.Value
	stubHooks(t, func(L *State, ci *CallInfo) error {
		gotSt, gotN, gotErr = L.Resume(L, 0) // from = self
		gotMsg = L.Get(L.Top() - 1)          // resumeError's message
		if err := L.SetTop(L.Top() - 1); err != nil {
			return err
		}
		return nil
	})
	co := NewThread(NewState())
	pushLuaClosure(co)
	st, _, err := co.Resume(nil, 0)
	if st != StatusOK || err != nil {
		t.Fatalf("outer Resume = (%d, %v), want (StatusOK, nil) — the stub swallowed the observation", st, err)
	}
	if gotSt != StatusErrRun || gotN != 0 || gotErr != nil {
		t.Errorf("nested Resume = (%d, %d, %v), want (StatusErrRun, 0, nil)", gotSt, gotN, gotErr)
	}
	if got, want := gotMsg.Str(), "cannot resume non-suspended coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestResumeDeepChainBudget(t *testing.T) {
	// nCcalls inheritance across a resume CHAIN (ldo.c:873-876): each level
	// inherits the masked depth of its resumer, so co_k's body runs at depth
	// k — until the budget bites. The Go-driven chain (no coroutine library)
	// trips the WORKER's ccall check (ldo.c:656-659, the same masked check
	// ccall runs): co_200 inherits 199, the ++ (ldo.c:876) brings it to 200,
	// and its body's ccall (inc=0) raises "C stack overflow" BEFORE any frame
	// is prepared — co_200 is dead-marked (ldo.c:883-888) and co_199 observes
	// the failure the way auxresume's error branch would (lcorolib.c:49-52).
	// A body at depth 200 can never run, so the resume pre-check budget path
	// (ldo.c:874-876) is unreachable from inside a chain — it is pinned
	// directly by the "budget resume_error" subtest. The library-driven probe
	// e04 fails at a different level (the official coresume adds its own ccall
	// increment per level — the exact-level differential is COR-006); what
	// this pins is golua54's deterministic arithmetic: the depth ladder, the
	// failure point, the message, and the dead marking of the blocked level.
	const levels = MaxCCalls + 1 // co_1..co_201
	cos := make([]*State, levels)
	depths := make([]int, levels)
	type observation struct {
		idx int
		st  ThreadStatus
		n   int
		err error
		msg value.Value
	}
	var failed *observation
	stubHooks(t, func(L *State, ci *CallInfo) error {
		idx := -1
		for i, c := range cos {
			if c == L {
				idx = i
				break
			}
		}
		if idx < 0 {
			return &ErrUnimplemented{What: "deep-chain stub: unknown state"}
		}
		depths[idx] = L.NCCalls() // the masked depth during the body
		if idx == levels-1 {
			return nil // the last level has no successor
		}
		next := cos[idx+1]
		st, n, err := next.Resume(L, 0) // from = L: the coresume shape
		if st != StatusOK && st != StatusYield {
			// The error branch shape (auxresume, lcorolib.c:49-52): the
			// message sits on the TARGET's stack; nresults is unused. A
			// dead-marked Lua error also rides the Go channel (COR-004's
			// documented divergence) — the status is the discriminator.
			failed = &observation{idx: idx, st: st, n: n, err: err, msg: next.Get(next.Top() - 1)}
		} else if err != nil {
			return err // Go-level failure: the frame survives (post-throw shape)
		}
		// The level completes with no results (e04's shape prints and
		// returns; moveresults wanted=0 + the frame pop).
		L.Poscall(0)
		return nil
	})
	for i := range cos {
		co := NewThread(NewState())
		pushLuaClosure(co)
		cos[i] = co
	}
	st, n, err := cos[0].Resume(nil, 0) // the C-level resume of the chain head
	if st != StatusOK || n != 0 || err != nil {
		t.Fatalf("chain-head Resume = (%d, %d, %v), want (StatusOK, 0, nil) — every level completes", st, n, err)
	}
	if failed == nil {
		t.Fatal("no level observed the budget failure")
	}
	// cos[198] (co_199, depth 199) observes the failure of cos[199] (co_200,
	// whose worker ccall tripped at depth 200).
	if failed.idx != MaxCCalls-2 {
		t.Errorf("failure observed at level %d, want %d", failed.idx, MaxCCalls-2)
	}
	if failed.st != StatusErrRun {
		t.Errorf("failed resume status = %d, want StatusErrRun (dead marking)", failed.st)
	}
	// n = top - (ci->func+1) with ci at the sentinel (the ccall check fired
	// before precall): [nil@0, closure@1, msg@2], top=3 -> 3-1 = 2.
	if failed.n != 2 {
		t.Errorf("failed resume n = %d, want 2 (the sentinel geometry)", failed.n)
	}
	var luaErr *Error
	if !errors.As(failed.err, &luaErr) || luaErr.Value.Str() != "C stack overflow" {
		t.Errorf("failed resume err = %v (%T), want *Error \"C stack overflow\"", failed.err, failed.err)
	}
	if !failed.msg.IsString() || failed.msg.Str() != "C stack overflow" {
		t.Errorf("message on the target stack = %v, want \"C stack overflow\"", failed.msg)
	}
	// The depth ladder: co_k (cos[k-1]) runs at depth k, for k = 1..199;
	// co_200's body never ran (the ccall check preceded precall) and co_201
	// was never resumed.
	for i := range MaxCCalls - 1 {
		if depths[i] != i+1 {
			t.Fatalf("depths[%d] = %d, want %d", i, depths[i], i+1)
		}
	}
	if depths[MaxCCalls-1] != 0 || depths[levels-1] != 0 {
		t.Errorf("depths = %d/%d at the blocked/never-resumed levels, want 0/0", depths[MaxCCalls-1], depths[levels-1])
	}
	// The blocked level is dead-marked (the contrast with the pre-check
	// budget path, which leaves the status untouched): co_200 carries the
	// error status and the object at the top.
	if cos[MaxCCalls-1].status != StatusErrRun {
		t.Errorf("co_200 status = %d, want StatusErrRun (dead-marked)", cos[MaxCCalls-1].status)
	}
	if got, want := cos[MaxCCalls-1].Get(cos[MaxCCalls-1].Top()-1).Str(), "C stack overflow"; got != want {
		t.Errorf("co_200 top = %q, want %q (the seterrorobj placement)", got, want)
	}
	// co_201 was never resumed: it keeps its initial status and geometry.
	if cos[levels-1].status != StatusOK {
		t.Errorf("co_201 status = %d, want StatusOK (never resumed)", cos[levels-1].status)
	}
}

// --- rawRunProtected (ldo.c:135-147) -------------------------------------------

func TestRawRunProtectedRestoresNCCalls(t *testing.T) {
	// The official restores L->nCcalls unconditionally — normal return AND
	// longjmp alike (ldo.c:145). The Golua54 mirror restores after
	// protectedRun on every path (panic converted, error returned).
	for _, tt := range []struct {
		name string
		f    func(L *State) error
	}{
		{"normal", func(L *State) error { L.nCCalls = 99; return nil }},
		{"lua error", func(L *State) error { L.nCCalls = 99; return &Error{Value: value.Str("x")} }},
		{"go error", func(L *State) error { L.nCCalls = 99; return &ErrUnimplemented{What: "x"} }},
		{"panic", func(L *State) error { L.nCCalls = 99; panic("test panic") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			L := NewState()
			saved := L.nCCalls
			err := L.rawRunProtected(func() error { return tt.f(L) })
			if L.nCCalls != saved {
				t.Errorf("nCCalls = %#x, want %#x (unconditional restore)", L.nCCalls, saved)
			}
			if tt.name == "panic" {
				luaErr, ok := asLuaError(err)
				if !ok || luaErr.Value.Str() != "internal error: test panic" {
					t.Errorf("err = %v, want the protectedRun conversion", err)
				}
			}
		})
	}
}

// --- nested resume basis (ADR-0005) ---------------------------------------------

func TestResumeNestedContexts(t *testing.T) {
	// ADR-0005's nested basis: thread A resumes thread B while A's body
	// runs — B's Go execution stack sits above A's worker frame, and one
	// State executes at a time (no goroutines). B suspends; A observes the
	// YIELD status (the coroutine.resume shape, lcorolib.c:32-53) and
	// continues to completion.
	B := NewThread(NewState())
	pushLuaClosure(B) // B's body
	A := NewState()
	pushLuaClosure(A) // A's body
	if err := A.Push(value.Int(1)); err != nil {
		t.Fatal(err)
	}

	type resumeResult struct {
		st  ThreadStatus
		n   int
		err error
	}
	var bRes resumeResult
	stubHooks(t, func(L *State, ci *CallInfo) error {
		if L == B {
			// B's body suspends through a NATIVE yield — the real shape:
			// lua_yieldk's throw comes from a C frame (the stub's Lua frame
			// would take the hook boundary instead).
			idx := pushNative(L, func(L2 *State) (int, error) { return 0, L2.Yield(1) })
			return L.Call(idx, 0)
		}
		// A's body resumes B (simulated coroutine.resume inside A).
		if err := B.Push(value.Int(5)); err != nil {
			return err
		}
		bRes.st, bRes.n, bRes.err = B.Resume(nil, 1)
		if bRes.err != nil {
			return bRes.err
		}
		if err := L.Push(value.Int(77)); err != nil {
			return err
		}
		L.Poscall(1)
		return nil
	})

	st, n, err := A.Resume(nil, 1)
	if st != StatusOK || n != 1 || err != nil {
		t.Fatalf("A Resume = (%d, %d, %v), want (StatusOK, 1, nil)", st, n, err)
	}
	if bRes.st != StatusYield || bRes.n != 1 || bRes.err != nil {
		t.Fatalf("B resume inside A = (%d, %d, %v), want (StatusYield, 1, nil)", bRes.st, bRes.n, bRes.err)
	}
	// B keeps its suspended geometry: status YIELD, the leaked frame chain
	// (the stub body frame + the yielding native frame — both survive, the
	// official longjmp shape).
	if B.status != StatusYield {
		t.Errorf("B status = %d, want StatusYield", B.status)
	}
	if got := B.FrameCount(); got != 3 {
		t.Errorf("B frame count = %d, want 3 (suspended shape)", got)
	}
	if got := A.FrameCount(); got != 1 {
		t.Errorf("A frame count = %d, want 1 (completed)", got)
	}
}

// --- COR-007: the dead-marking raise-site copy (ldo.c:104-107) ---------------

func TestDeadMarkingRaiseSiteCopySurvivesXmove(t *testing.T) {
	// Probe n09's regression: the official dead thread keeps the error
	// object at oldtop-1 — seterrorobj's default arm copies top-1 with
	// setobjs2s (copies, does not move), so the raise site's copy survives
	// inside the dead thread. The library error xmove (auxresume,
	// lcorolib.c:50) removes only the TOP copy, leaving top-1 = the object
	// for luaE_resetthread's top-1 read (lstate.c:342-343) — so
	// coroutine.close after a LIBRARY resume error returns the DECORATED
	// message ("chunk:line: msg"). COR-005's p4b drove Resume directly (no
	// xmove) and never exercised the gap; golua54's *Error channel
	// (ADR-0008) discards the raise-site push, so the dead marking
	// re-establishes the duplicate explicitly (resume.go's invariant note).
	stubHooks(t, func(L *State, ci *CallInfo) error {
		return &Error{Value: value.Str("n09.lua:10: z")}
	})
	co := NewThread(NewState())
	pushLuaClosure(co) // [nil@0, body@1], top=2
	st, _, err := co.Resume(nil, 0)
	if st != StatusErrRun {
		t.Fatalf("Resume status = %d, want StatusErrRun (the dead marking)", st)
	}
	if _, ok := asLuaError(err); !ok {
		t.Fatalf("err = %v (%T), want a Lua error value", err, err)
	}
	// The library's error xmove (auxresume's shape): the caller takes the
	// top copy ...
	caller := NewState()
	if err := caller.XMove(co, 1); err != nil {
		t.Fatal(err)
	}
	if got, want := caller.Get(caller.Top()-1).Str(), "n09.lua:10: z"; got != want {
		t.Errorf("xmoved object = %q, want %q", got, want)
	}
	// ... leaving top-1 = the object for the close pass.
	if got, want := co.Get(co.Top()-1).Str(), "n09.lua:10: z"; got != want {
		t.Errorf("raise-site copy = %q, want %q (ldo.c:104-107 duplicate)", got, want)
	}
	// CloseThread's top-1 read finds the decorated object (n09 d-close:
	// (false, "n09-close-status.lua:10: z")).
	st2, cerr := co.CloseThread(caller)
	if st2 == StatusOK {
		t.Fatal("CloseThread status = OK, want the carried error status")
	}
	closeErr, ok := asLuaError(cerr)
	if !ok {
		t.Fatalf("CloseThread err = %v (%T), want a Lua error value", cerr, cerr)
	}
	if got, want := closeErr.Value.Str(), "n09.lua:10: z"; got != want {
		t.Errorf("close error = %q, want %q (n09 d-close)", got, want)
	}
}
