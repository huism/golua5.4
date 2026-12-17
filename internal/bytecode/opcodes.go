// Package bytecode holds the in-memory Lua 5.4 bytecode representation:
// the opcode set and instruction-word encoding (official lopcodes.h) and
// the Prototype structure (official Proto, lobject.h:550) that the
// compiler (internal/compiler) produces and the register VM (internal/vm)
// executes.
//
// Official structure mapping (Lua 5.4.9 reference, behavior checked
// against the fixed source; nothing is ported):
//
//	official (lopcodes.h)              golua54
//	enum OpCode (83 values, 0..82)     OpCode: OpMove..OpExtraarg
//	enum OpMode iABC..isJ              OpMode: ModeABC..ModeSJ
//	field POS_*/SIZE_* constants       Pos*/Size* constants
//	MAXARG_*/OFFSET_* constants        MaxArg*/Offset* constants
//	luaP_opmodes table (lopcodes.c:18) opModes (mode field only; the
//	                                   official mm/ot/it/t/a bookkeeping
//	                                   flags are recorded in
//	                                   docs/specifications/opcodes.md)
//
//	official (lobject.h / ldebug.h)    golua54
//	Proto                              Proto (Source()/LineAt() implement
//	                                   runtime.ProtoInfo)
//	Upvaldesc / LocVar / AbsLineInfo   same names
//	ABSLINEINFO (-0x80)                AbslineInfoSentinel
//	luaG_getfuncline/getbaseline       Proto.LineAt / Proto.getBaseline
//
// Instruction words are uint32 with the official bit layout; the
// constructors and accessors mirror the CREATE_*/GETARG_* macros,
// including the biased storage of signed fields (sBx/sJ carry their
// OFFSET; sB and sC share OFFSET_sC — lopcodes.h:129 GETARG_sB =
// sC2int(GETARG_B)).
//
// Binary-chunk serialization (ldump.c/lundump.c format), the validator
// and the disassembler's full operand listing belong to the BC task
// family (docs/TASKS.md); the disassembler lands with CMP-002.
package bytecode

import "fmt"

// OpCode is a Lua 5.4 opcode (official enum OpCode, lopcodes.h:197).
// Values are fixed by the official enum order: OpMove = 0 ...
// OpExtraarg = 82, NUM_OPCODES = 83. The 7-bit opcode field of an
// instruction word carries this value.
type OpCode uint8

// The opcode set, in official enum order. Operand signatures and
// one-line semantics come from the lopcodes.h comments (the full
// per-opcode record — definition, encoding, execution, bounds, tests —
// is docs/specifications/opcodes.md, CMP-002).
const (
	OpMove       OpCode = iota // A B      R[A] := R[B]
	OpLoadi                    // A sBx    R[A] := sBx
	OpLoadf                    // A sBx    R[A] := (float)sBx
	OpLoadk                    // A Bx     R[A] := K[Bx]
	OpLoadkx                   // A Bx=0   R[A] := K[Ax of the following OP_EXTRAARG]
	OpLoadfalse                // A        R[A] := false
	OpLfalseSkip               // A        R[A] := false; pc++
	OpLoadtrue                 // A        R[A] := true
	OpLoadnil                  // A B      R[A]..R[A+B] := nil
	OpGetupval                 // A B      R[A] := UpValue[B]
	OpSetupval                 // A B      UpValue[B] := R[A]
	OpGettabup                 // A B C    R[A] := UpValue[B][K[C]]
	OpGettable                 // A B C    R[A] := R[B][R[C]]
	OpGeti                     // A B C    R[A] := R[B][C]
	OpGetfield                 // A B C    R[A] := R[B][K[C]]
	OpSettabup                 // A B C    UpValue[A][K[B]] := RK(C)
	OpSettable                 // A B C    R[A][R[B]] := RK(C)
	OpSeti                     // A B C    R[A][B] := RK(C)
	OpSetfield                 // A B C    R[A][K[B]] := RK(C)
	OpNewtable                 // A B C k  R[A] := {} (B: log2(hash)+1, C: array size;
	//                           k=1: array size += Ax of the following OP_EXTRAARG * 256;
	//                           the next instruction is always OP_EXTRAARG, lvm.c:1369-1381)
	OpSelf       // A B C    R[A+1] := R[B]; R[A] := R[B][RK(C)]
	OpAddi       // A B sC   R[A] := R[B] + sC
	OpAddk       // A B C    R[A] := R[B] + K[C]
	OpSubk       // A B C    R[A] := R[B] - K[C]
	OpMulk       // A B C    R[A] := R[B] * K[C]
	OpModk       // A B C    R[A] := R[B] % K[C]
	OpPowk       // A B C    R[A] := R[B] ^ K[C]
	OpDivk       // A B C    R[A] := R[B] / K[C]
	OpIdivk      // A B C    R[A] := R[B] // K[C]
	OpBandk      // A B C    R[A] := R[B] & K[C]
	OpBork       // A B C    R[A] := R[B] | K[C]
	OpBxork      // A B C    R[A] := R[B] ~ K[C]
	OpShri       // A B sC   R[A] := R[B] >> sC
	OpShli       // A B sC   R[A] := sC << R[B]
	OpAdd        // A B C    R[A] := R[B] + R[C]
	OpSub        // A B C    R[A] := R[B] - R[C]
	OpMul        // A B C    R[A] := R[B] * R[C]
	OpMod        // A B C    R[A] := R[B] % R[C]
	OpPow        // A B C    R[A] := R[B] ^ R[C]
	OpDiv        // A B C    R[A] := R[B] / R[C]
	OpIdiv       // A B C    R[A] := R[B] // R[C]
	OpBand       // A B C    R[A] := R[B] & R[C]
	OpBor        // A B C    R[A] := R[B] | R[C]
	OpBxor       // A B C    R[A] := R[B] ~ R[C]
	OpShl        // A B C    R[A] := R[B] << R[C]
	OpShr        // A B C    R[A] := R[B] >> R[C]
	OpMmBin      // A B C    call C metamethod over R[A] and R[B] (Phase 5)
	OpMmBinI     // A sB C k call C metamethod over R[A] and sB (Phase 5)
	OpMmBinK     // A B C k  call C metamethod over R[A] and K[B] (Phase 5)
	OpUnm        // A B      R[A] := -R[B]
	OpBnot       // A B      R[A] := ~R[B]
	OpNot        // A B      R[A] := not R[B]
	OpLen        // A B      R[A] := #R[B]
	OpConcat     // A B      R[A] := R[A].. ... ..R[A+B-1]
	OpClose      // A        close all upvalues >= R[A]
	OpTbc        // A        mark variable A "to be closed" (Phase 5)
	OpJmp        // sJ       pc += sJ
	OpEq         // A B k    if ((R[A] == R[B]) ~= k) then pc++
	OpLt         // A B k    if ((R[A] <  R[B]) ~= k) then pc++
	OpLe         // A B k    if ((R[A] <= R[B]) ~= k) then pc++
	OpEqk        // A B k    if ((R[A] == K[B]) ~= k) then pc++
	OpEqi        // A sB k   if ((R[A] == sB) ~= k) then pc++
	OpLti        // A sB k   if ((R[A] < sB) ~= k) then pc++
	OpLei        // A sB k   if ((R[A] <= sB) ~= k) then pc++
	OpGti        // A sB k   if ((R[A] > sB) ~= k) then pc++
	OpGei        // A sB k   if ((R[A] >= sB) ~= k) then pc++
	OpTest       // A k      if (not R[A] == k) then pc++
	OpTestset    // A B k    if (not R[B] == k) then pc++ else R[A] := R[B]
	OpCall       // A B C    R[A],...,R[A+C-2] := R[A](R[A+1],...,R[A+B-1])
	OpTailcall   // A B C k  return R[A](R[A+1],...,R[A+B-1])
	OpReturn     // A B C k  return R[A],...,R[A+B-2]
	OpReturn0    //           return
	OpReturn1    // A        return R[A]
	OpForloop    // A Bx     update counters; if loop continues then pc -= Bx
	OpForprep    // A Bx     check/prepare counters; if not to run then pc += Bx+1
	OpTforprep   // A Bx     create upvalue for R[A+3]; pc += Bx
	OpTforcall   // A C      R[A+4],...,R[A+3+C] := R[A](R[A+1], R[A+2])
	OpTforloop   // A Bx     if R[A+2] ~= nil then { R[A] := R[A+2]; pc -= Bx }
	OpSetlist    // A B C k  R[A][C+i] := R[A+i], 1 <= i <= B
	OpClosure    // A Bx     R[A] := closure(KPROTO[Bx])
	OpVararg     // A C      R[A],...,R[A+C-2] = vararg
	OpVarargprep // A        adjust vararg parameters
	OpExtraarg   // Ax       extra (larger) argument for previous opcode
)

// NumOpcodes is the official NUM_OPCODES (lopcodes.h:313):
// OP_EXTRAARG + 1 = 83.
const NumOpcodes = int(OpExtraarg) + 1

// OpMode is an instruction format (official enum OpMode, lopcodes.h:32).
// The numeric values match the official enum (iABC = 0 ... isJ = 4).
type OpMode uint8

const (
	ModeABC  OpMode = iota // iABC: A(8) k(1) B(8) C(8)
	ModeABx                // iABx: Bx(17) unsigned
	ModeASBx               // iAsBx: sBx(17) signed (biased by OffsetSBx)
	ModeAx                 // iAx: Ax(25) unsigned
	ModeSJ                 // isJ: sJ(25) signed (biased by OffsetSJ)
)

// Instruction-word field layout (official lopcodes.h:35-58). The bit
// numbering is the official one: the opcode occupies the low 7 bits.
const (
	PosOp  = 0
	SizeOp = 7

	SizeA = 8
	PosA  = PosOp + SizeOp // 7

	PosK = PosA + SizeA // 15 (the iABC 'k' flag bit)

	SizeB = 8
	PosB  = PosK + 1 // 16

	SizeC = 8
	PosC  = PosB + SizeB // 24

	SizeBx = SizeC + SizeB + 1 // 17
	PosBx  = PosK              // 15

	SizeAx = SizeBx + SizeA // 25
	PosAx  = PosA           // 7

	SizeSJ = SizeBx + SizeA // 25
	PosSJ  = PosA           // 7
)

// Argument limits and signed-field offsets (official lopcodes.h:60-101,
// LUAI_IS32INT-independent branch: all fields fit in 32 bits).
const (
	MaxArgA   = (1 << SizeA) - 1 // 255
	MaxArgB   = (1 << SizeB) - 1 // 255
	MaxArgC   = (1 << SizeC) - 1 // 255
	MaxArgBx  = (1 << SizeBx) - 1
	OffsetSBx = MaxArgBx >> 1 // sBx = raw - OffsetSBx, range [-65535, 65536]

	MaxArgAx = (1 << SizeAx) - 1
	MaxArgSJ = (1 << SizeSJ) - 1
	OffsetSJ = MaxArgSJ >> 1 // sJ = raw - OffsetSJ, range [-16777215, 16777216]

	// OffsetSC is shared by the signed C field (sC) and the signed B
	// field of the compare-with-immediate opcodes: the official
	// GETARG_sB(i) is sC2int(GETARG_B(i)) (lopcodes.h:129).
	OffsetSC = MaxArgC >> 1 // 127, range [-127, 128]
)

// opModes records each opcode's instruction format (official
// luaP_opmodes, lopcodes.c:18 — mode field; verified entry-by-entry
// against the reference table, including the iAsBx LOADI/LOADF, iABx
// LOADK/FORLOOP/FORPREP/TFORPREP/TFORLOOP/CLOSURE, iAx LOADKX/EXTRAARG
// and isJ JMP entries).
var opModes = [NumOpcodes]OpMode{
	ModeABC,  // OP_MOVE
	ModeASBx, // OP_LOADI
	ModeASBx, // OP_LOADF
	ModeABx,  // OP_LOADK
	ModeABx,  // OP_LOADKX (Bx = 0; the VM reads the Ax of the following
	// OP_EXTRAARG word — lvm.c:1213-1219; the official opmode table
	// lists iABx here)
	ModeABC, // OP_LOADFALSE
	ModeABC, // OP_LFALSESKIP
	ModeABC, // OP_LOADTRUE
	ModeABC, // OP_LOADNIL
	ModeABC, // OP_GETUPVAL
	ModeABC, // OP_SETUPVAL
	ModeABC, // OP_GETTABUP
	ModeABC, // OP_GETTABLE
	ModeABC, // OP_GETI
	ModeABC, // OP_GETFIELD
	ModeABC, // OP_SETTABUP
	ModeABC, // OP_SETTABLE
	ModeABC, // OP_SETI
	ModeABC, // OP_SETFIELD
	ModeABC, // OP_NEWTABLE
	ModeABC, // OP_SELF
	ModeABC, // OP_ADDI
	ModeABC, // OP_ADDK
	ModeABC, // OP_SUBK
	ModeABC, // OP_MUL
	ModeABC, // OP_MODK
	ModeABC, // OP_POWK
	ModeABC, // OP_DIVK
	ModeABC, // OP_IDIVK
	ModeABC, // OP_BANDK
	ModeABC, // OP_BORK
	ModeABC, // OP_BXORK
	ModeABC, // OP_SHRI
	ModeABC, // OP_SHLI
	ModeABC, // OP_ADD
	ModeABC, // OP_SUB
	ModeABC, // OP_MUL
	ModeABC, // OP_MOD
	ModeABC, // OP_POW
	ModeABC, // OP_DIV
	ModeABC, // OP_IDIV
	ModeABC, // OP_BAND
	ModeABC, // OP_BOR
	ModeABC, // OP_BXOR
	ModeABC, // OP_SHL
	ModeABC, // OP_SHR
	ModeABC, // OP_MMBIN
	ModeABC, // OP_MMBINI
	ModeABC, // OP_MMBINK
	ModeABC, // OP_UNM
	ModeABC, // OP_BNOT
	ModeABC, // OP_NOT
	ModeABC, // OP_LEN
	ModeABC, // OP_CONCAT
	ModeABC, // OP_CLOSE
	ModeABC, // OP_TBC
	ModeSJ,  // OP_JMP
	ModeABC, // OP_EQ
	ModeABC, // OP_LT
	ModeABC, // OP_LE
	ModeABC, // OP_EQK
	ModeABC, // OP_EQI
	ModeABC, // OP_LTI
	ModeABC, // OP_LEI
	ModeABC, // OP_GTI
	ModeABC, // OP_GEI
	ModeABC, // OP_TEST
	ModeABC, // OP_TESTSET
	ModeABC, // OP_CALL
	ModeABC, // OP_TAILCALL
	ModeABC, // OP_RETURN
	ModeABC, // OP_RETURN0
	ModeABC, // OP_RETURN1
	ModeABx, // OP_FORLOOP
	ModeABx, // OP_FORPREP
	ModeABx, // OP_TFORPREP
	ModeABC, // OP_TFORCALL
	ModeABx, // OP_TFORLOOP
	ModeABC, // OP_SETLIST
	ModeABx, // OP_CLOSURE
	ModeABC, // OP_VARARG
	ModeABC, // OP_VARARGPREP
	ModeAx,  // OP_EXTRAARG
}

// opNames holds the official enum identifiers (the disassembler and the
// golden tests use these names).
var opNames = [NumOpcodes]string{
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

// condJumpOps marks the opcodes whose iABC 'k' bit is the
// jump-inversion flag (official luaP_opmodes 'T' flag: OP_EQ..OP_TESTSET
// only). The VM consults it for docondjump semantics (VM-002); the
// other iABC opcodes leave the k bit at 0 (the official CREATE_ABCk
// callers pass k=0 for them).
var condJumpOps = [NumOpcodes]bool{
	int(OpEq): true, int(OpLt): true, int(OpLe): true, int(OpEqk): true,
	int(OpEqi): true, int(OpLti): true, int(OpLei): true, int(OpGti): true,
	int(OpGei): true, int(OpTest): true, int(OpTestset): true,
}

// noAModeOps marks the opcodes whose official luaP_opmodes 'A' flag
// (testAMode, lopcodes.h:383-399) is CLEAR: the opcode does not write a
// Lua value into its A register — it writes through the operand (SETTABUP/
// SETTABLE/SETI/SETFIELD write into the indexed object), reads A without
// writing it (RETURN/RETURN1, comparisons), or ignores A entirely (JMP,
// CLOSE/TBC, MMBIN family, SETUPVAL, TFORPREP/TFORCALL, SETLIST,
// EXTRAARG). findsetreg (ldebug.c:436-479) consults testAMode in the
// default case of its register-provenance scan (VM-002 error messages).
// Transcribed entry by entry from the official table (lopcodes.c:18-103,
// field order MM OT IT T A mode); the golden test pins all 83 entries.
var noAModeOps = [NumOpcodes]bool{
	int(OpSetupval): true,
	int(OpSettabup): true, int(OpSettable): true,
	int(OpSeti): true, int(OpSetfield): true,
	int(OpMmBin): true, int(OpMmBinI): true, int(OpMmBinK): true,
	int(OpClose): true, int(OpTbc): true,
	int(OpJmp): true,
	int(OpEq):  true, int(OpLt): true, int(OpLe): true,
	int(OpEqk): true, int(OpEqi): true,
	int(OpLti): true, int(OpLei): true, int(OpGti): true, int(OpGei): true,
	int(OpTest):   true,
	int(OpReturn): true, int(OpReturn0): true, int(OpReturn1): true,
	int(OpTforprep): true, int(OpTforcall): true,
	int(OpSetlist):  true,
	int(OpExtraarg): true,
}

// mmModeOps marks the opcodes whose official luaP_opmodes 'MM' flag
// (testMMMode, lopcodes.h:383-399) is SET: the metamethod fallback family
// (MMBIN/MMBINI/MMBINK — the only three entries with MM=1 in the official
// table, lopcodes.c:66-68). findsetreg skips the MM-flagged instruction at
// 'lastpc' before scanning ("previous instruction was not actually
// executed", ldebug.c:440-441: the paired arithmetic instruction's fast
// path failed without writing its destination).
var mmModeOps = [NumOpcodes]bool{
	int(OpMmBin): true, int(OpMmBinI): true, int(OpMmBinK): true,
}

// itModeOps marks the opcodes whose official luaP_opmodes 'IT' flag (bit 5,
// testITMode, lopcodes.h:386) is SET: the instruction reads 'L->top' that a
// previous instruction set (the isIT macro, lopcodes.h:396, combines the
// flag with B == 0). The five IT-flagged entries (transcribed from
// lopcodes.c:88-99): OP_CALL and OP_TAILCALL (B=0: arguments counted from
// top), OP_RETURN (B=0: results counted from top), OP_SETLIST (B=0: item
// count from top) and OP_VARARGPREP (actual = top - func - 1, ltm.c:241).
// The VM's trap check consults IsIT in luaG_traceexec's top correction
// (ldebug.c:951-952): a top-reading instruction must still see the top its
// producer set, so traceexec skips the ci->top correction for it.
var itModeOps = [NumOpcodes]bool{
	int(OpCall):       true,
	int(OpTailcall):   true,
	int(OpReturn):     true,
	int(OpSetlist):    true,
	int(OpVarargprep): true,
}

// Mode returns the opcode's instruction format. op must be a valid
// opcode (< NumOpcodes); the VM range-checks decoded opcodes before
// dispatch, so an out-of-range value here is an internal programming
// error and panics (the official check_exp asserts the same).
func (op OpCode) Mode() OpMode {
	if int(op) >= NumOpcodes {
		panic(fmt.Sprintf("bytecode: opcode %d out of range [0,%d)", uint8(op), NumOpcodes))
	}
	return opModes[op]
}

// Name returns the official enum identifier (e.g. "OP_LOADK").
func (op OpCode) Name() string {
	if int(op) >= NumOpcodes {
		panic(fmt.Sprintf("bytecode: opcode %d out of range [0,%d)", uint8(op), NumOpcodes))
	}
	return opNames[op]
}

// String implements fmt.Stringer with the official enum identifier.
func (op OpCode) String() string { return op.Name() }

// IsCondJump reports whether the opcode's k bit is the jump-inversion
// flag (the official luaP_opmodes 'T' flag set). Out-of-range opcodes
// are never cond-jump opcodes.
func (op OpCode) IsCondJump() bool {
	return int(op) < NumOpcodes && condJumpOps[op]
}

// ModifiesA reports the official luaP_opmodes 'A' flag (testAMode): the
// opcode writes a Lua value into its A register (its destination). Out-of-
// range opcodes never modify A — lenient, because findsetreg may scan
// unreachable garbage words of a malformed proto (the official indexes
// opmodes unchecked there, which is UB; golua54 reports instead — see the
// ErrIllegalInstruction policy in internal/vm).
func (op OpCode) ModifiesA() bool {
	return int(op) < NumOpcodes && !noAModeOps[op]
}

// IsMMFallback reports the official luaP_opmodes 'MM' flag (testMMMode):
// the opcode is a metamethod fallback of the preceding arithmetic
// instruction (MMBIN/MMBINI/MMBINK, lvm.c:1518-1546). Out-of-range
// opcodes are never MM fallbacks (same leniency as ModifiesA).
func (op OpCode) IsMMFallback() bool {
	return int(op) < NumOpcodes && mmModeOps[op]
}

// IsITMode reports the official luaP_opmodes 'IT' flag (testITMode): the
// opcode reads 'L->top' when B == 0 (the isIT macro combines this flag
// with the B check, lopcodes.h:396). Out-of-range opcodes are never IT
// opcodes (same leniency as ModifiesA).
func (op OpCode) IsITMode() bool {
	return int(op) < NumOpcodes && itModeOps[op]
}
