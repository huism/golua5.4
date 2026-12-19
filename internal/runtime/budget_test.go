package runtime

import (
	"errors"
	"strings"
	"testing"
)

// SEC-001 budget-mechanism battery (budget.go, ADR-0010's budget table):
// the group-shared cell's lifecycle, the instruction countdown's exact
// boundary and persistence, the per-thread ceilings (stack cap, C-call
// cap) including the leak-arm scaling for small caps, and the
// live-coroutine slot transitions. The script-level caliber (decoration,
// pcall interaction, the creation entries) is pinned in the lua package
// battery (lua/limits_test.go); the VM-level gate placement in
// internal/vm. Like the interrupt battery, these run on frame-less
// states: every decoration channel yields "" and the messages stand bare.

// TestCheckBudgetNoCell pins the default mode: no cell configured — the
// gate is the single nil check ADR-0010's near-zero-overhead promise
// rests on, and it never fires.
func TestCheckBudgetNoCell(t *testing.T) {
	L := NewState()
	for i := range 1000 {
		if err := L.CheckBudget(); err != nil {
			t.Fatalf("poll %d with no cell: %v, want nil", i, err)
		}
	}
}

// TestCheckBudgetCountdownBoundary pins the exact semantics: a budget of
// N lets exactly N gate polls pass (the countdown fires when the decrement
// goes negative), so dispatch N runs and dispatch N+1's gate aborts the
// run. The typed error carries the kind and the configured ceiling, and
// the message is the registered golua54 wording (the official has no
// budget machinery to mirror).
func TestCheckBudgetCountdownBoundary(t *testing.T) {
	const budget = 3
	L := NewState()
	L.ApplyLimits(Limits{InstructionBudget: budget})
	for i := 1; i <= budget; i++ {
		if err := L.CheckBudget(); err != nil {
			t.Fatalf("poll %d within budget: %v, want nil", i, err)
		}
	}
	err := L.CheckBudget()
	if err == nil {
		t.Fatal("budget did not fire at the boundary")
	}
	var be *BudgetError
	if !errors.As(err, &be) {
		t.Fatalf("got %T, want *BudgetError", err)
	}
	if be.Kind != BudgetInstruction {
		t.Errorf("kind = %d, want BudgetInstruction", be.Kind)
	}
	if be.Limit != budget {
		t.Errorf("Limit = %d, want %d", be.Limit, budget)
	}
	if got := be.Error(); got != "instruction budget exhausted" {
		t.Errorf("message = %q", got)
	}
	var lerr *Error
	if !errors.As(err, &lerr) {
		t.Errorf("the raised value is not an *Error (the Lua-visible form)")
	}
}

// TestCheckBudgetPersistent pins the enforcement semantics: exhaustion is
// NOT one-shot (unlike the InterruptedError sentinel's lstop reset) — the
// error re-fires at every later check, so pcall cannot restore execution
// capacity. The countdown keeps decreasing past zero (the monotone drift
// cannot overflow int64 in any realistic run).
func TestCheckBudgetPersistent(t *testing.T) {
	L := NewState()
	L.ApplyLimits(Limits{InstructionBudget: 1})
	if err := L.CheckBudget(); err != nil { // dispatch 1 passes
		t.Fatalf("first poll: %v", err)
	}
	for i := range 5 {
		err := L.CheckBudget()
		if err == nil {
			t.Fatalf("poll %d after exhaustion: want a persistent re-fire", i)
		}
		var be *BudgetError
		if !errors.As(err, &be) {
			t.Fatalf("poll %d: got %T, want *BudgetError", i, err)
		}
	}
}

// TestCheckBudgetGroupShared pins the group caliber: the countdown lives
// in the group's shared cell — a coroutine spends its creator's budget
// (ADR-0010's cancellation caliber runs group-wide through the shared
// cells).
func TestCheckBudgetGroupShared(t *testing.T) {
	L := NewState()
	L.ApplyLimits(Limits{InstructionBudget: 4})
	co := NewThread(L)
	if co.budget != L.budget {
		t.Fatal("the coroutine did not inherit the group's budget cell")
	}
	if err := L.CheckBudget(); err != nil { // dispatch 1 (main)
		t.Fatal(err)
	}
	if err := co.CheckBudget(); err != nil { // dispatch 2 (coroutine)
		t.Fatal(err)
	}
	if err := L.CheckBudget(); err != nil { // dispatch 3 (main)
		t.Fatal(err)
	}
	if err := co.CheckBudget(); err != nil { // dispatch 4 (coroutine)
		t.Fatal(err)
	}
	if err := L.CheckBudget(); err == nil {
		t.Fatal("the group budget did not fire across threads")
	}
}

// TestApplyLimitsNegativePanics pins the programmer-error contract: every
// negative field panics at ApplyLimits (the option surface cannot return
// errors; the lua layer validates first with the option name).
func TestApplyLimitsNegativePanics(t *testing.T) {
	cases := []struct {
		name   string
		limits Limits
	}{
		{"instruction budget", Limits{InstructionBudget: -1}},
		{"stack slots", Limits{MaxStackSlots: -1}},
		{"c calls", Limits{MaxCCalls: -1}},
		{"coroutines", Limits{MaxCoroutines: -1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("negative limit did not panic")
				}
				if !strings.Contains(anyToString(r), "negative") {
					t.Errorf("panic = %v, want a negative-limit message", r)
				}
			}()
			NewState().ApplyLimits(c.limits)
		})
	}
}

// anyToString renders a recover value for the assertion above.
func anyToString(r any) string {
	if s, ok := r.(string); ok {
		return s
	}
	if e, ok := r.(error); ok {
		return e.Error()
	}
	return "panic"
}

// TestStackCapCeiling pins MaxStackSlots: the per-thread cap replaces the
// official LUAI_MAXSTACK constant in growStack — beyond it the official
// "stack overflow" raise stands (decoration caliber unchanged), and the
// error-stack margin (cap+200) keeps message construction alive.
func TestStackCapCeiling(t *testing.T) {
	t.Run("within cap grows", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxStackSlots: 64})
		if got := L.StackLimit(); got != 64 {
			t.Fatalf("StackLimit = %d, want 64", got)
		}
		if err := L.CheckStack(32); err != nil {
			t.Fatalf("CheckStack within cap: %v", err)
		}
	})
	t.Run("below the minimum panics", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("a cap below BasicStackSize did not panic")
			}
		}()
		L := NewState()
		L.ApplyLimits(Limits{MaxStackSlots: BasicStackSize - 1})
	})
	t.Run("beyond cap overflows with the official message", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxStackSlots: 64})
		err := L.CheckStack(200)
		if err == nil {
			t.Fatal("CheckStack beyond the cap did not fail")
		}
		var lerr *Error
		if !errors.As(err, &lerr) {
			t.Fatalf("got %T, want *Error", err)
		}
		if got := lerr.Value.Str(); got != "stack overflow" {
			t.Errorf("message = %q, want the official \"stack overflow\"", got)
		}
	})
	t.Run("default is the official constant", func(t *testing.T) {
		L := NewState()
		if got := L.StackLimit(); got != MaxStack {
			t.Errorf("StackLimit = %d, want MaxStack (%d)", got, MaxStack)
		}
	})
	t.Run("coroutine inherits the cap", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxStackSlots: 48})
		co := NewThread(L)
		if got := co.StackLimit(); got != 48 {
			t.Errorf("coroutine StackLimit = %d, want 48", got)
		}
	})
}

// TestCCallsCapCeiling pins MaxCCalls: the exact-limit arm raises the
// official "C stack overflow"; the leak arm scales with the cap (the
// official 220 threshold at the default 200; floored at the cap for small
// caps, where limit/10*11 would underflow to 0).
func TestCCallsCapCeiling(t *testing.T) {
	t.Run("default keeps the official arms", func(t *testing.T) {
		L := NewState()
		L.nCCalls = MaxCCalls
		err := L.checkCStack()
		var lerr *Error
		if !errors.As(err, &lerr) || lerr.Value.Str() != "C stack overflow" {
			t.Errorf("at the default limit: %v, want \"C stack overflow\"", err)
		}
		L.nCCalls = MaxCCalls / 10 * 11 // 220 — the official leak arm
		err = L.checkCStack()
		var ee *ErrErrHandling
		if !errors.As(err, &ee) {
			t.Errorf("at the default leak threshold: %v, want *ErrErrHandling", err)
		}
		L.nCCalls = MaxCCalls - 1
		if err := L.checkCStack(); err != nil {
			t.Errorf("below the default limit: %v, want nil", err)
		}
	})
	t.Run("small cap floors the leak arm at the cap", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxCCalls: 3})
		L.nCCalls = 3
		err := L.checkCStack()
		var lerr *Error
		if !errors.As(err, &lerr) || lerr.Value.Str() != "C stack overflow" {
			t.Errorf("at the small limit: %v, want \"C stack overflow\"", err)
		}
		L.nCCalls = 4 // leaked past the cap: the err-err arm
		err = L.checkCStack()
		var ee *ErrErrHandling
		if !errors.As(err, &ee) {
			t.Errorf("leaked past the small limit: %v, want *ErrErrHandling", err)
		}
		L.nCCalls = 2 // a legitimate depth below the small cap
		if err := L.checkCStack(); err != nil {
			t.Errorf("below the small limit: %v, want nil", err)
		}
	})
}

// TestCoroutineSlotLifecycle pins the live-coroutine counter: creation
// takes a slot (only when the cap is configured), the cap check fires at
// the cap, and the release is idempotent — a thread holds at most one
// slot across its finish transitions.
func TestCoroutineSlotLifecycle(t *testing.T) {
	t.Run("no cap configured — slots are not taken", func(t *testing.T) {
		L := NewState()
		co := NewThread(L)
		if co.threadCounted {
			t.Error("a thread took a slot with no budget cell")
		}
		if err := L.CheckCoroutineLimit(); err != nil {
			t.Errorf("CheckCoroutineLimit with no cap: %v, want nil", err)
		}
	})
	t.Run("cap gates creation and releases free slots", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxCoroutines: 2})
		// Anchor the threads the way a script would (push the thread
		// values on the stack): the official reclaims unanchored threads
		// (g03 golden) and the sweep releases their slots — an unanchored
		// test thread would be reclaimed by a GC step inside the next
		// NewThread and release its slot early.
		co1 := NewThread(L)
		if err := L.Push(NewThreadValue(co1)); err != nil {
			t.Fatal(err)
		}
		co2 := NewThread(L)
		if err := L.Push(NewThreadValue(co2)); err != nil {
			t.Fatal(err)
		}
		if !co1.threadCounted || !co2.threadCounted {
			t.Fatal("the threads did not take their slots")
		}
		if L.budget.coroLive.Load() != 2 {
			t.Errorf("coroLive = %d, want 2", L.budget.coroLive.Load())
		}
		if err := L.CheckCoroutineLimit(); err == nil {
			t.Error("CheckCoroutineLimit at the cap did not fail")
		} else {
			var lerr *Error
			if !errors.As(err, &lerr) {
				t.Fatalf("got %T, want *Error", err)
			}
			if got := lerr.Value.Str(); got != "too many active coroutines" {
				t.Errorf("message = %q", got)
			}
		}
		// Release one slot (the close/completion/GC-sweep transitions all
		// funnel through releaseThreadCount).
		co1.releaseThreadCount()
		if L.budget.coroLive.Load() != 1 {
			t.Errorf("coroLive after release = %d, want 1", L.budget.coroLive.Load())
		}
		if err := L.CheckCoroutineLimit(); err != nil {
			t.Errorf("CheckCoroutineLimit below the cap: %v, want nil", err)
		}
		// The release is idempotent: a second release on the same thread
		// is a no-op (a completed-then-closed thread releases once).
		co1.releaseThreadCount()
		if L.budget.coroLive.Load() != 1 {
			t.Errorf("coroLive after double release = %d, want 1", L.budget.coroLive.Load())
		}
		// A fresh thread takes the freed slot.
		co3 := NewThread(L)
		if !co3.threadCounted || L.budget.coroLive.Load() != 2 {
			t.Error("the fresh thread did not take the freed slot")
		}
		co3.releaseThreadCount()
		co2.releaseThreadCount()
	})
	t.Run("the cap is a group property", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxCoroutines: 1})
		co := NewThread(L)
		if co.budget != L.budget {
			t.Fatal("the coroutine did not inherit the group's budget cell")
		}
		if err := L.CheckCoroutineLimit(); err == nil {
			t.Error("the creator did not see the group's occupied slot")
		}
	})
}
