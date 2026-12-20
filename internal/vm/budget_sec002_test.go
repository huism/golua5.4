package vm

// SEC-002 VM probe battery: the three creation/join chokepoints gate on
// the resource budgets BEFORE allocating —
//
//   - OP_CONCAT: the result-length gate (CheckStringBuild on the exact
//     joined length) before the strings.Join;
//   - OP_NEWTABLE: the birth probe (CheckMemory on the empty-table
//     estimate) before table.New — the probe gates, the JoinTable charge
//     then accounts the actual size;
//   - OP_CLOSURE: the creation-time memory probe (the closure object
//     charges lazily at the next marking traversal; the open upvalues
//     charge at birth inside the fill) before any mutation.
//
// The exhaustion fixtures use MemoryBudget 1 — below the birth baseline
// (registry/globals/thread charged before the ceiling installs), so every
// projection fires; the generous controls (1 MiB) pass. The messages are
// decorated by the Lua frame (addInfo), so the assertions use Contains on
// the registered wording.

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// concatCode builds the LOADK + instr + RETURN sequence over vals (the
// concatRun convention, hand-rolled here because the limits install on the
// state before the run).
func concatCode(vals []value.Value, instr bytecode.Instruction) ([]value.Value, []bytecode.Instruction) {
	k := []value.Value{}
	var code []bytecode.Instruction
	for i, v := range vals {
		code = append(code, loadK(&k, i, v))
	}
	code = append(code, instr, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
	return k, code
}

func TestConcatStringCeiling(t *testing.T) {
	two := bytecode.NewABC(bytecode.OpConcat, 0, 2, 0, 0)
	k, code := concatCode([]value.Value{value.Str("abcdef"), value.Str("ghijkl")}, two)
	p := execProtoK(4, k, code...)

	t.Run("result-over-ceiling-fires", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MaxStringLen: 10})
		err := runExecErr(t, L, p, nil, 1)
		if !strings.Contains(err.Error(), "string length budget exhausted") {
			t.Errorf("err = %v, want the registered string-ceiling wording", err)
		}
	})
	t.Run("result-at-ceiling-passes", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MaxStringLen: 12})
		idx := runExec(t, L, p, nil, 1)
		if got := L.Get(idx).Str(); got != "abcdefghijkl" {
			t.Errorf("result = %q", got)
		}
	})
	t.Run("default-mode-unbounded", func(t *testing.T) {
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		if got := L.Get(idx).Str(); got != "abcdefghijkl" {
			t.Errorf("result = %q", got)
		}
	})
}

func TestNewTableMemoryProbe(t *testing.T) {
	newTableCode := func() *bytecode.Proto {
		return execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
	}
	t.Run("exhausted-budget-fires", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1})
		err := runExecErr(t, L, newTableCode(), nil, 1)
		if !strings.Contains(err.Error(), "memory budget exhausted") {
			t.Errorf("err = %v, want the registered memory wording", err)
		}
	})
	t.Run("generous-ceiling-creates", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1 << 20})
		tbl := wantTable(t, L, runExec(t, L, newTableCode(), nil, 1))
		if tbl.Len() != 0 {
			t.Errorf("Len = %d, want 0", tbl.Len())
		}
	})
}

func TestClosureMemoryProbe(t *testing.T) {
	// make() { local x = 10; return function() end } — the CLOSURE captures
	// x through an OPEN upvalue (InStack, idx 0): the probe counts the
	// descriptor as a fresh upvalue (none exists yet) and projects the
	// closure estimate plus its birth charge.
	closureProto := func() *bytecode.Proto {
		inner := makeProto(0, 2, 0, bytecode.NewABC(bytecode.OpReturn0, 0, 1, 0, 0))
		inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
		outer := makeProto(0, 2, 0,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 10),      // x = 10
			bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = the closure (P[0])
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 1), // return R1, k=1 (close x)
		)
		outer.P = []*bytecode.Proto{inner}
		return outer
	}
	t.Run("exhausted-budget-fires", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1})
		err := runExecErr(t, L, closureProto(), nil, 1)
		if !strings.Contains(err.Error(), "memory budget exhausted") {
			t.Errorf("err = %v, want the registered memory wording", err)
		}
	})
	t.Run("generous-ceiling-creates", func(t *testing.T) {
		L := runtime.NewState()
		L.ApplyLimits(runtime.Limits{MemoryBudget: 1 << 20})
		idx := runExec(t, L, closureProto(), nil, 1)
		if L.Get(idx).Kind() != value.KindFunction {
			t.Errorf("result = %v, want the closure", L.Get(idx))
		}
	})
	t.Run("default-mode-unbounded", func(t *testing.T) {
		L := runtime.NewState()
		idx := runExec(t, L, closureProto(), nil, 1)
		if L.Get(idx).Kind() != value.KindFunction {
			t.Errorf("result = %v, want the closure", L.Get(idx))
		}
	})
}
