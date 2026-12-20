package compiler

import (
	"math"
	"math/bits"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

// Expression code generation driven by the AST (official lparser.c
// expression rules: simpleexp/primaryexp/suffixedexp/fieldsel/yindex/
// funcargs/explist/constructor, lparser.c:811-1260).
//
// The official compiler is grammar-driven: it reads tokens and dispatches
// on them. golua54 consumes the AST the parser already validated, so the
// dispatch mirrors the official decision structure node-for-node:
//
//	simpleexp    -> literals / '...' / constructor / function body
//	primaryexp   -> '(' exp ')' | NAME (singlevar) | suffixedexp
//	suffixedexp  -> '.' NAME (fieldsel) | '[' exp ']' (yindex) |
//	                ':' NAME funcargs (self) | funcargs
//
// Because the AST nests suffix chains (a.b.c(1) is
// CallExpr{Fn:SelectorExpr{Fn:SelectorExpr{...}}}), the recursive
// compileExpr reproduces the official suffix loop exactly: each level
// applies exp2anyregup + indexed for a field selection, exp2nextreg +
// funcArgs for a call, luaKSelf + funcArgs for a method call.
//
// Line handling: each dispatch stamps the compiler's current line with
// the node's Pos line (single-line expressions are then byte-exact
// against official listings; multi-line attribution is a documented
// refinement — see the plumbing note in expdesc.go). Operator lines are
// exact: luaK_fixline re-stamps with the captured operator token line,
// and BinaryExpr/UnaryExpr Pos IS the operator (ast.go conventions).

// compileExpr compiles expression e into out (the Go equivalent of the
// official expr/subexpr pipeline for one AST node). Errors latch on the
// compiler (sticky first error); out must not be consumed afterwards.
func (c *Compiler) compileExpr(fs *FuncState, e ast.Expr, out *ExpDesc) {
	if c.err != nil {
		return // sentinel discipline
	}
	switch n := e.(type) {
	case *ast.NilExpr:
		c.line = n.Pos.Line
		initExp(out, VNil, 0)
	case *ast.BoolExpr:
		c.line = n.Pos.Line
		if n.Value {
			initExp(out, VTrue, 0)
		} else {
			initExp(out, VFalse, 0)
		}
	case *ast.IntExpr:
		c.line = n.Pos.Line
		initExp(out, VKInt, 0)
		out.IVal = n.Value
	case *ast.FloatExpr:
		c.line = n.Pos.Line
		initExp(out, VKFlt, 0)
		out.NVal = n.Value
	case *ast.StringExpr:
		// Official simpleexp: codestring + the trailing luaX_next — the
		// consumption records ls->linenumber, which for a multi-line
		// long string is its END line (read_long_string's inclinenumber
		// already advanced it). The deferred LOADK materialization and
		// every later stamp inherit it (CLI-003 K family). Hand-built
		// trees without EndLine keep Pos.Line.
		if n.EndLine != 0 {
			c.line = n.EndLine
		} else {
			c.line = n.Pos.Line
		}
		codeString(out, n.Value)
	case *ast.VarargExpr:
		c.line = n.Pos.Line
		c.compileVararg(fs, out)
	case *ast.NameExpr:
		c.line = n.Pos.Line
		c.singleVar(fs, n.Name, out)
	case *ast.ParenExpr:
		// official primaryexp '(' exp ')': compile the inner expression,
		// consume ')' (check_match advances lastline to the ')' line),
		// THEN dischargevars — the deferred discharge carries that line
		// (CLI-003 probe H10, 2026-12-20).
		c.compileExpr(fs, n.X, out)
		c.line = n.EndLine
		c.dischargeVars(fs, out)
	case *ast.UnaryExpr:
		c.line = n.Pos.Line
		c.compileExpr(fs, n.X, out)
		c.luaKPrefix(fs, unOprFromAST(n.Op), out, n.Pos.Line)
	case *ast.BinaryExpr:
		c.compileBinary(fs, n, out)
	case *ast.SelectorExpr:
		c.compileFieldSel(fs, n, out)
	case *ast.IndexExpr:
		c.compileIndex(fs, n, out)
	case *ast.CallExpr:
		c.compileCall(fs, n, out)
	case *ast.MethodCallExpr:
		c.compileMethodCall(fs, n, out)
	case *ast.TableExpr:
		// Entry-line inheritance: official constructor emits NEWTABLE + the
		// extra-arg slot BEFORE checknext('{'), so both carry the lastline
		// of the token preceding '{' ('=' / ',' / '(' / the callee ...) —
		// NOT the '{' line (lparser.c constructor; CLI-003 probes
		// P1-P4/P14/P20, H1/H9, 2026-12-20). The inherited c.line is
		// exactly that lastline under the node-exit invariant (every
		// compileExpr case leaves c.line at the official lastline).
		c.constructor(fs, n, out)
	case *ast.FuncExpr:
		c.line = n.Pos.Line
		// official simpleexp TK_FUNCTION: body(ls, v, 0, ls->linenumber) —
		// an anonymous function is never a method; the CLOSURE lands in
		// 'out' (VRELOC at the last register of THIS function).
		c.compileBody(out, n, false)
	default:
		c.fail("unknown expression node") // unreachable: the switch is exhaustive
	}
}

// compileBinary implements the official subexpr binary pipeline for one
// AST binary node: infix on the left operand, compile the right operand,
// posfix. The AST already encodes precedence and associativity (the
// parser built it with the official priority table), so the recursion
// reproduces the official left-nested loop for chains like "a + b * c"
// and the right-nested form for "^" / "..".
func (c *Compiler) compileBinary(fs *FuncState, n *ast.BinaryExpr, out *ExpDesc) {
	opr := binOprFromAST(n.Op)
	var e1, e2 ExpDesc
	c.compileExpr(fs, n.L, &e1)
	// Official subexpr skips the operator token (luaX_next) BEFORE calling
	// luaK_infix, so the discharge of the left operand inside infix stamps
	// its materialization instruction (GETI/GETFIELD/GETTABLE/GETTABUP/
	// GETUPVAL) with the OPERATOR's line, not the left operand's own line
	// (lparser.c subexpr loop; lcode.c luaK_infix → luaK_dischargevars →
	// luaK_code savelineinfo(fs->ls->lastline)). Probe db.lua:207: left
	// 'b[1]' on line 2 with '+' on line 3 stamps the left GETI [3].
	c.line = n.Pos.Line
	c.luaKInfix(fs, opr, &e1)
	c.compileExpr(fs, n.R, &e2)
	c.luaKPosfix(fs, opr, &e1, &e2, n.Pos.Line) // line = operator token
	*out = e1
}

// compileVararg emits the VARARG instruction for '...' (official simpleexp
// TK_DOTS, lparser.c:1148-1153). The is_vararg gate is enforced by the
// parser already (internal/parser expr.go); the check here is the
// defensive backstop mirroring the official check_condition — codegen may
// be driven on any FuncState, and the official emits the same error at
// the same point.
func (c *Compiler) compileVararg(fs *FuncState, out *ExpDesc) {
	if fs.f.IsVararg != 1 {
		c.fail("cannot use '...' outside a vararg function")
		return
	}
	initExp(out, VVararg, c.codeABC(fs, bytecode.OpVararg, 0, 0, 1))
}

// ---------------------------------------------------------------------------
// Name resolution (official singlevar / singlevaraux / searchvar /
// searchupvalue, lparser.c:385-478)
// ---------------------------------------------------------------------------

// singleVarAux mirrors official singlevaraux: look the name up as a local
// of fs (with markupval capture marking when base is false), then as an
// existing upvalue, then recurse into the enclosing function. A nil FuncState
// yields VVoid ("default is global").
func (c *Compiler) singleVarAux(fs *FuncState, name string, base bool, out *ExpDesc) {
	if fs == nil { // no more levels?
		initExp(out, VVoid, 0) // default is global
		return
	}
	// searchvar: look up locals at the current level (innermost first)
	for i := fs.nactvar - 1; i >= 0; i-- {
		vd := fs.localVar(i)
		if vd.Name != name {
			continue
		}
		if vd.Kind == RdkCtc { // compile-time constant?
			// Info holds the ABSOLUTE actvar index (const2val indexes
			// dyd->actvar directly — lcode.c:75-78)
			initExp(out, VConst, fs.firstlocal+i)
		} else { // real variable
			initVar(fs, out, i)
		}
		if out.Kind == VLocal && !base {
			c.markupVal(fs, out.VarVidx) // local will be used as an upval
		}
		return
	}
	if idx := c.searchUpvalue(fs, name); idx >= 0 {
		initExp(out, VUpval, idx) // existing upvalue
		return
	}
	// not found at this level: try upper levels
	c.singleVarAux(fs.prev, name, false, out)
	if out.Kind == VLocal || out.Kind == VUpval {
		// local or upvalue in an enclosing function: capture it
		idx := c.newUpvalue(fs, name, out)
		initExp(out, VUpval, idx)
		return
	}
	// it is a global or a constant: don't need to do anything at this level
}

// singleVar finds a variable with the given name, handling globals too
// (official singlevar, lparser.c:467-478). A name not found as a local or
// upvalue anywhere resolves through the environment: _ENV[name].
func (c *Compiler) singleVar(fs *FuncState, name string, out *ExpDesc) {
	c.singleVarAux(fs, name, true, out)
	if out.Kind != VVoid {
		return
	}
	// global name?
	var env ExpDesc
	c.singleVarAux(fs, "_ENV", true, &env) // get environment variable
	// official: lua_assert(var->k != VVOID); this one must exist. The main
	// chunk always carries the _ENV upvalue (CompileMain), so VVoid is
	// unreachable; fail loudly rather than proceed on a sentinel.
	if env.Kind == VVoid {
		c.fail("internal error: _ENV not found")
		return
	}
	c.exp2anyregup(fs, &env) // but could be a constant
	var key ExpDesc
	codeString(&key, name)    // key is variable name
	c.indexed(fs, &env, &key) // env[varname]
	*out = env
}

// searchUpvalue looks for an existing upvalue named n in the current
// function (official searchupvalue, lparser.c:342-349 — forward scan).
func (c *Compiler) searchUpvalue(fs *FuncState, name string) int {
	for i := range fs.f.Upvalues {
		if fs.f.Upvalues[i].Name == name {
			return i
		}
	}
	return -1 // not found
}

// markupVal marks the block where the variable at the given level was
// defined (official markupval, lparser.c:412-419): every block from the
// current one outward that holds the variable gets upval=1 (so leaveBlock
// emits CLOSE for it), and the function is flagged as needing to close
// upvalues on return.
func (c *Compiler) markupVal(fs *FuncState, level int) {
	bl := fs.bl
	for bl.Nactvar > level {
		bl = bl.Previous
	}
	bl.Upval = true
	fs.needclose = true
}

// newUpvalue creates a new upvalue in the current function capturing
// variable v (official newupvalue, lparser.c:365-385). 'v' describes a
// variable of an ENCLOSING function (singleVarAux recursed outward and
// found it there), so the capture wiring reads the enclosing frame:
//
//   - VLOCAL: instack=1, idx = the variable's register in the owner,
//     kind = the owner's Vardesc kind (a captured <const> local would
//     carry RdkConst — though searchvar folds RdkCtc into VConst before
//     this point, so RdkCtc never reaches here);
//   - VUPVAL: instack=0, idx = the owner's upvalue slot, kind = that
//     slot's kind — the upvalue-of-upvalue chain (f15).
//
// The slot is allocated in the CURRENT function (allocupvalue, MAXUPVAL
// check); the returned index is the new slot's position in fs.f.Upvalues.
func (c *Compiler) newUpvalue(fs *FuncState, name string, v *ExpDesc) int {
	up := c.allocUpvalue(fs) // official allocupvalue(fs) — the capturing level
	if up == nil {
		return -1 // sentinel: error latched
	}
	prev := fs.prev
	if v.Kind == VLocal {
		up.InStack = true
		up.Idx = v.VarRidx
		up.Kind = prev.localVar(v.VarVidx).Kind
	} else { // VUPVAL
		up.InStack = false
		up.Idx = v.Info
		up.Kind = prev.f.Upvalues[v.Info].Kind
	}
	up.Name = name
	return len(fs.f.Upvalues) - 1 // official: return fs->nups - 1
}

// ---------------------------------------------------------------------------
// Suffix chains: fieldsel / yindex / funcargs (official lparser.c:811-830,
// 1013-1053, 1090-1135)
// ---------------------------------------------------------------------------

// compileFieldSel implements the official fieldsel ('.' NAME): the base
// moves to a register or stays an upvalue, the field name becomes a VKStr
// key, and indexed() picks the VINDEXSTR/VINDEXI/VINDEXED/VINDEXUP form.
func (c *Compiler) compileFieldSel(fs *FuncState, n *ast.SelectorExpr, out *ExpDesc) {
	c.line = n.Pos.Line
	var base ExpDesc
	c.compileExpr(fs, n.X, &base)
	c.exp2anyregup(fs, &base)
	// Official codename advances lastline to the NAME line before
	// luaK_indexed — the deferred GETFIELD/SETFIELD discharge and any
	// indexed-form emission carry that line, and the node's trailing
	// lastline is the NAME line (lparser.c fieldsel; CLI-003 probe H6/P9).
	c.line = n.EndLine
	var key ExpDesc
	codeString(&key, n.Sel) // codename: the field name as a string constant
	c.indexed(fs, &base, &key)
	*out = base
}

// compileIndex implements the official '[' exp ']' index (suffixedexp
// case '['): exp2anyregup on the base, yindex (compile + exp2val) on the
// key, then indexed().
func (c *Compiler) compileIndex(fs *FuncState, n *ast.IndexExpr, out *ExpDesc) {
	c.line = n.Pos.Line
	var base ExpDesc
	c.compileExpr(fs, n.X, &base)
	c.exp2anyregup(fs, &base)
	var key ExpDesc
	c.compileExpr(fs, n.Key, &key) // yindex: expr
	c.exp2val(fs, &key)
	// Official yindex consumes ']' (checknext) after fixing the key, so the
	// indexed-form emission (GETI/GETTABLE/GETUPVAL, whenever discharged)
	// carries that line, and the node's trailing lastline is the ']' line
	// (lparser.c yindex/suffixedexp; CLI-003 probe H11/P13).
	c.line = n.EndLine
	c.indexed(fs, &base, &key)
	*out = base
}

// compileCall implements the official funcargs suffix ('(' [explist] ')'):
// the callee is fixed to the next register, the argument list is compiled,
// and CALL is emitted with the result count fixed to 1 (or open when the
// last argument is multi-ret).
func (c *Compiler) compileCall(fs *FuncState, n *ast.CallExpr, out *ExpDesc) {
	c.line = n.Pos.Line // official funcargs entry line: the '(' / STRING / '{' token
	var fn ExpDesc
	c.compileExpr(fs, n.Fn, &fn)
	c.exp2nextReg(fs, &fn) // suffixedexp: callee must be on the stack
	// Official funcargs fixline: the entry `line = ls->linenumber` with
	// the opener current — for the STRING sugar that is the string's END
	// line (the parser records it as OpenLine; probe K11). Hand-built
	// trees without OpenLine keep the pre-K callee-Pos fallback.
	fixline := n.OpenLine
	if fixline == 0 {
		fixline = n.Pos.Line
	}
	c.funcArgs(fs, &fn, n.Args, n.SepLines, fixline, n.EndLine)
	*out = fn
}

// compileMethodCall implements the official ':' NAME funcargs suffix:
// codename key + luaK_self (which reserves the function+self registers and
// leaves the callee VNonreloc) + funcargs.
func (c *Compiler) compileMethodCall(fs *FuncState, n *ast.MethodCallExpr, out *ExpDesc) {
	c.line = n.Pos.Line
	var obj ExpDesc
	c.compileExpr(fs, n.Obj, &obj)
	// Official codename advances lastline to the NAME line before
	// luaK_self — SELF and the base materialization carry that line
	// (lparser.c suffixedexp case ':'; CLI-003 probe H7).
	c.line = n.NameLine
	var key ExpDesc
	codeString(&key, n.Name)
	c.luaKSelf(fs, &obj, &key)
	// The CALL fixline is the funcargs OPENER line (official funcargs entry
	// `line = ls->linenumber` with the opener current) — NOT the ':' line.
	// A multi-line long-string opener carries its END line there (probe
	// K12); hand-built trees without OpenLine fall back to Pos.
	fixline := n.OpenLine
	if fixline == 0 {
		fixline = n.Pos.Line
	}
	c.funcArgs(fs, &obj, n.Args, n.SepLines, fixline, n.EndLine)
	*out = obj
}

// explist compiles a comma-separated expression list (official explist,
// lparser.c:1013-1024): all but the last expression are fixed to one
// result in the next register; the last keeps its multi-ret nature for
// funcargs/retstat to detect. Returns the number of expressions — the
// grammar guarantees at least one at every call site (an empty list is
// handled by the caller before reaching here).
//
// seps[i] is the line of the ',' following exprs[i] (parser-recorded):
// official explist fixes expression i to the next register AFTER
// consuming that ',', so the placement stamps with the separator line
// (lparser.c explist; CLI-003 probe H3/P18).
func (c *Compiler) explist(fs *FuncState, exprs []ast.Expr, seps []int, out *ExpDesc) int {
	c.compileExpr(fs, exprs[0], out)
	n := 1
	for j, e := range exprs[1:] {
		if j < len(seps) {
			c.line = seps[j]
		}
		c.exp2nextReg(fs, out)
		c.compileExpr(fs, e, out)
		n++
	}
	return n
}

// funcArgs emits the CALL for a call expression (official funcargs,
// lparser.c:1013-1053). The callee f must be VNonreloc (the caller placed
// it); arguments occupy the registers above it. The result count is fixed
// to 1 (C=2) unless the last argument is a multi-ret expression — then the
// call stays open (B=0, "all results to the stack top").
//
// Line handling (CLI-003 probe H3/P5/P12/P16): fixline is the opener
// line; the last argument's placement happens after the closer was
// consumed, so it carries endLine; and after funcargs the trailing
// lastline is endLine (the node-exit invariant).
func (c *Compiler) funcArgs(fs *FuncState, f *ExpDesc, args []ast.Expr, seps []int, fixline, endLine int) {
	// official: lua_assert(f->k == VNONRELOC);
	var argsDesc ExpDesc
	if len(args) == 0 {
		initExp(&argsDesc, VVoid, 0) // arg list is empty
	} else {
		c.explist(fs, args, seps, &argsDesc)
		if hasmultret(argsDesc.Kind) {
			c.setMultRet(fs, &argsDesc) // open call
		}
	}
	base := f.Info // base register for call
	var nparams int
	if hasmultret(argsDesc.Kind) {
		nparams = multRet // open call
	} else {
		if argsDesc.Kind != VVoid {
			// official: check_match(')') consumed the closer BEFORE the
			// last argument is closed to the next register — the placement
			// stamps with that line (lparser.c funcargs; probe H3).
			c.line = endLine
			c.exp2nextReg(fs, &argsDesc)
		}
		nparams = fs.freereg - (base + 1)
	}
	initExp(f, VCall, c.codeABC(fs, bytecode.OpCall, base, nparams+1, 2))
	c.fixLine(fs, fixline)
	// Node-exit invariant: after funcargs the official lastline is the
	// closer line — later emissions (RETURN, TBC, the enclosing
	// storevar...) carry it (probe H8).
	c.line = endLine
	fs.freereg = base + 1 // call removes function and arguments and leaves
	// one result (unless changed later)
}

// ---------------------------------------------------------------------------
// Table constructors (official lparser.c:832-965: ConsControl /
// recfield / closelistfield / lastlistfield / listfield / field /
// constructor, plus luaK_setlist / luaK_settablesize from lcode.c)
// ---------------------------------------------------------------------------

// consControl tracks the state of a table constructor (official
// ConsControl, lparser.c:841-847).
type consControl struct {
	v       ExpDesc  // last list item read
	t       *ExpDesc // table descriptor
	nh      int      // total number of 'record' elements
	na      int      // number of array elements already stored
	tostore int      // number of array elements pending to be stored
}

// constructor generates code for a table constructor (official
// constructor, lparser.c:932-960): NEWTABLE + the extra-arg placeholder
// first (the sizes are rewritten at the end by setTableSize), then each
// field, then the final list flush and size fix-up.
func (c *Compiler) constructor(fs *FuncState, t *ast.TableExpr, out *ExpDesc) {
	pc := c.codeABC(fs, bytecode.OpNewtable, 0, 0, 0)
	c.code(fs, bytecode.Instruction(0)) // space for extra arg.
	var cc consControl
	cc.t = out
	initExp(out, VNonreloc, fs.freereg) // table will be at stack top
	c.reserveregs(fs, 1)
	initExp(&cc.v, VVoid, 0) // no value (yet)
	for i, field := range t.Fields {
		// Official do-while: the separator is consumed BEFORE the next
		// field is parsed, and closelistfield places the previous field
		// after that consumption — so an intermediate placement (and any
		// nested constructor's NEWTABLE entry, which inherits the line)
		// stamps with the separator line (lparser.c constructor; CLI-003
		// probes P4/P14/P19, H4).
		if i > 0 && i-1 < len(t.FieldSeps) {
			c.line = t.FieldSeps[i-1]
		}
		c.closeListField(fs, &cc)
		c.field(fs, &cc, field)
		c.checkLimit(fs, cc.tostore+cc.na+cc.nh, math.MaxInt32/2,
			"items in a constructor")
	}
	// Official lastlistfield + luaK_settablesize run after
	// check_match('}'): the final placement + SETLIST stamp with that
	// line, and the node's trailing lastline is the '}' line (probes
	// P19/H1/H4; the trailing-separator case falls here too — the
	// do-while breaks on '}' after consuming the sep).
	c.line = t.EndLine
	c.lastListField(fs, &cc)
	c.setTableSize(fs, pc, out.Info, cc.na, cc.nh)
}

// field dispatches one constructor field (official field, lparser.c:924-931):
// a keyless field is a list item, anything else is a record item. The AST
// records the parser's name-vs-bracket discrimination (Field.Key == nil
// for positional fields; both "name = v" and "[e] = v" carry a key).
func (c *Compiler) field(fs *FuncState, cc *consControl, f ast.Field) {
	if f.Key == nil {
		c.listField(fs, cc, f.Val)
		return
	}
	c.recField(fs, cc, f)
}

// listField compiles a positional field value (official listfield,
// lparser.c:919-922).
func (c *Compiler) listField(fs *FuncState, cc *consControl, val ast.Expr) {
	c.compileExpr(fs, val, &cc.v)
	cc.tostore++
}

// recField compiles a record field (official recfield, lparser.c:862-880).
// The key is compiled and fixed to a value (yindex's exp2val); a
// name-form key arrives as a StringExpr, which compiles to VKStr exactly
// like the official codename path (exp2val is a no-op for VKStr), so one
// path covers both source forms.
func (c *Compiler) recField(fs *FuncState, cc *consControl, f ast.Field) {
	reg := fs.freereg
	var tab, key, val ExpDesc
	c.compileExpr(fs, f.Key, &key)
	c.exp2val(fs, &key)
	c.checkLimit(fs, cc.nh, math.MaxInt32, "items in a constructor")
	cc.nh++
	tab = *cc.t
	c.indexed(fs, &tab, &key)
	c.compileExpr(fs, f.Val, &val)
	c.storeVar(fs, &tab, &val)
	fs.freereg = reg // free registers
}

// closeListField stores the pending list item, flushing when the pending
// count reaches LFIELDS_PER_FLUSH (official closelistfield,
// lparser.c:882-892).
func (c *Compiler) closeListField(fs *FuncState, cc *consControl) {
	if cc.v.Kind == VVoid {
		return // there is no list item
	}
	c.exp2nextReg(fs, &cc.v)
	cc.v.Kind = VVoid
	if cc.tostore == lfieldsPerFlush {
		c.setList(fs, cc.t.Info, cc.na, cc.tostore) // flush
		cc.na += cc.tostore
		cc.tostore = 0 // no more items pending
	}
}

// lastListField stores the final pending list item(s) (official
// lastlistfield, lparser.c:894-909). A multi-ret last item makes the
// SETLIST open (tostore=0) and the element count is not incremented (the
// official na-- comment: unknown number of elements).
func (c *Compiler) lastListField(fs *FuncState, cc *consControl) {
	if cc.tostore == 0 {
		return
	}
	if hasmultret(cc.v.Kind) {
		c.setMultRet(fs, &cc.v)
		c.setList(fs, cc.t.Info, cc.na, multRet)
		cc.na-- // do not count last expression (unknown number of elements)
	} else {
		if cc.v.Kind != VVoid {
			c.exp2nextReg(fs, &cc.v)
		}
		c.setList(fs, cc.t.Info, cc.na, cc.tostore)
	}
	cc.na += cc.tostore
}

// setList emits a SETLIST instruction (official luaK_setlist,
// lcode.c:1540-1556): 'base' holds the table, 'tostore' values sit in
// registers base+1...; nelems is the count already stored plus those
// added now. Arrays beyond MAXARG_C split the count across an EXTRAARG.
// The list registers are freed afterwards (freereg = base+1).
func (c *Compiler) setList(fs *FuncState, base, nelems, tostore int) {
	// official: lua_assert(tostore != 0 && tostore <= LFIELDS_PER_FLUSH)
	if tostore == multRet {
		tostore = 0
	}
	if nelems <= bytecode.MaxArgC {
		c.codeABC(fs, bytecode.OpSetlist, base, tostore, nelems)
	} else {
		extra := nelems / (bytecode.MaxArgC + 1)
		nelems %= (bytecode.MaxArgC + 1)
		c.codeABCk(fs, bytecode.OpSetlist, base, tostore, nelems, 1)
		c.codeExtraArg(fs, extra)
	}
	fs.freereg = base + 1 // free registers with list values
}

// setTableSize rewrites the constructor's NEWTABLE (and its extra-arg
// slot) with the final array/hash sizes (official luaK_settablesize,
// lcode.c:1526-1535): rb = ceil(log2(hsize))+1 when there are hash
// entries; the array size splits into rc (low bits) and an EXTRAARG when
// it exceeds MAXARG_C.
func (c *Compiler) setTableSize(fs *FuncState, pc, ra, asize, hsize int) {
	rb := 0
	if hsize != 0 {
		rb = ceilLog2(hsize) + 1 // hash size
	}
	extra := asize / (bytecode.MaxArgC + 1) // higher bits of array size
	rc := asize % (bytecode.MaxArgC + 1)    // lower bits of array size
	k := extra > 0                          // true iff needs extra argument
	fs.f.Code[pc] = bytecode.NewABC(bytecode.OpNewtable, ra, rb, rc, toInt(k))
	fs.f.Code[pc+1] = bytecode.NewAx(bytecode.OpExtraarg, extra)
}

// ceilLog2 computes ceil(log2(x)) for x >= 1 (official luaO_ceillog2,
// lobject.c:35-49: the 256-entry table plus the 8-bit shift loop is
// exactly the bit length of x-1).
func ceilLog2(x int) int {
	if x <= 1 {
		return 0
	}
	return bits.Len64(uint64(x - 1))
}
