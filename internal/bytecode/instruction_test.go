package bytecode

import "testing"

func TestFieldLayoutConstants(t *testing.T) {
	// Official lopcodes.h:35-101 values.
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"PosOp", PosOp, 0}, {"SizeOp", SizeOp, 7},
		{"PosA", PosA, 7}, {"SizeA", SizeA, 8},
		{"PosK", PosK, 15}, {"SizeB", SizeB, 8}, {"PosB", PosB, 16},
		{"SizeC", SizeC, 8}, {"PosC", PosC, 24},
		{"SizeBx", SizeBx, 17}, {"PosBx", PosBx, 15},
		{"SizeAx", SizeAx, 25}, {"PosAx", PosAx, 7},
		{"SizeSJ", SizeSJ, 25}, {"PosSJ", PosSJ, 7},
		{"MaxArgA", MaxArgA, 255}, {"MaxArgB", MaxArgB, 255}, {"MaxArgC", MaxArgC, 255},
		// The official offsets are MAXARG>>1 with floor: 131071>>1 =
		// 65535, 33554431>>1 = 16777215, 255>>1 = 127.
		{"MaxArgBx", MaxArgBx, 131071}, {"OffsetSBx", OffsetSBx, 65535},
		{"MaxArgAx", MaxArgAx, 33554431}, {"MaxArgSJ", MaxArgSJ, 33554431},
		{"OffsetSJ", OffsetSJ, 16777215}, {"OffsetSC", OffsetSC, 127},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}

func TestRoundTripABC(t *testing.T) {
	// Boundary combinations of the three 8-bit fields and the k flag.
	for _, a := range []int{0, 1, 128, 255} {
		for _, b := range []int{0, 1, 128, 255} {
			for _, c := range []int{0, 1, 128, 255} {
				for _, k := range []int{0, 1} {
					i := NewABC(OpTestset, a, b, c, k)
					if got := i.A(); got != a {
						t.Errorf("NewABC(a=%d).A() = %d", a, got)
					}
					if got := i.B(); got != b {
						t.Errorf("NewABC(b=%d).B() = %d", b, got)
					}
					if got := i.C(); got != c {
						t.Errorf("NewABC(c=%d).C() = %d", c, got)
					}
					if got := i.K(); got != k {
						t.Errorf("NewABC(k=%d).K() = %d", k, got)
					}
					if got := i.Opcode(); got != OpTestset {
						t.Errorf("Opcode = %v, want OP_TESTSET", got)
					}
				}
			}
		}
	}
}

func TestRoundTripABx(t *testing.T) {
	for _, bx := range []int{0, 1, 65536, 131070, 131071} {
		i := NewABx(OpLoadk, 200, bx)
		if got := i.Bx(); got != bx {
			t.Errorf("Bx round-trip: got %d, want %d", got, bx)
		}
		if got := i.A(); got != 200 {
			t.Errorf("A round-trip with Bx: got %d, want 200", got)
		}
		if got := i.Opcode(); got != OpLoadk {
			t.Errorf("Opcode = %v, want OP_LOADK", got)
		}
	}
}

func TestAsBxBias(t *testing.T) {
	// The signed sBx field is stored biased by OffsetSBx (official
	// SETARG_sBx / codeAsBx).
	cases := []int{-OffsetSBx, -1, 0, 1, 65535, MaxArgBx - OffsetSBx}
	for _, sbx := range cases {
		i := NewAsBx(OpLoadi, 7, sbx)
		if got := i.SBx(); got != sbx {
			t.Errorf("sBx round-trip: got %d, want %d", got, sbx)
		}
		if got := i.Bx(); got != sbx+OffsetSBx {
			t.Errorf("raw Bx for sBx=%d: got %d, want %d", sbx, got, sbx+OffsetSBx)
		}
		if got := i.A(); got != 7 {
			t.Errorf("A corrupted by sBx bias: got %d, want 7", got)
		}
		if got := i.Opcode(); got != OpLoadi {
			t.Errorf("Opcode = %v, want OP_LOADI", got)
		}
	}
	// Official golden: LOADI R7, -1 stores raw Bx = -1 + 65535 = 65534.
	i := NewAsBx(OpLoadi, 7, -1)
	if uint32(i) != (uint32(OpLoadi)<<PosOp)|(7<<PosA)|(65534<<PosBx) {
		t.Errorf("raw word = %#x, want %#x", uint32(i),
			(uint32(OpLoadi)<<PosOp)|(7<<PosA)|(65534<<PosBx))
	}
}

func TestSJBias(t *testing.T) {
	// The signed sJ field is stored biased by OffsetSJ (official
	// SETARG_sJ / codesJ); k is fixed at 0 (luaK_jump passes k = 0).
	cases := []int{-OffsetSJ, -1, 0, 1, MaxArgSJ - OffsetSJ}
	for _, sj := range cases {
		i := NewSJ(OpJmp, sj)
		if got := i.SJ(); got != sj {
			t.Errorf("sJ round-trip: got %d, want %d", got, sj)
		}
		// No k-bit check here: the k flag is an iABC concept (the
		// official GETARG_k asserts iABC mode); in isJ instructions
		// bit 15 is part of the 25-bit sJ field, and luaK_jump always
		// passes k = 0 (lcode.c:200-202).
		if got := i.Opcode(); got != OpJmp {
			t.Errorf("Opcode = %v, want OP_JMP", got)
		}
	}
}

func TestSignedBAndC(t *testing.T) {
	// GETARG_sB/GETARG_sC = sC2int(field): offset 127 = MAXARG_C>>1
	// (lopcodes.h:129/133, 96); range [-127, 128].
	cases := []struct {
		raw  int
		want int
	}{
		{0, -127}, {1, -126}, {127, 0}, {128, 1}, {255, 128},
	}
	for _, c := range cases {
		i := NewABC(OpEqi, 3, c.raw, c.raw, 0)
		if got := i.SB(); got != c.want {
			t.Errorf("SB(raw=%d) = %d, want %d", c.raw, got, c.want)
		}
		if got := i.SC(); got != c.want {
			t.Errorf("SC(raw=%d) = %d, want %d", c.raw, got, c.want)
		}
		// Unsigned accessors see the raw field.
		if i.B() != c.raw || i.C() != c.raw {
			t.Errorf("unsigned B/C corrupted for raw=%d", c.raw)
		}
	}
}

func TestConstructorMasking(t *testing.T) {
	// Out-of-range arguments are masked to field width (the official
	// release build truncates by shift; debug builds assert). Fields
	// must not bleed into neighbors.
	i := NewABC(OpMove, 300, 300, 300, 2)
	if i.A() != 300&MaxArgA || i.B() != 300&MaxArgB || i.C() != 300&MaxArgC || i.K() != 0 {
		t.Errorf("masked ABC round-trip failed: %+v (A=%d B=%d C=%d K=%d)", i, i.A(), i.B(), i.C(), i.K())
	}
	j := NewABx(OpLoadk, 0, 1<<17) // one past MaxArgBx wraps to 0
	if j.Bx() != 0 {
		t.Errorf("Bx masking: got %d, want 0", j.Bx())
	}
	k := NewAx(OpExtraarg, 1<<25)
	if k.Ax() != 0 {
		t.Errorf("Ax masking: got %d, want 0", k.Ax())
	}
}

func TestOpcodeRoundTripAll(t *testing.T) {
	// Every opcode survives the 7-bit field round-trip through its own
	// format's constructor.
	for op := OpCode(0); int(op) < NumOpcodes; op++ {
		var i Instruction
		switch op.Mode() {
		case ModeABC:
			i = NewABC(op, 1, 2, 3, 0)
		case ModeABx:
			i = NewABx(op, 1, 2)
		case ModeASBx:
			i = NewAsBx(op, 1, 2)
		case ModeAx:
			i = NewAx(op, 2)
		case ModeSJ:
			i = NewSJ(op, 2)
		}
		if got := i.Opcode(); got != op {
			t.Errorf("opcode round-trip: %d -> %d", op, got)
		}
	}
}

func TestNoRegConstant(t *testing.T) {
	// The official NO_REG sentinel is MAXARG_A (lopcodes.h:180) — the
	// compiler uses it for "no register"; pin the value here.
	if MaxArgA != 255 {
		t.Errorf("NO_REG basis MaxArgA = %d, want 255", MaxArgA)
	}
}
