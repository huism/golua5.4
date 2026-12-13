package bytecode

import "testing"

// officialOpNames is the enum order extracted from the official
// lopcodes.h (typedef enum block, entries 0..82) — the spec record the
// Go tables must match exactly (opcode values are observable: they are
// what the disassembler prints and what chunk serialization carries).
var officialOpNames = [...]string{
	"OP_MOVE", "OP_LOADI", "OP_LOADF", "OP_LOADK", "OP_LOADKX",
	"OP_LOADFALSE", "OP_LFALSESKIP", "OP_LOADTRUE", "OP_LOADNIL",
	"OP_GETUPVAL", "OP_SETUPVAL", "OP_GETTABUP", "OP_GETTABLE",
	"OP_GETI", "OP_GETFIELD", "OP_SETTABUP", "OP_SETTABLE", "OP_SETI",
	"OP_SETFIELD", "OP_NEWTABLE", "OP_SELF", "OP_ADDI", "OP_ADDK",
	"OP_SUBK", "OP_MULK", "OP_MODK", "OP_POWK", "OP_DIVK", "OP_IDIVK",
	"OP_BANDK", "OP_BORK", "OP_BXORK", "OP_SHRI", "OP_SHLI", "OP_ADD",
	"OP_SUB", "OP_MUL", "OP_MOD", "OP_POW", "OP_DIV", "OP_IDIV",
	"OP_BAND", "OP_BOR", "OP_BXOR", "OP_SHL", "OP_SHR", "OP_MMBIN",
	"OP_MMBINI", "OP_MMBINK", "OP_UNM", "OP_BNOT", "OP_NOT", "OP_LEN",
	"OP_CONCAT", "OP_CLOSE", "OP_TBC", "OP_JMP", "OP_EQ", "OP_LT",
	"OP_LE", "OP_EQK", "OP_EQI", "OP_LTI", "OP_LEI", "OP_GTI",
	"OP_GEI", "OP_TEST", "OP_TESTSET", "OP_CALL", "OP_TAILCALL",
	"OP_RETURN", "OP_RETURN0", "OP_RETURN1", "OP_FORLOOP", "OP_FORPREP",
	"OP_TFORPREP", "OP_TFORCALL", "OP_TFORLOOP", "OP_SETLIST",
	"OP_CLOSURE", "OP_VARARG", "OP_VARARGPREP", "OP_EXTRAARG",
}

func TestOpcodeEnumOrder(t *testing.T) {
	if NumOpcodes != len(officialOpNames) {
		t.Fatalf("NumOpcodes = %d, want %d (official NUM_OPCODES)", NumOpcodes, len(officialOpNames))
	}
	for i, want := range officialOpNames {
		if got := OpCode(i).Name(); got != want {
			t.Errorf("opcode %d: name = %q, want %q", i, got, want)
		}
		if got := OpCode(i).String(); got != want {
			t.Errorf("opcode %d: String = %q, want %q", i, got, want)
		}
	}
}

func TestOpModeTable(t *testing.T) {
	// The non-iABC entries of the official luaP_opmodes table
	// (lopcodes.c:18), extracted entry-by-entry: LOADK and LOADKX are
	// iABx (LOADKX carries Bx = 0 and reads the Ax of the following
	// OP_EXTRAARG — lvm.c:1213-1219), LOADI/LOADF are iAsBx, JMP is
	// isJ, the for/TFOR loop ops and CLOSURE are iABx, EXTRAARG is iAx.
	nonABC := map[OpCode]OpMode{
		OpLoadi:    ModeASBx,
		OpLoadf:    ModeASBx,
		OpLoadk:    ModeABx,
		OpLoadkx:   ModeABx,
		OpJmp:      ModeSJ,
		OpForloop:  ModeABx,
		OpForprep:  ModeABx,
		OpTforprep: ModeABx,
		OpTforloop: ModeABx,
		OpClosure:  ModeABx,
		OpExtraarg: ModeAx,
	}
	counts := map[OpMode]int{}
	for op := OpCode(0); int(op) < NumOpcodes; op++ {
		want := ModeABC
		if m, ok := nonABC[op]; ok {
			want = m
		}
		if got := op.Mode(); got != want {
			t.Errorf("%s: mode = %d, want %d", op.Name(), got, want)
		}
		counts[want]++
	}
	// Official distribution: 72 iABC + 7 iABx + 2 iAsBx + 1 iAx + 1 isJ.
	wantCounts := map[OpMode]int{ModeABC: 72, ModeABx: 7, ModeASBx: 2, ModeAx: 1, ModeSJ: 1}
	for m, want := range wantCounts {
		if counts[m] != want {
			t.Errorf("mode %d count = %d, want %d", m, counts[m], want)
		}
	}
}

func TestCondJumpOps(t *testing.T) {
	// The official luaP_opmodes 'T' flag set (k = jump inversion).
	want := []OpCode{
		OpEq, OpLt, OpLe, OpEqk, OpEqi, OpLti, OpLei, OpGti, OpGei,
		OpTest, OpTestset,
	}
	for _, op := range want {
		if !op.IsCondJump() {
			t.Errorf("%s: IsCondJump = false, want true", op.Name())
		}
	}
	for op := OpCode(0); int(op) < NumOpcodes; op++ {
		inWant := false
		for _, w := range want {
			if op == w {
				inWant = true
				break
			}
		}
		if op.IsCondJump() != inWant {
			t.Errorf("%s: IsCondJump = %v, want %v", op.Name(), op.IsCondJump(), inWant)
		}
	}
	if OpCode(NumOpcodes).IsCondJump() || OpCode(255).IsCondJump() {
		t.Error("out-of-range opcode must not report cond-jump")
	}
}

// TestAModeMMFlags pins the official luaP_opmodes 'A' (testAMode) and 'MM'
// (testMMMode) flags for all 83 entries. Golden discipline: the expected
// sets were transcribed by hand from the official table (lopcodes.c:18-103,
// field order "MM OT IT T A mode") — the A=0 entries are exactly the
// opcodes that do not write a Lua value into R[A] (SET* write through the
// indexed object; comparisons/RETURN/JMP read or ignore A; the MMBIN
// family, CLOSE/TBC, SETUPVAL, TFORPREP/TFORCALL, SETLIST and EXTRAARG
// belong to it). MM=1 only for the metamethod fallback family.
func TestAModeMMFlags(t *testing.T) {
	noA := []OpCode{
		OpSetupval,
		OpSettabup, OpSettable, OpSeti, OpSetfield,
		OpMmBin, OpMmBinI, OpMmBinK,
		OpClose, OpTbc, OpJmp,
		OpEq, OpLt, OpLe, OpEqk, OpEqi,
		OpLti, OpLei, OpGti, OpGei, OpTest,
		OpReturn, OpReturn0, OpReturn1,
		OpTforprep, OpTforcall, OpSetlist, OpExtraarg,
	}
	mm := []OpCode{OpMmBin, OpMmBinI, OpMmBinK}
	inSet := func(set []OpCode, op OpCode) bool {
		for _, s := range set {
			if op == s {
				return true
			}
		}
		return false
	}
	if len(noA) != 28 || len(mm) != 3 {
		t.Fatalf("hand-transcribed sets look wrong: len(noA)=%d len(mm)=%d", len(noA), len(mm))
	}
	for op := OpCode(0); int(op) < NumOpcodes; op++ {
		if got := op.ModifiesA(); got != !inSet(noA, op) {
			t.Errorf("%s: ModifiesA = %v, want %v", op.Name(), got, !inSet(noA, op))
		}
		if got := op.IsMMFallback(); got != inSet(mm, op) {
			t.Errorf("%s: IsMMFallback = %v, want %v", op.Name(), got, inSet(mm, op))
		}
	}
	// Out-of-range opcodes: lenient false (findsetreg scans malformed
	// protos' unreachable words; the official UB there is not mirrored).
	if OpCode(NumOpcodes).ModifiesA() || OpCode(255).ModifiesA() ||
		OpCode(NumOpcodes).IsMMFallback() || OpCode(255).IsMMFallback() {
		t.Error("out-of-range opcode must not report A/MM flags")
	}
	// Semantic spot checks (why the flags read as they do):
	//   SETLIST A=0 — writes table[R[A]][C+i], never R[A] itself (lvm.c:1846)
	//   VARARGPREP A=1 — official table marks it (lopcodes.c:101), even
	//     though the register shift happens through the CallInfo geometry
	//   RETURN1 A=0 — reads R[A] as the result, writes nothing (lvm.c:1758)
	//   TESTSET A=1 — writes R[A] on the taken path (lvm.c:1676)
	for _, tc := range []struct {
		op        OpCode
		modifiesA bool
	}{{OpSetlist, false}, {OpVarargprep, true}, {OpReturn1, false}, {OpTestset, true}} {
		if tc.op.ModifiesA() != tc.modifiesA {
			t.Errorf("%s: ModifiesA = %v, want %v", tc.op.Name(), tc.op.ModifiesA(), tc.modifiesA)
		}
	}
}

func TestInvalidOpCodePanics(t *testing.T) {
	for _, bad := range []OpCode{OpCode(NumOpcodes), 100, 255} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("OpCode(%d).Name() did not panic", bad)
				}
			}()
			_ = bad.Name()
		}()
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("OpCode(%d).Mode() did not panic", bad)
				}
			}()
			_ = bad.Mode()
		}()
	}
}

func TestOpModeValues(t *testing.T) {
	// The OpMode values match the official enum (lopcodes.h:32).
	if ModeABC != 0 || ModeABx != 1 || ModeASBx != 2 || ModeAx != 3 || ModeSJ != 4 {
		t.Errorf("OpMode values = %d/%d/%d/%d/%d, want 0/1/2/3/4",
			ModeABC, ModeABx, ModeASBx, ModeAx, ModeSJ)
	}
}
