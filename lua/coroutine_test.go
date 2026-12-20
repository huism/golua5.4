package lua

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
)

// The coroutine battery pins the public surface against the official C
// probe golden (/tmp/api003/p3_coro.c, Lua 5.4.9 reference build,
// captured 2026-12-19): the resume taxonomy (OK / YIELD / dead / pre-check),
// the C-body one-shot yield (the resume arguments complete the frame as its
// results — the poscall, k == NULL shape), the dead marking after a Lua
// error, the isyieldable caliber, the cocreate type-check order, and the
// luaB_close guard of CloseThread.

func TestIsYieldableMain(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// Golden: "isyieldable(main) = 0" — the official marks the main thread
	// non-yieldable at creation (lstate.c:382, incnny).
	if s.IsYieldable() {
		t.Error("the main thread reports yieldable — the official marks it non-yieldable at creation")
	}
	// A closed state reports false (doc.go's query caliber).
	s.Close()
	if s.IsYieldable() {
		t.Error("closed state reports yieldable")
	}
}

func TestIsYieldableInsideCoroutine(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	var seen bool
	if err := s.Register("isy", func(st *State, args ...Value) ([]Value, error) {
		seen = st.IsYieldable()
		return nil, nil
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	// Golden: "isyieldable inside C call from coroutine = 1" — a coroutine
	// is born yieldable (the noyield mask is main-only) and stays yieldable
	// inside a C call from it.
	if err := s.DoString(`
		local co = coroutine.create(function() isy() end)
		assert(coroutine.resume(co))`); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	if !seen {
		t.Error("IsYieldable inside a C call from a coroutine = false — the official reports 1")
	}
}

func TestResumeLuaBodyGolden(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// The probe's body: coroutine.yield('y1', a); return 'ret', coroutine.yield('y2')
	if err := s.DoString(
		"body = function(a) coroutine.yield('y1', a); return 'ret', coroutine.yield('y2') end"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	body, err := s.Gets("body")
	if err != nil {
		t.Fatalf("Gets: %v", err)
	}
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	// The anchor (lua_newthread caliber, lstate.c:303-304): the thread value
	// sits on the creator's stack — it keeps the coroutine reachable from
	// the Lua-layer collector across the resumes below.
	if s.Top() != 1 || !s.IsThread(1) {
		t.Errorf("CreateThread anchor missing: top=%d type=%s", s.Top(), s.Type(1).TypeName())
	}
	if tv, ok := runtime.AsThread(s.Get(1).unwrap()); !ok || tv != co.L {
		t.Error("the anchored thread value is not the created coroutine")
	}

	// Golden: lua-resume1: status=1 nres=2 vals: 'y1' nil
	vals, st, err := s.Resume(co)
	if st != StatusYield || err != nil {
		t.Fatalf("resume1: status=%d err=%v", st, err)
	}
	if len(vals) != 2 || vals[0].Str() != "y1" || !vals[1].IsNil() {
		t.Errorf("resume1 results: got %v, want ['y1', nil]", vals)
	}

	// Golden: lua-resume2(99): status=1 nres=1 vals: 'y2'
	// (99 became the yield call's return value — discarded at statement
	// position — then the body reached its second yield.)
	vals, st, err = s.Resume(co, Int(99))
	if st != StatusYield || err != nil {
		t.Fatalf("resume2: status=%d err=%v", st, err)
	}
	if len(vals) != 1 || vals[0].Str() != "y2" {
		t.Errorf("resume2 results: got %v, want ['y2']", vals)
	}

	// Golden: lua-resume3: status=0 nres=1 vals: 'ret'
	vals, st, err = s.Resume(co)
	if st != StatusOK || err != nil {
		t.Fatalf("resume3: status=%d err=%v", st, err)
	}
	if len(vals) != 1 || vals[0].Str() != "ret" {
		t.Errorf("resume3 results: got %v, want ['ret']", vals)
	}

	// Golden: lua-resume-dead: status=2 errobj=string 'cannot resume dead coroutine'
	_, st, err = s.Resume(co)
	if st != StatusErrRun {
		t.Fatalf("resume-dead: status=%d, want %d", st, StatusErrRun)
	}
	var lerr *Error
	if !errors.As(err, &lerr) || lerr.Value.Str() != "cannot resume dead coroutine" {
		t.Errorf("resume-dead error: got %v, want the pre-check message", err)
	}
}

func TestResumeCBodyOneShotYieldGolden(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// The probe's C body: push 7, 8, yield both — the resume arguments of
	// call #2 complete the frame as its results (poscall, k == NULL).
	body, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, st.Yield(Int(7), Int(8))
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	// Golden: c-resume1: status=1 nres=2 vals: 7 8
	vals, st, err := s.Resume(co)
	if st != StatusYield || err != nil {
		t.Fatalf("c-resume1: status=%d err=%v", st, err)
	}
	if len(vals) != 2 || vals[0].Int() != 7 || vals[1].Int() != 8 {
		t.Errorf("c-resume1 results: got %v, want [7, 8]", vals)
	}
	// Golden: c-resume2(5): status=0 nres=1 vals: 5
	vals, st, err = s.Resume(co, Int(5))
	if st != StatusOK || err != nil {
		t.Fatalf("c-resume2: status=%d err=%v", st, err)
	}
	if len(vals) != 1 || vals[0].Int() != 5 {
		t.Errorf("c-resume2 results: got %v, want [5]", vals)
	}
}

func TestResumeDeadMarkingGolden(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	bad, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, errors.New("boom from C")
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(bad)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	// Golden: cbad-resume: status=2 errobj=string 'boom from C' — the error
	// object propagates as-is (the GoFunc contract) and the dead marking ran.
	_, st, err := s.Resume(co)
	if st != StatusErrRun {
		t.Fatalf("cbad-resume: status=%d, want %d", st, StatusErrRun)
	}
	var lerr *Error
	if !errors.As(err, &lerr) || lerr.Value.Str() != "boom from C" {
		t.Errorf("cbad-resume error: got %v, want 'boom from C'", err)
	}
	// Golden: cbad-resume-again: status=2 errobj=string 'cannot resume dead coroutine'
	_, st, err = s.Resume(co)
	if st != StatusErrRun {
		t.Fatalf("cbad-resume-again: status=%d, want %d", st, StatusErrRun)
	}
	if !errors.As(err, &lerr) || lerr.Value.Str() != "cannot resume dead coroutine" {
		t.Errorf("cbad-resume-again error: got %v, want the pre-check message", err)
	}
	// The death object stayed readable for CloseThread's top-1 read (the
	// n09 invariant): closing the dead coroutine surfaces the death error.
	if err := s.CloseThread(co); err == nil ||
		!errors.As(err, &lerr) || lerr.Value.Str() != "boom from C" {
		t.Errorf("CloseThread(dead): got %v, want the death object", err)
	}
}

func TestCreateThreadTypeCheck(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// Golden (Lua level): "bad argument #1 to 'coroutine.create' (function
	// expected, got number)" — the public caliber keeps the official message
	// body with the host-level index prefix (the R1 precedent). cocreate's
	// checktype order: the check precedes the thread creation.
	for _, tc := range []struct {
		body Value
		want string
	}{
		{Int(5), "function expected, got number"},
		{Nil(), "function expected, got nil"},
		{Str("f"), "function expected, got string"},
	} {
		_, err := s.CreateThread(tc.body)
		var terr *TypeError
		if !errors.As(err, &terr) || terr.Index != 1 || terr.Msg != tc.want {
			t.Errorf("CreateThread(%s): got %v, want index 1: %s", tc.body.TypeName(), err, tc.want)
		}
	}
	// The rejected creation left no anchor behind.
	if s.Top() != 0 {
		t.Errorf("rejected CreateThread polluted the stack: top=%d", s.Top())
	}
}

func TestCreateThreadClosed(t *testing.T) {
	s := NewState()
	body, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	s.Pop(1) // drop the anchor
	s.Close()
	if _, err := s.CreateThread(body); !errors.Is(err, ErrStateClosed) {
		t.Errorf("CreateThread on closed: got %v, want ErrStateClosed", err)
	}
	if _, _, err := s.Resume(co); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Resume on closed: got %v, want ErrStateClosed", err)
	}
}

func TestCloseThreadHandleClosed(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(fn)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	s.Pop(1)
	co.Close() // mark only (registered deviation: no group teardown)
	if _, _, err := s.Resume(co); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Resume on closed handle: got %v, want ErrStateClosed", err)
	}
	if err := s.CloseThread(co); !errors.Is(err, ErrStateClosed) {
		t.Errorf("CloseThread on closed handle: got %v, want ErrStateClosed", err)
	}
	// The main state is untouched by the coroutine handle's Close.
	if err := s.DoString("x = 1"); err != nil {
		t.Errorf("main state damaged by the handle close: %v", err)
	}
}

func TestCloseThreadCaliber(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	// A suspended coroutine closes cleanly (luaB_close's true arm).
	if err := s.DoString("body = function() coroutine.yield() end"); err != nil {
		t.Fatalf("DoString: %v", err)
	}
	body, _ := s.Gets("body")
	co, err := s.CreateThread(body)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if _, st, err := s.Resume(co); st != StatusYield || err != nil {
		t.Fatalf("resume: status=%d err=%v", st, err)
	}
	if err := s.CloseThread(co); err != nil {
		t.Errorf("CloseThread(suspended): %v", err)
	}
	// A nil handle reports the getco caliber (lcorolib.c:187-190).
	err = s.CloseThread(nil)
	var terr *TypeError
	if !errors.As(err, &terr) || terr.Msg != "thread expected, got no value" {
		t.Errorf("CloseThread(nil): got %v, want the getco caliber", err)
	}
}

func TestCloseThreadRunningRejected(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// The luaB_close guard (lcorolib.c:183-185): a running coroutine is
	// rejected with the official "cannot close a %s coroutine" message —
	// reachable from inside a coroutine closing its own thread (the
	// self-observation reports "running", lcorolib.c:128).
	var closeErr error
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		closeErr = st.CloseThread(st)
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(fn)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if _, _, err := s.Resume(co); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if closeErr == nil {
		t.Fatal("the self-close never ran")
	}
	var lerr *Error
	if !errors.As(closeErr, &lerr) || lerr.Value.Str() != "cannot close a running coroutine" {
		t.Errorf("self-close: got %v, want the official guard message", closeErr)
	}
}

func TestYieldOutsideCoroutine(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// The official yieldable guard on the main thread (ldo.c:908-913):
	// "attempt to yield from outside a coroutine", wrapped for the host.
	err := s.Yield(Int(1))
	var lerr *Error
	if !errors.As(err, &lerr) || lerr.Value.Str() != "attempt to yield from outside a coroutine" {
		t.Fatalf("main Yield: got %v, want the official guard message", err)
	}
	// The failed yield restored the stack (the official longjmp carries the
	// dirty stack to the boundary, which restores it).
	if s.Top() != 0 {
		t.Errorf("failed Yield left the stack dirty: top=%d", s.Top())
	}
}

func TestYieldOnIdleHandle(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, nil
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(fn)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	s.Pop(1)
	// Yield on a never-started handle is C-API misuse the official leaves
	// undefined; golua54 reports explicitly instead of corrupting the base
	// sentinel's suspension geometry.
	err = co.Yield(Int(1))
	if err == nil || errors.Is(err, ErrStateClosed) {
		t.Fatalf("idle-handle Yield: got %v, want the not-running report", err)
	}
	if err.Error() == "" {
		t.Error("idle-handle Yield reported an empty message")
	}
}

func TestYieldResumeRoundTrip(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	// The GoFunc yield contract: Yield returns the suspension signal; the
	// GoFunc forwards it as-is; Resume collects the yielded values and the
	// next Resume's arguments complete the frame (the c-resume2 shape).
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, st.Yield(Str("yielded"), Int(42))
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(fn)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	vals, st, err := s.Resume(co)
	if st != StatusYield || err != nil {
		t.Fatalf("yield resume: status=%d err=%v", st, err)
	}
	if len(vals) != 2 || vals[0].Str() != "yielded" || vals[1].Int() != 42 {
		t.Errorf("yielded values: got %v, want ['yielded', 42]", vals)
	}
	vals, st, err = s.Resume(co, Str("resumed"))
	if st != StatusOK || err != nil {
		t.Fatalf("second resume: status=%d err=%v", st, err)
	}
	if len(vals) != 1 || vals[0].Str() != "resumed" {
		t.Errorf("second resume results: got %v, want ['resumed']", vals)
	}
}

func TestResumeTooManyArguments(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
		return nil, st.Yield()
	})
	if err != nil {
		t.Fatalf("NewFunction: %v", err)
	}
	co, err := s.CreateThread(fn)
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	// The coroutine library's caliber (auxresume's lua_checkstack,
	// lcorolib.c:38-41): "too many arguments to resume" when the
	// coroutine's stack cannot hold them. Reaching it from the public form
	// needs the budget exhausted — the fresh coroutine has MinStack
	// headroom, so the check passes here (the message shape is pinned by
	// the runtime battery); assert the happy path plus the closed-state
	// caliber.
	if _, st, err := s.Resume(co); st != StatusYield || err != nil {
		t.Fatalf("yield resume: status=%d err=%v", st, err)
	}
	co.Close()
	if _, _, err := s.Resume(co, Int(1), Int(2)); !errors.Is(err, ErrStateClosed) {
		t.Errorf("Resume on closed handle: got %v, want ErrStateClosed", err)
	}
}

func TestResumeNilHandle(t *testing.T) {
	s := NewState()
	t.Cleanup(s.Close)
	_, st, err := s.Resume(nil)
	if st != StatusErrRun {
		t.Errorf("Resume(nil): status=%d, want %d", st, StatusErrRun)
	}
	var terr *TypeError
	if !errors.As(err, &terr) || terr.Msg != "thread expected, got no value" {
		t.Errorf("Resume(nil): got %v, want the getco caliber", err)
	}
}

// TestCreateThreadMemoryBudgetGate pins the SEC-002 gate on the public
// creation entry: the memory-budget dimension rejects CreateThread with
// the registered message in the *Error shape (Value/Traceback/inner — the
// SEC-001 cap's wrapping covers both dimensions). The limits install
// AFTER the body exists: the birth baseline is charged before the ceiling
// (ApplyLimits' contract), and a budget below it fires every projection.
func TestCreateThreadMemoryBudgetGate(t *testing.T) {
	body := func(s *State) Value {
		fn, err := s.NewFunction(func(st *State, args ...Value) ([]Value, error) {
			return nil, nil
		})
		if err != nil {
			t.Fatalf("NewFunction: %v", err)
		}
		return fn
	}

	t.Run("exhausted-budget-rejects", func(t *testing.T) {
		s := NewState()
		t.Cleanup(s.Close)
		fn := body(s)
		s.L.ApplyLimits(runtime.Limits{MemoryBudget: 1})
		_, err := s.CreateThread(fn)
		if err == nil {
			t.Fatal("CreateThread under an exhausted memory budget did not reject")
		}
		var lerr *Error
		if !errors.As(err, &lerr) {
			t.Fatalf("err = %v (%T), want *Error", err, err)
		}
		// Frame-less geometry: the raise decoration resolves to nothing —
		// the registered wording arrives bare.
		if got := lerr.Value.Str(); got != "memory budget exhausted" {
			t.Errorf("message = %q, want the registered memory wording", got)
		}
	})
	t.Run("generous-ceiling-creates", func(t *testing.T) {
		s := NewState()
		t.Cleanup(s.Close)
		s.L.ApplyLimits(runtime.Limits{MemoryBudget: 1 << 20})
		fn := body(s)
		co, err := s.CreateThread(fn)
		if err != nil {
			t.Fatalf("CreateThread under a generous ceiling: %v", err)
		}
		if co == nil {
			t.Fatal("CreateThread returned a nil handle")
		}
	})
}
