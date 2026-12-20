package vm

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// Comparison/jump execution tests (VM-002). Official sources: lvm.c:1096-1111
// (dojump/donextjump/docondjump macros), lvm.c:1607-1680 (JMP/EQ/LT/LE/EQK/
// EQI/LTI/LEI/GTI/GEI/TEST/TESTSET cases), lvm.c:577-626 (luaV_equalobj),
// ltm.c:201-235 (callorderTM/callorderiTM with the LUA_COMPAT_LT_LE
// __le->__lt fallback), ldebug.c:811-819 (ordererror family).

// eqCond builds the EQ condition instruction (k bit as given).
func eqCond(a, b, k int) bytecode.Instruction {
	return bytecode.NewABC(bytecode.OpEq, a, b, 0, k)
}

// TestExecCompareEq pins luaV_equalobj (lvm.c:577-626) through OP_EQ, the
// raw path through OP_EQK (no __eq) and the number-only OP_EQI.
func TestExecCompareEq(t *testing.T) {
	// equalobj cross-tag rule (lvm.c:583-590): numbers compare across int/
	// float via F2Ieq; every other tag mismatch is false without error.
	// NaN: same-tag float -> numeq -> false (NaN never equals itself).
	pairs := []struct {
		name string
		a, b value.Value
		want bool
	}{
		{"int equal", value.Int(5), value.Int(5), true},
		{"int unequal", value.Int(5), value.Int(6), false},
		{"int equals integral float", value.Int(2), value.Float(2), true},
		{"float equals integral int", value.Float(2), value.Int(2), true},
		{"int vs fractional float", value.Int(2), value.Float(2.5), false},
		{"NaN never equals itself", value.Float(math.NaN()), value.Float(math.NaN()), false},
		{"same string content", value.Str("a"), value.Str("a"), true},
		{"different strings", value.Str("a"), value.Str("b"), false},
		{"empty strings", value.Str(""), value.Str(""), true},
		{"nil equals nil", value.Nil(), value.Nil(), true},
		{"nil vs false", value.Nil(), value.Bool(false), false},
		{"false vs nil", value.Bool(false), value.Nil(), false},
		{"true equals true", value.Bool(true), value.Bool(true), true},
		{"true vs false", value.Bool(true), value.Bool(false), false},
		{"number vs string", value.Int(1), value.Str("s"), false},
		{"string vs nil", value.Str("s"), value.Nil(), false},
		{"bool vs number", value.Bool(true), value.Int(1), false},
	}
	for _, tt := range pairs {
		t.Run(tt.name, func(t *testing.T) {
			var k []value.Value
			setup := []bytecode.Instruction{loadNum(&k, 0, tt.a), loadNum(&k, 1, tt.b)}
			p := condHarness(4, 2, k, setup, eqCond(0, 1, 1))
			wantCond(t, p, tt.want)
		})
	}

	t.Run("tables compare by identity", func(t *testing.T) {
		// equalobj table case (lvm.c:607-624): pointer equality first;
		// distinct tables without __eq -> false (probe: {} == {} is false).
		same, _ := newTable()
		other, _ := newTable()
		cond := eqCond(0, 1, 1)
		runPreloadCond(t, cond, same, same, true)
		runPreloadCond(t, cond, same, other, false)
		runPreloadCond(t, cond, other, other, true)
	})

	t.Run("EQ executes __eq (equalobj, lvm.c:609-624)", func(t *testing.T) {
		// equalobj: identity first, then fasttm(t1->mt, TM_EQ), then t2's
		// (lvm.c:609-615); found -> callTMres(tm, t1, t2, L->top.p) and
		// !isfalse(result) — res aliases the func slot after poscall (probe
		// p05: arguments (t1, t2), truthiness semantics).
		var gotP1, gotP2 value.Value
		eqTM := func(v value.Value) func(L *runtime.State) (int, error) {
			return func(L *runtime.State) (int, error) {
				fIdx := L.Ci().Func // the metamethod's arguments sit above it
				gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
				L.Push(v)
				return 1, nil
			}
		}
		tblA, mtA := newTable()
		setMTFn(t, mtA, "__eq", eqTM(value.Bool(true)))
		tblB, mtB := newTable()
		setMTFn(t, mtB, "__eq", eqTM(value.Bool(false)))
		a, b := tblA, tblB      // newTable returns (value, handle)
		cond := eqCond(0, 1, 1) // taken <=> equalObj true
		// t1's __eq wins the lookup order; the result is truthiness-tested.
		runPreloadCond(t, cond, a, b, true)
		if gotP1.Kind() != value.KindTable || gotP1.Object() != a.Object() ||
			gotP2.Kind() != value.KindTable || gotP2.Object() != b.Object() {
			t.Errorf("__eq received (%v, %v), want (t1, t2) (probe p05)",
				gotP1.Kind(), gotP2.Kind())
		}
		// t1 without a metatable -> the second lookup finds t2's __eq.
		c, _ := newTable()
		runPreloadCond(t, cond, c, b, false) // b's __eq pushes false
		if gotP1.Kind() != value.KindTable || gotP1.Object() != c.Object() ||
			gotP2.Kind() != value.KindTable || gotP2.Object() != b.Object() {
			t.Errorf("__eq received (%v, %v), want (t1=plain, t2)",
				gotP1.Kind(), gotP2.Kind())
		}
		// Truthiness: only nil and false are false (p05) — a __eq pushing
		// nil makes distinct tables unequal even though a metamethod ran.
		d, mtD := newTable()
		setMTFn(t, mtD, "__eq", eqTM(value.Nil()))
		runPreloadCond(t, cond, d, c, false)
		// Identical tables short-circuit BEFORE the __eq lookup (lvm.c:609-
		// 615: the pointer-equality check returns 1 first) — even when the
		// table carries __eq. Pins the lookup order the other way round.
		gotP1, gotP2 = value.Nil(), value.Nil()
		runPreloadCond(t, cond, a, a, true)
		if !gotP1.IsNil() || !gotP2.IsNil() {
			t.Error("__eq ran for identical tables; the identity check must come first")
		}
	})

	t.Run("EQK is raw — no __eq", func(t *testing.T) {
		// EQK (lvm.c:1627-1634): luaV_rawequalobj with L=NULL — the
		// metamethod path is unreachable by construction (the comment says
		// "basic types do not use '__eq'"; raw equality covers everything).
		tblVal, tbl := newTable()
		setMTFn(t, tbl, "__eq", func(L *runtime.State) (int, error) { return 1, nil })
		other, _ := newTable()

		// Same object in K and R -> raw pointer equality -> true.
		k := []value.Value{tblVal}
		p := condHarness(4, 2, k,
			[]bytecode.Instruction{bytecode.NewABx(bytecode.OpLoadk, 0, 0)},
			bytecode.NewABC(bytecode.OpEqk, 0, 0, 0, 1))
		wantCond(t, p, true)

		// Distinct table in K -> false despite __eq (preload R0).
		k2 := []value.Value{other}
		p2 := condHarness(4, 2, k2, nil, bytecode.NewABC(bytecode.OpEqk, 0, 0, 0, 1))
		// condHarness with nil setup starts at the cond — preload R0:
		L := runtime.NewState()
		idx := pushClosureWith(t, L, p2, nil)
		L.Set(baseOf(idx), tblVal) // R0 := tblVal; K[0] := other
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatal(err)
		}
		wantInt(t, L, idx, 0) // skip path: the mark stays 0

		// Numbers: rawequal keeps the F2Ieq cross-tag rule (2 == 2.0).
		k3 := []value.Value{value.Float(2.0)}
		p3 := condHarness(4, 2, k3,
			[]bytecode.Instruction{bytecode.NewAsBx(bytecode.OpLoadi, 0, 2)},
			bytecode.NewABC(bytecode.OpEqk, 0, 0, 0, 1))
		wantCond(t, p3, true)

		// Strings: content equality (rawequalobj string case).
		k4 := []value.Value{value.Str("a")}
		p4 := condHarness(4, 2, k4,
			[]bytecode.Instruction{bytecode.NewABx(bytecode.OpLoadk, 0, 0),
				bytecode.NewABC(bytecode.OpMove, 1, 0, 0, 0)},
			bytecode.NewABC(bytecode.OpEqk, 1, 0, 0, 1))
		wantCond(t, p4, true)

		// K index out of range.
		p5 := execProtoK(4, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 2),
			bytecode.NewABC(bytecode.OpEqk, 0, 7, 0, 1),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L5 := runtime.NewState()
		err5 := runExecErr(t, L5, p5, nil, 1)
		wantIllegal(t, err5, 1, "constant index 7 outside constant pool [0,1)")
	})

	t.Run("EQI compares numbers only", func(t *testing.T) {
		// EQI (lvm.c:1635-1647): int -> ==im; float -> numeq(cast(im));
		// anything else -> 0. No metamethod path exists (the official
		// comment at ldebug.c:649 confirms: EQI/EQK never call TMs).
		f2 := []value.Value{value.Float(2.0)}
		f25 := []value.Value{value.Float(2.5)}
		cases := []struct {
			name  string
			k     []value.Value
			setup []bytecode.Instruction
			im    int
			want  bool
		}{
			{"int equal", nil,
				[]bytecode.Instruction{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5)}, 5, true},
			{"int unequal", nil,
				[]bytecode.Instruction{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5)}, 6, false},
			{"float 2.0 equals im 2", f2,
				[]bytecode.Instruction{bytecode.NewABx(bytecode.OpLoadk, 0, 0)}, 2, true},
			{"float 2.5 vs im 2", f25,
				[]bytecode.Instruction{bytecode.NewABx(bytecode.OpLoadk, 0, 0)}, 2, false},
			{"nil never equals a number", nil,
				[]bytecode.Instruction{bytecode.NewABC(bytecode.OpLoadnil, 0, 0, 0, 0)}, 0, false},
			{"false never equals a number", nil,
				[]bytecode.Instruction{bytecode.NewABC(bytecode.OpLoadfalse, 0, 0, 0, 0)}, 0, false},
			{"string never equals a number", nil,
				[]bytecode.Instruction{bytecode.NewABx(bytecode.OpLoadk, 0, 0)}, 0, false},
		}
		// the string case needs its own pool entry
		strK := []value.Value{value.Str("s")}
		cases[6].k = strK
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p := condHarness(4, 2, c.k, c.setup,
					bytecode.NewABC(bytecode.OpEqi, 0, encSB(c.im), 0, 1))
				wantCond(t, p, c.want)
			})
		}
	})
}

// orderCond builds the comparison condition instruction.
func orderCond(op bytecode.OpCode, a, b, k int) bytecode.Instruction {
	return bytecode.NewABC(op, a, b, 0, k)
}

// TestExecOrder pins op_order (lvm.c:1021-1034: int∧int -> opi, number∧number
// -> opn, else lessthanothers/lessequalothers) and op_orderI (lvm.c:1041-1056:
// immediate fast paths + callorderiTM with the inv flag), plus the ordererror
// family (ldebug.c:811-819). Error directions probe-verified against 5.4.9:
//
//	{} < 1   -> "attempt to compare table with number"   (LTI: p1=R[A])
//	1 < {}   -> "attempt to compare number with table"   (GTI: p1=aux, flip=1)
//	1 > {}   -> "attempt to compare table with number"   (compiled to LTI)
//	1 >= {}  -> "attempt to compare table with number"   (compiled to LEI)
//	"s" >= 1 -> "attempt to compare number with string"  (GEI: p1=aux, flip=1)
//	{} < {}  -> "attempt to compare two table values"
func TestExecOrder(t *testing.T) {
	// --- register-register LT/LE (op_order) ---
	type orderCase struct {
		name string
		op   bytecode.OpCode
		a, b value.Value
		want bool
	}
	cases := []orderCase{
		{"lt ints", bytecode.OpLt, value.Int(1), value.Int(2), true},
		{"lt reversed", bytecode.OpLt, value.Int(2), value.Int(1), false},
		{"le equal", bytecode.OpLe, value.Int(1), value.Int(1), true},
		{"le below", bytecode.OpLe, value.Int(1), value.Int(2), true},
		{"le above", bytecode.OpLe, value.Int(2), value.Int(1), false},
		{"lt float", bytecode.OpLt, value.Float(1.5), value.Float(2.5), true},
		{"lt int vs float", bytecode.OpLt, value.Int(1), value.Float(1.5), true},
		{"lt float vs int", bytecode.OpLt, value.Float(1.5), value.Int(1), false},
		{"lt NaN left", bytecode.OpLt, value.Float(math.NaN()), value.Int(1), false},
		{"le NaN left", bytecode.OpLe, value.Float(math.NaN()), value.Int(1), false},
		{"lt NaN right", bytecode.OpLt, value.Int(1), value.Float(math.NaN()), false},
		{"le NaN right", bytecode.OpLe, value.Int(1), value.Float(math.NaN()), false},
		// string order is byte-wise (l_strcmp, lvm.c:380-387): "a" < "b";
		// prefix rule: "ab" < "b" ('a' < 'b' decides at the first byte).
		{"lt strings", bytecode.OpLt, value.Str("a"), value.Str("b"), true},
		{"lt strings reversed", bytecode.OpLt, value.Str("b"), value.Str("a"), false},
		{"lt prefix", bytecode.OpLt, value.Str("ab"), value.Str("b"), true},
		{"le equal strings", bytecode.OpLe, value.Str("a"), value.Str("a"), true},
		{"lt empty string", bytecode.OpLt, value.Str(""), value.Str("a"), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var k []value.Value
			setup := []bytecode.Instruction{loadNum(&k, 0, c.a), loadNum(&k, 1, c.b)}
			p := condHarness(4, 2, k, setup, orderCond(c.op, 0, 1, 1))
			wantCond(t, p, c.want)
		})
	}

	t.Run("mixed-type order errors", func(t *testing.T) {
		// op_order else-branch: lessthanothers/lessequalothers (lvm.c:
		// 1032-1033): both strings -> l_strcmp; else callorderTM -> notm ->
		// ordererror(p1, p2). Same typenames -> "two %s values", else
		// "%s with %s" (no "value" suffix — ldebug.c:811-819).
		tbl, _ := newTable()
		tbl2, _ := newTable()
		condLt := orderCond(bytecode.OpLt, 0, 1, 1)
		condLe := orderCond(bytecode.OpLe, 0, 1, 1)
		for _, c := range []struct {
			name string
			cond bytecode.Instruction
			a, b value.Value
			want string
		}{
			{"number lt string", condLt, value.Int(1), value.Str("s"),
				"[string \"\"]:-1: attempt to compare number with string"},
			{"string lt number", condLt, value.Str("s"), value.Int(1),
				"[string \"\"]:-1: attempt to compare string with number"},
			{"table lt number", condLt, tbl, value.Int(1),
				"[string \"\"]:-1: attempt to compare table with number"},
			{"number lt table", condLt, value.Int(1), tbl,
				"[string \"\"]:-1: attempt to compare number with table"},
			{"table le table", condLe, tbl, tbl2,
				"[string \"\"]:-1: attempt to compare two table values"},
			{"nil lt number", condLt, value.Nil(), value.Int(1),
				"[string \"\"]:-1: attempt to compare nil with number"},
			{"boolean le boolean", condLe, value.Bool(true), value.Bool(false),
				"[string \"\"]:-1: attempt to compare two boolean values"},
		} {
			t.Run(c.name, func(t *testing.T) {
				err := runPreloadCondErr(t, c.cond, c.a, c.b)
				wantLuaErr(t, err, c.want)
			})
		}
	})

	t.Run("order metamethods execute (callorderTM, ltm.c:201-218)", func(t *testing.T) {
		// callbinTM lookup order (ltm.c:137-145): p1 first, then p2. The
		// result is !isfalse for the event; the LUA_COMPAT_LT_LE fallback
		// 'p1 <= p2' = '!(p2 < p1)' returns the NEGATION — isfalse(result)
		// (ltm.c:206-214; probe p08: a truthy __lt(other, onlylt) makes
		// onlylt <= other false, and the fallback's __lt receives (p2, p1)).
		var gotP1, gotP2 value.Value
		ordTM := func(v value.Value) func(L *runtime.State) (int, error) {
			return func(L *runtime.State) (int, error) {
				fIdx := L.Ci().Func // the metamethod's arguments sit above it
				gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
				L.Push(v)
				return 1, nil
			}
		}
		mkTbl := func(ev string, v value.Value) value.Value {
			val, tbl := newTable()
			setMTFn(t, tbl, ev, ordTM(v))
			return val
		}
		withLT := mkTbl("__lt", value.Bool(true))
		withLTf := mkTbl("__lt", value.Bool(false))
		withLE := mkTbl("__le", value.Bool(true))
		one := value.Int(1)
		condLt := orderCond(bytecode.OpLt, 0, 1, 1)
		condLe := orderCond(bytecode.OpLe, 0, 1, 1)
		for _, c := range []struct {
			name  string
			cond  bytecode.Instruction
			a, b  value.Value
			taken bool
			swap  bool // the LE fallback calls callbinTM(p2, p1, TM_LT)
		}{
			{"__lt on p1", condLt, withLT, one, true, false},
			{"__lt on p2", condLt, one, withLT, true, false},
			{"__le on p1", condLe, withLE, one, true, false},
			{"__le on p2", condLe, one, withLE, true, false},
			// falsy __lt under OP_LT: !isfalse(false) -> not taken.
			{"__lt false serves OP_LT", condLt, withLTf, one, false, false},
			// LUA_COMPAT_LT_LE (ltm.c:205-214): TM_LE with no __le falls
			// back to '!(p2 < p1)' via TM_LT — truthy __lt -> false.
			{"__lt only serves __le from p1", condLe, withLT, one, false, true},
			{"__lt only serves __le from p2", condLe, one, withLT, false, true},
			// falsy __lt under the fallback: !(false) -> taken.
			{"__lt false serves __le", condLe, withLTf, one, true, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				runPreloadCond(t, c.cond, c.a, c.b, c.taken)
				wantP1, wantP2 := c.a, c.b
				if c.swap {
					wantP1, wantP2 = c.b, c.a
				}
				if !value.Equal(gotP1, wantP1) || !value.Equal(gotP2, wantP2) {
					t.Errorf("metamethod received (%v, %v), want (%v, %v)",
						gotP1, gotP2, wantP1, wantP2)
				}
			})
		}
	})

	t.Run("immediate forms LTI/LEI/GTI/GEI", func(t *testing.T) {
		// op_orderI (lvm.c:1041-1056): int R[A] -> opi(iv, im); float R[A]
		// -> opf(fa, cast(im)); else callorderiTM(R[A], im, inv, isf, tm).
		// inv: LTI/LEI = 0 (p1 = R[A]); GTI/GEI = 1 (p1 = aux, p2 = R[A]).
		// The C field is the RAW isfloat flag (aux typed float when 1).
		type iCase struct {
			name string
			op   bytecode.OpCode
			load floatLoad // R0
			im   int
			isf  int
			want bool
		}
		cases := []iCase{
			{"lti below", bytecode.OpLti, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 6, 0, true},
			{"lti equal", bytecode.OpLti, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 5, 0, false},
			{"lei equal", bytecode.OpLei, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 5, 0, true},
			{"lei above", bytecode.OpLei, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 4, 0, false},
			{"gti above", bytecode.OpGti, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 3, 0, true},
			{"gti below", bytecode.OpGti, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 7, 0, false},
			{"gei equal", bytecode.OpGei, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 5, 0, true},
			{"gei below", bytecode.OpGei, floatLoad{bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), nil}, 6, 0, false},
			{"gti float above", bytecode.OpGti, loadKFloat2(), 1, 1, true},
			{"lti float below", bytecode.OpLti, loadKFloat15(), 3, 1, true},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p := condHarness(4, 2, c.load.k, []bytecode.Instruction{c.load.inst},
					bytecode.NewABC(c.op, 0, encSB(c.im), c.isf, 1))
				wantCond(t, p, c.want)
			})
		}

		// I-form error directions: ordererror(aux, R[A]) for the flipped
		// forms (GTI/GEI), ordererror(R[A], aux) for LTI/LEI — probe-
		// verified: `1 < {}` -> "number with table"; `{} < 1` -> "table
		// with number"; `"s" >= 1` (GEI) -> "number with string".
		tbl, _ := newTable()
		for _, c := range []struct {
			name string
			op   bytecode.OpCode
			a    value.Value
			want string
		}{
			{"lti table", bytecode.OpLti, tbl, "[string \"\"]:-1: attempt to compare table with number"},
			{"lei table", bytecode.OpLei, tbl, "[string \"\"]:-1: attempt to compare table with number"},
			{"gti table", bytecode.OpGti, tbl, "[string \"\"]:-1: attempt to compare number with table"},
			{"gei table", bytecode.OpGei, tbl, "[string \"\"]:-1: attempt to compare number with table"},
			{"gei string", bytecode.OpGei, value.Str("s"), "[string \"\"]:-1: attempt to compare number with string"},
		} {
			t.Run(c.name, func(t *testing.T) {
				err := runPreloadCondErr(t, iFormHarness(c.op), c.a, value.Nil())
				wantLuaErr(t, err, c.want)
			})
		}

		// I-form metamethod execution: callorderiTM (ltm.c:221-235) builds
		// the aux immediate then callorderTM — flip=1 (GTI/GEI) puts aux
		// FIRST (p1 = aux, p2 = R[A], so R[A]'s TM is found on the second
		// lookup); the LE-compat fallback calls callbinTM(p2, p1, TM_LT)
		// and negates the result (probe p08).
		var gotP1, gotP2 value.Value
		ordTM := func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Bool(true))
			return 1, nil
		}
		mkTbl := func(ev string) value.Value {
			val, tbl := newTable()
			setMTFn(t, tbl, ev, ordTM)
			return val
		}
		withLT, withLE := mkTbl("__lt"), mkTbl("__le")
		one := value.Int(1) // im=1, isf=0 -> Int aux
		for _, c := range []struct {
			name           string
			op             bytecode.OpCode
			a              value.Value
			taken          bool
			wantP1, wantP2 value.Value
		}{
			// LTI/LEI: p1 = R[A] (the table), p2 = aux.
			{"lti __lt on R[A]", bytecode.OpLti, withLT, true, withLT, one},
			{"lei __le on R[A]", bytecode.OpLei, withLE, true, withLE, one},
			// GTI/GEI: flip=1 -> p1 = aux, p2 = R[A].
			{"gti __lt on R[A]", bytecode.OpGti, withLT, true, one, withLT},
			{"gei __le on R[A]", bytecode.OpGei, withLE, true, one, withLE},
			// LE-compat fallback: callbinTM(p2, p1, TM_LT), negated.
			// LEI: p2 = aux, p1 = table -> __lt(aux, table).
			{"lei __lt-only falls back to __lt", bytecode.OpLei, withLT, false, one, withLT},
			// GEI: p1 = aux, p2 = table -> __lt(table, aux).
			{"gei __lt-only falls back to __lt", bytecode.OpGei, withLT, false, withLT, one},
		} {
			t.Run(c.name, func(t *testing.T) {
				runPreloadCond(t, iFormHarness(c.op), c.a, value.Nil(), c.taken)
				if !value.Equal(gotP1, c.wantP1) || !value.Equal(gotP2, c.wantP2) {
					t.Errorf("metamethod received (%v, %v), want (%v, %v)",
						gotP1, gotP2, c.wantP1, c.wantP2)
				}
			})
		}
	})
}

// iFormHarness builds the preloaded-R0 condition harness for one
// immediate-compare opcode (im=1, C=0, k=1; R1 stays nil — the fast paths
// only read R[A], and the error paths blame R[A]/aux, never R1).
func iFormHarness(op bytecode.OpCode) bytecode.Instruction {
	return bytecode.NewABC(op, 0, encSB(1), 0, 1)
}

// floatLoad pairs an instruction loading R0 with the constant pool its
// LOADK references (nil for LOADI/LOADF forms).
type floatLoad struct {
	inst bytecode.Instruction
	k    []value.Value
}

// loadKFloat2/loadKFloat15 load Float(2.0)/Float(1.5) into R0 via LOADK.
func loadKFloat2() floatLoad {
	return floatLoad{bytecode.NewABx(bytecode.OpLoadk, 0, 0), []value.Value{value.Float(2.0)}}
}

func loadKFloat15() floatLoad {
	return floatLoad{bytecode.NewABx(bytecode.OpLoadk, 0, 0), []value.Value{value.Float(1.5)}}
}

// TestExecJumpTest pins the jump mechanics (lvm.c:1096-1111): dojump pc +=
// sJ + e at the post-fetch pc (cur+1), donextjump reading the following word
// and adding 1, docondjump's skip path (cur+2), TESTSET's copy-then-jump and
// the golua54 boundary checks the official release leaves unchecked.
func TestExecJumpTest(t *testing.T) {
	t.Run("JMP forward skips instructions", func(t *testing.T) {
		// dojump(ci, i, 0) at the JMP case: pc = (cur+1) + sJ.
		// [0] LOADI R0=5, [1] JMP sJ=2 -> target 4, [2..3] skipped.
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),
			bytecode.NewSJ(bytecode.OpJmp, 2),
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 777), // skipped
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 999), // skipped
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 5)
	})

	t.Run("JMP zero advances one", func(t *testing.T) {
		// sJ=0: pc = cur+1 — the JMP is a no-op slide.
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),
			bytecode.NewSJ(bytecode.OpJmp, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 5)
	})

	t.Run("JMP backward lands on an earlier instruction", func(t *testing.T) {
		// [0] LOADI R0=77, [1] JMP sJ=1 -> 3, [2] RETURN (dead),
		// [3] JMP sJ=-2 -> 2, [4] RETURN (dead). The backward jump runs.
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 77),
			bytecode.NewSJ(bytecode.OpJmp, 1),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
			bytecode.NewSJ(bytecode.OpJmp, -2),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 77)
	})

	t.Run("JMP target outside the code range", func(t *testing.T) {
		// The fetch-time range check catches the landed pc (VM-001 policy):
		// forward: target = 1+1+100 = 102; backward: 0+1-100 = -99.
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewSJ(bytecode.OpJmp, 100),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 102, "pc outside code range [0,3)")

		p2 := execProtoK(4, nil,
			bytecode.NewSJ(bytecode.OpJmp, -100),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, -99, "pc outside code range [0,2)")
	})

	t.Run("TEST polarity", func(t *testing.T) {
		// TEST (lvm.c:1664-1669): cond = !l_isfalse(RA); docondjump with k.
		// k=1: truthy takes the jump; k=0: falsy takes it.
		truthy := bytecode.NewABC(bytecode.OpLoadtrue, 0, 0, 0, 0)
		falsy := bytecode.NewABC(bytecode.OpLoadnil, 0, 0, 0, 0)
		for _, c := range []struct {
			name  string
			load  bytecode.Instruction
			k     int
			taken bool
		}{
			{"k=1 truthy taken", truthy, 1, true},
			{"k=1 falsy skipped", falsy, 1, false},
			{"k=0 truthy skipped", truthy, 0, false},
			{"k=0 falsy taken", falsy, 0, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				p := condHarness(4, 2, nil,
					[]bytecode.Instruction{c.load},
					bytecode.NewABC(bytecode.OpTest, 0, 0, 0, c.k))
				wantCond(t, p, c.taken)
			})
		}
	})

	t.Run("TESTSET copies the value on the taken path", func(t *testing.T) {
		// TESTSET (lvm.c:1670-1680): isfalse(RB) == k -> pc++ (skip: the
		// word at cur+1 is bypassed, landing at cur+2); else R[A] := R[B];
		// donextjump -> (cur+1) + sJ + 1. Layout:
		//   [0] load R2, [1] TESTSET 0 2 k, [2] JMP sJ=1, [3] LOADI 0 999,
		//   [4] RETURN 0, [5] RETURN 0.
		// k=0: falsy -> copy R2 to R0 + jump to 4; truthy -> fall to 3.
		// k=1: falsy -> fall to 3; truthy -> copy + jump.
		loadNil2 := bytecode.NewABC(bytecode.OpLoadnil, 2, 0, 0, 0)
		loadTrue2 := bytecode.NewABC(bytecode.OpLoadtrue, 2, 0, 0, 0)
		for _, c := range []struct {
			name string
			load bytecode.Instruction
			k    int
			want func(t *testing.T, L *runtime.State, idx int)
		}{
			{"k=0 falsy copies nil and jumps", loadNil2, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantNilValue(t, L, idx) }},
			{"k=0 truthy falls through", loadTrue2, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 999) }},
			{"k=1 falsy falls through", loadNil2, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 999) }},
			{"k=1 truthy copies true and jumps", loadTrue2, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantBoolVal(t, L, idx, true) }},
		} {
			t.Run(c.name, func(t *testing.T) {
				p := execProtoK(4, nil,
					c.load,
					bytecode.NewABC(bytecode.OpTestset, 0, 2, 0, c.k),
					bytecode.NewSJ(bytecode.OpJmp, 1),
					bytecode.NewAsBx(bytecode.OpLoadi, 0, 999),
					bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
					bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
				)
				L := runtime.NewState()
				idx := runExec(t, L, p, nil, 1)
				c.want(t, L, idx)
			})
		}
	})

	t.Run("conditional jump without a following JMP is a boundary", func(t *testing.T) {
		// donextjump reads *pc (the following word) and jumps by its sJ;
		// the official comment says the word "must be a jump" (lvm.c:1104).
		// golua54 validates it: missing word or wrong opcode -> illegal.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpLoadtrue, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpTest, 0, 0, 0, 1), // taken; no JMP follows
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 1, "following OP_JMP")

		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpLoadtrue, 0, 0, 0, 0),
			bytecode.NewABC(bytecode.OpTest, 0, 0, 0, 1),    // taken
			bytecode.NewABC(bytecode.OpLoadnil, 0, 0, 0, 0), // not a JMP
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, 2, "expected OP_JMP after the conditional jump")
	})

	t.Run("conditional jump register windows", func(t *testing.T) {
		// A/B operands of the compare family are validated (VM-001 policy).
		p := execProtoK(2, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewABC(bytecode.OpEq, 0, 5, 0, 1), // B=5 >= 2
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 1, "register B=5 outside frame window [0,2)")

		p2 := execProtoK(2, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewABC(bytecode.OpTestset, 4, 0, 0, 0), // A=4 >= 2
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, 1, "register A=4 outside frame window [0,2)")
	})
}
