package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/gc"
)

// SEC-002 resource-budget machinery battery (budget.go + the gc.Group
// caps, ADR-0010's budget table second row): the cumulative memory
// counter and its probe semantics, the per-operation ceilings (string
// length, chunk size, parse depth, pattern steps) and their readers, the
// Kind/message registry, and the cell-creation conditions — a
// memory-only configuration must NOT arm the instruction countdown (the
// coroutine-cap-only bug class from SEC-001's review). Same frame-less
// convention as the SEC-001 battery: every decoration channel yields ""
// and the messages stand bare.

// TestApplyLimitsNegativePanicsSEC002 pins the programmer-error contract
// for the six SEC-002 fields: a negative value panics at ApplyLimits
// (the option surface cannot return errors), and the message names the
// field.
func TestApplyLimitsNegativePanicsSEC002(t *testing.T) {
	cases := []struct {
		name   string
		limits Limits
	}{
		{"MemoryBudget", Limits{MemoryBudget: -1}},
		{"MaxStringLen", Limits{MaxStringLen: -1}},
		{"MaxTableNodes", Limits{MaxTableNodes: -1}},
		{"MaxChunkSize", Limits{MaxChunkSize: -1}},
		{"MaxParseDepth", Limits{MaxParseDepth: -1}},
		{"PatternBudget", Limits{PatternBudget: -1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatalf("negative %s did not panic", c.name)
				}
				if !strings.Contains(fmt.Sprint(r), c.name) {
					t.Errorf("panic = %v, want it to name %s", r, c.name)
				}
			}()
			NewState().ApplyLimits(c.limits)
		})
	}
}

// TestSingleBudgetCreatesCell pins the cell-creation condition for every
// SEC-002 dimension alone: each configured field mints the group cell
// (HasBudget true) and wires its ceilings — while the instruction
// countdown stays disarmed (instrLimit == 0), the exact bug class the
// coroutine-cap-only fix addressed.
func TestSingleBudgetCreatesCell(t *testing.T) {
	cases := []struct {
		name   string
		limits Limits
		check  func(t *testing.T, L *State)
	}{
		{"MemoryBudget", Limits{MemoryBudget: 4096}, func(t *testing.T, L *State) {
			if L.gc.MemLimit != 4096 {
				t.Errorf("MemLimit = %d, want 4096", L.gc.MemLimit)
			}
		}},
		{"MaxTableNodes", Limits{MaxTableNodes: 16}, func(t *testing.T, L *State) {
			if L.gc.TableNodeLimit != 16 {
				t.Errorf("TableNodeLimit = %d, want 16", L.gc.TableNodeLimit)
			}
		}},
		{"MaxStringLen", Limits{MaxStringLen: 64}, func(t *testing.T, L *State) {
			if L.StringLenLimit() != 64 {
				t.Errorf("StringLenLimit = %d, want 64", L.StringLenLimit())
			}
		}},
		{"MaxChunkSize", Limits{MaxChunkSize: 8192}, func(t *testing.T, L *State) {
			if L.ChunkSizeLimit() != 8192 {
				t.Errorf("ChunkSizeLimit = %d, want 8192", L.ChunkSizeLimit())
			}
		}},
		{"MaxParseDepth", Limits{MaxParseDepth: 32}, func(t *testing.T, L *State) {
			if L.ParseDepthLimit() != 32 {
				t.Errorf("ParseDepthLimit = %d, want 32", L.ParseDepthLimit())
			}
		}},
		{"PatternBudget", Limits{PatternBudget: 500}, func(t *testing.T, L *State) {
			if L.PatternStepLimit() != 500 {
				t.Errorf("PatternStepLimit = %d, want 500", L.PatternStepLimit())
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := NewState()
			L.ApplyLimits(c.limits)
			if !L.HasBudget() {
				t.Fatal("the configuration did not create the budget cell")
			}
			// The countdown must stay disarmed: only InstructionBudget
			// arms instrLeft.
			for i := range 8 {
				if err := L.CheckBudget(); err != nil {
					t.Fatalf("poll %d: a %s-only cell must not countdown: %v", i, c.name, err)
				}
			}
			c.check(t, L)
		})
	}
}

// TestMemoryBudgetProbe pins the probe semantics: with no ceiling (the
// default mode) the probe is a no-op at any estimate; with a ceiling the
// projection (charged bytes + estimate) passes at exactly the ceiling
// and fires beyond it, with the typed cause and the registered message.
func TestMemoryBudgetProbe(t *testing.T) {
	t.Run("default mode never fires", func(t *testing.T) {
		L := NewState()
		for i := range 100 {
			if err := L.CheckMemory(int64(i) * 100000); err != nil {
				t.Fatalf("probe %d with no ceiling: %v, want nil", i, err)
			}
		}
	})
	t.Run("projection boundary", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MemoryBudget: 1000})
		// The birth baseline (registry/globals/thread) is charged before
		// the ceiling installs — the projection is relative to what is
		// already charged.
		base := L.gc.MemoryUsed()
		if err := L.CheckMemory(1000 - base); err != nil {
			t.Fatalf("projection == ceiling: %v, want nil", err)
		}
		err := L.CheckMemory(1001 - base)
		if err == nil {
			t.Fatal("projection beyond the ceiling did not fire")
		}
		var be *BudgetError
		if !errors.As(err, &be) {
			t.Fatalf("got %T, want *BudgetError", err)
		}
		if be.Kind != BudgetMemory {
			t.Errorf("kind = %d, want BudgetMemory", be.Kind)
		}
		if be.Limit != 1000 {
			t.Errorf("Limit = %d, want 1000", be.Limit)
		}
		if got := be.Error(); got != "memory budget exhausted" {
			t.Errorf("message = %q", got)
		}
		var lerr *Error
		if !errors.As(err, &lerr) {
			t.Errorf("the raised value is not an *Error (the Lua-visible form)")
		}
	})
	t.Run("exhaustion is persistent and re-fires", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MemoryBudget: 1})
		// The birth baseline already exceeds the ceiling: every probe
		// fires — the counter never decreases, so catching the error
		// restores nothing (the enforcement semantics, registered in
		// docs/compatibility/security.md).
		for i := range 5 {
			err := L.CheckMemory(0)
			if err == nil {
				t.Fatalf("probe %d: the exhausted budget did not re-fire", i)
			}
			var be *BudgetError
			if !errors.As(err, &be) || be.Kind != BudgetMemory {
				t.Fatalf("probe %d: got %v, want *BudgetError{BudgetMemory}", i, err)
			}
		}
	})
}

// TestMemoryBudgetGroupSharing pins the group caliber: the counter and
// the ceiling are shared by every thread of the group (the coroutine
// resume spends its creator's budget — the same inheritance as the
// instruction cell), and a charge on one thread is visible to the other.
func TestMemoryBudgetGroupSharing(t *testing.T) {
	L := NewState()
	L.ApplyLimits(Limits{MemoryBudget: 1 << 20})
	co := NewThread(L)
	if co.gc != L.gc {
		t.Fatal("the coroutine does not share the group")
	}
	if co.gc.MemLimit != L.gc.MemLimit {
		t.Errorf("MemLimit = %d, want the group ceiling %d", co.gc.MemLimit, L.gc.MemLimit)
	}
	before := L.gc.MemoryUsed()
	co.gc.ChargeMemory(100)
	if L.gc.MemoryUsed() != before+100 {
		t.Errorf("a charge on the coroutine is not visible to the group: %d, want %d",
			L.gc.MemoryUsed(), before+100)
	}
	// The coroutine's own thread creation charged the birth estimate too.
	if err := co.CheckMemory(0); err != nil {
		t.Errorf("coroutine probe within a generous ceiling: %v", err)
	}
}

// TestLinkChargesMemory pins the charge path: every Link event adds its
// estimated size to the cumulative counter — a fresh userdata charges
// the sizeOfObject caliber (the object base for the Go-owned payload).
func TestLinkChargesMemory(t *testing.T) {
	L := NewState()
	before := L.gc.MemoryUsed()
	ud := L.NewUserdataUV(nil, 0)
	_ = ud
	if got := L.gc.MemoryUsed() - before; got != int64(gc.SizeObjectBase) {
		t.Errorf("userdata charge = %d, want the object base %d", got, gc.SizeObjectBase)
	}
}

// TestCheckNewThreadMemory pins the creation-entry probe: the estimate is
// the full birth-thread charge (object base + State estimate + birth
// stack), and the probe fires once the projection crosses the ceiling.
func TestCheckNewThreadMemory(t *testing.T) {
	L := NewState()
	if err := L.CheckNewThreadMemory(); err != nil {
		t.Fatalf("default mode: %v, want nil", err)
	}
	want := int64(gc.SizeObjectBase + stateBase + BasicStackSize*gcValueSize)
	L.ApplyLimits(Limits{MemoryBudget: L.gc.MemoryUsed() + want})
	if err := L.CheckNewThreadMemory(); err != nil {
		t.Fatalf("projection == ceiling: %v, want nil", err)
	}
	L.ApplyLimits(Limits{MemoryBudget: L.gc.MemoryUsed() + want - 1})
	if err := L.CheckNewThreadMemory(); err == nil {
		t.Fatal("one byte short of the birth estimate did not fire")
	}
}

// TestSEC002Readers pins the ceiling readers (0 = unlimited/default in
// the default mode) and CheckStringBuild's two dimensions: the
// single-string ceiling against n and the memory probe against the
// fresh-object estimate (object base + n — sizeOfObject's string
// caliber).
func TestSEC002Readers(t *testing.T) {
	t.Run("default mode", func(t *testing.T) {
		L := NewState()
		if L.StringLenLimit() != 0 || L.ChunkSizeLimit() != 0 ||
			L.ParseDepthLimit() != 0 || L.PatternStepLimit() != 0 {
			t.Fatal("the default mode must report no ceilings")
		}
		if err := L.CheckStringBuild(1 << 30); err != nil {
			t.Fatalf("default mode: %v, want nil", err)
		}
	})
	t.Run("string ceiling boundary", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MaxStringLen: 100})
		if err := L.CheckStringBuild(100); err != nil {
			t.Fatalf("n == ceiling: %v, want nil", err)
		}
		err := L.CheckStringBuild(101)
		if err == nil {
			t.Fatal("n beyond the ceiling did not fire")
		}
		var be *BudgetError
		if !errors.As(err, &be) || be.Kind != BudgetStringLen || be.Limit != 100 {
			t.Fatalf("got %v (%+v), want BudgetStringLen@100", err, be)
		}
		if got := be.Error(); got != "string length budget exhausted" {
			t.Errorf("message = %q", got)
		}
	})
	t.Run("string build probes memory too", func(t *testing.T) {
		L := NewState()
		L.ApplyLimits(Limits{MemoryBudget: L.gc.MemoryUsed() + gc.SizeObjectBase + 10})
		// n = 10: the projection is base + 10 == ceiling → passes.
		if err := L.CheckStringBuild(10); err != nil {
			t.Fatalf("projection == ceiling: %v, want nil", err)
		}
		err := L.CheckStringBuild(11)
		var be *BudgetError
		if !errors.As(err, &be) || be.Kind != BudgetMemory {
			t.Fatalf("got %v, want the memory dimension to fire", err)
		}
	})
}

// TestBudgetKindMessages pins the registered message registry: every
// kind renders its security.md wording (the official has no budget
// machinery to mirror — these are golua54's own, registered per item).
func TestBudgetKindMessages(t *testing.T) {
	cases := []struct {
		kind BudgetKind
		want string
	}{
		{BudgetInstruction, "instruction budget exhausted"},
		{BudgetMemory, "memory budget exhausted"},
		{BudgetStringLen, "string length budget exhausted"},
		{BudgetTableNodes, "table capacity budget exhausted"},
		{BudgetChunkSize, "chunk size budget exhausted"},
		{BudgetParseDepth, "parse depth budget exhausted"},
		{BudgetPattern, "pattern complexity budget exhausted"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			e := &BudgetError{Kind: c.kind, Limit: 7}
			if got := e.Error(); got != c.want {
				t.Errorf("message = %q, want %q", got, c.want)
			}
		})
	}
}

// TestBudgetMessageHelper pins BudgetMessage: the value-channel paths
// (the loader's chunk rejection) quote the single source of truth instead
// of duplicating the wording — it must render identically to Error().
func TestBudgetMessageHelper(t *testing.T) {
	for kind := range 7 {
		k := BudgetKind(kind)
		if got, want := BudgetMessage(k), (&BudgetError{Kind: k}).Error(); got != want {
			t.Errorf("BudgetMessage(%d) = %q, Error() = %q", k, got, want)
		}
	}
}

// TestClosureMemoryEstimate pins the SEC-002 OP_CLOSURE probe estimate:
// the sizeOfObject function caliber (object base + function base +
// descriptor bytes) plus the birth charge per fresh open upvalue.
func TestClosureMemoryEstimate(t *testing.T) {
	if got, want := ClosureMemoryEstimate(0, 0), int64(gc.SizeObjectBase+functionBase); got != want {
		t.Errorf("estimate(0,0) = %d, want %d", got, want)
	}
	if got, want := ClosureMemoryEstimate(3, 1),
		int64(gc.SizeObjectBase+functionBase+3*8+upvalueGCSize); got != want {
		t.Errorf("estimate(3,1) = %d, want %d", got, want)
	}
}

// TestHasOpenUpvalue pins the search-only reuse predicate the closure
// probe counts with: the descending-sorted scan finds existing levels and
// stops below them (no creation, no side effects).
func TestHasOpenUpvalue(t *testing.T) {
	L := NewState()
	if L.HasOpenUpvalue(5) {
		t.Error("a fresh state reports an open upvalue at 5")
	}
	L.FindUpvalue(10)
	if !L.HasOpenUpvalue(10) {
		t.Error("the created upvalue at 10 is not found")
	}
	if L.HasOpenUpvalue(9) {
		t.Error("level 9 (below the only entry) reported present")
	}
	L.FindUpvalue(20)
	if !L.HasOpenUpvalue(20) || !L.HasOpenUpvalue(10) {
		t.Error("both levels not found after the second creation")
	}
	if L.HasOpenUpvalue(15) {
		t.Error("level 15 (between the entries) reported present")
	}
}

// TestMemoryCeilingReader pins the group-ceiling reader: 0 (off) in the
// default mode, the configured value after ApplyLimits.
func TestMemoryCeilingReader(t *testing.T) {
	L := NewState()
	if L.MemoryCeiling() != 0 {
		t.Errorf("default MemoryCeiling = %d, want 0", L.MemoryCeiling())
	}
	L.ApplyLimits(Limits{MemoryBudget: 4096})
	if L.MemoryCeiling() != 4096 {
		t.Errorf("MemoryCeiling = %d, want 4096", L.MemoryCeiling())
	}
	// The ceiling is the GROUP's: a coroutine of the group shares it.
	co := NewThread(L)
	if co.MemoryCeiling() != 4096 {
		t.Errorf("coroutine MemoryCeiling = %d, want the group ceiling", co.MemoryCeiling())
	}
}
