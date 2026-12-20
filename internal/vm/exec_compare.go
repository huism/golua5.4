package vm

// VM-002 comparison/jump-family opcodes (official lvm.c:1607-1680 + the
// op_order / op_orderI macros at lvm.c:1021-1056 and the dojump macros at
// lvm.c:1096-1107).
//
// Jump mechanics (docondjump, lvm.c:1107): a conditional jump is always
// followed by a JMP word. taken <=> cond == k; not taken -> pc++ (skip the
// JMP word, land at cur+2); taken -> donextjump (read the JMP word at cur+1,
// land at cur+1+sJ+1). A plain JMP lands at cur+1+sJ (dojump with e=0).
//
// Equality (luaV_equalobj, lvm.c:577-626): same-object references are equal
// before any metamethod; distinct table/userdata consult __eq (t1's
// metatable, then t2's); everything else is raw equality (value.Equal <-
// rawequalobj). OP_EQK uses raw equality directly (no __eq — the official
// comment: "basic types do not use '__eq'").

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// relOp selects the relation of an immediate-form comparison (op_orderI).
type relOp int

const (
	relLT relOp = iota
	relLE
	relGT
	relGE
)

func (r relOp) int(a, b int64) bool {
	switch r {
	case relLT:
		return a < b
	case relLE:
		return a <= b
	case relGT:
		return a > b
	default:
		return a >= b
	}
}

func (r relOp) float(a, b float64) bool {
	switch r {
	case relLT:
		return a < b
	case relLE:
		return a <= b
	case relGT:
		return a > b
	default:
		return a >= b
	}
}

// execCompare runs the comparison/jump family.
func (x *execCtx) execCompare(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	case bytecode.OpJmp:
		// dojump(ci, i, 0) (lvm.c:1096/1607-1609): pc += sJ. The official pc
		// at case entry is cur+1 (vmfetch), so the landing is cur+1+sJ.
		x.next = x.pc + 1 + i.SJ()
		x.syncTrap() // dojump's updatetrap (lvm.c:1096): signals/hooks re-sync
		return nil

	case bytecode.OpEq:
		// lvm.c:1611-1617: cond = luaV_equalobj(ra, rb); docondjump.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		cond, err := x.equalObj(x.L.Get(aIdx), x.L.Get(bIdx))
		if err != nil {
			return err
		}
		return x.doCondJump(i, cond)

	case bytecode.OpEqk:
		// lvm.c:1627-1633: rb = KB(i) (raw B = K index); raw equality (no
		// __eq — basic types). Window A -> K bounds.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		kb, err := x.getK(i.B())
		if err != nil {
			return err
		}
		return x.doCondJump(i, value.Equal(x.L.Get(aIdx), kb))

	case bytecode.OpEqi:
		// lvm.c:1635-1646: Int -> iv==im, Float -> numeq(fa, (float)im),
		// else cond=0 (other types cannot equal a number). Window A only.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		ra := x.L.Get(aIdx)
		im := int64(i.SB())
		var cond bool
		switch ra.Kind() {
		case value.KindInt:
			cond = ra.Int() == im
		case value.KindFloat:
			cond = ra.Float() == float64(im)
		}
		return x.doCondJump(i, cond)

	case bytecode.OpLt:
		return x.opOrderReg(i, tmLt)
	case bytecode.OpLe:
		return x.opOrderReg(i, tmLe)

	case bytecode.OpLti:
		return x.opOrderImm(i, relLT, false, tmLt)
	case bytecode.OpLei:
		return x.opOrderImm(i, relLE, false, tmLe)
	case bytecode.OpGti:
		return x.opOrderImm(i, relGT, true, tmLt)
	case bytecode.OpGei:
		return x.opOrderImm(i, relGE, true, tmLe)

	case bytecode.OpTest:
		// lvm.c:1664-1668: cond = !l_isfalse(ra); docondjump. Window A only.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		return x.doCondJump(i, x.L.Get(aIdx).IsTrue())

	case bytecode.OpTestset:
		// lvm.c:1670-1680: if (isfalse(rb) == k) pc++ (not taken); else copy
		// R[B] -> R[A] and donextjump (taken). Windows A -> B.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		rb := x.L.Get(bIdx)
		if rb.IsFalse() == (i.K() != 0) {
			x.next = x.pc + 2 // not taken: skip the JMP word
			return nil
		}
		x.L.Set(aIdx, rb)
		return x.doNextJump()
	}
	return nil // unreachable: dispatch routes only compare opcodes here
}

// opOrderReg runs OP_LT/OP_LE (op_order, lvm.c:1021-1034): windows A -> B,
// then value.Less/LessEqual (number-number exact + string-string bytes.Compare)
// or, on OpNoOrder, callOrderTM(__lt/__le).
func (x *execCtx) opOrderReg(i bytecode.Instruction, event int) error {
	aIdx, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	bIdx, err := x.regIdx(i.B(), "B")
	if err != nil {
		return err
	}
	ra, rb := x.L.Get(aIdx), x.L.Get(bIdx)
	var cond bool
	if event == tmLe {
		if res, err := value.LessEqual(ra, rb); err == nil {
			cond = res
		} else {
			cond, err = x.callOrderTM(ra, rb, tmLe)
			if err != nil {
				return err
			}
		}
	} else {
		if res, err := value.Less(ra, rb); err == nil {
			cond = res
		} else {
			cond, err = x.callOrderTM(ra, rb, tmLt)
			if err != nil {
				return err
			}
		}
	}
	return x.doCondJump(i, cond)
}

// opOrderImm runs OP_LTI/LEI/GTI/GEI (op_orderI, lvm.c:1041-1056): window A
// only; Int -> exact integer compare vs the immediate, Float -> float compare
// vs (float)im, else callOrderITM(ra, im, inv, isf=GETARG_C raw, tm). inv=1
// (GTI/GEI) flips the operands so __lt/__le express > and >=.
func (x *execCtx) opOrderImm(i bytecode.Instruction, rel relOp, inv bool, event int) error {
	aIdx, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	ra := x.L.Get(aIdx)
	im := int64(i.SB())
	var cond bool
	switch ra.Kind() {
	case value.KindInt:
		cond = rel.int(ra.Int(), im)
	case value.KindFloat:
		cond = rel.float(ra.Float(), float64(im))
	default:
		isf := i.C() != 0 // GETARG_C raw (op_orderI else branch, lvm.c:1053)
		cond, err = x.callOrderITM(ra, im, inv, isf, event)
		if err != nil {
			return err
		}
	}
	return x.doCondJump(i, cond)
}

// equalObj is luaV_equalobj (lvm.c:577-626) for the OP_EQ site: distinct
// table/userdata references consult __eq (t1's metatable FIRST, then t2's —
// the official fasttm(t1->mt, TM_EQ) / fasttm(t2->mt, TM_EQ) order, probe
// p05); everything else (including same-object references) is raw equality.
// The official checks object identity BEFORE __eq; golua54 mirrors that.
// __eq is consulted only within one tag (table/userdata) — never across
// kinds (lvm.c:598). A found __eq of ANY type is executed (the official
// equalobj does not function-check it either: a non-function value dead-ends
// in runtime.Precall's tryfuncTM chain — probe p10 names it 'eq').
func (x *execCtx) equalObj(a, b value.Value) (bool, error) {
	if a.Kind() == b.Kind() &&
		(a.Kind() == value.KindTable || a.Kind() == value.KindUserdata) {
		if a.Object() == b.Object() {
			return true, nil // same object (official hvalue(t1)==hvalue(t2))
		}
		if tm, found := x.getTMByObj(a, tmEq); found {
			return x.callEqTM(tm, a, b)
		}
		if tm, found := x.getTMByObj(b, tmEq); found {
			return x.callEqTM(tm, a, b)
		}
		return false, nil // no __eq: objects are different
	}
	return value.Equal(a, b), nil
}

// callEqTM is the official __eq invocation (lvm.c:617-621): res = L->top.p
// is evaluated BEFORE callTMres pushes anything, so res aliases the func slot
// after poscall (the result move is a self-assignment; probe p05 confirms the
// truthiness semantics). The official OP_EQ site wraps equalobj in Protect
// (lvm.c:1607-1616) — savestate runs here so the pushes land above the frame
// window. The result is tested with !isfalse.
func (x *execCtx) callEqTM(tm, a, b value.Value) (bool, error) {
	if err := x.savestate(); err != nil {
		return false, err
	}
	resIdx := x.L.Top() // res = L->top.p, before the pushes (lvm.c:620)
	if err := x.callTMres(tm, a, b, resIdx); err != nil {
		return false, err
	}
	return !x.L.Get(resIdx).IsFalse(), nil
}

// doCondJump is docondjump (lvm.c:1107): taken <=> cond == k. Not taken ->
// x.next = pc+2 (skip the following JMP word — the official's bare `pc++`
// carries NO updatetrap, mirrored); taken -> doNextJump (the dojump tail,
// which does sync).
func (x *execCtx) doCondJump(i bytecode.Instruction, cond bool) error {
	if cond != (i.K() != 0) {
		x.next = x.pc + 2 // not taken: skip the JMP word
		return nil
	}
	return x.doNextJump()
}

// doNextJump is donextjump (lvm.c:1100): the instruction after the
// conditional jump must be a JMP; land at w + sJ + 1 (w = pc+1). The
// conditional instruction itself is not needed (the official macro reads
// the JMP word from *pc, lvm.c:1101).
func (x *execCtx) doNextJump() error {
	w := x.pc + 1
	if w >= len(x.code) {
		return x.illegalAt(x.pc, "conditional jump requires the following OP_JMP")
	}
	ni := x.code[w]
	if ni.Opcode() != bytecode.OpJmp {
		return x.illegalAt(w, "expected OP_JMP after the conditional jump")
	}
	x.next = w + ni.SJ() + 1
	x.syncTrap() // dojump's updatetrap (lvm.c:1096) via donextjump (lvm.c:1100)
	return nil
}
