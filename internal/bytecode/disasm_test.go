package bytecode

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// The goldens below were derived by reading the official PrintCode /
// PrintHeader / PrintDebug / PrintString / PrintConstant (luac.c) case
// by case and cross-checked byte-for-byte against `luac -l -l` output
// (cat -A) for the d1.lua probe; see docs/specifications/opcodes.md for
// the verification record. The only sanctioned differences are the
// documented %p deviations (host addresses → deterministic identity).

// d1Proto builds the prototype pair the official compiler produces for:
//
//	local x = 1 + 2
//	local function f(a, b)
//	  return a * b - 1
//	end
//	print(f(x, 3))
//
// (verified against luac -l -l; the official constant-folds 1+2 to 3).
func d1Proto() *Proto {
	nested := &Proto{
		SourceName:      "@d1.lua",
		NumParams:       2,
		MaxStacksize:    3,
		Linedefined:     2,
		Lastlinedefined: 4,
		Code: []Instruction{
			NewABC(OpMul, 2, 0, 1, 0),             // R[2] := R[0] * R[1]
			NewABC(OpMmBin, 0, 1, 8, 0),           // __mul fallback
			NewABC(OpAddi, 2, 2, -1+OffsetSC, 0),  // R[2] := R[2] - 1
			NewABC(OpMmBinI, 2, 1+OffsetSC, 7, 0), // __sub fallback
			NewABC(OpReturn1, 2, 0, 0, 0),
			NewABC(OpReturn0, 0, 0, 0, 0),
		},
		LineInfo: []int8{1, 0, 0, 0, 0, 1},
		LocVars: []LocVar{
			{Name: "a", StartPc: 0, EndPc: 6},
			{Name: "b", StartPc: 0, EndPc: 6},
		},
	}
	return &Proto{
		SourceName: "@d1.lua",
		// The official main chunk is a vararg function (lparser.c:955:
		// fs->f->is_vararg = 1) — hence "0+ params" and the VARARGPREP
		// at pc0 in the official listing.
		IsVararg:     1,
		MaxStacksize: 6,
		Code: []Instruction{
			NewABC(OpVarargprep, 0, 0, 0, 0),
			NewAsBx(OpLoadi, 0, 3), // x := 1+2 folded to 3
			NewABx(OpClosure, 1, 0),
			NewABC(OpGettabup, 2, 0, 0, 0), // _ENV "print"
			NewABC(OpMove, 3, 1, 0, 0),
			NewABC(OpMove, 4, 0, 0, 0),
			NewAsBx(OpLoadi, 5, 3),
			NewABC(OpCall, 3, 3, 0, 0),
			NewABC(OpCall, 2, 0, 1, 0),
			NewABC(OpReturn, 2, 1, 1, 0),
		},
		K:        []value.Value{value.Str("print")},
		P:        []*Proto{nested},
		LineInfo: []int8{1, 0, 3, 1, 0, 0, 0, 0, 0, 0},
		LocVars: []LocVar{
			{Name: "x", StartPc: 2, EndPc: 10},
			{Name: "f", StartPc: 3, EndPc: 10},
		},
		Upvalues: []Upvaldesc{{Name: "_ENV", InStack: true, Idx: 0}},
	}
}

func TestDisassembleD1Golden(t *testing.T) {
	want := "\n" +
		"main <d1.lua:0,0> (10 instructions)\n" +
		"0+ params, 6 slots, 1 upvalue, 2 locals, 1 constant, 1 function\n" +
		"\t1\t[1]\tVARARGPREP\t0\n" +
		"\t2\t[1]\tLOADI    \t0 3\n" +
		"\t3\t[4]\tCLOSURE  \t1 0\t; <d1.lua:2,4>\n" +
		"\t4\t[5]\tGETTABUP \t2 0 0\t; _ENV \"print\"\n" +
		"\t5\t[5]\tMOVE     \t3 1\n" +
		"\t6\t[5]\tMOVE     \t4 0\n" +
		"\t7\t[5]\tLOADI    \t5 3\n" +
		"\t8\t[5]\tCALL     \t3 3 0\t; 2 in all out\n" +
		"\t9\t[5]\tCALL     \t2 0 1\t; all in 0 out\n" +
		"\t10\t[5]\tRETURN   \t2 1 1\t; 0 out\n" +
		"constants (1) for <d1.lua:0,0>:\n" +
		"\t0\tS\t\"print\"\n" +
		"locals (2) for <d1.lua:0,0>:\n" +
		"\t0\tx\t3\t11\n" +
		"\t1\tf\t4\t11\n" +
		"upvalues (1) for <d1.lua:0,0>:\n" +
		"\t0\t_ENV\t1\t0\n" +
		"\n" +
		"function <d1.lua:2,4> (6 instructions)\n" +
		"2 params, 3 slots, 0 upvalues, 2 locals, 0 constants, 0 functions\n" +
		"\t1\t[3]\tMUL      \t2 0 1\n" +
		"\t2\t[3]\tMMBIN    \t0 1 8\t; __mul\n" +
		"\t3\t[3]\tADDI     \t2 2 -1\n" +
		"\t4\t[3]\tMMBINI   \t2 1 7 0\t; __sub\n" +
		"\t5\t[3]\tRETURN1  \t2\n" +
		"\t6\t[4]\tRETURN0  \t\n" +
		"constants (0) for <d1.lua:2,4>:\n" +
		"locals (2) for <d1.lua:2,4>:\n" +
		"\t0\ta\t1\t7\n" +
		"\t1\tb\t1\t7\n" +
		"upvalues (0) for <d1.lua:2,4>:\n"
	if got := DisassembleString(d1Proto()); got != want {
		t.Errorf("d1 golden mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// allOpcodeProto builds a proto whose code touches every display branch
// of the official PrintCode switch: one instruction per opcode (83) plus
// the EXTRAARG words the LOADKX/NEWTABLE/SETLIST comments read, plus
// k-flag / boundary duplicates. Comments use the deterministic proto
// identity for CLOSURE (documented %p deviation).
func allOpcodeProto() *Proto {
	nested := &Proto{
		SourceName:      "@nested.lua",
		Linedefined:     10,
		Lastlinedefined: 20,
	}
	p := &Proto{
		SourceName:   "@all.lua",
		NumParams:    1,
		IsVararg:     1,
		MaxStacksize: 70,
		K: []value.Value{
			value.Str("k0"), value.Int(42), value.Float(2.5),
			value.Bool(true), value.Nil(), value.Str("print"),
		},
		P:        []*Proto{nested},
		Upvalues: []Upvaldesc{{Name: "_ENV", InStack: true, Idx: 0}, {Name: "x", Idx: 2}},
		LocVars:  []LocVar{{Name: "v", StartPc: 10, EndPc: 90}},
	}
	code := []Instruction{
		NewABC(OpMove, 1, 2, 0, 0),
		NewAsBx(OpLoadi, 3, -4),
		NewAsBx(OpLoadf, 4, 5),
		NewABx(OpLoadk, 5, 0),
		NewABx(OpLoadkx, 6, 0), // reads EXTRAARG below → K[1] = 42
		NewAx(OpExtraarg, 1),
		NewABC(OpLoadfalse, 7, 0, 0, 0),
		NewABC(OpLfalseSkip, 8, 0, 0, 0),
		NewABC(OpLoadtrue, 9, 0, 0, 0),
		NewABC(OpLoadnil, 10, 4, 0, 0), // "; 5 out"
		NewABC(OpGetupval, 11, 0, 0, 0),
		NewABC(OpSetupval, 12, 1, 0, 0),
		NewABC(OpGettabup, 13, 0, 5, 0),
		NewABC(OpGettable, 14, 1, 2, 0),
		NewABC(OpGeti, 15, 1, 2, 0),
		NewABC(OpGetfield, 16, 1, 1, 0),
		NewABC(OpSettabup, 0, 0, 1, 0),
		NewABC(OpSettabup, 0, 2, 3, 1), // k → third constant in comment
		NewABC(OpSettable, 1, 2, 3, 0),
		NewABC(OpSettable, 4, 2, 3, 1),
		NewABC(OpSeti, 5, 2, 0, 0),
		NewABC(OpSeti, 6, 2, 1, 1),
		NewABC(OpSetfield, 7, 1, 2, 0),
		NewABC(OpSetfield, 8, 1, 2, 1),
		NewABC(OpNewtable, 9, 2, 3, 0), // 3 + 2*256 = 515
		NewAx(OpExtraarg, 2),
		NewABC(OpSelf, 10, 1, 1, 1),
		NewABC(OpAddi, 11, 12, -1+OffsetSC, 0),
		NewABC(OpAddk, 13, 1, 2, 0),
		NewABC(OpSubk, 14, 1, 1, 0),
		NewABC(OpMulk, 15, 1, 2, 0),
		NewABC(OpModk, 16, 1, 2, 0),
		NewABC(OpPowk, 17, 1, 2, 0),
		NewABC(OpDivk, 18, 1, 2, 0),
		NewABC(OpIdivk, 19, 1, 2, 0),
		NewABC(OpBandk, 20, 1, 1, 0),
		NewABC(OpBork, 21, 1, 1, 0),
		NewABC(OpBxork, 22, 1, 1, 0),
		NewABC(OpShri, 23, 24, -2+OffsetSC, 0),
		NewABC(OpShli, 25, 26, 3+OffsetSC, 0),
		NewABC(OpAdd, 27, 28, 29, 0),
		NewABC(OpSub, 27, 28, 29, 0),
		NewABC(OpMul, 27, 28, 29, 0),
		NewABC(OpMod, 27, 28, 29, 0),
		NewABC(OpPow, 27, 28, 29, 0),
		NewABC(OpDiv, 27, 28, 29, 0),
		NewABC(OpIdiv, 27, 28, 29, 0),
		NewABC(OpBand, 27, 28, 29, 0),
		NewABC(OpBor, 27, 28, 29, 0),
		NewABC(OpBxor, 27, 28, 29, 0),
		NewABC(OpShl, 27, 28, 29, 0),
		NewABC(OpShr, 27, 28, 29, 0),
		NewABC(OpMmBin, 30, 31, 8, 0),          // __mul
		NewABC(OpMmBinI, 32, 3+OffsetSC, 7, 0), // __sub
		NewABC(OpMmBinI, 33, 1+OffsetSC, 5, 1), // __eq flip
		NewABC(OpMmBinK, 34, 2, 6, 0),          // __add 2.5
		NewABC(OpMmBinK, 35, 1, 4, 1),          // __len 42 flip
		NewABC(OpUnm, 36, 37, 0, 0),
		NewABC(OpBnot, 36, 37, 0, 0),
		NewABC(OpNot, 36, 37, 0, 0),
		NewABC(OpLen, 36, 37, 0, 0),
		NewABC(OpConcat, 36, 37, 0, 0),
		NewABC(OpClose, 38, 0, 0, 0),
		NewABC(OpTbc, 39, 0, 0, 0),
		NewSJ(OpJmp, -3), // target comment: -3 + 64 + 2 = 63
		NewABC(OpEq, 40, 41, 0, 0),
		NewABC(OpLt, 40, 41, 0, 1),
		NewABC(OpLe, 42, 43, 0, 0),
		NewABC(OpEqk, 44, 1, 0, 0),
		NewABC(OpEqi, 45, -5+OffsetSC, 0, 0),
		NewABC(OpLti, 46, 2+OffsetSC, 0, 1),
		NewABC(OpLei, 47, -1+OffsetSC, 0, 0),
		NewABC(OpGti, 48, 3+OffsetSC, 0, 1),
		NewABC(OpGei, 49, 4+OffsetSC, 0, 0),
		NewABC(OpTest, 50, 0, 0, 0),
		NewABC(OpTestset, 51, 52, 0, 1),
		NewABC(OpCall, 53, 3, 0, 0), // "; 2 in all out"
		NewABC(OpCall, 54, 0, 2, 0), // "; all in 1 out"
		NewABC(OpTailcall, 55, 4, 0, 0),
		NewABC(OpTailcall, 56, 2, 2, 1),
		NewABC(OpReturn, 57, 2, 2, 0), // "; 1 out"
		NewABC(OpReturn, 58, 0, 1, 1), // "; all out"
		NewABC(OpReturn0, 0, 0, 0, 0),
		NewABC(OpReturn1, 59, 0, 0, 0),
		NewABx(OpForloop, 60, 5),  // "to 84-5+2 = 81"
		NewABx(OpForprep, 61, 7),  // "exit to 85+7+3 = 95"
		NewABx(OpTforprep, 62, 9), // "to 86+9+2 = 97"
		NewABC(OpTforcall, 63, 0, 2, 0),
		NewABx(OpTforloop, 64, 11),     // "to 88-11+2 = 79"
		NewABC(OpSetlist, 65, 3, 1, 1), // 1 + 4*256 = 1025
		NewAx(OpExtraarg, 4),
		NewABC(OpSetlist, 66, 2, 0, 0), // k=0 → no comment
		NewABx(OpClosure, 67, 0),
		NewABC(OpVararg, 68, 0, 0, 0), // "; all out"
		NewABC(OpVararg, 69, 0, 3, 0), // "; 2 out"
		NewABC(OpVarargprep, 70, 0, 0, 0),
		NewAx(OpExtraarg, MaxArgAx),
	}
	p.Code = code
	return p
}

func TestDisassembleAllOpcodesGolden(t *testing.T) {
	p := allOpcodeProto()
	if len(p.Code) != 97 {
		t.Fatalf("code length = %d, want 97", len(p.Code))
	}
	want := "\n" +
		"main <all.lua:0,0> (97 instructions)\n" +
		// Official SS(1) = "": singular "param" (d1.lua has 0 params →
		// "0+ params").
		"1+ param, 70 slots, 2 upvalues, 1 local, 6 constants, 1 function\n" +
		"\t1\t[-]\tMOVE     \t1 2\n" +
		"\t2\t[-]\tLOADI    \t3 -4\n" +
		"\t3\t[-]\tLOADF    \t4 5\n" +
		"\t4\t[-]\tLOADK    \t5 0\t; \"k0\"\n" +
		"\t5\t[-]\tLOADKX   \t6\t; 42\n" +
		"\t6\t[-]\tEXTRAARG \t1\n" +
		"\t7\t[-]\tLOADFALSE\t7\n" +
		"\t8\t[-]\tLFALSESKIP\t8\n" +
		"\t9\t[-]\tLOADTRUE \t9\n" +
		"\t10\t[-]\tLOADNIL  \t10 4\t; 5 out\n" +
		"\t11\t[-]\tGETUPVAL \t11 0\t; _ENV\n" +
		"\t12\t[-]\tSETUPVAL \t12 1\t; x\n" +
		"\t13\t[-]\tGETTABUP \t13 0 5\t; _ENV \"print\"\n" +
		"\t14\t[-]\tGETTABLE \t14 1 2\n" +
		"\t15\t[-]\tGETI     \t15 1 2\n" +
		"\t16\t[-]\tGETFIELD \t16 1 1\t; 42\n" +
		"\t17\t[-]\tSETTABUP \t0 0 1\t; _ENV \"k0\"\n" +
		"\t18\t[-]\tSETTABUP \t0 2 3k\t; _ENV 2.5 true\n" +
		"\t19\t[-]\tSETTABLE \t1 2 3\n" +
		"\t20\t[-]\tSETTABLE \t4 2 3k\t; true\n" +
		"\t21\t[-]\tSETI     \t5 2 0\n" +
		"\t22\t[-]\tSETI     \t6 2 1k\t; 42\n" +
		"\t23\t[-]\tSETFIELD \t7 1 2\t; 42\n" +
		"\t24\t[-]\tSETFIELD \t8 1 2k\t; 42 2.5\n" +
		"\t25\t[-]\tNEWTABLE \t9 2 3\t; 515\n" +
		"\t26\t[-]\tEXTRAARG \t2\n" +
		"\t27\t[-]\tSELF     \t10 1 1k\t; 42\n" +
		"\t28\t[-]\tADDI     \t11 12 -1\n" +
		"\t29\t[-]\tADDK     \t13 1 2\t; 2.5\n" +
		"\t30\t[-]\tSUBK     \t14 1 1\t; 42\n" +
		"\t31\t[-]\tMULK     \t15 1 2\t; 2.5\n" +
		"\t32\t[-]\tMODK     \t16 1 2\t; 2.5\n" +
		"\t33\t[-]\tPOWK     \t17 1 2\t; 2.5\n" +
		"\t34\t[-]\tDIVK     \t18 1 2\t; 2.5\n" +
		"\t35\t[-]\tIDIVK    \t19 1 2\t; 2.5\n" +
		"\t36\t[-]\tBANDK    \t20 1 1\t; 42\n" +
		"\t37\t[-]\tBORK     \t21 1 1\t; 42\n" +
		"\t38\t[-]\tBXORK    \t22 1 1\t; 42\n" +
		"\t39\t[-]\tSHRI     \t23 24 -2\n" +
		"\t40\t[-]\tSHLI     \t25 26 3\n" +
		"\t41\t[-]\tADD      \t27 28 29\n" +
		"\t42\t[-]\tSUB      \t27 28 29\n" +
		"\t43\t[-]\tMUL      \t27 28 29\n" +
		"\t44\t[-]\tMOD      \t27 28 29\n" +
		"\t45\t[-]\tPOW      \t27 28 29\n" +
		"\t46\t[-]\tDIV      \t27 28 29\n" +
		"\t47\t[-]\tIDIV     \t27 28 29\n" +
		"\t48\t[-]\tBAND     \t27 28 29\n" +
		"\t49\t[-]\tBOR      \t27 28 29\n" +
		"\t50\t[-]\tBXOR     \t27 28 29\n" +
		"\t51\t[-]\tSHL      \t27 28 29\n" +
		"\t52\t[-]\tSHR      \t27 28 29\n" +
		"\t53\t[-]\tMMBIN    \t30 31 8\t; __mul\n" +
		"\t54\t[-]\tMMBINI   \t32 3 7 0\t; __sub\n" +
		"\t55\t[-]\tMMBINI   \t33 1 5 1\t; __eq flip\n" +
		"\t56\t[-]\tMMBINK   \t34 2 6 0\t; __add 2.5\n" +
		"\t57\t[-]\tMMBINK   \t35 1 4 1\t; __len 42 flip\n" +
		"\t58\t[-]\tUNM      \t36 37\n" +
		"\t59\t[-]\tBNOT     \t36 37\n" +
		"\t60\t[-]\tNOT      \t36 37\n" +
		"\t61\t[-]\tLEN      \t36 37\n" +
		"\t62\t[-]\tCONCAT   \t36 37\n" +
		"\t63\t[-]\tCLOSE    \t38\n" +
		"\t64\t[-]\tTBC      \t39\n" +
		"\t65\t[-]\tJMP      \t-3\t; to 63\n" +
		"\t66\t[-]\tEQ       \t40 41 0\n" +
		"\t67\t[-]\tLT       \t40 41 1\n" +
		"\t68\t[-]\tLE       \t42 43 0\n" +
		"\t69\t[-]\tEQK      \t44 1 0\t; 42\n" +
		"\t70\t[-]\tEQI      \t45 -5 0\n" +
		"\t71\t[-]\tLTI      \t46 2 1\n" +
		"\t72\t[-]\tLEI      \t47 -1 0\n" +
		"\t73\t[-]\tGTI      \t48 3 1\n" +
		"\t74\t[-]\tGEI      \t49 4 0\n" +
		"\t75\t[-]\tTEST     \t50 0\n" +
		"\t76\t[-]\tTESTSET  \t51 52 1\n" +
		"\t77\t[-]\tCALL     \t53 3 0\t; 2 in all out\n" +
		"\t78\t[-]\tCALL     \t54 0 2\t; all in 1 out\n" +
		"\t79\t[-]\tTAILCALL \t55 4 0\t; 3 in\n" +
		"\t80\t[-]\tTAILCALL \t56 2 2k\t; 1 in\n" +
		"\t81\t[-]\tRETURN   \t57 2 2\t; 1 out\n" +
		"\t82\t[-]\tRETURN   \t58 0 1k\t; all out\n" +
		"\t83\t[-]\tRETURN0  \t\n" +
		"\t84\t[-]\tRETURN1  \t59\n" +
		"\t85\t[-]\tFORLOOP  \t60 5\t; to 81\n" +
		"\t86\t[-]\tFORPREP  \t61 7\t; exit to 95\n" +
		"\t87\t[-]\tTFORPREP \t62 9\t; to 97\n" +
		"\t88\t[-]\tTFORCALL \t63 2\n" +
		"\t89\t[-]\tTFORLOOP \t64 11\t; to 79\n" +
		// SETLIST prints no ISK suffix (luac.c:634-637): operands a b c,
		// the extra-arg comment only when k=1.
		"\t90\t[-]\tSETLIST  \t65 3 1\t; 1025\n" +
		"\t91\t[-]\tEXTRAARG \t4\n" +
		"\t92\t[-]\tSETLIST  \t66 2 0\n" +
		"\t93\t[-]\tCLOSURE  \t67 0\t; <nested.lua:10,20>\n" +
		"\t94\t[-]\tVARARG   \t68 0\t; all out\n" +
		"\t95\t[-]\tVARARG   \t69 3\t; 2 out\n" +
		"\t96\t[-]\tVARARGPREP\t70\n" +
		"\t97\t[-]\tEXTRAARG \t33554431\n" +
		"constants (6) for <all.lua:0,0>:\n" +
		"\t0\tS\t\"k0\"\n" +
		"\t1\tI\t42\n" +
		"\t2\tF\t2.5\n" +
		"\t3\tB\ttrue\n" +
		"\t4\tN\tnil\n" +
		"\t5\tS\t\"print\"\n" +
		"locals (1) for <all.lua:0,0>:\n" +
		"\t0\tv\t11\t91\n" +
		"upvalues (2) for <all.lua:0,0>:\n" +
		"\t0\t_ENV\t1\t0\n" +
		"\t1\tx\t0\t2\n" +
		// PrintFunction recurses into the child protos (the CLOSURE
		// target), listing it in full.
		"\nfunction <nested.lua:10,20> (0 instructions)\n" +
		"0 params, 0 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
		"constants (0) for <nested.lua:10,20>:\n" +
		"locals (0) for <nested.lua:10,20>:\n" +
		"upvalues (0) for <nested.lua:10,20>:\n"
	if got := DisassembleString(allOpcodeProto()); got != want {
		t.Errorf("all-opcode golden mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// officialMnemonics is the lopnames.h list (bare names, no OP_ prefix),
// extracted and verified against the reference source.
var officialMnemonics = []string{
	"MOVE", "LOADI", "LOADF", "LOADK", "LOADKX", "LOADFALSE", "LFALSESKIP",
	"LOADTRUE", "LOADNIL", "GETUPVAL", "SETUPVAL", "GETTABUP", "GETTABLE",
	"GETI", "GETFIELD", "SETTABUP", "SETTABLE", "SETI", "SETFIELD",
	"NEWTABLE", "SELF", "ADDI", "ADDK", "SUBK", "MULK", "MODK", "POWK",
	"DIVK", "IDIVK", "BANDK", "BORK", "BXORK", "SHRI", "SHLI", "ADD", "SUB",
	"MUL", "MOD", "POW", "DIV", "IDIV", "BAND", "BOR", "BXOR", "SHL", "SHR",
	"MMBIN", "MMBINI", "MMBINK", "UNM", "BNOT", "NOT", "LEN", "CONCAT",
	"CLOSE", "TBC", "JMP", "EQ", "LT", "LE", "EQK", "EQI", "LTI", "LEI",
	"GTI", "GEI", "TEST", "TESTSET", "CALL", "TAILCALL", "RETURN", "RETURN0",
	"RETURN1", "FORLOOP", "FORPREP", "TFORPREP", "TFORCALL", "TFORLOOP",
	"SETLIST", "CLOSURE", "VARARG", "VARARGPREP", "EXTRAARG",
}

func TestDisassembleMnemonics(t *testing.T) {
	if len(officialMnemonics) != NumOpcodes {
		t.Fatalf("mnemonic list length = %d, want %d", len(officialMnemonics), NumOpcodes)
	}
	for op := 0; op < NumOpcodes; op++ {
		if got, want := mnemonic(OpCode(op)), officialMnemonics[op]; got != want {
			t.Errorf("mnemonic(%d) = %q, want %q", op, got, want)
		}
	}
}

func TestEventNamesGolden(t *testing.T) {
	// luaT_eventname (ltm.c:39-47), TMS enum order (ltm.h).
	want := []string{
		"__index", "__newindex", "__gc", "__mode", "__len", "__eq",
		"__add", "__sub", "__mul", "__mod", "__pow", "__div", "__idiv",
		"__band", "__bor", "__bxor", "__shl", "__shr", "__unm", "__bnot",
		"__lt", "__le", "__concat", "__call", "__close",
	}
	if len(EventNames) != len(want) {
		t.Fatalf("EventNames length = %d, want %d", len(EventNames), len(want))
	}
	for i, w := range want {
		if EventNames[i] != w {
			t.Errorf("EventNames[%d] = %q, want %q", i, EventNames[i], w)
		}
		if got := EventName(i); got != w {
			t.Errorf("EventName(%d) = %q, want %q", i, got, w)
		}
	}
	// Out of range: the official indexes tmname[] unchecked (undefined);
	// golua54 stays defined.
	if got := EventName(25); got != "?25" {
		t.Errorf("EventName(25) = %q, want \"?25\"", got)
	}
	if got := EventName(-1); got != "?-1" {
		t.Errorf("EventName(-1) = %q, want \"?-1\"", got)
	}
}

func TestPrintStringEscapes(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"plain", `"plain"`},
		{`a"b`, `"a\"b"`},
		{`a\b`, `"a\\b"`},
		{"a\ab\b\ff\n\r\vt\tb", `"a\ab\b\ff\n\r\vt\tb"`},
		// Printable ASCII verbatim; everything else (control bytes,
		// DEL, high bytes) as decimal \%03d (31 → "031", 127 → "127").
		// Raw-string literal: the escapes are output text, not Go
		// string escapes.
		{"\x00\x1f ~\x7f", `"\000\031 ~\127"`},
		{string([]byte{200, 0, 10}), `"\200\000\n"`},
	}
	for _, c := range cases {
		if got := printString(c.in); got != c.want {
			t.Errorf("printString(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestConstantFormatting(t *testing.T) {
	// Constants section lines follow PrintConstant/PrintType: the float
	// "%.14g" + ".0" rule (value.NumberToString, VAL-002 verified),
	// plain decimal for integers, escapes for strings.
	p := &Proto{
		SourceName: "@fmt.lua",
		K: []value.Value{
			value.Nil(),
			value.Bool(false),
			value.Bool(true),
			value.Int(math.MinInt64),
			value.Int(math.MaxInt64),
			value.Float(3.0),                  // all-digits → ".0"
			value.Float(2.5),                  //
			value.Float(1e14),                 // "1e+14": not all digits → no ".0"
			value.Float(math.Copysign(0, -1)), // "-0" → "-0.0"
			value.Float(math.Inf(1)),
			value.Float(math.Inf(-1)),
			value.Float(math.NaN()),
			value.Str("s"),
		},
	}
	want := "\n" +
		"main <fmt.lua:0,0> (0 instructions)\n" +
		"0 params, 0 slots, 0 upvalues, 0 locals, 13 constants, 0 functions\n" +
		"constants (13) for <fmt.lua:0,0>:\n" +
		"\t0\tN\tnil\n" +
		"\t1\tB\tfalse\n" +
		"\t2\tB\ttrue\n" +
		"\t3\tI\t-9223372036854775808\n" +
		"\t4\tI\t9223372036854775807\n" +
		"\t5\tF\t3.0\n" +
		"\t6\tF\t2.5\n" +
		"\t7\tF\t1e+14\n" +
		"\t8\tF\t-0.0\n" +
		"\t9\tF\tinf\n" +
		"\t10\tF\t-inf\n" +
		"\t11\tF\tnan\n" +
		"\t12\tS\t\"s\"\n" +
		"locals (0) for <fmt.lua:0,0>:\n" +
		"upvalues (0) for <fmt.lua:0,0>:\n"
	if got := DisassembleString(p); got != want {
		t.Errorf("constant formatting mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestPercentConstantComments is the regression test for the CLI-003
// corpus probe (2026-12-20): the LOADK/LOADKX comment sites passed the
// rendered constant straight through as the Go format string, so a Lua
// string constant containing '%' rendered as fmt error text
// ("%!d(MISSING)"...) instead of the constant verbatim. The official
// comment path (addcomment, luac.c) appends the quoted text without any
// formatting, and the corpus programs (p03/p04/p07/p08/p10/p11/p12)
// carry '%' constants that hit exactly these two sites.
func TestPercentConstantComments(t *testing.T) {
	p := &Proto{
		SourceName: "@pct.lua",
		K: []value.Value{
			value.Str("%d|%x|%%"),
			value.Str("100%s"),
		},
		Code: []Instruction{
			NewABx(OpLoadk, 0, 0),
			NewABx(OpLoadkx, 1, 0), // reads the EXTRAARG below → K[1]
			NewAx(OpExtraarg, 1),
		},
	}
	want := "\n" +
		"main <pct.lua:0,0> (3 instructions)\n" +
		"0 params, 0 slots, 0 upvalues, 0 locals, 2 constants, 0 functions\n" +
		"\t1\t[-]\tLOADK    \t0 0\t; \"%d|%x|%%\"\n" +
		"\t2\t[-]\tLOADKX   \t1\t; \"100%s\"\n" +
		"\t3\t[-]\tEXTRAARG \t1\n" +
		"constants (2) for <pct.lua:0,0>:\n" +
		"\t0\tS\t\"%d|%x|%%\"\n" +
		"\t1\tS\t\"100%s\"\n" +
		"locals (0) for <pct.lua:0,0>:\n" +
		"upvalues (0) for <pct.lua:0,0>:\n"
	if got := DisassembleString(p); got != want {
		t.Errorf("percent-constant listing mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestDisplaySource(t *testing.T) {
	cases := []struct {
		in    string
		nilIn bool
		want  string
	}{
		{"@file.lua", false, "file.lua"},
		{"=expression", false, "expression"},
		{"\x1bLUA", false, "(bstring)"},
		{"plain string", false, "(string)"},
		// A NULL source: the official substitutes "=?" (luac.c:670), whose
		// '=' is then stripped by the same rule → "?".
		{"", true, "?"},
		// A genuine empty-string source is NOT NULL — the official's
		// *s=='\0' matches no arm and falls through to "(string)"
		// (luac.c:670-676; probe dbprobe2 case 5 renders [string ""]).
		{"", false, "(string)"},
	}
	for _, c := range cases {
		if got := displaySource(c.in, c.nilIn); got != c.want {
			t.Errorf("displaySource(%q, %v) = %q, want %q", c.in, c.nilIn, got, c.want)
		}
	}
}

func TestDisassembleGuards(t *testing.T) {
	// Malformed / boundary inputs must not panic; the official reads
	// out of bounds (undefined) where golua54 stays defined.
	t.Run("extraarg past end", func(t *testing.T) {
		// LOADKX as the last instruction: no following EXTRAARG word.
		p := &Proto{SourceName: "@g.lua", K: []value.Value{value.Int(7)},
			Code: []Instruction{NewABx(OpLoadkx, 0, 0)}}
		want := "\nmain <g.lua:0,0> (1 instruction)\n" +
			"0 params, 0 slots, 0 upvalues, 0 locals, 1 constant, 0 functions\n" +
			"\t1\t[-]\tLOADKX   \t0\t; 7\n" + // extraArg → 0 → K[0]
			"constants (1) for <g.lua:0,0>:\n\t0\tI\t7\n" +
			"locals (0) for <g.lua:0,0>:\nupvalues (0) for <g.lua:0,0>:\n"
		if got := DisassembleString(p); got != want {
			t.Errorf("LOADKX at end:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("newtable past end", func(t *testing.T) {
		p := &Proto{SourceName: "@g.lua", Code: []Instruction{NewABC(OpNewtable, 0, 1, 2, 0)}}
		if got := DisassembleString(p); !strings.Contains(got, "\t1\t[-]\tNEWTABLE \t0 1 2\t; 2\n") {
			t.Errorf("NEWTABLE at end comment missing/ wrong:\n%s", got)
		}
	})
	t.Run("constant index out of range", func(t *testing.T) {
		// Official PrintConstant(f, bx) with bx >= sizek reads out of
		// bounds (undefined); golua54 prints "?<idx>".
		p := &Proto{SourceName: "@g.lua", Code: []Instruction{NewABx(OpLoadk, 0, 7)}}
		if got := DisassembleString(p); !strings.Contains(got, "; ?7") {
			t.Errorf("out-of-range constant:\n%s", got)
		}
	})
	t.Run("closure index out of range", func(t *testing.T) {
		p := &Proto{SourceName: "@g.lua", Code: []Instruction{NewABx(OpClosure, 0, 3)}}
		if got := DisassembleString(p); !strings.Contains(got, "; ?3") {
			t.Errorf("out-of-range closure:\n%s", got)
		}
	})
	t.Run("upvalue name missing", func(t *testing.T) {
		p := &Proto{SourceName: "@g.lua", Code: []Instruction{NewABC(OpGetupval, 0, 9, 0, 0)}}
		if got := DisassembleString(p); !strings.Contains(got, "; -") {
			t.Errorf("missing upvalue name:\n%s", got)
		}
	})
	t.Run("invalid opcode word", func(t *testing.T) {
		// Opcode field 100 fits the 7-bit field but is ≥ NumOpcodes:
		// the official indexes opnames[] out of bounds (undefined);
		// golua54 marks the line.
		bad := Instruction(100)
		if bad.Opcode() != 100 {
			t.Fatalf("opcode field decode = %d, want 100", bad.Opcode())
		}
		p := &Proto{SourceName: "@g.lua", Code: []Instruction{bad}}
		if got := DisassembleString(p); !strings.Contains(got, "??100") {
			t.Errorf("invalid opcode:\n%s", got)
		}
	})
}

func TestDisassembleEmptyProto(t *testing.T) {
	// Zero value: a genuine empty-string source (the compiler never
	// produces a NULL source — only a stripped dump's chunks do), no
	// code, no debug info. The official display rules render it
	// "(string)": *s=='\0' matches neither the '@'/'=' prefix strip nor
	// the binary signature (luac.c:670-676).
	p := &Proto{}
	want := "\n" +
		"main <(string):0,0> (0 instructions)\n" +
		"0 params, 0 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
		"constants (0) for <(string):0,0>:\n" +
		"locals (0) for <(string):0,0>:\n" +
		"upvalues (0) for <(string):0,0>:\n"
	if got := DisassembleString(p); got != want {
		t.Errorf("empty proto:\ngot:\n%q\nwant:\n%q", got, want)
	}
	// A NULL source (sourceNil): the official substitutes "=?" (luac.c:670)
	// whose leading '=' is then stripped → "?" (luac.c:672).
	pNil := &Proto{sourceNil: true}
	wantNil := "\n" +
		"main <?:0,0> (0 instructions)\n" +
		"0 params, 0 slots, 0 upvalues, 0 locals, 0 constants, 0 functions\n" +
		"constants (0) for <?:0,0>:\n" +
		"locals (0) for <?:0,0>:\n" +
		"upvalues (0) for <?:0,0>:\n"
	if got := DisassembleString(pNil); got != wantNil {
		t.Errorf("nil-source proto:\ngot:\n%q\nwant:\n%q", got, wantNil)
	}
}

type failWriter struct{ n int }

func (w *failWriter) Write(p []byte) (int, error) {
	if w.n <= 0 {
		return 0, errors.New("disk full")
	}
	w.n -= len(p)
	return len(p), nil
}

func TestDisassembleWriterError(t *testing.T) {
	p := d1Proto()
	// Fail after a few bytes: Disassemble surfaces the first write error.
	err := Disassemble(p, &failWriter{n: 3})
	if err == nil {
		t.Fatal("Disassemble returned nil error for failing writer")
	}
	// A healthy writer never errors.
	if err := Disassemble(p, &strings.Builder{}); err != nil {
		t.Errorf("Disassemble to strings.Builder: %v", err)
	}
}

func TestDisassembleDefensiveBranches(t *testing.T) {
	// Defensive branches for inputs the compiler never produces; they
	// pin the documented behavior instead of panicking or printing
	// garbage (the official reads out of bounds — undefined).
	t.Run("non-constant kinds", func(t *testing.T) {
		// A table-kind value in the constant pool: PrintType/
		// PrintConstant default branches.
		p := &Proto{
			SourceName: "@d.lua",
			K:          []value.Value{value.Ref(value.NewRefObject(value.KindTable, nil))},
		}
		want := "\nmain <d.lua:0,0> (0 instructions)\n" +
			"0 params, 0 slots, 0 upvalues, 0 locals, 1 constant, 0 functions\n" +
			"constants (1) for <d.lua:0,0>:\n\t0\t?\t?\n" +
			"locals (0) for <d.lua:0,0>:\nupvalues (0) for <d.lua:0,0>:\n"
		if got := DisassembleString(p); got != want {
			t.Errorf("non-constant kind:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("unnamed upvalue in debug section", func(t *testing.T) {
		p := &Proto{SourceName: "@d.lua", Upvalues: []Upvaldesc{{Idx: 1}}}
		if got := DisassembleString(p); !strings.Contains(got, "\t0\t-\t0\t1\n") {
			t.Errorf("unnamed upvalue debug line:\n%s", got)
		}
	})
	t.Run("opcode beyond the table", func(t *testing.T) {
		// Safety net: printCode guards op < NumOpcodes, so this is
		// unreachable through Disassemble today; it pins the fallback
		// for a future opcode added without a display case.
		var b strings.Builder
		d := &disassembler{w: &b}
		d.printOperands(&Proto{}, 0, Instruction(NumOpcodes))
		if b.String() != "not handled" {
			t.Errorf("printOperands fallback = %q, want \"not handled\"", b.String())
		}
	})
}

func TestPluralAndVarargMark(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{{0, "s"}, {1, ""}, {2, "s"}, {255, "s"}}
	for _, c := range cases {
		if got := plural(c.n); got != c.want {
			t.Errorf("plural(%d) = %q, want %q", c.n, got, c.want)
		}
	}
	if varargMark(0) != "" || varargMark(1) != "+" {
		t.Error("varargMark mismatch")
	}
}

// TestDisassembleListingShort pins the official full-flag gate
// (PrintFunction, luac.c:716-723): the plain `luac -l` listing carries
// the headers and code alone — the constants/locals/upvalues debug
// sections print only in the full form (`luac -l -l`). The expected
// short form is the full listing reconstructed minus every debug
// section (marker line + its tab-indented body lines).
func TestDisassembleListingShort(t *testing.T) {
	full := DisassembleString(d1Proto())
	var shortB strings.Builder
	if err := DisassembleListing(d1Proto(), &shortB, false); err != nil {
		t.Fatalf("DisassembleListing: %v", err)
	}
	short := shortB.String()

	isMarker := func(ln string) bool {
		return strings.HasPrefix(ln, "constants (") ||
			strings.HasPrefix(ln, "locals (") ||
			strings.HasPrefix(ln, "upvalues (")
	}
	var want strings.Builder
	inSection := false
	lines := strings.Split(full, "\n")
	// The Split artifact: the listing ends with "\n", so the final
	// element is "" — a terminator, not a line. (A blank line between
	// protos is real and lands mid-slice.)
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for _, ln := range lines {
		if inSection {
			if strings.HasPrefix(ln, "\t") {
				continue // section body line
			}
			// The section ends at the first non-indented line — but a
			// following marker starts the next section (a proto with
			// zero constants runs its sections back to back).
			inSection = false
			if isMarker(ln) {
				inSection = true
				continue
			}
		} else if isMarker(ln) {
			inSection = true
			continue
		}
		want.WriteString(ln)
		want.WriteByte('\n')
	}
	if short != want.String() {
		t.Errorf("short listing differs from the full listing minus the debug sections:\n--- short ---\n%s\n--- want ---\n%s", short, want.String())
	}
	// The headers and code survive the gate.
	if !strings.Contains(short, "main <d1.lua:0,0>") ||
		!strings.Contains(short, "function <d1.lua:2,4>") {
		t.Errorf("short listing lost the proto headers:\n%s", short)
	}
}
