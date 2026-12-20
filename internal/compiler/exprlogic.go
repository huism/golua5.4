package compiler

import (
	"github.com/huism/golua54/internal/bytecode"
)

// Condition and short-circuit machinery (official lcode.c:1101-1218:
// negatecondition/jumponcond/luaK_goiftrue/luaK_goiffalse/codenot, plus
// condjump from lcode.c:223-226).
//
// Jump polarity model (verified against lvm.c and the official probe):
// every conditional jump TAKES the branch when the tested condition holds;
// the k bit inverts the test (lopcode comments describe the SKIP: "if
// ((R[A] op R[B]) ~= k) then pc++"). A t-list entry is jumped when the
// expression value is TRUE, an f-list entry when it is FALSE. TESTSET
// k=0 jumps when R[B] is falsy (value falls into R[A] otherwise);
// TESTSET k=1 jumps when R[B] is truthy. TEST k=0 skips the following JMP
// when R[A] is truthy.

// negateCondition flips the k bit of the comparison controlling the
// expression's jump (official negatecondition, lcode.c:1104-1110). The
// official asserts the control is a test-mode opcode that is neither
// TESTSET nor TEST — only comparison jumps reach here (codenot's VJmp
// case and goiftrue's VJmp case).
func (c *Compiler) negateCondition(fs *FuncState, e *ExpDesc) {
	if c.err != nil {
		return // sentinel discipline
	}
	ctrl := fs.getJumpControl(e.Info)
	w := fs.f.Code[ctrl]
	fs.f.Code[ctrl] = bytecode.NewABC(w.Opcode(), w.A(), w.B(), w.C(), w.K()^1)
}

// condJump emits a test/comparison opcode followed by an unresolved JMP
// and returns the jump position (official condjump, lcode.c:223-226).
func (c *Compiler) condJump(fs *FuncState, op bytecode.OpCode, a, b, cc, k int) int {
	c.codeABCk(fs, op, a, b, cc, k)
	return c.jump(fs)
}

// jumpOnCond emits code to jump when e is cond (official jumponcond,
// lcode.c:1115-1128): a preceding OP_NOT is cancelled in favor of an
// inverted TEST; otherwise the value is discharged to a register and
// TESTSET picks it up (NO_REG A, the official leaves A unused until
// patching decides the value's destination).
func (c *Compiler) jumpOnCond(fs *FuncState, e *ExpDesc, cond bool) int {
	if e.Kind == VReloc {
		w := fs.f.Code[e.Info]
		if w.Opcode() == bytecode.OpNot {
			c.removeLastInstruction() // remove previous OP_NOT
			return c.condJump(fs, bytecode.OpTest, w.B(), 0, 0, toInt(!cond))
		}
		// else go through
	}
	c.discharge2anyReg(fs, e)
	c.freeExp(fs, e)
	return c.condJump(fs, bytecode.OpTestset, noReg, e.Info, 0, toInt(cond))
}

// toInt converts a condition to the official int (0/1) for a k field.
func toInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// goifTrue emits code to go through when e is true, jumping otherwise
// (official luaK_goiftrue, lcode.c:1133-1155). The new jump joins the
// false list; the true list jumps to here (to go through) and is closed.
func (c *Compiler) goifTrue(fs *FuncState, e *ExpDesc) {
	var pc int // pc of new jump
	c.dischargeVars(fs, e)
	switch e.Kind {
	case VJmp: // condition?
		c.negateCondition(fs, e) // jump when it is false
		pc = e.Info              // save jump position
	case VK, VKFlt, VKInt, VKStr, VTrue:
		pc = noJump // always true; do nothing
	default:
		pc = c.jumpOnCond(fs, e, false) // jump when false
	}
	c.concat(fs, &e.F, pc) // insert new jump in false list
	c.patchToHere(fs, e.T) // true list jumps to here (to go through)
	e.T = noJump
}

// goiffalse emits code to go through when e is false, jumping otherwise
// (official luaK_goiffalse, lcode.c:1160-1182). The new jump joins the
// true list; the false list jumps to here and is closed.
func (c *Compiler) goiffalse(fs *FuncState, e *ExpDesc) {
	var pc int // pc of new jump
	c.dischargeVars(fs, e)
	switch e.Kind {
	case VJmp:
		pc = e.Info // already jump if true
	case VNil, VFalse:
		pc = noJump // always false; do nothing
	default:
		pc = c.jumpOnCond(fs, e, true) // jump if true
	}
	c.concat(fs, &e.T, pc) // insert new jump in 't' list
	c.patchToHere(fs, e.F) // false list jumps to here (to go through)
	e.F = noJump
}

// codeNot generates code for 'not e', folding constants (official codenot,
// lcode.c:1187-1218). After the operation the true/false lists are
// interchanged and both are value-free (removevalues): a negated test
// never needs its value materialized.
func (c *Compiler) codeNot(fs *FuncState, e *ExpDesc) {
	if c.err != nil {
		return
	}
	switch e.Kind {
	case VNil, VFalse:
		e.Kind = VTrue // true == not nil == not false
	case VK, VKFlt, VKInt, VKStr, VTrue:
		e.Kind = VFalse // false == not "x" == not 0.5 == not 1 == not true
	case VJmp:
		c.negateCondition(fs, e)
	case VReloc, VNonreloc:
		c.discharge2anyReg(fs, e)
		c.freeExp(fs, e)
		e.Info = c.codeABC(fs, bytecode.OpNot, 0, e.Info, 0)
		e.Kind = VReloc
	}
	// interchange true and false lists
	e.F, e.T = e.T, e.F
	c.removeValues(fs, e.F) // values are useless when negated
	c.removeValues(fs, e.T)
}
