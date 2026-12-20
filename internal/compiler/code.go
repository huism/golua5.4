package compiler

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// ---------------------------------------------------------------------------
// Instruction emitters (official lcode.c:383-465)
// ---------------------------------------------------------------------------
//
// Every emitter funnels into code(), which appends the instruction word
// and stamps its line info (official luaK_code -> savelineinfo with
// ls->lastline). After an error is latched, emitters are no-ops returning
// sentinels (-1 / noJump), mirroring the official longjmp unwind: nothing
// after the first error may be consumed.

// code appends instruction i to the current function and returns its pc
// (official luaK_code, lcode.c:383-396).
func (c *Compiler) code(fs *FuncState, i bytecode.Instruction) int {
	if c.err != nil {
		return -1
	}
	fs.f.Code = append(fs.f.Code, i)
	fs.f.LineInfo = append(fs.f.LineInfo, 0) // placeholder; saveLineInfo fills it
	fs.saveLineInfo(c.line)
	return len(fs.f.Code) - 1
}

// codeABCk emits an iABC instruction (official luaK_codeABCk, lcode.c:398-406).
func (c *Compiler) codeABCk(fs *FuncState, op bytecode.OpCode, a, b, cc, k int) int {
	return c.code(fs, bytecode.NewABC(op, a, b, cc, k))
}

// codeABC emits an iABC instruction with k=0 (official luaK_codeABC).
func (c *Compiler) codeABC(fs *FuncState, op bytecode.OpCode, a, b, cc int) int {
	return c.codeABCk(fs, op, a, b, cc, 0)
}

// codeABx emits an iABx instruction (official luaK_codeABx, lcode.c:409-417).
func (c *Compiler) codeABx(fs *FuncState, op bytecode.OpCode, a, bx int) int {
	return c.code(fs, bytecode.NewABx(op, a, bx))
}

// codeAsBx emits an iAsBx instruction (official codeAsBx, lcode.c:419-428).
func (c *Compiler) codeAsBx(fs *FuncState, op bytecode.OpCode, a, sbx int) int {
	return c.code(fs, bytecode.NewAsBx(op, a, sbx))
}

// codeSJ emits a JMP with the given signed offset (official codesJ for
// OP_JMP, lcode.c:430-439; the k bit of isJ words belongs to sJ and is
// always 0 — opcodes.md §1.2).
func (c *Compiler) codeSJ(fs *FuncState, sj int) int {
	return c.code(fs, bytecode.NewSJ(bytecode.OpJmp, sj))
}

// codeExtraArg emits an OP_EXTRAARG word (official codeextraarg,
// lcode.c:441-450). It is never dispatched alone by the VM; it feeds the
// preceding LOADKX/NEWTABLE/SETLIST (lopcodes.h Notes).
func (c *Compiler) codeExtraArg(fs *FuncState, a int) int {
	return c.code(fs, bytecode.NewAx(bytecode.OpExtraarg, a))
}

// codeK emits "load constant K[k] into R[reg]": OP_LOADK when the index
// fits MAXARG_Bx, otherwise OP_LOADKX followed by OP_EXTRAARG (official
// luaK_codek, lcode.c:452-465).
func (c *Compiler) codeK(fs *FuncState, reg, k int) int {
	if k <= bytecode.MaxArgBx {
		return c.codeABx(fs, bytecode.OpLoadk, reg, k)
	}
	p := c.codeABx(fs, bytecode.OpLoadkx, reg, 0)
	c.codeExtraArg(fs, k)
	return p
}

// ret emits a return instruction (official luaK_ret, lcode.c:208-221):
// RETURN0 for nret==0, RETURN1 for nret==1, RETURN otherwise; B = nret+1
// always (the B field counts the function itself for RETURN/RETURN1 —
// lvm.c reads it back in luaK_finish for vararg frames).
func (c *Compiler) ret(fs *FuncState, first, nret int) {
	var op bytecode.OpCode
	switch nret {
	case 0:
		op = bytecode.OpReturn0
	case 1:
		op = bytecode.OpReturn1
	default:
		op = bytecode.OpReturn
	}
	c.codeABC(fs, op, first, nret+1, 0)
}

// loadNil emits OP_LOADNIL setting R[from]..R[from+n-1] to nil, merging
// with a preceding compatible LOADNIL when possible (official luaK_nil,
// lcode.c:132-153 — e.g. `local a; local b` generates a single opcode).
// The merge is guarded by the lasttarget mark: a jump target between the
// instructions disables it (previousinstruction).
func (c *Compiler) loadNil(fs *FuncState, from, n int) {
	if c.err != nil {
		return
	}
	l := from + n - 1 // last register to set nil
	if prev, ok := fs.previousInstruction(); ok && prev.Opcode() == bytecode.OpLoadnil {
		pfrom := prev.A()      // previous range start
		pl := pfrom + prev.B() // previous range end
		if (pfrom <= from && from <= pl+1) ||
			(from <= pfrom && pfrom <= l+1) { // can connect both?
			if pfrom < from {
				from = pfrom // from = min(from, pfrom)
			}
			if pl > l {
				l = pl // l = max(l, pl)
			}
			fs.f.Code[fs.pc()-1] = bytecode.NewABC(bytecode.OpLoadnil, from, l-from, 0, 0)
			return
		} // else: fall through to a new instruction
	}
	c.codeABC(fs, bytecode.OpLoadnil, from, n-1, 0)
}

// loadInt loads integer i into R[reg] (official luaK_int, lcode.c:673-679):
// OP_LOADI when i fits the sBx field, otherwise a constant-pool entry.
func (c *Compiler) loadInt(fs *FuncState, reg int, i int64) {
	if c.err != nil {
		return
	}
	if fitsBx(i) {
		c.codeAsBx(fs, bytecode.OpLoadi, reg, int(i))
	} else {
		c.codeK(fs, reg, c.intK(fs, i))
	}
}

// loadFloat loads float f into R[reg] (official luaK_float, lcode.c:681-691):
// OP_LOADF when f is an integral value that fits the sBx field, otherwise a
// constant-pool entry (numberK separates integral floats from integer keys).
//
// Note: a source-level -0.0 never reaches here as a negative zero — the
// official compiler parses it as unary minus applied to 0.0 (LOADF + UNM,
// verified by probe), and loadFloat(+0.0) emits LOADF sBx=0.
func (c *Compiler) loadFloat(fs *FuncState, reg int, f float64) {
	if c.err != nil {
		return
	}
	if fi, ok := value.FltToInt(f, value.F2Ieq); ok && fitsBx(fi) {
		c.codeAsBx(fs, bytecode.OpLoadf, reg, int(fi))
	} else {
		c.codeK(fs, reg, c.numberK(fs, f))
	}
}

// fitsBx reports whether i can be stored in an sBx operand (official
// fitsBx, lcode.c:668-671): sBx range [-OFFSET_sBx, MAXARG_Bx-OFFSET_sBx]
// = [-65535, 65536] (opcodes.md §1.2).
func fitsBx(i int64) bool {
	return i >= -bytecode.OffsetSBx && i <= bytecode.MaxArgBx-bytecode.OffsetSBx
}

// fitsC reports whether i can be stored in an sC operand (official fitsC,
// lcode.c:660-666), computed without overflow risk in the hidden addition:
// (uint(i) + OFFSET_sC) <= MAXARG_C.
func fitsC(i int64) bool {
	return uint64(i)+uint64(bytecode.OffsetSC) <= bytecode.MaxArgC
}

// ---------------------------------------------------------------------------
// Register allocation (official lcode.c:467-543 + lparser.c reglevel)
// ---------------------------------------------------------------------------
//
// The register file is one flat stack: local variables occupy registers
// [0, nvarStack), expression temporaries are reserved above it.
// maxstacksize tracks the high-water mark (and doubles as the function's
// stack-size declaration in the Proto header); MAXREGS=255 is the hard cap
// because the A field is 8 bits.

// checkStack grows the function's maxstacksize to accommodate n more
// registers, failing with the official message at the MAXREGS cap
// (official luaK_checkstack, lcode.c:467-479).
func (c *Compiler) checkStack(fs *FuncState, n int) {
	newstack := fs.freereg + n
	if newstack > fs.f.MaxStacksize {
		if newstack >= maxRegs {
			c.fail("function or expression needs too many registers")
			return
		}
		fs.f.MaxStacksize = newstack
	}
}

// reserveregs reserves n registers for expression temporaries (official
// luaK_reserveregs, lcode.c:481-486).
func (c *Compiler) reserveregs(fs *FuncState, n int) {
	if c.err != nil {
		return
	}
	c.checkStack(fs, n)
	fs.freereg += n
}

// freeReg frees one temporary register (official freereg, lcode.c:492-497):
// only registers at or above the local level are freed. (The official
// lua_assert(reg == fs->freereg) is debug-only; callers free LIFO.)
func (c *Compiler) freeReg(fs *FuncState, reg int) {
	if reg >= fs.nvarStack() {
		fs.freereg--
	}
}

// freeRegs frees two temporary registers, larger index first (official
// freeregs, lcode.c:503-514) — the freereg counter only steps down by one,
// so the order matters when the two are adjacent.
func (c *Compiler) freeRegs(fs *FuncState, r1, r2 int) {
	if r1 > r2 {
		c.freeReg(fs, r1)
		c.freeReg(fs, r2)
	} else {
		c.freeReg(fs, r2)
		c.freeReg(fs, r1)
	}
}

// previousInstruction returns the instruction before the current pc, or
// ok=false when a jump target sits between them (official
// previousinstruction, lcode.c:117-130: the official returns an invalid
// all-ones word whose opcode 127 can never match; ok=false is the Go
// equivalent and callers branch on it).
func (fs *FuncState) previousInstruction() (bytecode.Instruction, bool) {
	pc := fs.pc()
	if pc > fs.lasttarget {
		return fs.f.Code[pc-1], true
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// Jump backpatching (official lcode.c:155-315)
// ---------------------------------------------------------------------------
//
// Patch lists are intrusive singly-linked chains threaded through the sJ
// field of OP_JMP words: a list head is a pc; getjump(pc) reads the
// successor ((pc+1)+sJ) or NO_JUMP at the tail. fixjump rewrites the sJ
// field once the destination is known. This is the 5.4 replacement for the
// 5.1-era "jmpgap" scheme named in the TASKS row.

// jump emits an unconditional JMP with an unresolved destination and
// returns its pc — the head of a (singleton) patch list (official
// luaK_jump, lcode.c:200-206).
func (c *Compiler) jump(fs *FuncState) int {
	return c.codeSJ(fs, noJump)
}

// getLabel returns the current pc and marks it as a jump target, so
// optimizations like the LOADNIL merge do not cross a basic-block
// boundary (official luaK_getlabel, lcode.c:233-238).
func (fs *FuncState) getLabel() int {
	fs.lasttarget = fs.pc()
	return fs.pc()
}

// getJump returns the absolute destination of the jump at pc, or noJump
// for the list tail (official getjump, lcode.c:155-166).
func (fs *FuncState) getJump(pc int) int {
	offset := fs.f.Code[pc].SJ()
	if offset == noJump {
		return noJump // point to itself represents end of list
	}
	return (pc + 1) + offset
}

// fixJump rewrites the jump at pc to target dest (official fixjump,
// lcode.c:168-180). Destinations beyond the sJ range are the official
// "control structure too long" syntax error.
func (c *Compiler) fixJump(fs *FuncState, pc, dest int) {
	if c.err != nil {
		return
	}
	offset := dest - (pc + 1)
	if offset < -bytecode.OffsetSJ || offset > bytecode.MaxArgSJ-bytecode.OffsetSJ {
		c.fail("control structure too long")
		return
	}
	w := fs.f.Code[pc]
	// Only the sJ field changes (official SETARG_sJ); the opcode is
	// preserved from the word being fixed.
	fs.f.Code[pc] = bytecode.NewSJ(w.Opcode(), offset)
}

// concat splices patch list l2 onto the end of list l1 (official
// luaK_concat, lcode.c:182-198).
func (c *Compiler) concat(fs *FuncState, l1 *int, l2 int) {
	if c.err != nil {
		return
	}
	if l2 == noJump {
		return // nothing to concatenate
	}
	if *l1 == noJump {
		*l1 = l2 // l1 points to l2
		return
	}
	list := *l1
	for {
		next := fs.getJump(list)
		if next == noJump {
			break
		}
		list = next
	}
	c.fixJump(fs, list, l2) // last element links to l2
}

// patchList points every jump in list to target (official luaK_patchlist,
// lcode.c:307-311). TESTSET controls are demoted to TEST (no value is
// produced by a plain patch — patchtestreg with NO_REG).
func (c *Compiler) patchList(fs *FuncState, list, target int) {
	// Official: lua_assert(target <= fs->pc) — debug-only.
	c.patchListAux(fs, list, target, noReg, target)
}

// patchToHere patches list to the current pc, marked as a jump target
// (official luaK_patchtohere, lcode.c:313-316).
func (c *Compiler) patchToHere(fs *FuncState, list int) {
	hr := fs.getLabel()
	c.patchList(fs, list, hr)
}

// getJumpControl returns the position of the instruction "controlling" the
// jump at pc: the preceding instruction when it is a test/conditional jump
// (official testTMode — luaP_opmodes bit 4, "operator is a test (next
// instruction must be a jump)"; the same set as bytecode.OpCode.IsCondJump,
// verified in CMP-001), or the jump itself (official getjumpcontrol,
// lcode.c:244-258 — the official returns Instruction*; the position is the
// Go equivalent, keeping the write site in the caller's hands).
func (fs *FuncState) getJumpControl(pc int) int {
	if pc >= 1 && fs.f.Code[pc-1].Opcode().IsCondJump() {
		return pc - 1
	}
	return pc
}

// patchTestReg patches the destination register of a TESTSET control and
// returns 1 when the control was a TESTSET, 0 otherwise (official
// patchtestreg, lcode.c:260-276):
//
//   - reg != NO_REG and reg != B: the value lands in R[reg] (SETARG_A);
//   - otherwise the control becomes a plain TEST (no register value) —
//     CREATE_ABCk(OP_TEST, B, 0, 0, k).
//
// The control instruction lives at node or node-1 (getJumpControl); the
// word is rewritten in place.
func (c *Compiler) patchTestReg(fs *FuncState, node, reg int) int {
	ctrl := fs.getJumpControl(node)
	i := fs.f.Code[ctrl]
	if i.Opcode() != bytecode.OpTestset {
		return 0 // cannot patch other instructions
	}
	if reg != noReg && reg != i.B() {
		fs.f.Code[ctrl] = bytecode.NewABC(bytecode.OpTestset, reg, i.B(), 0, i.K())
	} else {
		// no register to put the value in, or the register already holds it
		fs.f.Code[ctrl] = bytecode.NewABC(bytecode.OpTest, i.B(), 0, 0, i.K())
	}
	return 1
}

// removeValues traverses a list of tests ensuring none produces a value
// (official removevalues, lcode.c:278-286).
func (c *Compiler) removeValues(fs *FuncState, list int) {
	if c.err != nil {
		return
	}
	for ; list != noJump; list = fs.getJump(list) {
		c.patchTestReg(fs, list, noReg)
	}
}

// patchListAux traverses a list of tests patching destinations and
// registers (official patchlistaux, lcode.c:289-305): tests producing
// values jump to vtarget and put their value in reg; other tests jump to
// dtarget.
func (c *Compiler) patchListAux(fs *FuncState, list, vtarget, reg, dtarget int) {
	if c.err != nil {
		return
	}
	for list != noJump {
		next := fs.getJump(list)
		if c.patchTestReg(fs, list, reg) != 0 {
			c.fixJump(fs, list, vtarget)
		} else {
			c.fixJump(fs, list, dtarget) // jump to default target
		}
		list = next
	}
}
