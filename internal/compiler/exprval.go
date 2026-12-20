package compiler

import (
	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// Register placement of expression values (official lcode.c:716-1105:
// setreturns/setoneret/dischargevars/discharge2reg/discharge2anyreg/
// exp2reg/exp2nextreg/exp2anyreg/exp2anyregup/exp2val/exp2K/exp2RK/
// codeABRK/storevar/self/indexed).
//
// The discipline: an expression's value lives either in a fixed register
// (VNonreloc), in a relocatable instruction (VReloc — SETARG_A chooses
// the register), in the constant pool (VK), or — for short-circuit
// expressions — across the t/f patch lists, which exp2reg resolves into
// LFALSESKIP/LOADTRUE materialization when the expression must become a
// plain value.

// maxIndexRK is the largest constant-pool index addressable through the
// R/K (RK) operand encoding (official MAXINDEXRK = MAXARG_B,
// lopcodes.h:174-175).
const maxIndexRK = bytecode.MaxArgB

// lfieldsPerFlush is the SETLIST flush granularity (official
// LFIELDS_PER_FLUSH, lopcodes.h:403).
const lfieldsPerFlush = 50

// multRet is the "all results" marker (official LUA_MULTRET, lua.h:36).
const multRet = -1

// ---------------------------------------------------------------------------
// Result-count fixing (official luaK_setreturns / luaK_setoneret)
// ---------------------------------------------------------------------------

// setReturns fixes an expression to return nResults results (official
// luaK_setreturns, lcode.c:719-731): the CALL/VARARG word's C field is
// rewritten to nResults+1 (C=0 means "all"); a vararg additionally moves
// to the next free register.
func (c *Compiler) setReturns(fs *FuncState, e *ExpDesc, nResults int) {
	if c.err != nil {
		return // sentinel discipline: Info may be a post-error -1
	}
	pc := e.Info // official getinstruction(fs, e)
	w := fs.f.Code[pc]
	w = bytecode.NewABC(w.Opcode(), w.A(), w.B(), nResults+1, w.K())
	fs.f.Code[pc] = w
	if e.Kind == VVararg {
		// official: SETARG_A(*pc, fs->freereg); luaK_reserveregs(fs, 1);
		fs.f.Code[pc] = bytecode.NewABC(w.Opcode(), fs.freereg, w.B(), w.C(), w.K())
		c.reserveregs(fs, 1)
	}
}

// setMultRet fixes an expression to return all its results (official
// luaK_setmultret, lcode.h:52: luaK_setreturns(fs, e, LUA_MULTRET)).
func (c *Compiler) setMultRet(fs *FuncState, e *ExpDesc) {
	c.setReturns(fs, e, multRet)
}

// setOneRet fixes an expression to return exactly one result (official
// luaK_setoneret, lcode.c:755-768): a call already returns one value (its
// C field is 2 — asserted officially) and becomes VNonreloc at the call's
// base register; a vararg is pinned to two results and becomes relocatable.
func (c *Compiler) setOneRet(fs *FuncState, e *ExpDesc) {
	if c.err != nil {
		return // sentinel discipline
	}
	switch e.Kind {
	case VCall:
		// already returns 1 value (official lua_assert C == 2)
		e.Kind = VNonreloc // result has fixed position
		e.Info = fs.f.Code[e.Info].A()
	case VVararg:
		w := fs.f.Code[e.Info]
		fs.f.Code[e.Info] = bytecode.NewABC(w.Opcode(), w.A(), w.B(), 2, w.K())
		e.Kind = VReloc // can relocate its simple result
	}
}

// ---------------------------------------------------------------------------
// Discharge: make the value available "somewhere" (official luaK_dischargevars)
// ---------------------------------------------------------------------------

// dischargeVars ensures the expression is not a variable (nor a const);
// the value may still carry jump lists (official luaK_dischargevars,
// lcode.c:771-812). Variable kinds emit their load instruction and become
// relocatable; calls/varargs are fixed to one result.
func (c *Compiler) dischargeVars(fs *FuncState, e *ExpDesc) {
	switch e.Kind {
	case VConst:
		const2Exp(c.const2Val(e), e)
	case VLocal:
		// already in a register: copy ridx into Info (the official notes
		// the union overlap forbids a direct assignment)
		e.Info = e.VarRidx
		e.Kind = VNonreloc
	case VUpval:
		// move value to some (pending) register
		e.Info = c.codeABC(fs, bytecode.OpGetupval, 0, e.Info, 0)
		e.Kind = VReloc
	case VIndexUp:
		e.Info = c.codeABC(fs, bytecode.OpGettabup, 0, e.IndT, e.IndIdx)
		e.Kind = VReloc
	case VIndexI:
		c.freeReg(fs, e.IndT)
		e.Info = c.codeABC(fs, bytecode.OpGeti, 0, e.IndT, e.IndIdx)
		e.Kind = VReloc
	case VIndexStr:
		c.freeReg(fs, e.IndT)
		e.Info = c.codeABC(fs, bytecode.OpGetfield, 0, e.IndT, e.IndIdx)
		e.Kind = VReloc
	case VIndexed:
		c.freeRegs(fs, e.IndT, e.IndIdx)
		e.Info = c.codeABC(fs, bytecode.OpGettable, 0, e.IndT, e.IndIdx)
		e.Kind = VReloc
	case VVararg, VCall:
		c.setOneRet(fs, e)
	}
	// default: one value is available somewhere (VK/K/nil/bool/VReloc/
	// VNonreloc/VJmp/VVoid need no action)
}

// discharge2Reg puts the expression's value into register reg, making it
// VNonreloc (official discharge2reg, lcode.c:818-874). Jump-list values
// are NOT resolved here — exp2reg layers that on top.
func (c *Compiler) discharge2Reg(fs *FuncState, e *ExpDesc, reg int) {
	if c.err != nil {
		return // sentinel discipline: Info may be a post-error -1
	}
	c.dischargeVars(fs, e)
	switch e.Kind {
	case VNil:
		c.loadNil(fs, reg, 1)
	case VFalse:
		c.codeABC(fs, bytecode.OpLoadfalse, reg, 0, 0)
	case VTrue:
		c.codeABC(fs, bytecode.OpLoadtrue, reg, 0, 0)
	case VKStr:
		c.str2K(fs, e)
		fallthrough
	case VK:
		c.codeK(fs, reg, e.Info)
	case VKFlt:
		c.loadFloat(fs, reg, e.NVal)
	case VKInt:
		c.loadInt(fs, reg, e.IVal)
	case VReloc:
		// instruction will put result in 'reg'
		w := fs.f.Code[e.Info]
		fs.f.Code[e.Info] = bytecode.NewABC(w.Opcode(), reg, w.B(), w.C(), w.K())
	case VNonreloc:
		if reg != e.Info {
			c.codeABC(fs, bytecode.OpMove, reg, e.Info, 0)
		}
	default:
		// VJmp: nothing to do — exp2reg materializes the value from the
		// patch lists (official lua_assert(e->k == VJMP); return).
		return
	}
	e.Info = reg
	e.Kind = VNonreloc
}

// discharge2anyReg puts the value in some fresh register when it has no
// fixed one yet (official discharge2anyreg, lcode.c:880-886).
func (c *Compiler) discharge2anyReg(fs *FuncState, e *ExpDesc) {
	if e.Kind != VNonreloc { // no fixed register yet?
		c.reserveregs(fs, 1) // get a register
		c.discharge2Reg(fs, e, fs.freereg-1)
	}
}

// ---------------------------------------------------------------------------
// exp2reg / exp2nextreg / exp2anyreg family
// ---------------------------------------------------------------------------

// exp2Reg ensures the final expression result — including the values
// promised by its jump lists — lands in register reg (official exp2reg,
// lcode.c:912-940). Pending tests are patched either to the final position
// (those that produce a value, i.e. TESTSET) or to LFALSESKIP/LOADTRUE
// materializations (plain TESTs).
func (c *Compiler) exp2Reg(fs *FuncState, e *ExpDesc, reg int) {
	c.discharge2Reg(fs, e, reg)
	if e.Kind == VJmp { // expression itself is a test?
		c.concat(fs, &e.T, e.Info) // put this jump in 't' list
	}
	if hasjumps(e) {
		var final, pF, pT int // position after whole expression; bool loads
		pF = noJump
		pT = noJump
		if c.needValue(fs, e.T) || c.needValue(fs, e.F) {
			fj := noJump
			if e.Kind != VJmp {
				fj = c.jump(fs)
			}
			pF = c.codeLoadBool(fs, reg, bytecode.OpLfalseSkip) // skip next inst.
			pT = c.codeLoadBool(fs, reg, bytecode.OpLoadtrue)
			// jump around these booleans if 'e' is not a test
			c.patchToHere(fs, fj)
		}
		final = fs.getLabel()
		c.patchListAux(fs, e.F, final, reg, pF)
		c.patchListAux(fs, e.T, final, reg, pT)
	}
	e.F = noJump
	e.T = noJump
	e.Info = reg
	e.Kind = VNonreloc
}

// exp2nextReg ensures the final result is in the next available register
// (official luaK_exp2nextreg, lcode.c:945-951).
func (c *Compiler) exp2nextReg(fs *FuncState, e *ExpDesc) {
	c.dischargeVars(fs, e)
	c.freeExp(fs, e)
	c.reserveregs(fs, 1)
	c.exp2Reg(fs, e, fs.freereg-1)
}

// exp2anyReg ensures the final result is in some register and returns it
// (official luaK_exp2anyreg, lcode.c:956-972).
func (c *Compiler) exp2anyReg(fs *FuncState, e *ExpDesc) int {
	c.dischargeVars(fs, e)
	if e.Kind == VNonreloc { // expression already has a register?
		if !hasjumps(e) { // no jumps?
			return e.Info // result is already in a register
		}
		if e.Info >= fs.nvarStack() { // reg. is not a local?
			c.exp2Reg(fs, e, e.Info) // put final result in it
			return e.Info
		}
		// else: jumps + local register — fall through (cannot move the
		// value without clobbering the local)
	}
	c.exp2nextReg(fs, e) // default: use next available register
	return e.Info
}

// exp2anyregup ensures the result is in a register or stays an upvalue
// (official luaK_exp2anyregup, lcode.c:977-980).
func (c *Compiler) exp2anyregup(fs *FuncState, e *ExpDesc) {
	if e.Kind != VUpval || hasjumps(e) {
		c.exp2anyReg(fs, e)
	}
}

// exp2val ensures the result is either in a register or a constant
// (official luaK_exp2val, lcode.c:985-991).
func (c *Compiler) exp2val(fs *FuncState, e *ExpDesc) {
	if e.Kind == VJmp || hasjumps(e) {
		c.exp2anyReg(fs, e)
	} else {
		c.dischargeVars(fs, e)
	}
}

// exp2K tries to make e a VK with a pool index in RK range (official
// luaK_exp2K, lcode.c:996-1020). Returns 1 on success (e becomes VK).
func (c *Compiler) exp2K(fs *FuncState, e *ExpDesc) int {
	if !hasjumps(e) {
		var info int
		switch e.Kind { // move constants to 'k'
		case VTrue:
			info = c.boolT(fs)
		case VFalse:
			info = c.boolF(fs)
		case VNil:
			info = c.nilK(fs)
		case VKInt:
			info = c.intK(fs, e.IVal)
		case VKFlt:
			info = c.numberK(fs, e.NVal)
		case VKStr:
			info = c.stringK(fs, e.SVal)
		case VK:
			info = e.Info
		default:
			return 0 // not a constant
		}
		if info <= maxIndexRK { // does constant fit in 'argC'?
			e.Kind = VK // make expression a 'K' expression
			e.Info = info
			return 1
		}
	}
	// else, expression doesn't fit; leave it unchanged
	return 0
}

// exp2RK ensures the final result is in a valid R/K index and reports
// whether it landed in K (official exp2RK, lcode.c:1027-1035).
func (c *Compiler) exp2RK(fs *FuncState, e *ExpDesc) int {
	if c.exp2K(fs, e) != 0 {
		return 1
	}
	c.exp2anyReg(fs, e) // not a constant in range: put it in a register
	return 0
}

// codeABRK emits opcode o with a RK-encoded C operand from ec (official
// codeABRK, lcode.c:1037-1043).
func (c *Compiler) codeABRK(fs *FuncState, o bytecode.OpCode, a, b int, ec *ExpDesc) {
	k := c.exp2RK(fs, ec)
	c.codeABCk(fs, o, a, b, ec.Info, k)
}

// ---------------------------------------------------------------------------
// storevar / self / indexed (official lcode.c:1048-1105 + 1223-1268)
// ---------------------------------------------------------------------------

// storeVar generates code to store the result of expression ex into
// variable var (official luaK_storevar, lcode.c:1048-1082).
func (c *Compiler) storeVar(fs *FuncState, varE, ex *ExpDesc) {
	switch varE.Kind {
	case VLocal:
		c.freeExp(fs, ex)
		c.exp2Reg(fs, ex, varE.VarRidx) // compute 'ex' into proper place
		return
	case VUpval:
		e := c.exp2anyReg(fs, ex)
		c.codeABC(fs, bytecode.OpSetupval, e, varE.Info, 0)
	case VIndexUp:
		c.codeABRK(fs, bytecode.OpSettabup, varE.IndT, varE.IndIdx, ex)
	case VIndexI:
		c.codeABRK(fs, bytecode.OpSeti, varE.IndT, varE.IndIdx, ex)
	case VIndexStr:
		c.codeABRK(fs, bytecode.OpSetfield, varE.IndT, varE.IndIdx, ex)
	case VIndexed:
		c.codeABRK(fs, bytecode.OpSettable, varE.IndT, varE.IndIdx, ex)
	}
	c.freeExp(fs, ex)
}

// luaKSelf emits SELF, converting e into "e:key(e," (official luaK_self,
// lcode.c:1087-1099): the object moves to a fresh base register, the key
// becomes the RK C operand, and two registers (function + self) are
// reserved for the upcoming CALL.
func (c *Compiler) luaKSelf(fs *FuncState, e, key *ExpDesc) {
	ereg := c.exp2anyReg(fs, e) // register where 'e' was placed
	c.freeExp(fs, e)
	e.Info = fs.freereg  // base register for op_self
	e.Kind = VNonreloc   // self expression has a fixed register
	c.reserveregs(fs, 2) // function and 'self' produced by op_self
	c.codeABRK(fs, bytecode.OpSelf, e.Info, ereg, key)
	c.freeExp(fs, key)
}

// indexed creates the expression t[k] (official luaK_indexed,
// lcode.c:1274-1305). 't' must already hold its final result (register or
// upvalue); upvalues can only be indexed by literal short strings —
// otherwise they are moved to a register first.
func (c *Compiler) indexed(fs *FuncState, t, k *ExpDesc) {
	if k.Kind == VKStr {
		c.str2K(fs, k)
	}
	// official: lua_assert(!hasjumps(t) && (VLOCAL || VNONRELOC || VUPVAL))
	if t.Kind == VUpval && !c.isKstr(fs, k) { // upvalue indexed by non-'Kstr'?
		c.exp2anyReg(fs, t) // put it in a register
	}
	if t.Kind == VUpval {
		temp := t.Info // upvalue index
		t.IndT = temp
		t.IndIdx = k.Info // literal short string
		t.Kind = VIndexUp
	} else {
		// register index of the table
		if t.Kind == VLocal {
			t.IndT = t.VarRidx
		} else {
			t.IndT = t.Info
		}
		switch {
		case c.isKstr(fs, k):
			t.IndIdx = k.Info // literal short string
			t.Kind = VIndexStr
		case isCint(k):
			t.IndIdx = int(k.IVal) // int. constant in proper range
			t.Kind = VIndexI
		default:
			t.IndIdx = c.exp2anyReg(fs, k) // register
			t.Kind = VIndexed
		}
	}
}

// ---------------------------------------------------------------------------
// Constant predicates (official lcode.c:1223-1268)
// ---------------------------------------------------------------------------

// isKstr reports whether e is a short literal string in the pool
// (official isKstr: VK, no jumps, index <= MAXARG_B, and the pool entry is
// a SHORT string — official ttisshrstring, lstring.c:223: length <=
// LUAI_MAXSHORTLEN = 40).
func (c *Compiler) isKstr(fs *FuncState, e *ExpDesc) bool {
	return e.Kind == VK && !hasjumps(e) && e.Info <= bytecode.MaxArgB &&
		e.Info < len(fs.f.K) && len(fs.f.K[e.Info].Str()) <= maxShortLen
}

// maxShortLen is LUAI_MAXSHORTLEN (llimits.h:215-216): strings up to this
// length are "short" (interned in the short-string table).
const maxShortLen = 40

// isKint reports whether e is a literal integer constant
// (official isKint, lcode.c:1234-1237).
func isKint(e *ExpDesc) bool {
	return e.Kind == VKInt && !hasjumps(e)
}

// isCint reports whether e is a literal integer fitting the C field as an
// UNSIGNED value (official isCint: l_castS2U(ival) <= l_castS2U(MAXARG_C),
// lcode.c:1239-1241). The unsigned comparison admits exactly 0..MAXARG_C:
// a negative literal does NOT qualify — l_castS2U sign-extends it to a huge
// unsigned value (uint64(-1) = 2^64-1 > 255).
func isCint(e *ExpDesc) bool {
	return isKint(e) && uint64(e.IVal) <= uint64(bytecode.MaxArgC)
}

// isSCint reports whether e is a literal integer fitting the SIGNED C
// field (official isSCint: isKint && fitsC, lcode.c:1252-1255).
func isSCint(e *ExpDesc) bool {
	return isKint(e) && fitsC(e.IVal)
}

// isSCnumber reports whether e is a literal integer or an exactly
// integral float fitting the signed C field; on success im receives the
// sC-encoded immediate and isFloat reports the float case (official
// isSCnumber, lcode.c:1261-1272; luaV_flttointeger with F2Ieq).
func isSCnumber(e *ExpDesc) (im int, isFloat bool, ok bool) {
	var i int64
	switch e.Kind {
	case VKInt:
		i = e.IVal
	case VKFlt:
		fi, convOK := value.FltToInt(e.NVal, value.F2Ieq)
		if !convOK {
			return 0, false, false // not a number
		}
		i = fi
		isFloat = true
	default:
		return 0, false, false // not a number
	}
	if !hasjumps(e) && fitsC(i) {
		return int2sc(i), isFloat, true
	}
	return 0, false, false
}

// int2sc encodes an integer into the sC field (official int2sC,
// lopcodes.h:126-127: v + OFFSET_sC).
func int2sc(i int64) int { return int(i) + bytecode.OffsetSC }

// ---------------------------------------------------------------------------
// Value materialization helpers (official need_value / code_loadbool)
// ---------------------------------------------------------------------------

// needValue reports whether any jump in the list does not produce a value
// or produces an inverted one — i.e. any control that is NOT a TESTSET
// (official need_value, lcode.c:900-907).
func (c *Compiler) needValue(fs *FuncState, list int) bool {
	for ; list != noJump; list = fs.getJump(list) {
		ctrl := fs.getJumpControl(list)
		if fs.f.Code[ctrl].Opcode() != bytecode.OpTestset {
			return true
		}
	}
	return false // not found
}

// codeLoadBool emits a load-boolean instruction at A, marked as a jump
// target (official code_loadbool, lcode.c:892-896: those instructions may
// be jump targets).
func (c *Compiler) codeLoadBool(fs *FuncState, a int, op bytecode.OpCode) int {
	fs.getLabel() // those instructions may be jump targets
	return c.codeABC(fs, op, a, 0, 0)
}
