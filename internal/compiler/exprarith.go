package compiler

import (
	"math"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// Binary/unary operator code selection (official lcode.c:1200-1830:
// binopr2op/unopr2op/binopr2TM, codeunexpval, finishbinexpval,
// codebinexpval, codebini, codebinK, finishbinexpneg, swapexps,
// codebinNoK, codearith, codecommutative, codebitwise, codeorder, codeeq,
// luaK_prefix, luaK_infix, codeconcat, luaK_posfix, luaK_fixline) plus
// constant folding (validop/constfolding over luaO_rawarith).
//
// The official BinOpr/UnOpr enum orders are the contract for the
// opcode-offset conversions (binopr2op) and the metamethod-event mapping
// (binopr2TM); the AST operator enums have a different order, so the
// mapping functions below translate once at the dispatch boundary.
//
// Instruction shapes emitted by the value-producing binary coder
// (finishBinExpVal): the arithmetic instruction is emitted with A=0 and
// B/C = the two operands, then marked VReloc — discharge2Reg later
// rewrites A to the destination register. The paired MMBIN/MMBINI/MMBINK
// word carries A=v1, B=v2, C=event, k=flip for the VM's metamethod path
// (VM-007: callbinTM dispatch — the result slot is the paired instruction's
// A, lvm.c:1518-1526).

// Binary operators (official BinOpr, lcode.h:25-42 — "ORDER OPR").
const (
	oprAdd = iota
	oprSub
	oprMul
	oprMod
	oprPow
	oprDiv
	oprIDiv
	oprBand
	oprBor
	oprBXor
	oprShl
	oprShr
	oprConcat
	oprEq
	oprLt
	oprLe
	oprNe
	oprGt
	oprGe
	oprAnd
	oprOr
)

// Unary operators (official UnOpr, lcode.h:48).
const (
	oprMinus = iota
	oprBNot
	oprNot
	oprLen
)

// foldbinop reports whether the operator is arithmetic or bitwise — the
// only ones the official constant folder handles (official foldbinop,
// lcode.h:45: op <= OPR_SHR).
func foldbinop(op int) bool { return op <= oprShr }

// tmAdd is the first metamethod event index (official TMS enum, ltm.h:
// INDEX/NEWINDEX/GC/MODE/LEN/EQ occupy 0..5, ADD is 6). binopr2TM maps
// OPR_ADD..OPR_SHR onto TM_ADD..TM_SHR by offset; bytecode.EventNames
// follows the same order (verified in CMP-002).
const tmAdd = 6

// binOprFromAST translates an AST binary operator to the official BinOpr
// enumeration.
func binOprFromAST(op ast.BinaryOp) int {
	switch op {
	case ast.OpAdd:
		return oprAdd
	case ast.OpSub:
		return oprSub
	case ast.OpMul:
		return oprMul
	case ast.OpDiv:
		return oprDiv
	case ast.OpIDiv:
		return oprIDiv
	case ast.OpMod:
		return oprMod
	case ast.OpPow:
		return oprPow
	case ast.OpConcat:
		return oprConcat
	case ast.OpShl:
		return oprShl
	case ast.OpShr:
		return oprShr
	case ast.OpBand:
		return oprBand
	case ast.OpBor:
		return oprBor
	case ast.OpBXor:
		return oprBXor
	case ast.OpEq:
		return oprEq
	case ast.OpNe:
		return oprNe
	case ast.OpLt:
		return oprLt
	case ast.OpLe:
		return oprLe
	case ast.OpGt:
		return oprGt
	case ast.OpGe:
		return oprGe
	case ast.OpAnd:
		return oprAnd
	case ast.OpOr:
		return oprOr
	}
	return -1 // unreachable: the parser only produces the 21 operators
}

// unOprFromAST translates an AST unary operator to the official UnOpr
// enumeration.
func unOprFromAST(op ast.UnaryOp) int {
	switch op {
	case ast.OpNot:
		return oprNot
	case ast.OpMinus:
		return oprMinus
	case ast.OpBNot:
		return oprBNot
	case ast.OpLen:
		return oprLen
	}
	return -1 // unreachable
}

// binopr2op converts a BinOpr to an OpCode by offset (official
// binopr2op, lcode.c:1330-1338: ORDER OPR - ORDER OP). baser must be
// oprAdd (arithmetic/block range) or oprLt (comparison range).
func binopr2op(opr, baser int, base bytecode.OpCode) bytecode.OpCode {
	return bytecode.OpCode(int(base) + (opr - baser))
}

// unopr2op converts a UnOpr to an OpCode by offset (official unopr2op,
// lcode.c:1343-1346): OPR_MINUS..OPR_LEN map onto OP_UNM, OP_BNOT,
// OP_NOT, OP_LEN (consecutive in the 5.4 opcode set; luaK_prefix never
// calls this for OPR_NOT — codenot handles it).
func unopr2op(opr int) bytecode.OpCode {
	return bytecode.OpCode(int(bytecode.OpUnm) + (opr - oprMinus))
}

// binopr2TM converts a BinOpr to its metamethod event (official
// binopr2TM, lcode.c:1351-1354): OPR_ADD..OPR_SHR map onto TM_ADD..
// TM_SHR by offset.
func binopr2TM(opr int) int {
	return tmAdd + (opr - oprAdd)
}

// ---------------------------------------------------------------------------
// Value-producing unary / binary coders
// ---------------------------------------------------------------------------

// codeUnExpVal emits code for a unary expression that produces a value
// (everything but 'not'; official codeunexpval, lcode.c:1385-1392).
func (c *Compiler) codeUnExpVal(fs *FuncState, op bytecode.OpCode, e *ExpDesc, line int) {
	r := c.exp2anyReg(fs, e) // opcodes operate only on registers
	c.freeExp(fs, e)
	e.Info = c.codeABC(fs, op, 0, r, 0) // generate opcode
	e.Kind = VReloc                     // all those operations are relocatable
	c.fixLine(fs, line)
}

// finishBinExpVal finalizes a value-producing binary operation: the
// arithmetic instruction (A=0 placeholder, VReloc) followed by the
// metamethod hook (official finishbinexpval, lcode.c:1400-1414).
func (c *Compiler) finishBinExpVal(fs *FuncState, e1, e2 *ExpDesc, op bytecode.OpCode, v2, flip, line int, mmop bytecode.OpCode, event int) {
	v1 := c.exp2anyReg(fs, e1)
	pc := c.codeABCk(fs, op, 0, v1, v2, 0)
	c.freeExps(fs, e1, e2)
	e1.Info = pc
	e1.Kind = VReloc // all those operations are relocatable
	c.fixLine(fs, line)
	c.codeABCk(fs, mmop, v1, v2, event, flip) // to call metamethod
	c.fixLine(fs, line)
}

// codeBinExpVal emits code for a binary operation over two registers
// (official codebinexpval, lcode.c:1204-1216).
func (c *Compiler) codeBinExpVal(fs *FuncState, opr int, e1, e2 *ExpDesc, line int) {
	op := binopr2op(opr, oprAdd, bytecode.OpAdd)
	v2 := c.exp2anyReg(fs, e2) // make sure 'e2' is in a register
	// 'e1' must be already in a register or it is a constant (official
	// lua_assert; the infix stage guarantees it)
	c.finishBinExpVal(fs, e1, e2, op, v2, 0, line, bytecode.OpMmBin, binopr2TM(opr))
}

// codeBinI emits a binary operation with an immediate (sC) operand
// (official codebini, lcode.c:1221-1229).
func (c *Compiler) codeBinI(fs *FuncState, op bytecode.OpCode, e1, e2 *ExpDesc, flip, line int, event int) {
	v2 := int2sc(e2.IVal) // immediate operand
	// official: lua_assert(e2->k == VKINT)
	c.finishBinExpVal(fs, e1, e2, op, v2, flip, line, bytecode.OpMmBinI, event)
}

// codeBinK emits a binary operation with a pool (K) operand (official
// codebinK, lcode.c:1234-1241).
func (c *Compiler) codeBinK(fs *FuncState, opr int, e1, e2 *ExpDesc, flip, line int) {
	event := binopr2TM(opr)
	v2 := e2.Info // K index
	op := binopr2op(opr, oprAdd, bytecode.OpAddk)
	c.finishBinExpVal(fs, e1, e2, op, v2, flip, line, bytecode.OpMmBinK, event)
}

// finishBinExpNeg tries to code a binary operation by negating its second
// operand (official finishbinexpneg, lcode.c:1246-1263): the arithmetic
// instruction uses -I, while the metamethod hook keeps the original value
// (its B field is corrected afterwards). Returns 1 when coded.
func (c *Compiler) finishBinExpNeg(fs *FuncState, e1, e2 *ExpDesc, op bytecode.OpCode, line, event int) int {
	if !isKint(e2) {
		return 0 // not an integer constant
	}
	i2 := e2.IVal
	if !(fitsC(i2) && fitsC(-i2)) {
		return 0 // not in the proper range
	}
	v2 := int(i2)
	c.finishBinExpVal(fs, e1, e2, op, int2sc(-int64(v2)), 0, line, bytecode.OpMmBinI, event)
	// correct metamethod argument (official SETARG_B of the MMBINI word)
	w := fs.f.Code[fs.pc()-1]
	fs.f.Code[fs.pc()-1] = bytecode.NewABC(w.Opcode(), w.A(), int2sc(int64(v2)), w.C(), w.K())
	return 1 // successfully coded
}

// swapExps exchanges two expressions (official swapexps, lcode.c:1266-1269).
func swapExps(e1, e2 *ExpDesc) {
	*e1, *e2 = *e2, *e1
}

// codeBinNoK emits a binary operation with no constant operand
// (official codebinNoK, lcode.c:1274-1280).
func (c *Compiler) codeBinNoK(fs *FuncState, opr int, e1, e2 *ExpDesc, flip, line int) {
	if flip != 0 {
		swapExps(e1, e2) // back to original order
	}
	c.codeBinExpVal(fs, opr, e1, e2, line) // use standard operators
}

// codeArith emits code for an arithmetic operator; when the second
// operand is a numeric constant in K range, the K variant opcode is used
// (official codearith, lcode.c:1285-1293).
func (c *Compiler) codeArith(fs *FuncState, opr int, e1, e2 *ExpDesc, flip, line int) {
	if _, isNum := tonumeral(e2); isNum && c.exp2K(fs, e2) != 0 { // K operand?
		c.codeBinK(fs, opr, e1, e2, flip, line)
	} else { // 'e2' is neither an immediate nor a K operand
		c.codeBinNoK(fs, opr, e1, e2, flip, line)
	}
}

// codeCommutative emits code for a commutative operator ('+', '*'): a
// numeric first operand is swapped to the second position so an immediate
// or K variant can be used (official codecommutative, lcode.c:1299-1312).
func (c *Compiler) codeCommutative(fs *FuncState, op int, e1, e2 *ExpDesc, line int) {
	flip := 0
	if _, isNum := tonumeral(e1); isNum { // is first operand a numeric constant?
		swapExps(e1, e2) // change order
		flip = 1
	}
	if op == oprAdd && isSCint(e2) { // immediate operand?
		c.codeBinI(fs, bytecode.OpAddi, e1, e2, flip, line, tmAdd)
	} else {
		c.codeArith(fs, op, e1, e2, flip, line)
	}
}

// codeBitwise emits code for a bitwise operation; all are commutative, so
// an integer constant is moved to the second operand (official
// codebitwise, lcode.c:1317-1330).
func (c *Compiler) codeBitwise(fs *FuncState, opr int, e1, e2 *ExpDesc, line int) {
	flip := 0
	if e1.Kind == VKInt {
		swapExps(e1, e2) // 'e2' will be the constant operand
		flip = 1
	}
	if e2.Kind == VKInt && c.exp2K(fs, e2) != 0 { // K operand?
		c.codeBinK(fs, opr, e1, e2, flip, line)
	} else { // no constants
		c.codeBinNoK(fs, opr, e1, e2, flip, line)
	}
}

// codeOrder emits code for an order comparison; with an immediate operand
// the isFloat flag tells whether the original value was a float (official
// codeorder, lcode.c:1364-1391). The result is a VJmp: the comparison
// jumps when the order holds (k=1).
func (c *Compiler) codeOrder(fs *FuncState, opr int, e1, e2 *ExpDesc) {
	var r1, r2, im int
	isFloat := false
	var op bytecode.OpCode
	if imF, fl, ok := isSCnumber(e2); ok {
		// use immediate operand
		im = imF
		isFloat = fl
		r1 = c.exp2anyReg(fs, e1)
		r2 = im
		op = binopr2op(opr, oprLt, bytecode.OpLti)
	} else if imF, fl, ok := isSCnumber(e1); ok {
		// transform (A < B) to (B > A) and (A <= B) to (B >= A)
		im = imF
		isFloat = fl
		r1 = c.exp2anyReg(fs, e2)
		r2 = im
		op = binopr2op(opr, oprLt, bytecode.OpGti)
	} else { // regular case, compare two registers
		r1 = c.exp2anyReg(fs, e1)
		r2 = c.exp2anyReg(fs, e2)
		op = binopr2op(opr, oprLt, bytecode.OpLt)
	}
	c.freeExps(fs, e1, e2)
	e1.Info = c.condJump(fs, op, r1, r2, toInt(isFloat), 1)
	e1.Kind = VJmp
}

// codeEq emits code for an equality comparison ('==', '~='), where e1 was
// already placed as RK by luaK_infix (official codeeq, lcode.c:1396-1420).
func (c *Compiler) codeEq(fs *FuncState, opr int, e1, e2 *ExpDesc) {
	var r1, r2 int
	isFloat := false // not needed here, but kept for symmetry
	var op bytecode.OpCode
	if e1.Kind != VNonreloc {
		// official: lua_assert(e1->k == VK || VKINT || VKFLT)
		swapExps(e1, e2)
	}
	r1 = c.exp2anyReg(fs, e1) // 1st expression must be in register
	if imF, fl, ok := isSCnumber(e2); ok {
		op = bytecode.OpEqi
		r2 = imF // immediate operand
		isFloat = fl
	} else if c.exp2RK(fs, e2) != 0 { // 2nd expression is constant?
		op = bytecode.OpEqk
		r2 = e2.Info // constant index
	} else {
		op = bytecode.OpEq // will compare two registers
		r2 = c.exp2anyReg(fs, e2)
	}
	c.freeExps(fs, e1, e2)
	e1.Info = c.condJump(fs, op, r1, r2, toInt(isFloat), toInt(opr == oprEq))
	e1.Kind = VJmp
}

// ---------------------------------------------------------------------------
// Prefix / infix / posfix (official luaK_prefix/luaK_infix/luaK_posfix)
// ---------------------------------------------------------------------------

// luaKPrefix applies a unary operator to expression e (official
// luaK_prefix, lcode.c:1425-1440). MINUS/BNOT first try constant folding
// with a fake second operand of 0 (the official ef = {VKINT, 0}); the
// folding op codes are OPR op + LUA_OPUNM (UNM=12, BNOT=13 in the lvm.h
// op enum).
func (c *Compiler) luaKPrefix(fs *FuncState, opr int, e *ExpDesc, line int) {
	c.dischargeVars(fs, e)
	switch opr {
	case oprMinus, oprBNot: // use 'ef' as fake 2nd operand
		var ef ExpDesc
		initExp(&ef, VKInt, 0) // {VKINT, 0}
		if c.constFolding(fs, opr+opUnmBase, e, &ef) {
			return
		}
		fallthrough // else: emit the runtime unary op
	case oprLen:
		c.codeUnExpVal(fs, unopr2op(opr), e, line)
	case oprNot:
		c.codeNot(fs, e)
	}
}

// opUnmBase is LUA_OPUNM in the lvm.h operation enum (ADD=0..SHR=11,
// UNM=12, BNOT=13): the official constfolding call for unary operators is
// `opr + LUA_OPUNM`, mapping OPR_MINUS->LUA_OPUNM and OPR_BNOT->
// LUA_OPBNOT.
const opUnmBase = 12

// luaKInfix processes the first operand of a binary operation before the
// second is read (official luaK_infix, lcode.c:1445-1490).
func (c *Compiler) luaKInfix(fs *FuncState, op int, v *ExpDesc) {
	c.dischargeVars(fs, v)
	switch op {
	case oprAnd:
		c.goifTrue(fs, v) // go ahead only if 'v' is true
	case oprOr:
		c.goiffalse(fs, v) // go ahead only if 'v' is false
	case oprConcat:
		c.exp2nextReg(fs, v) // operand must be on the stack
	case oprAdd, oprSub, oprMul, oprDiv, oprIDiv, oprMod, oprPow,
		oprBand, oprBor, oprBXor, oprShl, oprShr:
		if _, isNum := tonumeral(v); !isNum {
			c.exp2anyReg(fs, v)
		}
		// else keep numeral, which may be folded or used as an immediate
		// operand
	case oprEq, oprNe:
		if _, isNum := tonumeral(v); !isNum {
			c.exp2RK(fs, v)
		}
		// else keep numeral, which may be an immediate operand
	case oprLt, oprLe, oprGt, oprGe:
		if _, _, ok := isSCnumber(v); !ok {
			c.exp2anyReg(fs, v)
		}
		// else keep numeral, which may be an immediate operand
	}
}

// luaKPosfix finalizes a binary operation after the second operand is
// read (official luaK_posfix, lcode.c:1703-1795). Foldable operators are
// constant-folded first; the rest select their instruction form.
func (c *Compiler) luaKPosfix(fs *FuncState, opr int, e1, e2 *ExpDesc, line int) {
	c.dischargeVars(fs, e2)
	if foldbinop(opr) && c.constFolding(fs, opr+opAddBase, e1, e2) {
		return // done by folding
	}
	switch opr {
	case oprAnd:
		// official: lua_assert(e1->t == NO_JUMP) — closed by luaK_infix
		c.concat(fs, &e2.F, e1.F)
		*e1 = *e2
	case oprOr:
		// official: lua_assert(e1->f == NO_JUMP) — closed by luaK_infix
		c.concat(fs, &e2.T, e1.T)
		*e1 = *e2
	case oprConcat: // e1 .. e2
		c.exp2nextReg(fs, e2)
		c.codeConcat(fs, e1, e2, line)
	case oprAdd, oprMul:
		c.codeCommutative(fs, opr, e1, e2, line)
	case oprSub:
		if c.finishBinExpNeg(fs, e1, e2, bytecode.OpAddi, line, tmSub) != 0 {
			return // coded as (r1 + -I)
		}
		// else fall through
		fallthrough
	case oprDiv, oprIDiv, oprMod, oprPow:
		c.codeArith(fs, opr, e1, e2, 0, line)
	case oprBand, oprBor, oprBXor:
		c.codeBitwise(fs, opr, e1, e2, line)
	case oprShl:
		if isSCint(e1) {
			swapExps(e1, e2)
			c.codeBinI(fs, bytecode.OpShli, e1, e2, 1, line, tmShl) // I << r2
		} else if c.finishBinExpNeg(fs, e1, e2, bytecode.OpShri, line, tmShl) != 0 {
			// coded as (r1 >> -I)
		} else { // regular case (two registers)
			c.codeBinExpVal(fs, opr, e1, e2, line)
		}
	case oprShr:
		if isSCint(e2) {
			c.codeBinI(fs, bytecode.OpShri, e1, e2, 0, line, tmShr) // r1 >> I
		} else { // regular case (two registers)
			c.codeBinExpVal(fs, opr, e1, e2, line)
		}
	case oprEq, oprNe:
		c.codeEq(fs, opr, e1, e2)
	case oprGt, oprGe:
		// '(a > b)' <=> '(b < a)';  '(a >= b)' <=> '(b <= a)'
		swapExps(e1, e2)
		opr = (opr - oprGt) + oprLt
		fallthrough
	case oprLt, oprLe:
		c.codeOrder(fs, opr, e1, e2)
	}
}

// opAddBase is LUA_OPADD (= 0) in the lvm.h operation enum; the official
// constfolding call for binary operators is `opr + LUA_OPADD`, i.e. the
// BinOpr value doubled as the fold op code.
const opAddBase = 0

// tmSub/tmShl/tmShr are the metamethod events for '-'/'<<'/'>>'
// (TM_SUB=7, TM_SHL=16, TM_SHR=17 in ltm.h).
const (
	tmSub = tmAdd + 1
	tmShl = tmAdd + 10
	tmShr = tmAdd + 11
)

// codeConcat creates code for '(e1 .. e2)' (official codeconcat,
// lcode.c:1495-1512). Right associativity means a chain
// "e1 .. e2.1 .. e2.2" parses as "(e1 .. (e2.1 .. e2.2))"; when e2 is
// itself a concatenation (the previous instruction is OP_CONCAT), both
// CONCATs merge into one with a widened element count.
func (c *Compiler) codeConcat(fs *FuncState, e1, e2 *ExpDesc, line int) {
	if prev, ok := fs.previousInstruction(); ok && prev.Opcode() == bytecode.OpConcat {
		// is 'e2' a concatenation?
		n := prev.B() // # of elements concatenated in 'e2'
		// official: lua_assert(e1->u.info + 1 == GETARG_A(*ie2))
		c.freeExp(fs, e2)
		fs.f.Code[fs.pc()-1] = bytecode.NewABC(bytecode.OpConcat, e1.Info, n+1, 0, 0)
		return
	}
	// 'e2' is not a concatenation: new concat opcode
	c.codeABC(fs, bytecode.OpConcat, e1.Info, 2, 0)
	c.freeExp(fs, e2)
	c.fixLine(fs, line)
}

// fixLine changes the line information of the last emitted instruction to
// line (official luaK_fixline, lcode.c:1517-1521: removelastlineinfo +
// savelineinfo).
func (c *Compiler) fixLine(fs *FuncState, line int) {
	if c.err != nil || len(fs.f.Code) == 0 {
		return // sentinel discipline
	}
	fs.removeLastLineInfo()
	fs.saveLineInfo(line)
}

// ---------------------------------------------------------------------------
// Constant folding (official validop/constfolding + luaO_rawarith)
// ---------------------------------------------------------------------------

// validOp reports whether folding op cannot raise an error (official
// validop, lcode.c:1310-1327 in lcode.c numbering — the block just above
// constfolding): bitwise operations need both operands convertible to
// integers (LUA_FLOORN2I = F2Ieq), division operations cannot have 0 as
// the divisor (nvalue(v2) != 0 — NaN passes, -0.0 fails).
func validOp(op int, v1, v2 value.Value) bool {
	switch op {
	case opBandFold, opBorFold, opBXorFold, opShlFold, opShrFold, opBnotFold: // conversion errors
		_, ok1 := v1.ToInt(value.F2Ieq)
		_, ok2 := v2.ToInt(value.F2Ieq)
		return ok1 && ok2
	case opDivFold, opIDivFold, opModFold: // division by 0
		return numValue(v2) != 0
	}
	return true // everything else is valid
}

// The fold operation codes double as the lvm.h op enum (ADD=0..SHR=11,
// UNM=12, BNOT=13); the named aliases keep validOp/rawArith readable.
const (
	opBandFold = 7  // LUA_OPBAND
	opBorFold  = 8  // LUA_OPBOR
	opBXorFold = 9  // LUA_OPBXOR
	opShlFold  = 10 // LUA_OPSHL
	opShrFold  = 11 // LUA_OPSHR
	opUnmFold  = 12 // LUA_OPUNM
	opBnotFold = 13 // LUA_OPBNOT

	opDivFold  = 5 // LUA_OPDIV
	opIDivFold = 6 // LUA_OPIDIV
	opModFold  = 3 // LUA_OPMOD
	opPowFold  = 4 // LUA_OPPOW
	opAddFold  = 0 // LUA_OPADD
	opSubFold  = 1 // LUA_OPSUB
	opMulFold  = 2 // LUA_OPMUL
)

// numValue is the float value of a number (official nvalue).
func numValue(v value.Value) float64 {
	if v.Kind() == value.KindInt {
		return float64(v.Int())
	}
	return v.Float()
}

// constFolding tries to constant-fold an operation; it returns true iff
// successful (official constfolding, lcode.c:1332-1352 — the 'e1' operand
// receives the folded result). NaN and 0.0 float results are NOT folded
// (the official comment: "to avoid problems with -0.0").
// The official signature carries FuncState (it reaches ls->L for
// luaO_rawarith); the Go rawArith needs no state, so the parameter is
// kept only for signature parity.
func (c *Compiler) constFolding(_ *FuncState, op int, e1, e2 *ExpDesc) bool {
	v1, ok1 := tonumeral(e1)
	v2, ok2 := tonumeral(e2)
	if !ok1 || !ok2 || !validOp(op, v1, v2) {
		return false // non-numeric operands or not safe to fold
	}
	res, ok := rawArith(op, v1, v2) // does operation
	if !ok {
		return false // defensive: the official ignores rawarith's failure
		// return (unreachable after validOp — see rawArith)
	}
	if res.Kind() == value.KindInt {
		e1.Kind = VKInt
		e1.IVal = res.Int()
	} else { // folds neither NaN nor 0.0 (to avoid problems with -0.0)
		n := res.Float()
		if math.IsNaN(n) || n == 0 {
			return false
		}
		e1.Kind = VKFlt
		e1.NVal = n
	}
	return true
}

// rawArith performs the raw arithmetic of luaO_rawarith (lobject.c:89-127)
// on two numeric values: bitwise operations require integer-convertible
// operands and produce integers; DIV/POW always produce floats; everything
// else stays integer for int+int and becomes float otherwise. The bool
// reports failure (the official returns 0 when a conversion fails — after
// validOp this is unreachable, but the contract is kept).
func rawArith(op int, v1, v2 value.Value) (value.Value, bool) {
	switch op {
	case opBandFold, opBorFold, opBXorFold, opShlFold, opShrFold, opBnotFold:
		// operate only on integers
		i1, ok1 := v1.ToInt(value.F2Ieq)
		i2, ok2 := v2.ToInt(value.F2Ieq)
		if !ok1 || !ok2 {
			return value.Value{}, false // fail
		}
		a, b := value.Int(i1), value.Int(i2)
		var r value.Value
		switch op {
		case opBandFold:
			r, _ = value.Band(a, b)
		case opBorFold:
			r, _ = value.Bor(a, b)
		case opBXorFold:
			r, _ = value.Bxor(a, b)
		case opShlFold:
			r, _ = value.Shl(a, b)
		case opShrFold:
			r, _ = value.Shr(a, b)
		case opBnotFold:
			r, _ = value.Bnot(a)
		}
		return r, true
	case opDivFold, opPowFold: // operate only on floats
		n1, n2 := value.Float(numValue(v1)), value.Float(numValue(v2))
		switch op {
		case opDivFold:
			return value.Div(n1, n2), true
		default:
			return value.Pow(n1, n2), true
		}
	default: // other operations
		if v1.Kind() == value.KindInt && v2.Kind() == value.KindInt {
			return intArith(op, v1, v2), true
		}
		n1, n2 := value.Float(numValue(v1)), value.Float(numValue(v2))
		return numArith(op, n1, n2), true
	}
}

// intArith is the official intarith (lobject.c:55-70): integer operations
// with two's-complement wrap; IDIV/MOD delegate to luaV_idiv/luaV_mod
// (the value package mirrors them, including the -1 divisor special cases).
// validOp has already excluded zero divisors.
func intArith(op int, v1, v2 value.Value) value.Value {
	switch op {
	case opAddFold:
		return value.Add(v1, v2)
	case opSubFold:
		return value.Sub(v1, v2)
	case opMulFold:
		return value.Mul(v1, v2)
	case opModFold:
		r, err := value.Mod(v1, v2)
		if err != nil {
			return value.Nil() // unreachable after validOp
		}
		return r
	case opIDivFold:
		r, err := value.IDiv(v1, v2)
		if err != nil {
			return value.Nil() // unreachable after validOp
		}
		return r
	case opUnmFold:
		return value.Unm(v1)
	}
	return value.Nil() // unreachable: callers pass valid ops only
}

// numArith is the official numarith (lobject.c:74-87): float operations;
// IDIV is float floor division, MOD is luai_nummod (the value package
// mirrors both, including the glibc NaN rendering).
func numArith(op int, v1, v2 value.Value) value.Value {
	switch op {
	case opAddFold:
		return value.Add(v1, v2)
	case opSubFold:
		return value.Sub(v1, v2)
	case opMulFold:
		return value.Mul(v1, v2)
	case opDivFold:
		return value.Div(v1, v2)
	case opPowFold:
		return value.Pow(v1, v2)
	case opIDivFold:
		r, _ := value.IDiv(v1, v2)
		return r
	case opUnmFold:
		return value.Unm(v1)
	case opModFold:
		r, _ := value.Mod(v1, v2)
		return r
	}
	return value.Nil() // unreachable
}
