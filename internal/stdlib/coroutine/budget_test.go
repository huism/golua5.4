package coroutine

// COR-008 budget-exhaustion fixtures (SEC-001's configured-cap seam): the
// auxresume/auxwrap/close "too many" defenses and the native entry points'
// Push/XMove failure arms are budget-defensive on both sides — golua54's
// CheckStack grows on demand and fails only beyond the thread's cap, while
// the official lua_checkstack fails on reserved-margin exhaustion. With the
// official LUAI_MAXSTACK (1,000,000) they are near-unreachable; SEC-001's
// WithLimits/ApplyLimits MaxStackSlots makes the minimum honest cap
// (BasicStackSize = 40) configurable, so every reachable arm runs for real
// here — a full stack at the cap turns each CheckStack/Push/XMove failure
// into the registered "stack overflow" raise (the error-stack margin,
// cap+200, keeps message construction alive exactly as upstream).
//
// Geometry note: the states below run frame-less (ci = 0, the base
// sentinel), so GetTop reads top-1 and the natives see their arguments at
// stack[1] — the same direct-call shape the existing unit tests use. The
// structurally-dead remainders (documented at COR-008): the SetTop/Push
// failure arms INSIDE the "too many results" branch (after the overflow
// realloc the error stack guarantees headroom), auxresume's result xmove
// and ResumeNative's result pushes (CheckStack(nres+1) just passed — the
// moves are constructor-guaranteed), auxwrap's bridge co.Push (net-zero:
// the value just moved off co's top goes back), the Go-level close-
// failure arms (no producer — CloseThread's failures are Lua errors),
// nl.XMove in cocreate (the new thread is born with headroom),
// WrapNative's pop-then-push (the pop guarantees the margin), and NewLib's
// table.Set (string keys never fail).

import (
	"errors"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// minCap is the smallest honest stack cap: BasicStackSize (2×MinStack),
// the state's birth allocation — ApplyLimits rejects anything below it.
const minCap = 40

// cappedState returns a state at the minimum cap with its stack filled to
// top = n (the stack length is BasicStackSize = minCap, so n == minCap is
// "full": every further CheckStack(1)/Push overflows).
func cappedState(t *testing.T, n int) *runtime.State {
	t.Helper()
	L := runtime.NewState()
	L.ApplyLimits(runtime.Limits{MaxStackSlots: minCap})
	if err := L.SetTop(n); err != nil {
		t.Fatalf("SetTop(%d): %v", n, err)
	}
	return L
}

// noopBody is the placeholder body (the existing geometry tests' fixture).
func noopBody() value.Value { return noopFunc() }

// boomBody raises "boom" — the error-death geometry.
func boomBody() value.Value {
	return runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			return 0, L.Raise(value.Str("boom"))
		},
	})
}

// deadCoroutine creates a coroutine from a throwaway parent AT THE MINIMUM
// CAP with the erroring body and resumes it to error death (the dead
// marking places the message on co's top — ResetThread's close pass reads
// it back). The cap matters for the auxwrap fixture: a dead co's own
// CheckStack must overflow at the configured cap for the literal-message
// path to run.
func deadCoroutine(t *testing.T) *runtime.State {
	t.Helper()
	parent := runtime.NewState()
	parent.ApplyLimits(runtime.Limits{MaxStackSlots: minCap})
	if err := parent.Push(boomBody()); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateNative(parent); err != nil {
		t.Fatal(err)
	}
	co, ok := runtime.AsThread(parent.Get(parent.Top() - 1))
	if !ok {
		t.Fatal("CreateNative did not push a thread")
	}
	if _, _, err := co.Resume(nil, 0); err == nil {
		t.Fatal("the erroring body did not die")
	}
	return co
}

// suspendedCoroutine creates a coroutine carrying a body (gettop > 0 —
// auxstatus's "initial state" suspended branch, the closable shape).
func suspendedCoroutine(t *testing.T) *runtime.State {
	t.Helper()
	co := runtime.NewThread(runtime.NewState())
	if err := co.Push(noopBody()); err != nil {
		t.Fatal(err)
	}
	return co
}

// TestAuxresumeTooManyResults pins the official "too many results to
// resume" (lcorolib.c:37-40): the resumer's stack cannot hold the yielded
// results, so the branch pops them off co anyway ("remove results anyway")
// and pushes the literal message — the failure is a return (r = -1), never
// a raise. The geometry: L filled to top 25 at the cap, co yields 15 —
// CheckStack(16) needs 41 slots past a 40-slot cap and takes the overflow
// arm, which reserves the error stack so the message push still fits.
func TestAuxresumeTooManyResults(t *testing.T) {
	L := cappedState(t, 25)
	body := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			for i := 1; i <= 15; i++ {
				if err := L.Push(value.Int(int64(i))); err != nil {
					return 0, err
				}
			}
			return 0, L.Yield(15)
		},
	})
	parent := runtime.NewState()
	if err := parent.Push(body); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateNative(parent); err != nil {
		t.Fatal(err)
	}
	co, ok := runtime.AsThread(parent.Get(parent.Top() - 1))
	if !ok {
		t.Fatal("CreateNative did not push a thread")
	}
	r, err := auxresume(L, co, 0)
	if err != nil {
		t.Fatalf("auxresume: %v", err)
	}
	if r != -1 {
		t.Errorf("r = %d, want -1 (the error flag)", r)
	}
	v := L.Get(L.Top() - 1)
	if !v.IsString() || v.Str() != "too many results to resume" {
		t.Errorf("top = %v, want the official literal message", v)
	}
	// The results were popped off co anyway (lua_pop(co, nres)): co's top
	// is back at the body frame's function slot + nargs — gettop 0 (the
	// official shape: the yielded values are gone, the suspended frame
	// geometry below them is untouched).
	if got := co.GetTop(); got != 0 {
		t.Errorf("co gettop = %d, want 0 (the results removed anyway)", got)
	}
}

// TestAuxresumeExhaustionArms pins the three failure arms around auxresume's
// moves, each through the configured cap:
//
//   - the first Push ("too many arguments to resume") failing at the cap
//     (L full — the literal's push takes the overflow raise);
//   - the L→co XMove's api_checknelems diagnostic (the official's debug
//     assert, lapi.c:132 — golua54 reports it explicitly);
//   - the error branch's L.XMove(co, 1) failing at the cap (the dead
//     coroutine's message cannot land on a full L).
func TestAuxresumeExhaustionArms(t *testing.T) {
	t.Run("the literal push fails at a full L", func(t *testing.T) {
		// L full (top = cap), co at the SAME minimum cap (born from a
		// capped parent — the cap inherits through newState), bare
		// (top = 1), narg past co's cap: co.CheckStack overflows first,
		// then the literal push on the full L overflows too — the arm
		// returns the push's raise.
		L := cappedState(t, minCap)
		coParent := runtime.NewState()
		coParent.ApplyLimits(runtime.Limits{MaxStackSlots: minCap})
		co := runtime.NewThread(coParent)
		r, err := auxresume(L, co, minCap) // co.top 1 + 40 > cap
		if r != -1 {
			t.Errorf("r = %d, want -1", r)
		}
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q, want the overflow raise from the literal push", got)
		}
	})
	t.Run("the argument xmove reports its precondition", func(t *testing.T) {
		// L top 38 → GetTop 37; narg 38 fits co's stack (1+38 ≤ 40) but
		// exceeds L's element count — the api_checknelems diagnostic.
		L := cappedState(t, 38)
		co := runtime.NewThread(runtime.NewState())
		r, err := auxresume(L, co, 38)
		if r != -1 {
			t.Errorf("r = %d, want -1", r)
		}
		var luaErr *runtime.Error
		if errors.As(err, &luaErr) {
			t.Errorf("err = %v, want a Go-level diagnostic (not *Error)", err)
		}
		if !strings.Contains(err.Error(), "not enough elements") {
			t.Errorf("err = %v, want the xmove precondition diagnostic", err)
		}
	})
	t.Run("the error message cannot land on a full L", func(t *testing.T) {
		// L full, co's body raises "boom" DURING this resume: the error
		// branch's xmove of the dead marking's message onto L overflows.
		L := cappedState(t, minCap)
		parent := runtime.NewState()
		if err := parent.Push(boomBody()); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateNative(parent); err != nil {
			t.Fatal(err)
		}
		co, ok := runtime.AsThread(parent.Get(parent.Top() - 1))
		if !ok {
			t.Fatal("CreateNative did not push a thread")
		}
		r, err := auxresume(L, co, 0)
		if r != -1 {
			t.Errorf("r = %d, want -1", r)
		}
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q, want the overflow raise from the message xmove", got)
		}
	})
}

// TestCloseNativeExhaustionArms pins CloseNative's two result pushes and
// its message xmove at the cap: the true push (a clean close), the false
// push (an error death's close) and the message xmove after a successful
// false push (L one slot short of the second move).
func TestCloseNativeExhaustionArms(t *testing.T) {
	t.Run("the true push fails at a full L", func(t *testing.T) {
		L := cappedState(t, minCap)
		co := suspendedCoroutine(t)
		L.Set(1, runtime.NewThreadValue(co))
		n, err := CloseNative(L)
		if n != 0 {
			t.Errorf("n = %d, want 0", n)
		}
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q, want the overflow raise from the true push", got)
		}
	})
	t.Run("the false push fails at a full L", func(t *testing.T) {
		L := cappedState(t, minCap)
		co := deadCoroutine(t)
		L.Set(1, runtime.NewThreadValue(co))
		_, err := CloseNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q, want the overflow raise from the false push", got)
		}
	})
	t.Run("the message xmove fails one slot short", func(t *testing.T) {
		// L top 39: the false push fits (top → 40), the message xmove needs
		// one more slot and overflows.
		L := cappedState(t, minCap-1)
		co := deadCoroutine(t)
		L.Set(1, runtime.NewThreadValue(co))
		_, err := CloseNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q, want the overflow raise from the message xmove", got)
		}
	})
}

// TestAuxwrapXmoveExhaustion pins auxwrap's post-close message xmove at the
// cap — the one move auxwrap makes on L after the bridge.
//
// The reachable shape is the wrap call on a DEAD coroutine under a full
// stack: auxresume's co.CheckStack overflows co's own cap (the dead
// coroutine's top 3 + 38 arguments past the 40-slot cap), so the literal
// "too many arguments to resume" lands on L (top 39→40 — at the cap) and
// auxresume returns the error-flag shape. auxwrap then reads co's DEAD raw
// status (not OK/YIELD), runs the bridge + close pass, and its final
// message xmove needs one more slot on the full L — the overflow raise
// returns through the arm. (The official's lua_xmove has no bound check —
// the EXTRA_STACK margin absorbs the move — the registered divergence
// class: golua54 bound-checks every move, budget-defensive on both sides.)
//
// The error-death path cannot reach this arm: auxresume's argument xmove
// drops L's top to 1 (the source's top decrements by narg) and the resume
// machinery never refills it, so the error branch's xmove lands at top 2 —
// the guard-guaranteed shape the COR-008 registration documents.
func TestAuxwrapXmoveExhaustion(t *testing.T) {
	co := deadCoroutine(t) // dead from "boom", co.top = 3
	L := cappedState(t, minCap-1)
	_, err := auxwrap(L, co) // auxresume narg = GetTop = 38
	if err == nil {
		t.Fatal("auxwrap: want the raise")
	}
	// The arm returns the xmove's raise directly (no lua_error — the move
	// failure has no message to decorate): the overflow raise from the
	// post-close xmove.
	if got := luaErrMsg(t, err); got != "stack overflow" {
		t.Errorf("message = %q, want the overflow raise from the post-close xmove", got)
	}
}

// TestEntryPointsExhaustionArms pins the Push failure arms of the native
// entry points at the cap: status/isyieldable's result push (thread at the
// argument slot), running's two pushes (the first fails at a full L; with
// L one slot short the thread lands and the ismain push overflows), and
// cocreate's two pushes (the thread value at a full L; the body value one
// slot short — the thread lands and the pushvalue overflows).
func TestEntryPointsExhaustionArms(t *testing.T) {
	t.Run("status push fails", func(t *testing.T) {
		L := cappedState(t, minCap)
		co := suspendedCoroutine(t)
		L.Set(1, runtime.NewThreadValue(co))
		n, err := StatusNative(L)
		if n != 0 {
			t.Errorf("n = %d, want 0", n)
		}
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("isyieldable push fails", func(t *testing.T) {
		L := cappedState(t, minCap)
		co := suspendedCoroutine(t)
		L.Set(1, runtime.NewThreadValue(co))
		_, err := YieldableNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("running first push fails", func(t *testing.T) {
		L := cappedState(t, minCap)
		_, err := RunningNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("running second push fails", func(t *testing.T) {
		// L one slot short: the thread value lands at the cap, the ismain
		// boolean push overflows.
		L := cappedState(t, minCap-1)
		_, err := RunningNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("cocreate thread push fails", func(t *testing.T) {
		L := cappedState(t, minCap)
		L.Set(1, noopBody())
		n, err := CreateNative(L)
		if n != 0 {
			t.Errorf("n = %d, want 0", n)
		}
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("cocreate body push fails", func(t *testing.T) {
		// L one slot short: the thread value lands at the cap, the
		// pushvalue(body) overflows.
		L := cappedState(t, minCap-1)
		L.Set(1, noopBody())
		_, err := CreateNative(L)
		if got := luaErrMsg(t, err); got != "stack overflow" {
			t.Errorf("message = %q", got)
		}
	})
}

// TestTypeNameRendering pins typeName's three value-kind arms the
// typeerror chain reaches: the light-userdata special case (lauxlib.c:
// 200-201 — the explicit "light userdata" rendering distinct from the
// standard tag), the userdata metatable arm (no metatable → the standard
// "userdata"), and the string metatable arm (no string metatable →
// "string"). The __name replacement itself is pinned by probe cor16's
// table shape in the integration battery.
func TestTypeNameRendering(t *testing.T) {
	L := runtime.NewState()
	cases := []struct {
		name string
		v    value.Value
		want string
	}{
		{"light userdata", value.Ref(value.NewRefObject(value.KindLightUserdata, nil)), "light userdata"},
		{"userdata", value.Ref(value.NewRefObject(value.KindUserdata, nil)), "userdata"},
		{"string", value.Str("x"), "string"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := typeName(L, c.v); got != c.want {
				t.Errorf("typeName = %q, want %q", got, c.want)
			}
		})
	}
}

// TestCocreateMemoryBudgetGate pins the SEC-002 creation-entry probe: the
// birth-thread estimate projects before anything is created — a budget
// below the birth baseline rejects cocreate with the registered memory
// message (the SEC-001 coroutine cap runs first and passes; the memory
// dimension fires). A generous ceiling creates normally (the birth charge
// NewThread accounts fits under it).
func TestCocreateMemoryBudgetGate(t *testing.T) {
	t.Run("exhausted-budget-rejects", func(t *testing.T) {
		L := runtime.NewState()
		// Below the birth baseline: every projection fires (the persistent
		// counter never decreases — ApplyLimits' exhaustion semantics).
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1})
		if err := L.Push(noopBody()); err != nil {
			t.Fatal(err)
		}
		_, err := CreateNative(L)
		if err == nil {
			t.Fatal("cocreate under an exhausted memory budget did not reject")
		}
		if got := luaErrMsg(t, err); !strings.Contains(got, "memory budget exhausted") {
			t.Errorf("message = %q, want the registered memory wording", got)
		}
	})
	t.Run("generous-ceiling-creates", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1 << 20})
		if err := L.Push(noopBody()); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateNative(L); err != nil {
			t.Fatalf("cocreate under a generous ceiling: %v", err)
		}
	})
}
