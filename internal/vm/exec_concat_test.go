package vm

// VM-002 CONCAT execution tests (task row docs/TASKS.md VM-002).
//
// Goldens (official Lua 5.4.9, reference source read verbatim):
//   - opcode case: lvm.c:1556-1566 — n=GETARG_B; L->top=ra+n; run
//     luaV_concat(n); after: L->top=ra+1 (RETURN B=0 therefore returns
//     exactly the result).
//   - luaV_concat (lvm.c:651-692): total==1 returns (B=1 is a no-op);
//     otherwise loop over [top-total, top): a non-tostring-able operand
//     (not string and not cvt2str — cvt2str is exactly "is number")
//     triggers luaT_tryconcatTM; empty-second-operand keeps the first
//     (coerced); empty-first-operand copies the second over the first
//     (setobjs2s); otherwise collect as many consecutive tostring-able
//     values as possible (right to left — tostring(top-1) runs first)
//     and build one result at top-n.
//   - tostring coerces numbers IN PLACE (lvm.c:628-630: the macro writes
//     the string back into the operand slot) — observable after the
//     instruction: R1 of "v="..42 holds the string "42" — in the parked
//     steady state (GCdebt <= 0: the lvm.c:1593 step site is inert). A
//     fresh state steps there (debt > 0), the cycle completes, and the
//     atomic dead-slice clearing (lgc.c:649-650) nils [ra+1, stack_last):
//     the coerced slot is dead after concat, so the official clears it —
//     the coercion is guaranteed, the dead slot's leftover is not. Both
//     calibers are pinned (GC-002).
//   - number rendering: value.NumberToString mirrors luaO_tostring/%.14g
//     with the integer-like ".0" rule (value/number.go).
//   - error blame (luaG_concaterror, ldebug.c): p1 is blamed unless it is
//     a string or number-convertible — then p2 is blamed; message
//     "attempt to concatenate a X value" + varinfo (bare here: LOADK of
//     non-string constants names nothing).
//   - metamethod path (luaT_tryconcatTM -> callbinTM(p1, p2, res=p1,
//     TM_CONCAT)): a function metamethod EXECUTES (VM-007 — probe p17:
//     the result replaces the FIRST operand slot and, when the TM pass is
//     the final one, flows through uncoerced); a non-function one follows
//     the official tryfuncTM chain and ends in "attempt to call a X value
//     (metamethod 'concat')" (probe-verified for the 'add' family —
//     exec_varinfo_test.go).
//   - B=0 is a hand-built-only shape (the official do-while would read
//     below R[A]); golua54 rejects it as an illegal instruction. The
//     official "string length overflow" guard (MAX_SIZE headroom) is
//     unreachable before the Go allocator fails (documented divergence).
//
// VM-007: function metamethods execute — see the pins below and
// exec_table_test.go for the shared policy.

import (
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestExecConcat(t *testing.T) {
	// concatRun loads vals into R0..R[n-1], runs instr, RETURN 0 2.
	concatRun := func(t *testing.T, vals []value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		var code []bytecode.Instruction
		for i, v := range vals {
			code = append(code, loadK(&k, i, v))
		}
		code = append(code, instr, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p := execProtoK(4, k, code...)
		L := runtime.NewState()
		return runExec(t, L, p, nil, 1), L
	}
	concatRunErr := func(t *testing.T, vals []value.Value, instr bytecode.Instruction) error {
		t.Helper()
		k := []value.Value{}
		var code []bytecode.Instruction
		for i, v := range vals {
			code = append(code, loadK(&k, i, v))
		}
		code = append(code, instr, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p := execProtoK(4, k, code...)
		L := runtime.NewState()
		return runExecErr(t, L, p, nil, 1)
	}
	// concatRunParked runs concatRun over a state whose collector is parked
	// first: a completed FullGC leaves the debt negative (setpause parks it
	// at total - 2*estimate, lgc.c:1063-1074), so the OP_CONCAT step site's
	// luaC_condGC (lvm.c:1593 — `if (GCdebt > 0)`) is INERT and the atomic
	// dead-slice clearing (traversethread, lgc.c:649-650 — [top, stack_last))
	// does not run. That is the official steady state, where the in-place
	// coerced operand slots survive exactly as luaV_concat left them. A
	// FRESH state has debt > 0 (GC-001's chained base objects + the run's
	// allocations), the step site runs a cycle, and the dead slice — which
	// after concat starts at ra+1 — nils the coerced slots: the official
	// guarantees the coercion happened (lvm.c:628-630), not that the dead
	// slot still shows it. Both calibers are pinned below.
	concatRunParked := func(t *testing.T, vals []value.Value, instr bytecode.Instruction) (int, *runtime.State) {
		t.Helper()
		k := []value.Value{}
		var code []bytecode.Instruction
		for i, v := range vals {
			code = append(code, loadK(&k, i, v))
		}
		code = append(code, instr, bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
		p := execProtoK(4, k, code...)
		L := runtime.NewState()
		L.Collect() // park the debt (steady state: GCdebt < 0)
		return runExec(t, L, p, nil, 1), L
	}
	two := bytecode.NewABC(bytecode.OpConcat, 0, 2, 0, 0)

	t.Run("two strings", func(t *testing.T) {
		idx, L := concatRun(t, []value.Value{value.Str("a"), value.Str("b")}, two)
		wantStr(t, L, idx, "ab")
	})

	t.Run("chain of three", func(t *testing.T) {
		idx, L := concatRun(t,
			[]value.Value{value.Str("a"), value.Str("b"), value.Str("c")},
			bytecode.NewABC(bytecode.OpConcat, 0, 3, 0, 0))
		wantStr(t, L, idx, "abc")
	})

	t.Run("number coerces in place", func(t *testing.T) {
		// tostring writes the string back into the operand slot
		// (lvm.c:628-630): R1 becomes the string "42". Parked steady state
		// (concatRunParked): the step site is inert, so the coerced slot
		// still shows the write-back after the run.
		idx, L := concatRunParked(t, []value.Value{value.Str("v="), value.Int(42)}, two)
		wantStr(t, L, idx, "v=42")
		wantStr(t, L, baseOf(idx)+1, "42")
	})

	t.Run("two integers coerce both slots", func(t *testing.T) {
		idx, L := concatRunParked(t, []value.Value{value.Int(1), value.Int(2)}, two)
		wantStr(t, L, idx, "12")
		wantStr(t, L, baseOf(idx)+1, "2")
	})

	t.Run("coerced slot nilled when the cycle completes", func(t *testing.T) {
		// Fresh state (debt > 0): the OP_CONCAT step site runs a cycle, and
		// the atomic dead-slice clearing nils [top=ra+1, stack_last) — the
		// coerced operand slot is dead after concat (the result sits at ra),
		// so the official clears it (lgc.c:649-650 + lvm.c:1593 checkGC at
		// the post-concat top). The result is unaffected.
		idx, L := concatRun(t, []value.Value{value.Str("v="), value.Int(42)}, two)
		wantStr(t, L, idx, "v=42")
		if v := L.Get(baseOf(idx) + 1); !v.IsNil() {
			t.Errorf("dead coerced slot = %v, want nil (official dead-slice clearing)", v)
		}
	})

	t.Run("float with empty second operand", func(t *testing.T) {
		// isemptystr(top-1): the result is the (coerced) first operand.
		idx, L := concatRun(t, []value.Value{value.Float(1.5), value.Str("")}, two)
		wantStr(t, L, idx, "1.5")
	})

	t.Run("empty first operand keeps the second", func(t *testing.T) {
		// isemptystr(top-2): setobjs2s copies the second over the first.
		idx, L := concatRun(t, []value.Value{value.Str(""), value.Str("a")}, two)
		wantStr(t, L, idx, "a")
	})

	t.Run("B=1 is a no-op (total==1 returns)", func(t *testing.T) {
		idx, L := concatRun(t, []value.Value{value.Str("x"), value.Str("y")},
			bytecode.NewABC(bytecode.OpConcat, 0, 1, 0, 0))
		wantStr(t, L, idx, "x")
	})

	t.Run("raises top to R[A]+1 (RETURN B=0 returns it)", func(t *testing.T) {
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Str("v="))
		i1 := loadK(&k, 1, value.Int(42))
		p := execProtoK(4, k, i0, i1,
			bytecode.NewABC(bytecode.OpConcat, 0, 2, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 0, 0, 0))
		L := runtime.NewState()
		wantStr(t, L, runExec(t, L, p, nil, 1), "v=42")
	})

	t.Run("boolean first operand is blamed", func(t *testing.T) {
		// luaG_concaterror: p1 not string/number-convertible -> p1.
		wantLuaErr(t, concatRunErr(t,
			[]value.Value{value.Bool(true), value.Str("x")}, two),
			"[string \"\"]:-1: attempt to concatenate a boolean value")
	})

	t.Run("boolean second operand shifts the blame", func(t *testing.T) {
		// p1 is a string -> p1 = p2 (the boolean).
		wantLuaErr(t, concatRunErr(t,
			[]value.Value{value.Str("a"), value.Bool(true)}, two),
			"[string \"\"]:-1: attempt to concatenate a boolean value")
	})

	t.Run("table operand", func(t *testing.T) {
		tv, _ := newTable()
		wantLuaErr(t, concatRunErr(t, []value.Value{tv, value.Str("x")}, two),
			"[string \"\"]:-1: attempt to concatenate a table value")
	})

	t.Run("nil operand", func(t *testing.T) {
		wantLuaErr(t, concatRunErr(t,
			[]value.Value{value.Nil(), value.Str("x")}, two),
			"[string \"\"]:-1: attempt to concatenate a nil value")
	})

	t.Run("middle operand of a chain is blamed", func(t *testing.T) {
		// "a"..{}.."b": top-2 is not tostring-able -> tryconcatTM ->
		// concaterror blames the table.
		tv, _ := newTable()
		wantLuaErr(t, concatRunErr(t,
			[]value.Value{value.Str("a"), tv, value.Str("b")},
			bytecode.NewABC(bytecode.OpConcat, 0, 3, 0, 0)),
			"[string \"\"]:-1: attempt to concatenate a table value")
	})

	t.Run("function __concat executes (tryconcatTM, ltm.c:167-172)", func(t *testing.T) {
		// The TM receives the failing pair (temp1, temp2) = the two RIGHT-
		// MOST operands; its single result REPLACES temp1 (res = top-2) and
		// the fall-through bookkeeping continues the loop (lvm.c:659 "may
		// invalidate 'top'"). For a 2-operand concat the result is the TM's
		// return value ALONE — the left operand is an argument, not a prefix
		// (probe p17: "a" .. tm returning "Z" is "Z"; returning 42 is the
		// NUMBER 42 — the official applies no final string coercion).
		var gotP1, gotP2 value.Value
		tv, tbl := newTable()
		setMTFn(t, tbl, "__concat", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func // the metamethod's arguments sit above it
			gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Str("Z"))
			return 1, nil
		})
		idx, L := concatRun(t, []value.Value{value.Str("a"), tv}, two)
		wantStr(t, L, idx, "Z")
		if !value.Equal(gotP1, value.Str("a")) || !value.Equal(gotP2, tv) {
			t.Errorf("__concat received (%v, %v), want the failing pair (left, right)",
				gotP1, gotP2)
		}

		// A NUMBER return keeps its type through the 2-operand shape.
		tvN, tblN := newTable()
		setMTFn(t, tblN, "__concat", func(L *runtime.State) (int, error) {
			L.Push(value.Int(42))
			return 1, nil
		})
		idxN, LN := concatRun(t, []value.Value{value.Str("a"), tvN}, two)
		if v := LN.Get(idxN); !v.IsNumber() || v.Int() != 42 {
			t.Errorf("result = %v (%v), want the number 42 (no coercion)", v, v.Kind())
		}

		// 3 operands, RIGHT-TO-LEFT: the TM consumes the rightmost pair
		// (tm, "post"); its number result becomes pass 2's second operand,
		// coerced in place -> "pre42" (probe p17).
		var recSeen string
		tvR, tblR := newTable()
		setMTFn(t, tblR, "__concat", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			recSeen = value.TypeName(L.Get(fIdx + 1).Kind())
			L.Push(value.Int(42))
			return 1, nil
		})
		idxR, LR := concatRun(t,
			[]value.Value{value.Str("pre"), tvR, value.Str("post")},
			bytecode.NewABC(bytecode.OpConcat, 0, 3, 0, 0))
		wantStr(t, LR, idxR, "pre42")
		if recSeen != "table" {
			t.Errorf("__concat p1 = %v, want the table (rightmost failing pair)", recSeen)
		}
	})

	t.Run("non-function __concat follows tryfuncTM (callerror)", func(t *testing.T) {
		tv, tbl := newTable()
		setMT(t, tbl, "__concat", value.Int(5))
		wantLuaErr(t, concatRunErr(t,
			[]value.Value{value.Str("a"), tv}, two),
			"[string \"\"]:-1: attempt to call a number value (metamethod 'concat')")
	})

	t.Run("windows A / A+B-1 and the B=0 guard", func(t *testing.T) {
		k := []value.Value{}
		i0 := loadK(&k, 0, value.Str("a"))
		i1 := loadK(&k, 1, value.Str("b"))
		cases := []struct {
			instr bytecode.Instruction
			want  string
		}{
			{bytecode.NewABC(bytecode.OpConcat, 4, 2, 0, 0), "register A=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpConcat, 0, 5, 0, 0), "register A+B-1=4 outside frame window [0,4)"},
			{bytecode.NewABC(bytecode.OpConcat, 0, 0, 0, 0), "OP_CONCAT requires B >= 1"},
		}
		for _, c := range cases {
			p := execProtoK(4, k, i0, i1, c.instr,
				bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0))
			L := runtime.NewState()
			wantIllegal(t, runExecErr(t, L, p, nil, 1), 2, c.want)
		}
	})
}
