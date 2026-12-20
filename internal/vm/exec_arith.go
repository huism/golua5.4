package vm

// VM-002 arithmetic-family opcodes (official lvm.c:1402-1573 + the op_*
// macros at lvm.c:913-1013): immediate / K-constant / register binary forms,
// the MMBIN* metamethod-fallback family, and the unary UNM/BNOT/NOT/LEN.
//
// Pairing (exec_test.go encoding notes, lvm.c:1518-1546): every binary
// arithmetic instruction is followed by its metamethod fallback — MMBIN
// (register form), MMBINI (immediate form), MMBINK (K form). The fast path
// does pc++ on success (x.next = pc+2, skipping the paired word); on failure
// it falls through (x.next = pc+1) into the MMBIN*, which carries the operand
// registers/immediate/constant, the TMS event (C), and the flip bit (k). The
// RESULT register is the A of the paired arithmetic instruction at cur-1.
//
// Zero-divisor policy (lvm.c:1481/1490 savestate): MOD/IDIV raise the
// error DIRECTLY (luaV_mod/luaV_idiv call luaG_runerror) — no MMBIN
// fall-through. Bitwise no-integer-representation falls through (MMBIN*
// re-derives the tointerror). ADD/SUB/MUL/POW/DIV never raise on the fast
// path (POW/DIV are always float; x/0 = inf, no error).

import (
	"strconv"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// arithReg runs a register-form binary arithmetic fast path (windows A->B->C,
// v1=R[B], v2=R[C]). compute returns (result, error); onErr decides the error
// policy: "raise" raises compute's error directly (MOD/IDIV zero divisor,
// official savestate), anything else falls through to the paired MMBIN*
// (bitwise no-integer-representation). compute is only called when both
// operands are numbers (the value package panics on non-numbers).
func (x *execCtx) arithReg(i bytecode.Instruction, compute func(a, b value.Value) (value.Value, error), onErr string) error {
	aIdx, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	bIdx, err := x.regIdx(i.B(), "B")
	if err != nil {
		return err
	}
	cIdx, err := x.regIdx(i.C(), "C")
	if err != nil {
		return err
	}
	v1, v2 := x.L.Get(bIdx), x.L.Get(cIdx)
	if !v1.IsNumber() || !v2.IsNumber() {
		return nil // fall through to the paired MMBIN*
	}
	res, err := compute(v1, v2)
	if err != nil {
		if onErr == "raise" {
			return x.raiseRunError(err.Error())
		}
		return nil // fall through
	}
	x.L.Set(aIdx, res)
	x.next = x.pc + 2 // skip the paired MMBIN*
	return nil
}

// arithK runs a K-form binary arithmetic fast path (windows A->B, then the
// constant at index C). kind selects the constant validation: "number"
// (ADDK..IDIVK, op_arithK/op_arithfK lua_assert(ttisnumber)) or "integer"
// (BANDK/BORK/BXORK, op_bitwiseK i2=ivalue(v2)). compute returns (result,
// error); onErr: "raise" for MODK/IDIVK (savestate), otherwise fall through
// (bitwise no-integer-representation falls through to MMBINK).
func (x *execCtx) arithK(i bytecode.Instruction, kind string, compute func(a, b value.Value) (value.Value, error), onErr string) error {
	aIdx, err := x.regIdx(i.A(), "A")
	if err != nil {
		return err
	}
	bIdx, err := x.regIdx(i.B(), "B")
	if err != nil {
		return err
	}
	var v2 value.Value
	if kind == "integer" {
		v2, err = x.getKInteger(i.C())
	} else {
		v2, err = x.getKNumber(i.C())
	}
	if err != nil {
		return err
	}
	v1 := x.L.Get(bIdx)
	if !v1.IsNumber() {
		return nil // fall through to the paired MMBINK
	}
	res, err := compute(v1, v2)
	if err != nil {
		if onErr == "raise" {
			return x.raiseRunError(err.Error())
		}
		return nil // fall through
	}
	x.L.Set(aIdx, res)
	x.next = x.pc + 2 // skip the paired MMBINK
	return nil
}

// execArith runs the arithmetic family.
func (x *execCtx) execArith(op bytecode.OpCode, i bytecode.Instruction) error {
	switch op {
	// --- immediate forms (op_arithI / shifts): operand R[B], immediate sC ---
	case bytecode.OpAddi:
		// op_arithI (lvm.c:913-925): Int -> integer add, Float -> float add;
		// a non-number falls through to MMBINI.
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		v1 := x.L.Get(bIdx)
		imm := int64(i.SC())
		switch v1.Kind() {
		case value.KindInt:
			x.L.Set(aIdx, value.Add(v1, value.Int(imm)))
			x.next = x.pc + 2
			return nil
		case value.KindFloat:
			x.L.Set(aIdx, value.Add(v1, value.Float(float64(imm))))
			x.next = x.pc + 2
			return nil
		}
		return nil // fall through to MMBINI

	case bytecode.OpShri:
		// lvm.c:1456-1465: tointegerns(rb) -> luaV_shiftl(ib, -ic) (right).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		v1 := x.L.Get(bIdx)
		if v1.IsNumber() {
			if res, err := value.Shr(v1, value.Int(int64(i.SC()))); err == nil {
				x.L.Set(aIdx, res)
				x.next = x.pc + 2
				return nil
			}
		}
		return nil // fall through to MMBINI

	case bytecode.OpShli:
		// lvm.c:1467-1476: tointegerns(rb) -> luaV_shiftl(ic, ib) (the
		// immediate is the shifted value, the register the shift amount).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		v1 := x.L.Get(bIdx)
		if v1.IsNumber() {
			if res, err := value.Shl(value.Int(int64(i.SC())), v1); err == nil {
				x.L.Set(aIdx, res)
				x.next = x.pc + 2
				return nil
			}
		}
		return nil // fall through to MMBINI

	// --- K-constant arithmetic forms (op_arithK / op_arithfK) ---
	case bytecode.OpAddk:
		return x.arithK(i, "number", noErr(value.Add), "")
	case bytecode.OpSubk:
		return x.arithK(i, "number", noErr(value.Sub), "")
	case bytecode.OpMulk:
		return x.arithK(i, "number", noErr(value.Mul), "")
	case bytecode.OpModk:
		return x.arithK(i, "number", value.Mod, "raise") // savestate: direct raise
	case bytecode.OpIdivk:
		return x.arithK(i, "number", value.IDiv, "raise") // savestate: direct raise
	case bytecode.OpPowk:
		return x.arithK(i, "number", noErr(value.Pow), "")
	case bytecode.OpDivk:
		return x.arithK(i, "number", noErr(value.Div), "")

	// --- K-constant bitwise forms (op_bitwiseK): constant must be integer ---
	case bytecode.OpBandk:
		return x.arithK(i, "integer", value.Band, "")
	case bytecode.OpBork:
		return x.arithK(i, "integer", value.Bor, "")
	case bytecode.OpBxork:
		return x.arithK(i, "integer", value.Bxor, "")

	// --- register-form arithmetic (op_arith / op_arithf / op_bitwise) ---
	case bytecode.OpAdd:
		return x.arithReg(i, noErr(value.Add), "")
	case bytecode.OpSub:
		return x.arithReg(i, noErr(value.Sub), "")
	case bytecode.OpMul:
		return x.arithReg(i, noErr(value.Mul), "")
	case bytecode.OpMod:
		return x.arithReg(i, value.Mod, "raise") // savestate: direct raise
	case bytecode.OpIdiv:
		return x.arithReg(i, value.IDiv, "raise") // savestate: direct raise
	case bytecode.OpPow:
		return x.arithReg(i, noErr(value.Pow), "")
	case bytecode.OpDiv:
		return x.arithReg(i, noErr(value.Div), "")
	case bytecode.OpBand:
		return x.arithReg(i, value.Band, "")
	case bytecode.OpBor:
		return x.arithReg(i, value.Bor, "")
	case bytecode.OpBxor:
		return x.arithReg(i, value.Bxor, "")
	case bytecode.OpShl:
		return x.arithReg(i, value.Shl, "")
	case bytecode.OpShr:
		return x.arithReg(i, value.Shr, "")

	// --- MMBIN family: the metamethod fallback for the paired arithmetic ---
	case bytecode.OpMmBin:
		// lvm.c:1518-1526: ra=RA(i) (left), rb=vRB(i) (right), tm=GETARG_C,
		// result=RA(pi) where pi=*(pc-2) is the paired arithmetic.
		if x.pc == 0 {
			return x.illegal(op.Name() + " requires the paired arithmetic instruction")
		}
		pi := x.code[x.pc-1]
		if !isArithOpcode(pi.Opcode()) {
			return x.illegal(pi.Opcode().Name() + " is not an arithmetic opcode")
		}
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		event := i.C()
		if event < 0 || event >= numTMEvents {
			return x.illegal("metamethod event " + strconv.Itoa(event) +
				" outside [0," + strconv.Itoa(numTMEvents) + "]")
		}
		// result = RA(pi) as an ABSOLUTE stack index (the official StkId
		// res): pi already ran (fall-through) and validated its A field.
		return x.tryBinTM(x.L.Get(aIdx), x.L.Get(bIdx), x.base+pi.A(), event)

	case bytecode.OpMmBinI:
		// lvm.c:1528-1537: ra=RA(i) (operand), imm=GETARG_sB, flip=GETARG_k,
		// tm=GETARG_C, result=RA(pi). No paired-opcode assert.
		if x.pc == 0 {
			return x.illegal(op.Name() + " requires the paired arithmetic instruction")
		}
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		event := i.C()
		if event < 0 || event >= numTMEvents {
			return x.illegal("metamethod event " + strconv.Itoa(event) +
				" outside [0," + strconv.Itoa(numTMEvents) + "]")
		}
		pi := x.code[x.pc-1]
		return x.tryBinITM(x.L.Get(aIdx), int64(i.SB()), i.K() != 0, x.base+pi.A(), event)

	case bytecode.OpMmBinK:
		// lvm.c:1538-1546: ra=RA(i) (operand), imm=KB(i) (K at raw B index),
		// flip=GETARG_k, tm=GETARG_C, result=RA(pi).
		if x.pc == 0 {
			return x.illegal(op.Name() + " requires the paired arithmetic instruction")
		}
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		imm, err := x.getK(i.B())
		if err != nil {
			return err
		}
		event := i.C()
		if event < 0 || event >= numTMEvents {
			return x.illegal("metamethod event " + strconv.Itoa(event) +
				" outside [0," + strconv.Itoa(numTMEvents) + "]")
		}
		pi := x.code[x.pc-1]
		return x.tryBinAssocTM(x.L.Get(aIdx), imm, i.K() != 0, x.base+pi.A(), event)

	// --- unary: UNM / BNOT / NOT / LEN (no MMBIN pairing; inline TM) ---
	case bytecode.OpUnm:
		// lvm.c:1548-1561: Int -> -ib, number -> numunm, else trybinTM(rb,rb).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		rb := x.L.Get(bIdx)
		if rb.IsNumber() {
			x.L.Set(aIdx, value.Unm(rb))
			return nil
		}
		return x.tryBinTM(rb, rb, aIdx, tmUnm) // res = RA(i), absolute

	case bytecode.OpBnot:
		// lvm.c:1563-1572: tointegerns(rb) -> ~ib, else trybinTM(rb,rb).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		rb := x.L.Get(bIdx)
		if rb.IsNumber() {
			if res, err := value.Bnot(rb); err == nil {
				x.L.Set(aIdx, res)
				return nil
			}
		}
		return x.tryBinTM(rb, rb, aIdx, tmBnot) // res = RA(i), absolute

	case bytecode.OpNot:
		// lvm.c:1574-1582: if (l_isfalse(rb)) setbtvalue(ra) else setbfvalue
		// (ra) — R[A] := not R[B], the NEGATION of truthiness (no metamethod).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		x.L.Set(aIdx, value.Bool(x.L.Get(bIdx).IsFalse()))
		return nil

	case bytecode.OpLen:
		// lvm.c:1583-1586: luaV_objlen(ra, vRB).
		aIdx, err := x.regIdx(i.A(), "A")
		if err != nil {
			return err
		}
		bIdx, err := x.regIdx(i.B(), "B")
		if err != nil {
			return err
		}
		return x.execLen(x.L.Get(bIdx), aIdx, i.B())
	}
	return nil // unreachable: dispatch routes only arithmetic opcodes here
}

// noErr adapts a value arithmetic function that returns just a Value (it
// panics on non-numbers; arithReg/arithK guard with IsNumber first) to the
// (Value, error) compute signature.
func noErr(f func(a, b value.Value) value.Value) func(a, b value.Value) (value.Value, error) {
	return func(a, b value.Value) (value.Value, error) { return f(a, b), nil }
}
