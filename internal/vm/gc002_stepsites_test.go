package vm

// GC-002 step-site e2e tests: the three opcode step sites that raise top
// before luaC_condGC (the official checkGC pre-hook, lvm.c:1139-1142:
// `{ savepc(L); L->top.p = (c); updatetrap(ci); }` with c = ra+1 / the
// post-concat top / ra+1):
//
//	OP_NEWTABLE  lvm.c:1380-1385  (top = ra+1 UNCONDITIONALLY — "correct
//	                              top in case of emergency GC" — then
//	                              checkGC(ra+1))
//	OP_CONCAT    lvm.c:1591-1593  (top = ra+n for the operands; after
//	                              luaV_concat top = ra+1; checkGC(top))
//	OP_CLOSURE   lvm.c:1881       (checkGC(ra+1) — pushclosure does NOT
//	                              set top, the pre-hook does)
//
// The raise is load-bearing because traversethread's GCSatomic dead-slice
// clearing nils [top, stack_last) (lgc.c:649-650): a step site that left
// top at the CALLER's boundary would wipe the running frame's live
// registers. GC-002's first-run defect (2026-12-15) was exactly that at
// OP_CLOSURE: exec_closure stepped without the raise, top stayed at the
// harness level, and the cycle's clearing nilled the frame — the closure
// tests read "result = nil" and the differential coroutine cases failed
// with "local 'fact' is nil". The subtests below pin the fixed geometry:
// a fresh state (debt > 0) runs a FULL cycle inside the step site, and
// every live register + result survives.
//
// Fresh-state calibers used here (both official):
//   - the cycle COMPLETES inside the site (tiny heap: incstep's budget
//     outlasts the cycle -> pause -> setpause parks the debt), so later
//     step sites in the same run are INERT (parked steady state);
//   - the completion's dead-slice clearing nils [ra+1, ...) — the coerced
//     concat operand slot is dead after the result lands at ra, so the
//     official clears it (pinned in subtest 2; the parked caliber — the
//     coerced slot survives — is pinned in internal/vm/exec_concat_test.go).

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestVMStepSitesIncrementalE2E(t *testing.T) {
	// Subtest 1 — OP_CLOSURE is the first step site on a fresh state: the
	// cycle runs INSIDE the closure instruction (pre-fix: top stayed at the
	// caller's boundary and the clearing nilled R0/R1 -> "result = nil").
	// Post-fix: top = ra+1 before the step, both registers survive, the
	// closure is intact and callable, and the open upvalue still reads the
	// captured local.
	t.Run("closure site steps without wiping registers", func(t *testing.T) {
		inner := makeProto(0, 2, 0,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 99), // R0 = 99
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
		k := []value.Value{}
		maker := execProtoK(2, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 10),      // R0 = x = 10
			bytecode.NewABx(bytecode.OpClosure, 1, 0),      // R1 = closure(P[0]) — STEP SITE
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0), // return R1, k=0
		)
		maker.P = []*bytecode.Proto{inner}

		L := runtime.NewState() // fresh: debt > 0 -> the cycle runs at CLOSURE
		idx := runExec(t, L, maker, nil, 1)
		// Pre-fix geometry: L.Get(idx) == nil (R1 wiped), R0 wiped too.
		f, ok := runtime.AsFunction(L.Get(idx))
		if !ok {
			t.Fatalf("result = %v, want the closure (pre-fix: nilled by the step)", L.Get(idx))
		}
		if f.Closure.Proto.(*bytecode.Proto) != inner {
			t.Error("result closure proto != inner proto")
		}
		// R0 (the captured local) survived: the clearing started at ra+1.
		if v := L.Get(baseOf(idx)); !v.IsNumber() || v.Int() != 10 {
			t.Errorf("R0 = %v, want 10 (pre-fix: nilled)", v)
		}
		// The open upvalue still reads the captured slot (check BEFORE the
		// call: the inner frame reuses the register area).
		if uv := f.Closure.Upvalues[0]; uv != nil {
			if got := L.UpvalueValue(uv); !got.IsNumber() || got.Int() != 10 {
				t.Errorf("open upvalue = %v, want 10", got)
			}
		} else {
			t.Error("closure has no upvalue")
		}
		// The closure is intact and callable after the cycle.
		res := callClosure(t, L, idx, 1)
		wantInt(t, L, res, 99)
	})

	// Subtest 2 — OP_CONCAT is the first step site: the cycle completes
	// there (fresh state), the result is correct, and the dead coerced
	// operand slot is nilled by the clearing (top = ra+1). The following
	// OP_NEWTABLE site is INERT (parked debt) and still produces its table.
	t.Run("concat site steps; dead slot nilled; neutable inert", func(t *testing.T) {
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Str("v="))
		i1 := loadK(&k, 1, value.Int(42))
		p := execProtoK(3, k, i0, i1,
			bytecode.NewABC(bytecode.OpConcat, 0, 2, 0, 0),   // R0 = "v="..42 — STEP SITE
			bytecode.NewABC(bytecode.OpNewtable, 2, 0, 0, 0), // R2 = {} — inert (parked)
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantStr(t, L, idx, "v=42")
		// R1 (idx+2) held the coerced "42"; the cycle's clearing nilled
		// [ra+1=idx+2, ...) — the dead slot shows nil (fresh-state caliber).
		if v := L.Get(baseOf(idx) + 1); !v.IsNil() {
			t.Errorf("dead coerced slot = %v, want nil (official dead-slice clearing)", v)
		}
		if v := L.Get(baseOf(idx) + 2); v.Kind() != value.KindTable {
			t.Errorf("R2 = %v (%v), want a table (inert site still writes)", v, v.Kind())
		}
	})

	// Subtest 3 — all three step sites in ONE fresh-state run: the cycle
	// runs at OP_CLOSURE (first site with debt > 0), the later CONCAT and
	// NEWTABLE sites are inert (parked), and every result is intact — the
	// combination pin: no site wipes a live register, no site miscounts top.
	t.Run("all three sites in one run", func(t *testing.T) {
		inner := makeProto(0, 2, 0,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 99),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		inner.Upvalues = []bytecode.Upvaldesc{{Name: "x", InStack: true, Idx: 0}}
		k := []value.Value{}
		i2 := loadK(&k, 2, value.Str("v=")) // R2 = "v="
		i3 := loadK(&k, 3, value.Int(42))   // R3 = 42
		p := execProtoK(5, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 10), // R0 = x = 10
			bytecode.NewABx(bytecode.OpClosure, 1, 0), // R1 = closure — SITE 1 (steps)
			i2, // R2 = "v="
			i3, // R3 = 42
			bytecode.NewABC(bytecode.OpConcat, 2, 2, 0, 0),   // R2 = "v=42" — SITE 2 (inert)
			bytecode.NewABC(bytecode.OpNewtable, 4, 0, 0, 0), // R4 = {} — SITE 3 (inert)
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0), // return R2
		)
		p.P = []*bytecode.Proto{inner}
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantStr(t, L, idx, "v=42")
		// R1: the closure made at SITE 1 survived the cycle that ran there.
		f, ok := runtime.AsFunction(L.Get(baseOf(idx) + 1))
		if !ok {
			t.Fatalf("R1 = %v, want the closure", L.Get(baseOf(idx)))
		}
		if uv := f.Closure.Upvalues[0]; uv == nil {
			t.Error("closure has no upvalue")
		} else if got := L.UpvalueValue(uv); !got.IsNumber() || got.Int() != 10 {
			t.Errorf("open upvalue = %v, want 10", got)
		}
		// R3: the parked (inert) concat site left the coerced slot intact —
		// the steady-state caliber.
		wantStr(t, L, baseOf(idx)+3, "42")
		// R4: the inert neutable site produced its table.
		if v := L.Get(baseOf(idx) + 4); v.Kind() != value.KindTable {
			t.Errorf("R4 = %v (%v), want a table", v, v.Kind())
		}
	})
}
