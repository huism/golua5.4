package compiler

import "github.com/huism/golua54/internal/bytecode"

// luaKFinish is the final pass over a finished function's code
// (official luaK_finish, lcode.c:1847-1885 + finaltarget, lcode.c:1830-1843).
// It applies three fixes that only make sense once the whole body is known:
//
//   - RETURN0/RETURN1 are promoted to OP_RETURN when the function is
//     vararg or needs to close upvalues (OP_RETURN carries the k bit and
//     the C field those cases require);
//   - OP_RETURN/OP_TAILCALL get k=1 when the function builds upvalues
//     (needclose) and C = numparams+1 when vararg (the VM restores the
//     func field of a vararg frame from it — lvm.c:1702/1739);
//   - every OP_JMP is re-aimed at the end of any chain of jumps it starts
//     (finaltarget), so the VM never walks a JMP-of-JMPs.
//
// Words are rewritten through the bytecode constructors (the official
// mutates fields in place; both preserve every other bit).
func (c *Compiler) luaKFinish(fs *FuncState) {
	p := fs.f
	for i := 0; i < len(p.Code); i++ {
		w := p.Code[i]
		switch w.Opcode() {
		case bytecode.OpReturn0, bytecode.OpReturn1:
			if !(fs.needclose || p.IsVararg == 1) {
				continue // no extra work
			}
			// use OP_RETURN to do the extra work (official FALLTHROUGH)
			p.Code[i] = bytecode.NewABC(bytecode.OpReturn, w.A(), w.B(), w.C(), w.K())
			p.Code[i] = applyReturnArgs(fs, p.Code[i])
		case bytecode.OpReturn, bytecode.OpTailcall:
			p.Code[i] = applyReturnArgs(fs, w)
		case bytecode.OpJmp:
			c.fixJump(fs, i, finalTarget(p.Code, i))
		}
	}
}

// applyReturnArgs applies the RETURN/TAILCALL fixes of luaK_finish:
// k=1 when the function needs to close upvalues; C = numparams+1 when
// vararg (opcodes.md §3 rows 69/70; lopcodes.h Notes: "C > 0 means the
// function is vararg, so that its 'func' must be corrected before
// returning").
func applyReturnArgs(fs *FuncState, w bytecode.Instruction) bytecode.Instruction {
	if fs.needclose {
		w = bytecode.NewABC(w.Opcode(), w.A(), w.B(), w.C(), 1)
	}
	if fs.f.IsVararg == 1 {
		w = bytecode.NewABC(w.Opcode(), w.A(), w.B(), fs.f.NumParams+1, w.K())
	}
	return w
}

// finalTarget follows a chain of OP_JMP words from i and returns the first
// non-jump position it reaches (official finaltarget, lcode.c:1830-1843).
// The 100-hop bound mirrors the official "avoid infinite loops" guard.
func finalTarget(code []bytecode.Instruction, i int) int {
	for count := 0; count < 100; count++ {
		w := code[i]
		if w.Opcode() != bytecode.OpJmp {
			break
		}
		i += w.SJ() + 1
	}
	return i
}
