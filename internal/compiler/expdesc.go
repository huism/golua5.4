package compiler

import (
	"github.com/huism/golua54/internal/value"
)

// Expression descriptions (official expdesc, lparser.h:68-86).
//
// An ExpDesc is the compiler's working set for one expression: its kind,
// the location of its value (register, constant-pool index, jump
// instruction, or indexed variable), and the two patch lists t/f that
// track "jump when true" / "jump when false" for short-circuit and/or.
// The official stores the payload in a union (u.info / u.ival / u.nval /
// u.strval / u.ind / u.var); Go's explicit fields keep the same data with
// no aliasing.

// Expression kinds (official expkind, lparser.h:68-86). The order matters
// only for the official's debug assertion VNIL <= k <= VKSTR in
// codebinexpval; the kinds themselves are referenced by name.
const (
	VVoid     = iota // expression has no value (empty argument list, pending list item)
	VNil             // constant nil
	VTrue            // constant true
	VFalse           // constant false
	VK               // constant with pool index in Info (any type)
	VKFlt            // constant float in NVal
	VKInt            // constant integer in IVal
	VKStr            // constant string in SVal (not yet interned in the pool)
	VNonreloc        // value in a fixed register (Info = register)
	VLocal           // local variable (VarRidx = register, VarVidx = function-relative index)
	VUpval           // upvalue (Info = upvalue index)
	VConst           // compile-time constant local (Info = absolute index in Compiler.actvar)
	VIndexed         // t[k] with both in registers (IndT, IndIdx)
	VIndexUp         // _ENV-style upvalue table indexed by pool string (IndT, IndIdx)
	VIndexI          // table indexed by small integer constant (IndT, IndIdx = raw C value)
	VIndexStr        // table indexed by short string pool index (IndT, IndIdx)
	VJmp             // expression IS a test: Info = jump position, value not yet materialized
	VReloc           // relocatable instruction producing the value (Info = pc; SETARG_A relocates)
	VCall            // open call whose result register is Info (CALL already emitted)
	VVararg          // vararg expression (VARARG emitted; Info = pc)
)

// ExpDesc describes one expression being compiled (official expdesc).
type ExpDesc struct {
	Kind int     // one of the V* kinds above
	Info int     // official u.info: register / pool index / upvalue index / pc / absolute actvar index
	NVal float64 // official u.nval (VKFlt)
	IVal int64   // official u.ival (VKInt)
	SVal string  // official u.strval (VKStr)
	// official u.ind (VINDEXED..VINDEXSTR): table register and key.
	IndT   int // table operand (register or upvalue index)
	IndIdx int // key operand (register or pool index or raw integer)
	// official u.var (VLOCAL): register and function-relative index.
	VarRidx int // register holding the variable
	VarVidx int // function-relative local variable index
	// patch lists (official t/f): head pc of a JMP chain threaded through
	// the sJ field; noJump (-1) is the tail. t = jumps taken when the value
	// is TRUE; f = jumps taken when the value is FALSE.
	T int
	F int
}

// initExp initializes e as kind k with Info = i and empty patch lists
// (official init_exp, lparser.c:150-154).
func initExp(e *ExpDesc, k, i int) {
	e.Kind = k
	e.Info = i
	e.T = noJump
	e.F = noJump
}

// initVar initializes e as a local variable reference (official init_var,
// lparser.c:270-275): VarVidx is the function-relative index and VarRidx
// is copied from the Vardesc (the official reads it at init time, so a
// later adjustlocalvars of the same index does not affect this reference).
func initVar(fs *FuncState, e *ExpDesc, vidx int) {
	e.T = noJump
	e.F = noJump
	e.Kind = VLocal
	e.VarVidx = vidx
	e.VarRidx = fs.localVar(vidx).Ridx
}

// hasjumps reports whether the expression carries pending test jumps
// (official hasjumps, lcode.c:37: the t and f lists differ).
func hasjumps(e *ExpDesc) bool { return e.T != e.F }

// hasmultret reports whether the expression is an open multi-result
// expression (official hasmultret, lparser.c:1043-1044 region: VCALL or
// VVARARG).
func hasmultret(k int) bool { return k == VCall || k == VVararg }

// tonumeral fills v with the numeric value of e when e is a numeric
// constant without pending jumps (official tonumeral, lcode.c:57-69).
// Only VKInt/VKFlt qualify — VConst (const-folded locals) is NOT a
// numeral here; it is handled by luaK_exp2const (CMP-005).
func tonumeral(e *ExpDesc) (value.Value, bool) {
	if hasjumps(e) {
		return value.Value{}, false // not a numeral
	}
	switch e.Kind {
	case VKInt:
		return value.Int(e.IVal), true
	case VKFlt:
		return value.Float(e.NVal), true
	}
	return value.Value{}, false
}

// const2Val returns the constant value of a VConst expression: the
// official indexes the shared actvar array ABSOLUTELY (lcode.c:75-78:
// dyd->actvar.arr[e->u.info].k — Info already holds firstlocal+i from
// searchvar).
func (c *Compiler) const2Val(e *ExpDesc) value.Value {
	return c.actvar[e.Info].K
}

// const2Exp materializes a constant value as an expression (official
// const2exp, lcode.c:693-715): numbers keep their tag, booleans become
// VTrue/VFalse, strings become VKStr (re-interned at use).
func const2Exp(v value.Value, e *ExpDesc) {
	switch v.Kind() {
	case value.KindInt:
		e.Kind = VKInt
		e.IVal = v.Int()
	case value.KindFloat:
		e.Kind = VKFlt
		e.NVal = v.Float()
	case value.KindBool:
		if v.Bool() {
			e.Kind = VTrue
		} else {
			e.Kind = VFalse
		}
	case value.KindNil:
		e.Kind = VNil
	case value.KindString:
		e.Kind = VKStr
		e.SVal = v.Str()
	}
	// The official lua_assert(0) covers every other tag; a VConst local
	// only ever holds nil/bool/number/string (semantic analysis), so no
	// other case can arise.
}

// luaK_exp2const fills v with the constant value of e when e is a
// constant (official luaK_exp2const, lcode.c:85-108): booleans, nil,
// strings and VConst locals count; numeric literals fall through to
// tonumeral. Implemented for the CMP-005 local-statement const folding
// that consumes it (lparser.c:1756); harmless here as part of the lcode
// surface.
func (c *Compiler) exp2Const(e *ExpDesc) (value.Value, bool) {
	if hasjumps(e) {
		return value.Value{}, false // not a constant
	}
	switch e.Kind {
	case VFalse:
		return value.Bool(false), true
	case VTrue:
		return value.Bool(true), true
	case VNil:
		return value.Nil(), true
	case VKStr:
		return value.Str(e.SVal), true
	case VConst:
		return c.const2Val(e), true
	default:
		return tonumeral(e)
	}
}

// codeString initializes e as an unevaluated string constant (official
// codestring, lparser.c:156-160).
func codeString(e *ExpDesc, s string) {
	e.T = noJump
	e.F = noJump
	e.Kind = VKStr
	e.SVal = s
}

// str2K converts a VKStr to a VK by interning the string in the constant
// pool (official str2K, lcode.c:737-741).
func (c *Compiler) str2K(fs *FuncState, e *ExpDesc) {
	e.Info = c.stringK(fs, e.SVal)
	e.Kind = VK
}

// freeExp releases the temporary register held by e, when it is a
// VNonreloc (official freeexp, lcode.c:518-521).
func (c *Compiler) freeExp(fs *FuncState, e *ExpDesc) {
	if e.Kind == VNonreloc {
		c.freeReg(fs, e.Info)
	}
}

// freeExps frees the registers used by expressions e1 and e2 (if any) in
// the proper order (official freeexps, lcode.c:528-532): a non-register
// operand contributes -1, which freereg ignores (below the local level).
func (c *Compiler) freeExps(fs *FuncState, e1, e2 *ExpDesc) {
	r1 := -1
	if e1.Kind == VNonreloc {
		r1 = e1.Info
	}
	r2 := -1
	if e2.Kind == VNonreloc {
		r2 = e2.Info
	}
	c.freeRegs(fs, r1, r2)
}

// ---------------------------------------------------------------------------
// AST position / line plumbing
// ---------------------------------------------------------------------------
//
// The official compiler stamps every instruction with ls->lastline — the
// line of the last token consumed — and luaK_fixline re-stamps an
// instruction with the operator's line. golua54 walks the AST instead of
// the token stream: each dispatch sets the compiler's current line to the
// node's Pos line (single-line expressions are then byte-exact against
// the official output; multi-line attribution is a documented refinement
// in the same family as the Error near-suffix, see compiler.go). Operator
// lines are exact by construction: BinaryExpr/UnaryExpr Pos IS the
// operator token (internal/ast Pos conventions), and CallExpr.Pos is the
// '(' / STRING / '{' token, TableExpr.Pos the '{' — exactly the tokens
// the official funcargs/constructor capture as `line`.
