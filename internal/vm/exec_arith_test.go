package vm

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// Arithmetic execution tests (VM-002). Official sources: lvm.c:905-1013
// (op_arith/op_arithf/op_arithK/op_arithfK/op_bitwise/op_bitwiseK macros),
// lvm.c:1395-1517 (K-form and register-form cases), lvm.c:1518-1547 (MMBIN
// family), lvm.c:733-794 (luaV_idiv/luaV_mod/luaV_modf/luaV_shiftl),
// ltm.c:137-190 (callbinTM/trybinTM/trybinassocTM/trybiniTM), ldebug.c:751-809
// (typeerror/opinterror/tointerror family).

// --- load helpers ---------------------------------------------------------------

// loadK appends v to the constant pool and returns the LOADK instruction
// loading it into reg (strings and non-LOADI-range numbers need K).
func loadK(k *[]value.Value, reg int, v value.Value) bytecode.Instruction {
	*k = append(*k, v)
	return bytecode.NewABx(bytecode.OpLoadk, reg, len(*k)-1)
}

// loadNum loads a number into reg with the cheapest official form: LOADI for
// sBx-range integers (lvm.c:1196-1200), LOADF for integral in-range values
// when the caller wants a float, otherwise LOADK.
func loadNum(k *[]value.Value, reg int, v value.Value) bytecode.Instruction {
	if v.Kind() == value.KindInt && v.Int() >= -65535 && v.Int() <= 65536 {
		return bytecode.NewAsBx(bytecode.OpLoadi, reg, int(v.Int()))
	}
	return loadK(k, reg, v)
}

// binEvent maps a register-form arithmetic opcode to the TMS event its
// paired MMBIN carries (the compiler emits the pair together — lcode.c
// finishbinexpval, lcode.c:1433-1474).
func binEvent(op bytecode.OpCode) int {
	switch op {
	case bytecode.OpAdd:
		return tmsAdd
	case bytecode.OpSub:
		return tmsSub
	case bytecode.OpMul:
		return tmsMul
	case bytecode.OpMod:
		return tmsMod
	case bytecode.OpPow:
		return tmsPow
	case bytecode.OpDiv:
		return tmsDiv
	case bytecode.OpIdiv:
		return tmsIDiv
	case bytecode.OpBand:
		return tmsBand
	case bytecode.OpBor:
		return tmsBor
	case bytecode.OpBxor:
		return tmsBxor
	case bytecode.OpShl:
		return tmsShl
	case bytecode.OpShr:
		return tmsShr
	}
	panic("vm test: not a register-form arithmetic opcode")
}

// kEvent maps a K-form arithmetic opcode to the TMS event its paired MMBINK
// carries (same emission site, lcode.c finishbinexpval).
func kEvent(op bytecode.OpCode) int {
	switch op {
	case bytecode.OpAddk:
		return tmsAdd
	case bytecode.OpSubk:
		return tmsSub
	case bytecode.OpMulk:
		return tmsMul
	case bytecode.OpModk:
		return tmsMod
	case bytecode.OpIdivk:
		return tmsIDiv
	case bytecode.OpPowk:
		return tmsPow
	case bytecode.OpDivk:
		return tmsDiv
	case bytecode.OpBandk:
		return tmsBand
	case bytecode.OpBork:
		return tmsBor
	case bytecode.OpBxork:
		return tmsBxor
	}
	panic("vm test: not a K-form arithmetic opcode")
}

// iEvent maps an immediate-form shift opcode to the TMS event its paired
// MMBINI carries (codebini, lcode.c:1445-1457).
func iEvent(op bytecode.OpCode) int {
	switch op {
	case bytecode.OpShri:
		return tmsShr
	case bytecode.OpShli:
		return tmsShl
	}
	panic("vm test: not an immediate-form opcode")
}

// arith2 runs [loadA, loadB, op 2 0 1, MMBIN 0 1 event, RETURN 2 2] and
// returns the func slot. The paired MMBIN word is mandatory even for the
// success cases: the fast path succeeds by skipping it (the arith cases
// pc++ past their MMBIN partner, lvm.c:905-1013), and the result lands on
// R2 — the A field of the paired instruction, which is the MMBIN result
// register (lvm.c:1523: result = RA(pi)). RETURN 2 2 returns R2.
func arith2(t *testing.T, a, b value.Value, op bytecode.OpCode, extra ...bytecode.Instruction) (int, *runtime.State) {
	t.Helper()
	var k []value.Value
	ia := loadNum(&k, 0, a)
	ib := loadNum(&k, 1, b)
	code := append([]bytecode.Instruction{ia, ib}, extra...)
	code = append(code,
		bytecode.NewABC(op, 2, 0, 1, 0),
		bytecode.NewABC(bytecode.OpMmBin, 0, 1, binEvent(op), 0),
		bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0))
	p := execProtoK(4, k, code...)
	L := runtime.NewState()
	idx := runExec(t, L, p, nil, 1)
	return idx, L
}

func wantInf(t *testing.T, L *runtime.State, idx int, sign int) {
	t.Helper()
	v := L.Get(idx)
	if v.Kind() != value.KindFloat || !math.IsInf(v.Float(), sign) {
		t.Errorf("stack[%d] = %v (%v), want %sInf", idx, v, v.Kind(),
			map[int]string{1: "+", -1: "-"}[sign])
	}
}

// TestExecArithSuccess pins the fast-path results of every arithmetic
// opcode: register-register (op_arith/op_arithf/op_bitwise), immediate
// (ADDI/SHRI/SHLI) and K forms (op_arithK/op_arithfK/op_bitwiseK).
// Semantics verified against the reference binary (lua 5.4.9): floor-mod,
// floor-idiv, MinInt wrap rules, logical shifts (intop casts to unsigned,
// lvm.h:73 — -1>>63 is 1), always-float pow/div.
func TestExecArithSuccess(t *testing.T) {
	regOps := []struct {
		name string
		a, b value.Value
		op   bytecode.OpCode
		want func(t *testing.T, L *runtime.State, idx int)
	}{
		// --- op_arith: int∧int fast, else op_arithf_aux (lvm.c:955-975) ---
		{"add ints", value.Int(2), value.Int(3), bytecode.OpAdd,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 5) }},
		{"add int wraps", value.Int(math.MaxInt64), value.Int(1), bytecode.OpAdd,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, math.MinInt64) }},
		{"sub ints", value.Int(5), value.Int(3), bytecode.OpSub,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 2) }},
		{"sub minint wraps", value.Int(math.MinInt64), value.Int(1), bytecode.OpSub,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, math.MaxInt64) }},
		{"mul ints", value.Int(3), value.Int(4), bytecode.OpMul,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 12) }},
		{"mul wraps", value.Int(math.MaxInt64), value.Int(2), bytecode.OpMul,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, -2) }},
		// mod: floor semantics (luaV_mod: r corrected toward the divisor).
		{"mod positive", value.Int(7), value.Int(3), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }},
		{"mod negative dividend", value.Int(-7), value.Int(3), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 2) }},
		{"mod negative divisor", value.Int(7), value.Int(-3), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, -2) }},
		{"mod minint by -1 avoids overflow", value.Int(math.MinInt64), value.Int(-1), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 0) }},
		// idiv: floor division (luaV_idiv: C division corrected).
		{"idiv positive", value.Int(7), value.Int(2), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 3) }},
		{"idiv negative dividend", value.Int(-7), value.Int(2), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, -4) }},
		{"idiv negative divisor", value.Int(7), value.Int(-2), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, -4) }},
		{"idiv minint by -1 wraps", value.Int(math.MinInt64), value.Int(-1), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, math.MinInt64) }},
		// pow/div: always float (op_arithf, lvm.c:930-953).
		{"pow is float", value.Int(2), value.Int(10), bytecode.OpPow,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 1024.0) }},
		{"pow negative exponent", value.Int(2), value.Int(-1), bytecode.OpPow,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 0.5) }},
		{"div is float", value.Int(7), value.Int(2), bytecode.OpDiv,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 3.5) }},
		{"div by zero is +Inf", value.Int(1), value.Int(0), bytecode.OpDiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInf(t, L, idx, 1) }},
		{"neg div by zero is -Inf", value.Int(-1), value.Int(0), bytecode.OpDiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInf(t, L, idx, -1) }},
		{"0/0 is NaN", value.Int(0), value.Int(0), bytecode.OpDiv,
			func(t *testing.T, L *runtime.State, idx int) { wantNaN(t, L, idx) }},
		// mixed int/float (op_arithf_aux: tonumberns both sides).
		{"int + float", value.Int(1), value.Float(2.5), bytecode.OpAdd,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 3.5) }},
		{"float + int", value.Float(2.5), value.Int(1), bytecode.OpAdd,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 3.5) }},
		{"float mod", value.Float(7.5), value.Float(2.5), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 0.0) }},
		{"int mod float", value.Int(7), value.Float(2.5), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 2.0) }},
		{"float mod zero is NaN", value.Float(1), value.Int(0), bytecode.OpMod,
			func(t *testing.T, L *runtime.State, idx int) { wantNaN(t, L, idx) }},
		{"float idiv floors", value.Float(7.0), value.Int(2), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 3.0) }},
		{"float idiv negative floors", value.Float(-7.0), value.Int(2), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, -4.0) }},
		{"float idiv by zero is +Inf", value.Float(1), value.Int(0), bytecode.OpIdiv,
			func(t *testing.T, L *runtime.State, idx int) { wantInf(t, L, idx, 1) }},
		{"pow fractional", value.Int(2), value.Float(0.5), bytecode.OpPow,
			func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, math.Sqrt(2)) }},
		{"pow negative base fractional is NaN", value.Int(-2), value.Float(0.5), bytecode.OpPow,
			func(t *testing.T, L *runtime.State, idx int) { wantNaN(t, L, idx) }},
		// --- op_bitwise: both sides tointegerns (lvm.c:990-1000) ---
		{"band", value.Int(5), value.Int(3), bytecode.OpBand,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }},
		{"bor", value.Int(5), value.Int(2), bytecode.OpBor,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 7) }},
		{"bxor", value.Int(5), value.Int(3), bytecode.OpBxor,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 6) }},
		{"shl", value.Int(1), value.Int(3), bytecode.OpShl,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 8) }},
		// luaV_shiftl (lvm.c:785-794): negative counts shift the other way;
		// |count| >= 64 yields 0; intop casts to unsigned -> LOGICAL right
		// shift (-1 >> 63 is 1, verified against the reference binary).
		{"shr logical", value.Int(-1), value.Int(63), bytecode.OpShr,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }},
		{"shl past 64 is 0", value.Int(1), value.Int(64), bytecode.OpShl,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 0) }},
		{"shl by negative shifts right", value.Int(1), value.Int(-1), bytecode.OpShl,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 0) }},
		{"shr by negative shifts left", value.Int(5), value.Int(-1), bytecode.OpShr,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 10) }},
		{"shr past 64 is 0", value.Int(-1), value.Int(64), bytecode.OpShr,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 0) }},
		// integral floats pass tointegerns (F2Ieq): 2.0 >> 1 == 1 (probe).
		{"bitwise accepts integral float", value.Float(2.0), value.Int(1), bytecode.OpShr,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }},
		{"band integral float", value.Float(6.0), value.Int(3), bytecode.OpBand,
			func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 2) }},
	}
	for _, tt := range regOps {
		t.Run(tt.name, func(t *testing.T) {
			idx, L := arith2(t, tt.a, tt.b, tt.op)
			tt.want(t, L, idx)
		})
	}

	t.Run("ADDI immediate", func(t *testing.T) {
		// op_arithI (lvm.c:905-928): int -> iop + pc++; float -> fop + pc++.
		// The pc++ skips the paired MMBINI (codebini always emits it,
		// lcode.c:1433-1445): success cases carry the word and RETURN 2 2
		// returns the R2 result.
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 10),
			bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(5), 0),        // R2 := 10 + 5
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(5), tmsAdd, 0), // skipped
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 15)

		// negative sC
		p2 := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 10),
			bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(-3), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(-3), tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L2 := runtime.NewState()
		idx2 := runExec(t, L2, p2, nil, 1)
		wantInt(t, L2, idx2, 7)

		// wrap: MaxInt + 1 (LOADK — MaxInt is outside the sBx range)
		k := []value.Value{value.Int(math.MaxInt64)}
		p3 := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(1), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L3 := runtime.NewState()
		idx3 := runExec(t, L3, p3, nil, 1)
		wantInt(t, L3, idx3, math.MinInt64)

		// float register: 2.0 + 0.5 via LOADK... sC is an int, so the float
		// path casts it: fop(nb, cast(imm)).
		k2 := []value.Value{value.Float(2.5)}
		p4 := execProtoK(4, k2,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0), // R0 := 2.5
			bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(1), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L4 := runtime.NewState()
		idx4 := runExec(t, L4, p4, nil, 1)
		wantFloat(t, L4, idx4, 3.5)
	})

	t.Run("SHRI/SHLI immediates", func(t *testing.T) {
		// SHRI (lvm.c:1448-1457): tointegerns(RB) -> shiftl(ib, -ic), pc++.
		// SHLI (lvm.c:1458-1467): tointegerns(RB) -> shiftl(ic, ib), pc++.
		// On failure neither writes nor advances: the paired MMBINI runs.
		cases := []struct {
			name string
			load bytecode.Instruction // loads R0
			sc   int                  // sC immediate
			op   bytecode.OpCode
			want int64
		}{
			{"shr positive", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), 1, bytecode.OpShri, 2},
			{"shr negative value logical", bytecode.NewAsBx(bytecode.OpLoadi, 0, -1), 63, bytecode.OpShri, 1},
			{"shr by negative sC shifts left", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), -1, bytecode.OpShri, 10},
			{"shl immediate", bytecode.NewAsBx(bytecode.OpLoadi, 0, 3), 1, bytecode.OpShli, 8},
			{"shl negative immediate", bytecode.NewAsBx(bytecode.OpLoadi, 0, 63), -1, bytecode.OpShli, math.MinInt64},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p := execProtoK(4, nil,
					c.load,
					bytecode.NewABC(c.op, 2, 0, encSC(c.sc), 0),
					bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(c.sc), iEvent(c.op), 0), // skipped
					bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
				)
				L := runtime.NewState()
				idx := runExec(t, L, p, nil, 1)
				wantInt(t, L, idx, c.want)
			})
		}

		// integral float register passes tointegerns (probe: 2.0 >> 1 == 1).
		k := []value.Value{value.Float(2.0)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpShri, 2, 0, encSC(1), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsShr, 0), // skipped
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 1)
	})

	t.Run("K-form arithmetic", func(t *testing.T) {
		// op_arithK (lvm.c:977-990): K asserted number; int R[B] -> iop,
		// float R[B] -> fop, else fall through to the paired MMBINK (whose
		// trybinassocTM -> trybinTM runs). op_arithfK (lvm.c:963-975) for
		// POW/DIV: always float. op_bitwiseK (lvm.c:1002-1013): K asserted
		// integer; only R[B] is coerced.
		k := []value.Value{
			value.Int(5),             // 0
			value.Int(3),             // 1
			value.Float(2.5),         // 2
			value.Int(10),            // 3
			value.Int(0),             // 4: zero divisor
			value.Int(-1),            // 5
			value.Int(math.MinInt64), // 6
		}
		type kCase struct {
			name string
			load bytecode.Instruction // R0
			op   bytecode.OpCode
			kidx int
			want func(t *testing.T, L *runtime.State, idx int)
		}
		cases := []kCase{
			{"addk int", bytecode.NewABx(bytecode.OpLoadk, 0, 0), bytecode.OpAddk, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 10) }}, // 5+5
			{"subk int", bytecode.NewABx(bytecode.OpLoadk, 0, 0), bytecode.OpSubk, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 2) }}, // 5-3
			{"mulk int", bytecode.NewABx(bytecode.OpLoadk, 0, 3), bytecode.OpMulk, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 50) }}, // 10*5
			{"modk int", bytecode.NewABx(bytecode.OpLoadk, 0, 3), bytecode.OpModk, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }}, // 10%3
			{"modk minint by -1 avoids overflow", bytecode.NewABx(bytecode.OpLoadk, 0, 6), bytecode.OpModk, 5,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 0) }}, // luaV_mod n==-1
			{"idivk int", bytecode.NewABx(bytecode.OpLoadk, 0, 3), bytecode.OpIdivk, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 3) }}, // 10//3
			{"idivk minint by -1 wraps", bytecode.NewABx(bytecode.OpLoadk, 0, 6), bytecode.OpIdivk, 5,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, math.MinInt64) }},
			{"powk float result", bytecode.NewAsBx(bytecode.OpLoadi, 0, 2), bytecode.OpPowk, 3,
				func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 1024.0) }}, // 2^10
			{"divk float result", bytecode.NewAsBx(bytecode.OpLoadi, 0, 7), bytecode.OpDivk, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 1.4) }}, // 7/5
			{"bandk", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), bytecode.OpBandk, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 1) }}, // 5&3
			{"bork", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), bytecode.OpBork, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 7) }}, // 5|3
			{"bxork", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), bytecode.OpBxork, 1,
				func(t *testing.T, L *runtime.State, idx int) { wantInt(t, L, idx, 6) }}, // 5~3
			{"addk float register", bytecode.NewABx(bytecode.OpLoadk, 0, 2), bytecode.OpAddk, 0,
				func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 7.5) }}, // 2.5+5
			{"modk float", bytecode.NewABx(bytecode.OpLoadk, 0, 2), bytecode.OpModk, 2,
				func(t *testing.T, L *runtime.State, idx int) { wantFloat(t, L, idx, 0.0) }}, // 2.5%2.5
			{"divk by zero is +Inf", bytecode.NewAsBx(bytecode.OpLoadi, 0, 1), bytecode.OpDivk, 4,
				func(t *testing.T, L *runtime.State, idx int) { wantInf(t, L, idx, 1) }},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				p := execProtoK(4, k,
					c.load,
					bytecode.NewABC(c.op, 2, 0, c.kidx, 0),
					bytecode.NewABC(bytecode.OpMmBinK, 0, c.kidx, kEvent(c.op), 0), // skipped
					bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
				)
				L := runtime.NewState()
				idx := runExec(t, L, p, nil, 1)
				c.want(t, L, idx)
			})
		}
		// idivk/modk by zero are error cases (TestExecArithErrors).
	})
}

// TestExecArithErrors pins the arithmetic error family (ldebug.c:751-809):
// opinterror blames the first non-number operand; tointerror blames the
// operand without an integer representation; division-by-zero messages come
// from luaV_idiv/luaV_mod (lvm.c:733-768). Varinfo suffixes appear when the
// blamed operand traces to a LOADK string constant (kname, ldebug.c:487-495).
func TestExecArithErrors(t *testing.T) {
	t.Run("string + int blames the string with constant suffix", func(t *testing.T) {
		// opinterror(p1="s", p2=1): !ttisnumber(p1) -> p2 = p1 -> typeerror
		// "s"; varinfo traces R0 <- LOADK "s" -> "(constant 's')".
		k := []value.Value{value.Str("s")}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a string value (constant 's')")
	})

	t.Run("table + int has no suffix", func(t *testing.T) {
		// NEWTABLE-written register: findsetreg finds NEWTABLE but
		// basicgetobjname's switch has no case for it -> kind NULL -> bare.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0), // NEWTABLE always consumes EXTRAARG (lvm.c:1379)
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("int + table blames the table", func(t *testing.T) {
		// opinterror: p1 is a number -> keep p2 (the table).
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewABC(bytecode.OpNewtable, 1, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("bitwise on string blames with constant suffix", func(t *testing.T) {
		// trybinTM TM_BAND (ltm.c:152-170): neither operand has a TM;
		// not both numbers -> opinterror(..., "perform bitwise operation on").
		k := []value.Value{value.Str("s")}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABC(bytecode.OpBand, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform bitwise operation on a string value (constant 's')")
	})

	t.Run("bitwise on table blames the table", func(t *testing.T) {
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABC(bytecode.OpBor, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBor, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform bitwise operation on a table value")
	})

	t.Run("non-integral float has no integer representation", func(t *testing.T) {
		// 1.5 & 1: tointerror(p1=1.5 convertible? NO -> p2 = p1) -> bare
		// message (float constant traces to kind NULL, ldebug.c:487-495).
		k := []value.Value{value.Float(1.5)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 1),
			bytecode.NewABC(bytecode.OpBand, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: number has no integer representation")

		// 1 & 1.5: p1 convertible -> blame p2 (the float register); float
		// K -> kind NULL -> bare as well.
		k2 := []value.Value{value.Float(1.5)}
		p2 := execProtoK(4, k2,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewABx(bytecode.OpLoadk, 1, 0),
			bytecode.NewABC(bytecode.OpBand, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantLuaErr(t, err2, "[string \"\"]:-1: number has no integer representation")
	})

	t.Run("bnot on non-integral float", func(t *testing.T) {
		// BNOT (lvm.c:1563-1573): tointegerns fails -> trybinTM(rb, rb,
		// TM_BNOT) -> both numbers -> tointerror -> p1 not convertible ->
		// blame p1 (= the float register, LOADK float -> no suffix).
		k := []value.Value{value.Float(1.5)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpBnot, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: number has no integer representation")
	})

	t.Run("bnot on string is a bitwise message", func(t *testing.T) {
		// trybinTM TM_BNOT: not both numbers -> opinterror "perform bitwise
		// operation on" (ltm.c:157-163).
		k := []value.Value{value.Str("s")}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpBnot, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform bitwise operation on a string value (constant 's')")
	})

	t.Run("unm on string/table is an arithmetic message", func(t *testing.T) {
		// UNM (lvm.c:1548-1562): trybinTM(rb, rb, TM_UNM) -> default branch
		// of trybinTM's switch -> "perform arithmetic on".
		k := []value.Value{value.Str("s")}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a string value (constant 's')")

		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantLuaErr(t, err2, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("idiv by zero", func(t *testing.T) {
		// luaV_idiv (lvm.c:733-737): n==0 -> "attempt to divide by zero"
		// (bare luaG_runerror — no varinfo suffix; probe-verified).
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 7),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),
			bytecode.NewABC(bytecode.OpIdiv, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to divide by zero")
	})

	t.Run("mod by zero", func(t *testing.T) {
		// luaV_mod (lvm.c:753-757): "attempt to perform 'n%0'" (probe).
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 7),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 0),
			bytecode.NewABC(bytecode.OpMod, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform 'n%0'")
	})

	t.Run("K-form division by zero", func(t *testing.T) {
		k := []value.Value{value.Int(0), value.Int(0)}
		p := execProtoK(4, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 7),
			bytecode.NewABC(bytecode.OpIdivk, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to divide by zero")

		p2 := execProtoK(4, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 7),
			bytecode.NewABC(bytecode.OpModk, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantLuaErr(t, err2, "[string \"\"]:-1: attempt to perform 'n%0'")
	})

	t.Run("non-number arithmetic K is a golua54 boundary", func(t *testing.T) {
		// Official: lua_assert(ttisnumber(KC)) (op_arithK) — release builds
		// read garbage. golua54 reports the malformed constant instead
		// (boundary policy, package doc).
		k := []value.Value{value.Str("s")}
		p := execProtoK(4, k,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 1),
			bytecode.NewABC(bytecode.OpAddk, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 1, "constant index 0 is not a number")

		// bitwise K must be an integer (op_bitwiseK: i2 = ivalue(KC)).
		k2 := []value.Value{value.Float(1.5)}
		p2 := execProtoK(4, k2,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 5),
			bytecode.NewABC(bytecode.OpBandk, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, 1, "constant index 0 is not an integer")
	})

	t.Run("non-number register operand of a K form falls to trybinTM", func(t *testing.T) {
		// op_arithK: R[B] not a number -> the fast path fails WITHOUT
		// advancing, so execution falls through to the paired MMBINK (the
		// compiler always emits it — lcode.c finishbinexpval), whose
		// trybinassocTM -> trybinTM(RA, KC, ...) runs. Table with no
		// __add: opinterror blames the table (NEWTABLE writes carry no
		// name — basicgetobjname has no case -> no suffix).
		p := execProtoK(4, []value.Value{value.Int(1)},
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpAddk, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpMmBinK, 0, 0, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("SHRI on non-integral float reaches the paired MMBINI", func(t *testing.T) {
		// "x >> 1" compiles to SHRI sC=1 + MMBINI sB=1 k=0 (lcode.c
		// codebini/OPR_SHR). 2.5 fails tointegerns -> MMBINI -> trybiniTM
		// -> trybinTM(2.5, 1, TM_SHR) -> bitwise list -> both numbers ->
		// tointerror -> p1 not convertible -> blame p1 (float K -> bare).
		k := []value.Value{value.Float(2.5)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpShri, 2, 0, encSC(1), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsShr, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: number has no integer representation")
	})
}

// TestExecUnaryNotLen covers UNM/BNOT/NOT/LEN (lvm.c:1548-1600, objlen
// lvm.c:698-724).
func TestExecUnaryNotLen(t *testing.T) {
	t.Run("unm int wraps and float flips sign", func(t *testing.T) {
		// intop(-, 0, ib) (lvm.c:1552-1555): MinInt unmapped is itself
		// (two's-complement wrap); luai_numunm: float sign flip.
		k := []value.Value{value.Int(math.MinInt64), value.Float(2.5)}
		p := execProtoK(5, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),     // R0 := MinInt
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0), // R1 := -MinInt
			bytecode.NewABx(bytecode.OpLoadk, 2, 1),     // R2 := 2.5
			bytecode.NewABC(bytecode.OpUnm, 3, 2, 0, 0), // R3 := -2.5
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, math.MinInt64) // R1 landed on the func slot
		wantFloat(t, L, baseOf(idx)+3, -2.5)
	})

	t.Run("unm of integral float stays float", func(t *testing.T) {
		// tonumberns(2.0) succeeds -> luai_numunm -> Float(-2.0), not int.
		k := []value.Value{value.Float(2.0)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantFloat(t, L, idx, -2.0)
	})

	t.Run("unm minus-zero keeps the sign bit", func(t *testing.T) {
		k := []value.Value{value.Float(0.0)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		v := L.Get(idx)
		if v.Kind() != value.KindFloat || !math.Signbit(v.Float()) {
			t.Errorf("unm(0.0) = %v, want -0.0 (signbit set)", v)
		}
	})

	t.Run("bnot integral float yields int", func(t *testing.T) {
		// BNOT: tointegerns(2.0) ok -> intop(^, ~0, 2) = -3 (INT, probe).
		k := []value.Value{value.Float(2.0)}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpBnot, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, -3)
	})

	t.Run("not truth table", func(t *testing.T) {
		// NOT (lvm.c:1574-1582): l_isfalse(RB) -> true else false. Only
		// nil and false are falsy; 0 and "" are truthy.
		p := execProtoK(8, []value.Value{value.Str("s")},
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 0),        // R0 := 0 (truthy)
			bytecode.NewABC(bytecode.OpNot, 1, 0, 0, 0),     // R1 := false
			bytecode.NewABC(bytecode.OpLoadnil, 2, 0, 0, 0), // R2 := nil
			bytecode.NewABC(bytecode.OpNot, 3, 2, 0, 0),     // R3 := true
			bytecode.NewABC(bytecode.OpLoadfalse, 4, 0, 0, 0),
			bytecode.NewABC(bytecode.OpNot, 5, 4, 0, 0), // R5 := true
			bytecode.NewABx(bytecode.OpLoadk, 6, 0),     // R6 := "s"
			bytecode.NewABC(bytecode.OpNot, 7, 6, 0, 0), // R7 := false
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		base := baseOf(idx)
		wantBoolVal(t, L, base+1, false) // not 0
		wantBoolVal(t, L, base+3, true)  // not nil
		wantBoolVal(t, L, base+5, true)  // not false
		wantBoolVal(t, L, base+7, false) // not "s"
	})

	t.Run("len string counts bytes", func(t *testing.T) {
		// luaV_objlen string case (lvm.c:712-714): byte length (probe:
		// #"héllo" == 6 — UTF-8 lead bytes count).
		k := []value.Value{value.Str("héllo"), value.Str("")}
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 0),
			bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 6)

		p2 := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 1),
			bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L2 := runtime.NewState()
		idx2 := runExec(t, L2, p2, nil, 1)
		wantInt(t, L2, idx2, 0)
	})

	t.Run("len table uses luaH_getn", func(t *testing.T) {
		// Empty table -> 0; after inserting a string key the border stays
		// 0 (hash part), integer keys extend it.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpNewtable, 0, 0, 0, 0),
			bytecode.NewAx(bytecode.OpExtraarg, 0),
			bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 0)
		// The table itself lives in R0 (RETURN 1 2 moved only the length to
		// the func slot); read it from the frame window.
		tbl := wantTable(t, L, baseOf(idx))
		if err := tbl.Set(value.Int(1), value.Int(10)); err != nil {
			t.Fatal(err)
		}
		if err := tbl.Set(value.Int(2), value.Int(20)); err != nil {
			t.Fatal(err)
		}
		if got := tbl.Len(); got != 2 {
			t.Errorf("table Len after integer inserts = %d, want 2", got)
		}
	})

	t.Run("len of non-lengthable types", func(t *testing.T) {
		// objlen default (lvm.c:716-721): gettmbyobj TM_LEN -> notm ->
		// typeerror "get length of" (probe-verified bare messages; LOADI
		// trace has no basicgetobjname case -> no suffix).
		for _, c := range []struct {
			name string
			load bytecode.Instruction // puts the offending value into R0
			want string
		}{
			{"number", bytecode.NewAsBx(bytecode.OpLoadi, 0, 5), "[string \"\"]:-1: attempt to get length of a number value"},
			{"boolean", bytecode.NewABC(bytecode.OpLoadtrue, 0, 0, 0, 0), "[string \"\"]:-1: attempt to get length of a boolean value"},
			{"nil", bytecode.NewABC(bytecode.OpLoadnil, 0, 0, 0, 0), "[string \"\"]:-1: attempt to get length of a nil value"},
		} {
			t.Run(c.name, func(t *testing.T) {
				p := execProtoK(4, nil,
					c.load,
					bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
					bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
				)
				L := runtime.NewState()
				err := runExecErr(t, L, p, nil, 1)
				wantLuaErr(t, err, c.want)
			})
		}
	})

	t.Run("len with __len executes it (objlen, lvm.c:704-706)", func(t *testing.T) {
		// VM-007: the found __len runs through callTMres(tm, rb, rb, ra) —
		// the SAME object passed twice (probe p06) — under a savestate
		// (the official OP_LEN Protect site, lvm.c:1583-1596).
		var p1, p2 value.Value
		tblVal, tbl := newTable()
		setMTFn(t, tbl, "__len", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func // the metamethod's arguments sit above it
			p1, p2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Int(99))
			return 1, nil
		})
		// R0 preloaded with the metamethod-carrying table, LEN R1 R0.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := pushClosureWith(t, L, p, nil)
		L.Set(baseOf(idx), tblVal)
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 99) // the single result lands at the function slot
		if p1.Kind() != value.KindTable || p2.Kind() != value.KindTable ||
			p1.Object() != tblVal.Object() || p2.Object() != tblVal.Object() {
			t.Errorf("__len received (%v, %v), want the same table twice (probe p06)",
				p1.Kind(), p2.Kind())
		}
	})

	t.Run("len of a function", func(t *testing.T) {
		// functions have no TM_LEN in Phase 4 (the string/function default
		// metatables of the official stdlib are Phase 8).
		fn := fnValue(func(L *runtime.State) (int, error) { return 0, nil })
		var k []value.Value
		p := execProtoK(4, k,
			loadK(&k, 0, fn),
			bytecode.NewABC(bytecode.OpLen, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to get length of a function value")
	})
}

// TestExecMmBinFamily covers the metamethod fallback instructions (lvm.c:
// 1518-1547): the paired-instruction lookup, the result register RA(pi),
// the trybinTM/trybiniTM/trybinassocTM dispatch and the golua54 boundary
// checks the official release build leaves unchecked.
func TestExecMmBinFamily(t *testing.T) {
	// mtTableWith loads a table value carrying __add into a register slot
	// (preloaded: NEWTABLE cannot attach metatables — Phase 5 CLOSURE/
	// setmetatable territory).
	preloadTable := func(t *testing.T, withMT bool) value.Value {
		t.Helper()
		tblVal, tbl := newTable()
		if withMT {
			setMTFn(t, tbl, "__add", func(L *runtime.State) (int, error) {
				L.Push(value.Int(99))
				return 1, nil
			})
		}
		return tblVal
	}

	// runMm assembles the MMBIN observation harness: ADD R2 = R0 + R1 (the
	// fast path fails when an operand is a table), the MMBIN* instruction mm
	// (p1 = R0, p2 = R1, result = RA(pi) = R2), then RETURN R2. It returns
	// the state, the function slot (the single result lands there after
	// poscall) and the execution error.
	runMm := func(t *testing.T, left, right value.Value, mm bytecode.Instruction, fsize int) (*runtime.State, int, error) {
		t.Helper()
		p := execProtoK(fsize, nil,
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0), // fast path fails below
			mm,
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := pushClosureWith(t, L, p, nil)
		L.Set(baseOf(idx), left)
		L.Set(baseOf(idx)+1, right)
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return L, idx, Execute(L, ci)
	}

	t.Run("MMBIN executes the found metamethod (trybinTM, ltm.c:148-164)", func(t *testing.T) {
		// callbinTM (ltm.c:137-145): gettmbyobj(p1) first; notm -> p2. The
		// found metamethod is invoked with the RAW operands (probe p01:
		// 7 + seen -> TM(7, seen)) and its single result lands in RA(pi).
		var gotP1, gotP2 value.Value
		mmVal, mmTbl := newTable()
		setMTFn(t, mmTbl, "__add", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func // the metamethod's arguments sit above it
			gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Int(99))
			return 1, nil
		})
		L, idx, err := runMm(t, mmVal, value.Int(1),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), 4)
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 99)
		if gotP1.Kind() != value.KindTable || gotP1.Object() != mmVal.Object() {
			t.Errorf("__add p1 = %v (%v), want the table", gotP1, gotP1.Kind())
		}
		if !gotP2.IsNumber() || gotP2.Int() != 1 {
			t.Errorf("__add p2 = %v (%v), want int 1", gotP2, gotP2.Kind())
		}
		// savestate discipline: the transient f/p1/p2 slots sat ABOVE the
		// frame window — the operand registers survive the TM call intact.
		if v := L.Get(baseOf(idx)); v.Kind() != value.KindTable {
			t.Errorf("R0 after the TM call = %v (%v), want the table intact", v, v.Kind())
		}
		if v := L.Get(baseOf(idx) + 1); !v.IsNumber() || v.Int() != 1 {
			t.Errorf("R1 after the TM call = %v, want int 1 intact", v)
		}

		// __add on p2 only: still found (second lookup) and executed.
		L2, idx2, err2 := runMm(t, preloadTable(t, false), preloadTable(t, true),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), 4)
		if err2 != nil {
			t.Fatalf("Execute: %v", err2)
		}
		wantInt(t, L2, idx2, 99)

		// both plain: notm -> opinterror -> "arithmetic on a table value"
		// (p1 blamed; NEWTABLE-less preloaded register -> no suffix).
		_, _, err3 := runMm(t, preloadTable(t, false), preloadTable(t, false),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), 4)
		wantLuaErr(t, err3, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("MMBIN fast path success skips the fallback", func(t *testing.T) {
		// int+int succeeds in the fast path (pc++ skips MMBIN); executing
		// MMBIN anyway would raise opinterror on numbers — the silent skip
		// is the observable contract (lvm.c:905-928 op_arithI/op_arith).
		p := execProtoK(4, nil,
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 2),
			bytecode.NewAsBx(bytecode.OpLoadi, 1, 3),
			bytecode.NewABC(bytecode.OpAdd, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0), // must NOT execute
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := runExec(t, L, p, nil, 1)
		wantInt(t, L, idx, 5)
	})

	t.Run("MMBIN boundaries", func(t *testing.T) {
		// pi = *(pc-2) (lvm.c:1520): at pc 0 there is no predecessor.
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantIllegal(t, err, 0, "MMBIN requires the paired arithmetic instruction")

		// paired instruction must be an arithmetic opcode (lvm.c:1524
		// lua_assert(OP_ADD <= pi <= OP_SHR)).
		p2 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpMove, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L2 := runtime.NewState()
		err2 := runExecErr(t, L2, p2, nil, 1)
		wantIllegal(t, err2, 1, "OP_MOVE is not an arithmetic opcode")

		// left operand register out of window (tables force the fast path
		// to fail so MMBIN actually runs).
		_, _, err3 := runMm(t, preloadTable(t, false), value.Int(1),
			bytecode.NewABC(bytecode.OpMmBin, 0, 9, tmsAdd, 0), 4)
		wantIllegal(t, err3, 1, "register B=9 outside frame window [0,4)")

		// right operand (result comes from RA(pi), checked by the paired
		// arithmetic instruction itself); event out of TMS range.
		_, _, err4 := runMm(t, preloadTable(t, false), value.Int(1),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, 25, 0), 4)
		wantIllegal(t, err4, 1, "metamethod event 25 outside [0,25]")
	})

	t.Run("MMBINI immediate form", func(t *testing.T) {
		// MMBINI (lvm.c:1528-1537): A = left-operand register, sB =
		// immediate, k = flip, C = event; result = RA(pi). The official
		// asserts nothing about pi's opcode here (unlike MMBIN). The
		// recording metamethod pins the operand order both ways.
		var gotP1, gotP2 value.Value
		tblVal, tbl := newTable()
		setMTFn(t, tbl, "__add", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Int(99))
			return 1, nil
		})
		runMmi := func(t *testing.T, kbit int) (*runtime.State, int, error) {
			t.Helper()
			p := execProtoK(4, nil,
				bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(1), 0), // fast path fails (table)
				bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(1), tmsAdd, kbit),
				bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
			)
			L := runtime.NewState()
			idx := pushClosureWith(t, L, p, nil)
			L.Set(baseOf(idx), tblVal)
			L.Set(baseOf(idx)+1, value.Int(1))
			ci, err := PrecallLua(L, idx, 1)
			if err != nil {
				t.Fatal(err)
			}
			return L, idx, Execute(L, ci)
		}
		// k=0: trybiniTM keeps the order — the TM receives (table, im).
		L, idx, err := runMmi(t, 0)
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, 99)
		if gotP1.Kind() != value.KindTable || gotP1.Object() != tblVal.Object() {
			t.Errorf("flip=0: __add p1 = %v (%v), want the table", gotP1, gotP1.Kind())
		}
		if !gotP2.IsNumber() || gotP2.Int() != 1 {
			t.Errorf("flip=0: __add p2 = %v (%v), want int 1", gotP2, gotP2.Kind())
		}

		// flip=1 (the "1 + x" commuted form, lcode.c codecommutative):
		// trybiniTM (ltm.c:184-189) swaps the operands — the TM now
		// receives (im, table); the observable order pins the swap.
		L2, idx2, err2 := runMmi(t, 1)
		if err2 != nil {
			t.Fatalf("Execute: %v", err2)
		}
		wantInt(t, L2, idx2, 99)
		if !gotP1.IsNumber() || gotP1.Int() != 1 {
			t.Errorf("flip=1: __add p1 = %v (%v), want int 1", gotP1, gotP1.Kind())
		}
		if gotP2.Kind() != value.KindTable || gotP2.Object() != tblVal.Object() {
			t.Errorf("flip=1: __add p2 = %v (%v), want the table", gotP2, gotP2.Kind())
		}

		// sB decoding: the immediate must come out biased (GETARG_sB,
		// lopcodes.h:129). A wrong decode would still find __add on the
		// table, so pin it through the no-TM error path instead: table +
		// immediate with no metamethod -> opinterror blames the table.
		plain := preloadTable(t, false)
		p3 := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpAddi, 2, 0, encSC(-7), 0),
			bytecode.NewABC(bytecode.OpMmBinI, 0, encSB(-7), tmsAdd, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L3 := runtime.NewState()
		idx3 := pushClosureWith(t, L3, p3, nil)
		L3.Set(baseOf(idx3), plain)
		ci3, err := PrecallLua(L3, idx3, 1)
		if err != nil {
			t.Fatal(err)
		}
		err = Execute(L3, ci3)
		wantLuaErr(t, err, "[string \"\"]:-1: attempt to perform arithmetic on a table value")
	})

	t.Run("MMBIN K form", func(t *testing.T) {
		// MMBINK (lvm.c:1538-1547): B = raw K index (KB(i)), immediate is
		// the K TValue itself; pairs with the K-form bitwise ops in
		// compiler output (codebitwise -> codebinK).
		k := []value.Value{value.Int(3), value.Float(2.5), value.Int(1)}
		// 2.5 & 3: BANDK fails tointegerns(2.5) -> MMBINK -> trybinTM
		// (2.5, K=3, TM_BAND) -> both numbers -> tointerror -> p1 not
		// convertible -> blame p1 (float register, LOADK float -> bare).
		p := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 1), // R0 := 2.5
			bytecode.NewABC(bytecode.OpBandk, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpMmBinK, 0, 0, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L := runtime.NewState()
		err := runExecErr(t, L, p, nil, 1)
		wantLuaErr(t, err, "[string \"\"]:-1: number has no integer representation")

		// table & K[0]: trybinTM(table, K, TM_BAND) with __band on the
		// table -> executed (VM-007): the TM receives (table, immediate)
		// and the single result lands in RA(pi) = R2.
		var gotP1, gotP2 value.Value
		tblVal, tbl := newTable()
		setMTFn(t, tbl, "__band", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			gotP1, gotP2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Int(7))
			return 1, nil
		})
		p2 := execProtoK(4, k,
			bytecode.NewABC(bytecode.OpBandk, 2, 0, 0, 0), // R0 must be a table: preload
			bytecode.NewABC(bytecode.OpMmBinK, 0, 0, tmsBand, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 2, 0, 0),
		)
		L2 := runtime.NewState()
		idx2 := pushClosureWith(t, L2, p2, nil)
		L2.Set(baseOf(idx2), tblVal)
		ci2, err := PrecallLua(L2, idx2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L2, ci2); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L2, idx2, 7)
		if gotP1.Kind() != value.KindTable || gotP1.Object() != tblVal.Object() {
			t.Errorf("__band p1 = %v (%v), want the table", gotP1, gotP1.Kind())
		}
		if !gotP2.IsNumber() || gotP2.Int() != 3 {
			t.Errorf("__band p2 = %v (%v), want int 3 (K[0])", gotP2, gotP2.Kind())
		}

		// K index out of range.
		p3 := execProtoK(4, k,
			bytecode.NewABx(bytecode.OpLoadk, 0, 1),
			bytecode.NewABC(bytecode.OpBandk, 2, 0, 9, 0),
			bytecode.NewABC(bytecode.OpReturn, 0, 2, 0, 0),
		)
		L3 := runtime.NewState()
		err3 := runExecErr(t, L3, p3, nil, 1)
		wantIllegal(t, err3, 1, "constant index 9 outside constant pool [0,3)")
	})

	t.Run("unm with __unm executes it (lvm.c:1548-1562)", func(t *testing.T) {
		// UNM: non-number -> trybinTM(rb, rb, ra, TM_UNM) — the SAME object
		// passed twice (probe p02: unm:true/bnot:true).
		var p1, p2 value.Value
		tblVal, tbl := newTable()
		setMTFn(t, tbl, "__unm", func(L *runtime.State) (int, error) {
			fIdx := L.Ci().Func
			p1, p2 = L.Get(fIdx+1), L.Get(fIdx+2)
			L.Push(value.Int(-1))
			return 1, nil
		})
		p := execProtoK(4, nil,
			bytecode.NewABC(bytecode.OpUnm, 1, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn, 1, 2, 0, 0),
		)
		L := runtime.NewState()
		idx := pushClosureWith(t, L, p, nil)
		L.Set(baseOf(idx), tblVal)
		ci, err := PrecallLua(L, idx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := Execute(L, ci); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		wantInt(t, L, idx, -1)
		if p1.Kind() != value.KindTable || p2.Kind() != value.KindTable ||
			p1.Object() != tblVal.Object() || p2.Object() != tblVal.Object() {
			t.Errorf("__unm received (%v, %v), want the same table twice (probe p02)",
				p1.Kind(), p2.Kind())
		}
	})
}
