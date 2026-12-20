package integration

// COR-005 — coroutine.close end-to-end through the REAL compiler + VM +
// harness: the lua_closethread entry (CloseThread), the luaE_resetthread
// error branch (the dead-from-error status carrying into the close pass),
// the yy=0 yield ban on the protected close (closepaux), the yy=1 yieldable
// close at OP_CLOSE/OP_RETURN and inside finishpcallk's error unwind (the
// recst-preserving re-entry), and luaB_close's status dispatch + message
// (lcorolib.c:170-189).
//
// Goldens are the official stdout / close results, captured 2026-12-15 with
// the reference 5.4.9 build (/tmp/cor005 c01/c04/c05/c06/c08/c09/c10/c13/
// p4b). The bodies are the coroutine functions of those probes with
// `coroutine.yield` replaced by the harness `yield` native and the
// create/resume wrapper removed (harness.NewCoroutine provides the
// create+resume geometry). Where an error MESSAGE decoration is a golden
// (c05/p4b/c08), the body layout places the error() on the same chunk line
// as the probe file, so the decoration pins verbatim.
//
// The library create/resume/status wrappers are COR-006; these tests drive
// runtime.State.Resume directly and call the new coroutine.CloseNative with
// a caller thread holding the target as argument 1.

import (
	"bytes"
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/stdlib/coroutine"
	"github.com/huism/golua54/internal/value"
)

// closeViaCaller pushes the target coroutine's thread value onto a fresh
// caller thread and runs coroutine.CloseNative on it — the luaB_close shape
// (the close runs on the CALLER, which xmove'd the target in). It returns the
// caller (so the test can read the pushed result values), the native's result
// count, and the error (nil for a Lua-level outcome; a non-nil error is the
// raised message for the running/getco arms).
func closeViaCaller(t *testing.T, co *runtime.State) (*runtime.State, int, error) {
	t.Helper()
	caller := runtime.NewState()
	if err := caller.Push(runtime.NewThreadValue(co)); err != nil {
		t.Fatalf("push thread value: %v", err)
	}
	nres, err := coroutine.CloseNative(caller)
	return caller, nres, err
}

func TestCloseSuspendedLIFO(t *testing.T) {
	// Probe c01: close a suspended coroutine with two pending <close>
	// variables. The official prints `true / suspended / true /
	// close:b:err=nil|close:a:err=nil / dead`: LIFO close order (b registered
	// last, closed first) and a NIL error object (the suspended coroutine's
	// YIELD status normalizes to OK, so prepcallclosemth forces nil —
	// lfunc.c:149-150).
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c01.lua",
		`local a <close> = setmetatable({}, {__close = function(self, err) print("close:a:err=" .. tostring(err)) end})
local b <close> = setmetatable({}, {__close = function(self, err) print("close:b:err=" .. tostring(err)) end})
yield()`, &out)
	st, _, _ := resumeStep(t, co)
	if st != runtime.StatusYield {
		t.Fatalf("resume#1 = %d, want StatusYield (suspended)", st)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosSuspended {
		t.Fatalf("status = %d, want suspended", got)
	}
	_, nres, err := closeViaCaller(t, co)
	if err != nil {
		t.Fatalf("CloseNative: %v", err)
	}
	if nres != 1 {
		t.Fatalf("nres = %d, want 1 (the single true result)", nres)
	}
	// LIFO order + errobj=nil, verbatim.
	if got, want := out.String(), "close:b:err=nil\nclose:a:err=nil\n"; got != want {
		t.Errorf("close log = %q, want %q (LIFO + nil errobj)", got, want)
	}
	// The thread is dead after a successful close (top=1, no frames).
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead", got)
	}
}

func TestCloseRunningError(t *testing.T) {
	// Probe c04: closing the RUNNING thread (coroutine.close(coroutine.
	// running())) is an error: auxstatus returns COS_RUN for self==co
	// (lcorolib.c:128), and luaB_close's default arm raises
	// "cannot close a running coroutine" (lcorolib.c:187-188). The message is
	// raised from a C frame, so it is bare (no chunk:line decoration).
	caller := runtime.NewState()
	if err := caller.Push(runtime.NewThreadValue(caller)); err != nil {
		t.Fatal(err)
	}
	_, err := coroutine.CloseNative(caller)
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the running-coroutine *Error", err, err)
	}
	if got, want := luaErr.Value.Str(), "cannot close a running coroutine"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestCloseGetcoErrors(t *testing.T) {
	// Probe c10: getco's argument check (lcorolib.c:20-24). A non-thread
	// argument reports its type; a MISSING argument reads as LUA_TNONE
	// ("no value" — index2value returns nilvalue for a slot at/above top and
	// lua_type maps it to LUA_TNONE). Both are bare (C-frame raises).
	t.Run("number", func(t *testing.T) {
		caller := runtime.NewState()
		if err := caller.Push(value.Int(42)); err != nil {
			t.Fatal(err)
		}
		_, err := coroutine.CloseNative(caller)
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want the type-error *Error", err, err)
		}
		want := "bad argument #1 to 'coroutine.close' (thread expected, got number)"
		if got := luaErr.Value.Str(); got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	})
	t.Run("no value", func(t *testing.T) {
		caller := runtime.NewState() // no arguments: gettop == 0
		_, err := coroutine.CloseNative(caller)
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want the type-error *Error", err, err)
		}
		want := "bad argument #1 to 'coroutine.close' (thread expected, got no value)"
		if got := luaErr.Value.Str(); got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	})
}

func TestCloseFailingMethod(t *testing.T) {
	// Probe c05: a __close that errors during the close. The close returns
	// false + the message, and the thread is DEAD (the xmove in luaB_close
	// drops co's top to 1, so auxstatus reports dead). A SECOND close then
	// succeeds (the tbc list is empty — the failed entry was popped before
	// its call). The error message is decorated with the __close's chunk
	// line (error() inside a Lua frame); the body layout places it on line 4
	// to pin the golden verbatim.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c05.lua",
		`-- pad
-- pad
-- pad
local a <close> = setmetatable({}, {__close = function() error("close-a failed") end})
local b <close> = setmetatable({}, {__close = function(self) print("b-closed") end})
yield()`, &out)
	resumeStep(t, co)
	caller, nres, err := closeViaCaller(t, co)
	if err != nil {
		t.Fatalf("CloseNative#1: %v", err)
	}
	if nres != 2 {
		t.Fatalf("nres = %d, want 2 (false + message)", nres)
	}
	// b (registered last) closed first and succeeded; a (closed second) failed.
	if got, want := out.String(), "b-closed\n"; got != want {
		t.Errorf("close log = %q, want %q (b closed before a failed)", got, want)
	}
	// false + the decorated message (error() on body line 4), verbatim.
	if v := caller.Get(caller.Top() - 2); !v.IsBool() || !v.IsFalse() {
		t.Errorf("result[0] = %v, want false", v)
	}
	if got, want := caller.Get(caller.Top()-1).Str(), "c05.lua:4: close-a failed"; got != want {
		t.Errorf("message = %q, want %q (the __close's decorated error)", got, want)
	}
	// The thread is dead after the failed close (xmove drained it).
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead", got)
	}
	// A second close succeeds (the tbc list is empty — both entries were
	// popped during the first close pass, before their __close calls).
	_, nres2, err2 := closeViaCaller(t, co)
	if err2 != nil {
		t.Fatalf("CloseNative#2: %v", err2)
	}
	if nres2 != 1 {
		t.Errorf("nres#2 = %d, want 1 (true — the list is empty)", nres2)
	}
}

func TestCloseYieldBanned(t *testing.T) {
	// Probe c06: a __close that yields during the protected (yy=0) close.
	// The close runs ON co, and co is not the main thread, so the yield is
	// rejected with "attempt to yield across a C-call boundary" (ldo.c:908-
	// 913). The close returns false + the message; the thread is dead.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c06.lua",
		`local f <close> = setmetatable({}, {__close = function() yield("nope") end})
yield()`, &out)
	resumeStep(t, co)
	caller, nres, err := closeViaCaller(t, co)
	if err != nil {
		t.Fatalf("CloseNative: %v", err)
	}
	if nres != 2 {
		t.Fatalf("nres = %d, want 2 (false + message)", nres)
	}
	// false + the yielded-during-close ban, raised bare (the yield native is
	// a C frame, so no chunk:line decoration), verbatim.
	if v := caller.Get(caller.Top() - 2); !v.IsBool() || !v.IsFalse() {
		t.Errorf("result[0] = %v, want false", v)
	}
	if got, want := caller.Get(caller.Top()-1).Str(), "attempt to yield across a C-call boundary"; got != want {
		t.Errorf("message = %q, want %q (yy=0 ban on co, ldo.c:910)", got, want)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead", got)
	}
}

func TestCloseDeadFromError(t *testing.T) {
	// Probe p4b: a coroutine that died from an uncaught error leaves its tbc
	// registered (the dead marking does NOT reset the thread). A later close
	// passes the ORIGINAL error status into the close pass: the __close runs
	// (seeing the original error), and close returns false + the ORIGINAL
	// message (ResetThread re-places it at stack[1]). The body layout places
	// error() on line 4 to pin the decoration verbatim.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p4b.lua",
		`-- pad
-- pad
local g <close> = setmetatable({}, {__close = function(self, err) print("late-closed:err=" .. tostring(err)) end})
error("x")`, &out)
	// The body errors uncaught, so Resume returns the error on the Go channel
	// (the dead marking, ldo.c:884) — resumeStep cannot be used here (it fails
	// on any Resume error); drive Resume directly like COR-004's e01.
	st, _, err := co.Resume(nil, 0)
	if st != runtime.StatusErrRun {
		t.Fatalf("resume = %d, want StatusErrRun (the uncaught error)", st)
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want the uncaught error value", err, err)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Fatalf("status = %d, want dead", got)
	}
	caller, nres, err := closeViaCaller(t, co)
	if err != nil {
		t.Fatalf("CloseNative: %v", err)
	}
	if nres != 2 {
		t.Fatalf("nres = %d, want 2 (false + the original message)", nres)
	}
	// The __close ran and saw the ORIGINAL error as its err argument (the
	// dead-marking object carried into the close pass — probe p4b).
	if got, want := out.String(), "late-closed:err=p4b.lua:4: x\n"; got != want {
		t.Errorf("close log = %q, want %q (the __close saw the original error)", got, want)
	}
	// The close result is false + the ORIGINAL message (ResetThread re-placed
	// it at stack[1]; the xmove moved it to the caller), verbatim.
	if v := caller.Get(caller.Top() - 2); !v.IsBool() || !v.IsFalse() {
		t.Errorf("result[0] = %v, want false", v)
	}
	if got, want := caller.Get(caller.Top()-1).Str(), "p4b.lua:4: x"; got != want {
		t.Errorf("message = %q, want %q (the original error, carried)", got, want)
	}
}

func TestCloseNonCallableMethod(t *testing.T) {
	// Probe c13: a non-callable __close (a boolean). The variable IS
	// registered at OP_TBC (a __close metamethod exists — lfunc.c:169-179),
	// but calling it at close time fails: "attempt to call a boolean value".
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c13.lua",
		`local g <close> = setmetatable({}, {__close = true})
yield()`, &out)
	resumeStep(t, co)
	caller, nres, err := closeViaCaller(t, co)
	if err != nil {
		t.Fatalf("CloseNative: %v", err)
	}
	if nres != 2 {
		t.Fatalf("nres = %d, want 2 (false + message)", nres)
	}
	// false + the non-callable error, verbatim. The official golden carries NO
	// "(metamethod 'close')" suffix here (the close call goes through
	// luaD_call, not the metamethod-dispatch path the namer tracks) — probe
	// c13.
	if v := caller.Get(caller.Top() - 2); !v.IsBool() || !v.IsFalse() {
		t.Errorf("result[0] = %v, want false", v)
	}
	if got, want := caller.Get(caller.Top()-1).Str(), "attempt to call a boolean value"; got != want {
		t.Errorf("message = %q, want %q (no metamethod suffix, probe c13)", got, want)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead", got)
	}
}

func TestYieldDuringErrorUnwind(t *testing.T) {
	// Probe c08: a __close that yields during finishpcallk's error unwind
	// (yy=1 — yieldable). resume#1 suspends with the yield value; resume#2
	// re-enters finishpcallk (recst PRESERVED across the yield — the COR-005
	// reordering), closes any remaining methods, and delivers the protected
	// call's (false, error) result. The body layout places error() on line 5
	// to pin the decoration verbatim.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c08.lua",
		`-- pad
-- pad
local ok, err = pcall(function()
  local g <close> = setmetatable({}, {__close = function() yield("byclose") end})
  error("boom")
end)
return ok, err`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 1 || vals[0].Str() != "byclose" {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, [byclose])", st, n, vals)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosSuspended {
		t.Fatalf("status = %d, want suspended", got)
	}
	// resume#2: the __close returns, finishpcallk re-runs with recst intact,
	// and pcall delivers (false, "c08.lua:5: boom").
	st, n, vals = resumeStep(t, co)
	if st != runtime.StatusOK {
		t.Fatalf("resume#2 = %d, want StatusOK", st)
	}
	if n != 2 {
		t.Fatalf("resume#2 n = %d, want 2 (false + error)", n)
	}
	if !vals[0].IsBool() || !vals[0].IsFalse() {
		t.Errorf("resume#2[0] = %v, want false (pcall caught the error)", vals[0])
	}
	if got, want := vals[1].Str(), "c08.lua:5: boom"; got != want {
		t.Errorf("resume#2[1] = %q, want %q (the decorated error)", got, want)
	}
	// The body completed. A DIRECT Resume leaves the results on co's stack
	// (gettop > 0 -> auxstatus's initial-state branch -> "suspended"); the
	// official's coroutine.resume xmove's them off via auxresume (lcorolib.c:50),
	// which is COR-006. Move them off here to reach the official's terminal
	// geometry, where the thread reports dead.
	sink := runtime.NewState()
	if err := sink.XMove(co, n); err != nil {
		t.Fatalf("xmove results: %v", err)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead (after the results are xmove'd off)", got)
	}
}

func TestYieldAtReturnClose(t *testing.T) {
	// Probe c09: a __close that yields at a normal OP_CLOSE/OP_RETURN block
	// exit (yy=1 — yieldable). resume#1 suspends with the yield value;
	// resume#2 completes the return and the body finishes.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "c09.lua",
		`local r = (function()
  local g <close> = setmetatable({}, {__close = function() yield("exitclose") end})
  return "body-done"
end)()
return r`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 1 || vals[0].Str() != "exitclose" {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, [exitclose])", st, n, vals)
	}
	st, n, vals = resumeStep(t, co)
	if st != runtime.StatusOK || n != 1 || vals[0].Str() != "body-done" {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 1, [body-done])", st, n, vals)
	}
	// The body completed. A DIRECT Resume leaves the results on co's stack
	// (auxstatus -> "suspended"); move them off to reach the official's
	// terminal dead geometry (the library's auxresume xmove is COR-006).
	sink := runtime.NewState()
	if err := sink.XMove(co, n); err != nil {
		t.Fatalf("xmove results: %v", err)
	}
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("status = %d, want dead (after the results are xmove'd off)", got)
	}
}
