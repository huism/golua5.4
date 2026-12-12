package bytecode

// Instruction is one Lua 5.4 bytecode instruction: an unsigned 32-bit
// word with the official bit layout (lopcodes.h:14-27). The opcode
// occupies the low 7 bits; the remaining fields depend on the opcode's
// format (OpMode).
type Instruction uint32

// getarg mirrors the official getarg macro (lopcodes.h:120).
func getarg(i Instruction, pos, size uint) uint32 {
	mask := uint32(1)<<size - 1
	return (uint32(i) >> pos) & mask
}

// setarg mirrors the official setarg macro (lopcodes.h:121).
func setarg(i Instruction, v uint32, pos, size uint) Instruction {
	mask := Instruction((uint32(1)<<size - 1) << pos)
	return (i & ^mask) | (Instruction(v<<pos) & mask)
}

// The constructors mirror the official CREATE_* macros (lopcodes.h:156-
// 171). Arguments are masked to their field width: the official debug
// builds assert the ranges (luaK_codeABCk et al., lcode.c:398-435) and
// release builds truncate by the C shift, so masking is the faithful
// release behavior for out-of-range input. The compiler (CMP-003+)
// stays in range by construction; the chunk validator (BC task family)
// rejects malformed instructions on load.
//
// NewAsBx and NewSJ take the signed value and store it biased, exactly
// like the official emitters (codeAsBx/codesJ, lcode.c:419-435). NewSJ
// fixes k = 0: OP_JMP is the only isJ opcode and luaK_jump always passes
// k = 0 (lcode.c:200-202).

// NewABC builds an iABC instruction (A, k, B, C).
func NewABC(op OpCode, a, b, c, k int) Instruction {
	i := Instruction(op) << PosOp
	i = setarg(i, uint32(a)&MaxArgA, PosA, SizeA)
	i = setarg(i, uint32(k)&1, PosK, 1)
	i = setarg(i, uint32(b)&MaxArgB, PosB, SizeB)
	i = setarg(i, uint32(c)&MaxArgC, PosC, SizeC)
	return i
}

// NewABx builds an iABx instruction (A, unsigned Bx).
func NewABx(op OpCode, a, bx int) Instruction {
	i := Instruction(op) << PosOp
	i = setarg(i, uint32(a)&MaxArgA, PosA, SizeA)
	i = setarg(i, uint32(bx)&MaxArgBx, PosBx, SizeBx)
	return i
}

// NewAsBx builds an iAsBx instruction (A, signed sBx in
// [-OffsetSBx, MaxArgBx-OffsetSBx]).
func NewAsBx(op OpCode, a, sbx int) Instruction {
	return NewABx(op, a, sbx+OffsetSBx)
}

// NewAx builds an iAx instruction (A position, unsigned Ax).
func NewAx(op OpCode, ax int) Instruction {
	i := Instruction(op) << PosOp
	i = setarg(i, uint32(ax)&MaxArgAx, PosAx, SizeAx)
	return i
}

// NewSJ builds an isJ instruction (signed sJ in
// [-OffsetSJ, MaxArgSJ-OffsetSJ]); k is fixed at 0 (see NewSJ doc).
func NewSJ(op OpCode, sj int) Instruction {
	i := Instruction(op) << PosOp
	i = setarg(i, uint32(sj+OffsetSJ)&MaxArgSJ, PosSJ, SizeSJ)
	return i
}

// Opcode returns the 7-bit opcode field.
func (i Instruction) Opcode() OpCode { return OpCode(getarg(i, PosOp, SizeOp)) }

// A returns the A field (unsigned, [0, MaxArgA]).
func (i Instruction) A() int { return int(getarg(i, PosA, SizeA)) }

// K returns the iABC k flag bit.
func (i Instruction) K() int { return int(getarg(i, PosK, 1)) }

// B returns the iABC B field (unsigned).
func (i Instruction) B() int { return int(getarg(i, PosB, SizeB)) }

// SB returns the B field interpreted as signed (official GETARG_sB =
// sC2int(GETARG_B), lopcodes.h:129; range [-OffsetSC, MaxArgB-OffsetSC]).
// Only the compare-with-immediate opcodes (OP_EQI/LTI/LEI/GTI/GEI and
// OP_MMBINI) give it signed meaning.
func (i Instruction) SB() int { return int(getarg(i, PosB, SizeB)) - OffsetSC }

// C returns the iABC C field (unsigned).
func (i Instruction) C() int { return int(getarg(i, PosC, SizeC)) }

// SC returns the C field interpreted as signed (official GETARG_sC,
// lopcodes.h:133; range [-OffsetSC, MaxArgC-OffsetSC]). Only OP_ADDI/
// OP_SHRI/OP_SHLI give it signed meaning.
func (i Instruction) SC() int { return int(getarg(i, PosC, SizeC)) - OffsetSC }

// Bx returns the unsigned 17-bit Bx field.
func (i Instruction) Bx() int { return int(getarg(i, PosBx, SizeBx)) }

// SBx returns the sBx field interpreted as signed (official GETARG_sBx,
// lopcodes.h:145-146; range [-OffsetSBx, MaxArgBx-OffsetSBx]).
func (i Instruction) SBx() int { return int(getarg(i, PosBx, SizeBx)) - OffsetSBx }

// Ax returns the unsigned 25-bit Ax field (iAx mode).
func (i Instruction) Ax() int { return int(getarg(i, PosAx, SizeAx)) }

// SJ returns the sJ field interpreted as signed (official GETARG_sJ,
// lopcodes.h:150-151; range [-OffsetSJ, MaxArgSJ-OffsetSJ]).
func (i Instruction) SJ() int { return int(getarg(i, PosSJ, SizeSJ)) - OffsetSJ }
