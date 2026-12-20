package vm

// VM-002 load-family opcodes (official lvm.c:1184-1240): MOVE / LOADI /
// LOADF / LOADK / LOADKX / LOADFALSE / LFALSESKIP / LOADTRUE / LOADNIL.
//
// These never carry a metamethod fallback, so no MMBIN* pairing: each either
// advances pc by one (the loop default) or, for LOADKX / LFALSESKIP, by two
// (x.next = pc+2 skips the consumed OP_EXTRAARG word / the skipped
// instruction).

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// execLoad runs the load family.
func (x *execCtx) execLoad(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpMove:
		// setobj2s(RA, vRB) (lvm.c:1185-1190): a value copy including
		// reference identity.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, x.L.Get(bIdx))
		return nil

	case bytecode.OpLoadi:
		// setivalue(ra, GETARG_SBx(i)) (lvm.c:1192-1197).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Int(int64(i.SBx())))
		return nil

	case bytecode.OpLoadf:
		// setfltvalue(ra, cast_num(GETARG_SBx(i))) (lvm.c:1199-1204).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Float(float64(i.SBx())))
		return nil

	case bytecode.OpLoadk:
		// setobj2s(ra, k + GETARG_Bx(i)) (lvm.c:1206-1211).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		kv, err := x.getK(i.Bx())
		if err != nil {
			return err
		}
		x.L.Set(aIdx, kv)
		return nil

	case bytecode.OpLoadkx:
		// rb = k + GETARG_Ax(*pc); pc++ (lvm.c:1216-1222): the constant
		// index rides in the following OP_EXTRAARG word, so an invalid
		// index blames that word (getKAt at w).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		w := x.pc + 1
		if w >= len(x.code) {
			return x.illegalAt(x.pc, "OP_LOADKX requires the following OP_EXTRAARG")
		}
		ex := x.code[w]
		if ex.Opcode() != bytecode.OpExtraarg {
			return x.illegalAt(w, "expected OP_EXTRAARG after OP_LOADKX")
		}
		kv, err := x.getKAt(ex.Ax(), w)
		if err != nil {
			return err
		}
		x.L.Set(aIdx, kv)
		x.next = w + 1 // consume the EXTRAARG word
		return nil

	case bytecode.OpLoadfalse:
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Bool(false))
		return nil

	case bytecode.OpLfalseSkip:
		// setbfvalue(ra); pc++ (skip the next instruction) (lvm.c:1224-1229).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Bool(false))
		x.next = x.pc + 2
		return nil

	case bytecode.OpLoadtrue:
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Bool(true))
		return nil

	case bytecode.OpLoadnil:
		// do { setnilvalue(s2v(ra++)); } while (b--) (lvm.c:1235-1240):
		// nil out B+1 slots R[A]..R[A+B]. Window check A then A+B.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		b := i.B()
		if _, err := x.regIdx(i.A()+b, "A+B"); err != nil {
			return err
		}
		for r := 0; r <= b; r++ {
			x.L.Set(aIdx+r, value.Nil())
		}
		return nil
	}
	return nil // unreachable: dispatch routes only load opcodes here
}
