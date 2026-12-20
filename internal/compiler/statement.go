package compiler

import (
	"fmt"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/bytecode"
)

// Statement code generation (CMP-005) — the official statement grammar
// of lparser.c, re-derived from the fixed official sources (ADR-0001):
// assignment with the multi-assignment rotation (restassign recursion,
// check_conflict, adjust_assign), local declarations with the <const>
// compile-time-constant fold, if/elseif/else and while/repeat/do with
// jump backpatching, break through the synthetic "break" label that
// leaveBlock creates for every loop block, numeric for (FORPREP/FORLOOP
// over the hidden "(for state)" registers) and generic for (TFORPREP/
// TFORCALL/TFORLOOP), return with the official tail-call promotion, and
// the local-function scaffolding.
//
// Line model: the official attributes every emitted instruction to
// ls->lastline — the line of the last consumed token (luaX_next,
// llex.c:565-573; luaK_code -> savelineinfo(fs, f, fs->ls->lastline),
// lcode.c:389). golua54's compiler walks the AST instead of a token
// stream, so c.line tracks the current AST node's position (set per
// expression node in compileExpr and per statement here). Single-line
// code is byte-identical to the official; multi-line attribution is a
// documented refinement of the same family as the Error near-suffix
// (compiler.go). The official enterlevel/leavelevel pair around each
// statement is a C-stack recursion guard (luaE_incCstack); the Go
// compiler has no C stack to guard — parser depth limits bound recursion
// instead — so they are intentionally absent.
//
// The former loud boundaries are all wired in: function bodies (CMP-006),
// goto/label statements (CMP-007, on the labels.go machinery break
// resolution consumes) and <close> locals (CMP-008 — localStat's toclose
// bookkeeping + checktoclose). Any regression must keep failing loudly
// with the official wording (CLAUDE.md §6/§10 — never fake success; see
// TestCompileMainRemainingBoundaries).

// ---------------------------------------------------------------------------
// Kind predicates (official lparser.h:64-65)
// ---------------------------------------------------------------------------

// vkisvar reports whether k is a variable kind the assignment machinery
// accepts (official vkisvar: VLOCAL <= k <= VINDEXSTR).
func vkisvar(k int) bool { return VLocal <= k && k <= VIndexStr }

// vkisindexed reports whether k is an indexed-variable kind
// (official vkisindexed: VINDEXED <= k <= VINDEXSTR).
func vkisindexed(k int) bool { return VIndexed <= k && k <= VIndexStr }

// ---------------------------------------------------------------------------
// Dispatch (official statement, lparser.c:1846-1922)
// ---------------------------------------------------------------------------

// stmtLine returns the source line of a statement — the line the official
// 'statement' records at entry (ls->linenumber, the current token's line)
// for error messages and forstat/funcstat's fixline.
func stmtLine(st ast.Stmt) int {
	switch s := st.(type) {
	case *ast.AssignStmt:
		return s.Pos.Line
	case *ast.LocalAssignStmt:
		return s.Pos.Line
	case *ast.LocalFuncStmt:
		return s.Pos.Line
	case *ast.ExprStmt:
		return s.Pos.Line
	case *ast.DoStmt:
		return s.Pos.Line
	case *ast.WhileStmt:
		return s.Pos.Line
	case *ast.RepeatStmt:
		return s.Pos.Line
	case *ast.ForNumStmt:
		return s.Pos.Line
	case *ast.ForInStmt:
		return s.Pos.Line
	case *ast.IfStmt:
		return s.Pos.Line
	case *ast.FuncStmt:
		return s.Pos.Line
	case *ast.LabelStmt:
		return s.Pos.Line
	case *ast.GotoStmt:
		return s.Pos.Line
	case *ast.BreakStmt:
		return s.Pos.Line
	case *ast.ReturnStmt:
		return s.Pos.Line
	}
	return 0 // unreachable: the parser produces only the listed types
}

// statement compiles one statement (official statement, lparser.c:1846-1922):
// set the current line, dispatch, then free registers back to the local
// level (the official epilogue, lparser.c:1918-1921).
func (c *Compiler) statement(fs *FuncState, st ast.Stmt) {
	c.line = stmtLine(st)
	switch s := st.(type) {
	case *ast.AssignStmt:
		c.assignStat(fs, s)
	case *ast.LocalAssignStmt:
		c.localStat(fs, s)
	case *ast.LocalFuncStmt:
		c.localFunc(fs, s)
	case *ast.ExprStmt:
		c.exprStat(fs, s)
	case *ast.DoStmt:
		c.block(fs, s.Body) // official: block(ls)
		// Official do-stat: check_match(TK_END) consumes 'end' after
		// block(ls), so ls->lastline is the 'end' line for the next
		// emission (an enclosing loop's back jump — probe G). Mirror it
		// (same mechanism as ifStat's EndLine).
		c.line = s.EndLine
	case *ast.WhileStmt:
		c.whileStat(fs, s)
	case *ast.RepeatStmt:
		c.repeatStat(fs, s)
	case *ast.ForNumStmt:
		c.forStat(fs, s)
	case *ast.ForInStmt:
		c.forStat(fs, s)
	case *ast.IfStmt:
		c.ifStat(fs, s)
	case *ast.FuncStmt:
		c.funcStat(fs, s)
	case *ast.LabelStmt:
		c.labelStat(fs, s)
	case *ast.GotoStmt:
		c.gotoStat(fs, s)
	case *ast.BreakStmt:
		c.breakStat(fs, s)
	case *ast.ReturnStmt:
		c.retStat(fs, s)
	default:
		c.fail("internal error: unknown statement")
	}
	fs.freereg = fs.nvarStack() // free registers (official epilogue)
}

// statList compiles a statement list (official statlist, lparser.c:799-809).
// The official loop condition (!block_follow) is structural here — the AST
// block boundaries encode it. A return statement terminates the list
// ('return' must be last); the sticky error stops compilation like the
// official longjmp.
func (c *Compiler) statList(fs *FuncState, stats []ast.Stmt) {
	for _, st := range stats {
		c.statement(fs, st)
		if c.err != nil {
			return // official longjmp: nothing after the first error runs
		}
		if _, ok := st.(*ast.ReturnStmt); ok {
			return // 'return' must be last statement
		}
	}
}

// block compiles a block (official block, lparser.c:1306-1312): enter a
// non-loop block, the statement list, leave it.
func (c *Compiler) block(fs *FuncState, b *ast.Block) {
	var bl BlockCnt
	fs.enterBlock(&bl, false)
	c.statList(fs, b.Stats)
	c.leaveBlock()
}

// ---------------------------------------------------------------------------
// Assignment (official exprstat/restassign/check_conflict/adjust_assign)
// ---------------------------------------------------------------------------

// lhsAssign chains the left-hand-side variables of one assignment
// (official struct LHS_assign, lparser.c:1318-1321). prev links toward
// the first target; check_conflict walks the chain to find assignments
// that would clobber a variable being assigned later in the same
// statement.
type lhsAssign struct {
	prev *lhsAssign
	v    ExpDesc // variable (global, local, upvalue, or indexed)
}

// assignStat compiles "varlist = explist" (official exprstat's assignment
// branch, lparser.c:1796-1812: suffixedexp + restassign with prev NULL;
// the parser has already split assignment from call statements).
func (c *Compiler) assignStat(fs *FuncState, n *ast.AssignStmt) {
	var first lhsAssign // official: v.prev = NULL
	c.compileExpr(fs, n.Targets[0], &first.v)
	c.restAssign(fs, &first, 1, 0, n)
}

// restAssign compiles the remainder of a multiple assignment
// (official restassign, lparser.c:1376-1405). 'nvars' is the number of
// targets seen so far — the official passes nvars+1 per ',' — so the
// invariant nvars == idx+1 holds; both are carried for faithfulness.
//
// The recursion compiles targets left to right; the assignments happen
// right to left (each level falls through to the default assignment
// after its recursive call returns): explist/adjust_assign place the
// values on the stack, and every level stores the top register into its
// target and frees it — the multi-assignment rotation.
func (c *Compiler) restAssign(fs *FuncState, lh *lhsAssign, nvars, idx int, n *ast.AssignStmt) {
	if c.err != nil {
		return
	}
	var e ExpDesc
	if !vkisvar(lh.v.Kind) {
		c.fail("syntax error") // check_condition(ls, vkisvar(lh->v.k), "syntax error")
		return
	}
	c.checkReadonly(fs, &lh.v)
	if c.err != nil {
		return
	}
	if idx+1 < len(n.Targets) {
		// restassign -> ',' suffixedexp restassign
		var nv lhsAssign
		nv.prev = lh
		c.compileExpr(fs, n.Targets[idx+1], &nv.v)
		if !vkisindexed(nv.v.Kind) {
			c.checkConflict(fs, lh, &nv.v)
		}
		// enterlevel/leavelevel: C-stack recursion guard — none needed.
		c.restAssign(fs, &nv, nvars+1, idx+1, n)
		// fall through to the default assignment below
	} else {
		// restassign -> '=' explist. Official checknext('=') advances
		// lastline to the '=' line BEFORE the RHS explist runs — a RHS
		// constructor's NEWTABLE entry (emitted before checknext('{'))
		// carries that line, not the statement-start line (lparser.c
		// restassign; CLI-003 probe H9/P20). The guard keeps hand-built
		// ASTs (EqLine unset) on the inherited line.
		if n.EqLine != 0 {
			c.line = n.EqLine
		}
		nexps := c.explist(fs, n.Values, n.SepLines, &e)
		if nexps != nvars {
			c.adjustAssign(fs, nvars, nexps, &e)
		} else {
			c.setOneRet(fs, &e) // close last expression
			c.storeVar(fs, &lh.v, &e)
			return // avoid default
		}
	}
	// default assignment: the value at the top of the stack goes to this
	// target (official init_exp(VNONRELOC, freereg-1) + storevar).
	initExp(&e, VNonreloc, fs.freereg-1)
	c.storeVar(fs, &lh.v, &e)
}

// checkReadonly raises the official error when 'e' names a read-only
// variable (official check_readonly, lparser.c:277-308): <const> locals
// (VCONST carries the ABSOLUTE actvar index; VLOCAL/VUPVAL carry their
// variable kind, which must be VDKREG).
func (c *Compiler) checkReadonly(fs *FuncState, e *ExpDesc) {
	if c.err != nil {
		return
	}
	varname := ""
	readonly := false
	switch e.Kind {
	case VConst:
		varname = c.actvar[e.Info].Name // absolute index (official dyd->actvar.arr[e->u.info])
		readonly = true
	case VLocal:
		vd := fs.localVar(e.VarVidx)
		if vd.Kind != VdkReg { // not a regular variable?
			varname = vd.Name
			readonly = true
		}
	case VUpval:
		up := &fs.f.Upvalues[e.Info]
		if up.Kind != VdkReg {
			varname = up.Name
			readonly = true
		}
	}
	// default: other kinds cannot be read-only
	if readonly {
		c.fail(fmt.Sprintf("attempt to assign to const variable '%s'", varname))
	}
}

// checkConflict saves a variable's original value in a safe temporary
// when a later target of the same assignment would clobber it
// (official check_conflict, lparser.c:1332-1373): "t[p], p = 10, 20"
// must store 10 into t[p] using p's OLD value, so p is copied to a
// temporary register first and the table assignment is rewritten to use
// it. Walks the whole LHS chain (lh, lh.prev, ...).
func (c *Compiler) checkConflict(fs *FuncState, lh *lhsAssign, v *ExpDesc) {
	if c.err != nil {
		return
	}
	extra := fs.freereg // eventual position to save local variable
	conflict := false
	for ; lh != nil; lh = lh.prev { // check all previous assignments
		if vkisindexed(lh.v.Kind) { // assignment to table field?
			if lh.v.Kind == VIndexUp { // is table an upvalue?
				if v.Kind == VUpval && lh.v.IndT == v.Info {
					conflict = true // table is the upvalue being assigned now
					lh.v.Kind = VIndexStr
					lh.v.IndT = extra // assignment will use safe copy
				}
			} else { // table is a register
				if v.Kind == VLocal && lh.v.IndT == v.VarRidx {
					conflict = true // table is the local being assigned now
					lh.v.IndT = extra
				}
				// is index the local being assigned?
				if lh.v.Kind == VIndexed && v.Kind == VLocal && lh.v.IndIdx == v.VarRidx {
					conflict = true
					lh.v.IndIdx = extra // previous assignment will use safe copy
				}
			}
		}
	}
	if conflict {
		// copy upvalue/local value to a temporary (in position 'extra')
		if v.Kind == VLocal {
			c.codeABC(fs, bytecode.OpMove, extra, v.VarRidx, 0)
		} else {
			c.codeABC(fs, bytecode.OpGetupval, extra, v.Info, 0)
		}
		c.reserveregs(fs, 1)
	}
}

// adjustAssign fixes the value list to the target count (official
// adjust_assign, lparser.c:482-512): a multi-ret last expression provides
// the difference (setreturns with needed+1), missing values are filled
// with nils, and the register level moves by 'needed' (adding a negative
// is a subtraction — the rotation frees the extra values).
func (c *Compiler) adjustAssign(fs *FuncState, nvars, nexps int, e *ExpDesc) {
	needed := nvars - nexps // extra values needed
	if hasmultret(e.Kind) { // last expression has multiple returns?
		extra := needed + 1 // discount last expression itself
		if extra < 0 {
			extra = 0
		}
		c.setReturns(fs, e, extra) // last exp. provides the difference
	} else {
		if e.Kind != VVoid { // at least one expression?
			c.exp2nextReg(fs, e) // close last expression
		}
		if needed > 0 { // missing values?
			c.loadNil(fs, fs.freereg, needed) // complete with nils
		}
	}
	if needed > 0 {
		c.reserveregs(fs, needed) // registers for extra values
	} else {
		fs.freereg += needed // adding 'needed' is actually a subtraction
	}
}

// ---------------------------------------------------------------------------
// Expression statements (official exprstat, lparser.c:1796-1812)
// ---------------------------------------------------------------------------

// exprStat compiles a call statement (official exprstat's non-assignment
// branch): the call is fixed to use no results (SETARG_C 1 — the parser
// guarantees X is a call expression; the VCall check is the official
// check_condition backstop).
func (c *Compiler) exprStat(fs *FuncState, n *ast.ExprStmt) {
	var v ExpDesc
	c.compileExpr(fs, n.X, &v)
	if v.Kind != VCall {
		c.fail("syntax error") // check_condition(ls, v.v.k == VCALL, "syntax error")
		return
	}
	w := fs.f.Code[v.Info]
	fs.f.Code[v.Info] = bytecode.NewABC(w.Opcode(), w.A(), w.B(), 1, w.K()) // SETARG_C(*inst, 1)
}

// ---------------------------------------------------------------------------
// Local declarations (official localstat, lparser.c:1727-1767)
// ---------------------------------------------------------------------------

// localStat compiles "local namelist [= explist]" (official localstat,
// lparser.c:1728-1767). The <close> attribute records RDKTOCLOSE on the
// variable and drives the toclose bookkeeping: at most one <close> per
// declaration list (the official duplicate check — "multiple to-be-closed
// variables in local list" — is reported by the parser/semantic layer
// first, ADR-0011; the compiler keeps it as a defensive backstop for
// direct compiles), and checktoclose (lparser.c:1719-1725) marks the
// block and emits OP_TBC at the variable's register after the values are
// assigned and the variables enter their scope.
func (c *Compiler) localStat(fs *FuncState, n *ast.LocalAssignStmt) {
	nvars := 0
	vidx := 0
	toclose := -1 // index of the to-be-closed variable (official localstat)
	for _, lv := range n.Vars {
		vidx = c.newLocalVar(lv.Name)
		if c.err != nil {
			// Official longjmps out of new_localvar (lparser.c:198-199);
			// statList unwinds on the sticky error. Without this guard a
			// -1 index would reach localVar (review F1, 2026-12-20).
			return
		}
		kind := VdkReg
		switch lv.Attr {
		case ast.AttrConst:
			kind = RdkConst // read-only variable
		case ast.AttrClose:
			kind = RdkToClose // to-be-closed variable
		}
		fs.localVar(vidx).Kind = kind
		if kind == RdkToClose {
			// Official duplicate check ("multiple to-be-closed variables
			// in local list", lparser.c:1741-1743): the full pipeline
			// reports it in the parser (internal/parser/stat.go) before
			// codegen; this is the defensive backstop (same pattern as
			// newLocalVar's MAXVARS check).
			if toclose != -1 {
				c.fail("multiple to-be-closed variables in local list")
				return
			}
			toclose = fs.nactvar + nvars // absolute variable index
		}
		nvars++
	}
	var e ExpDesc
	nexps := 0
	if len(n.Values) > 0 {
		// Official localstat's testnext('=') advances lastline to the '='
		// line before the explist — a value constructor's NEWTABLE entry
		// carries that line (lparser.c localstat; CLI-003 probe H9
		// family). The guard keeps hand-built ASTs on the inherited line.
		if n.EqLine != 0 {
			c.line = n.EqLine
		}
		nexps = c.explist(fs, n.Values, n.SepLines, &e)
	} else {
		initExp(&e, VVoid, 0) // e.k = VVOID; nexps = 0
	}
	lastVar := fs.localVar(vidx) // get last variable
	// Official CTC fold: with no adjustment (nvars == nexps) a trailing
	// <const> whose value is a compile-time constant becomes RDKCTC —
	// no register, no debug info — and only the preceding variables
	// enter their scope (the const still counts as a variable).
	folded := false
	if nvars == nexps && lastVar.Kind == RdkConst {
		if v, ok := c.exp2Const(&e); ok {
			lastVar.Kind = RdkCtc // variable is a compile-time constant
			lastVar.K = v
			c.adjustLocalVars(nvars - 1) // exclude last variable
			fs.nactvar++                 // but count it
			folded = true
		}
	}
	if !folded {
		c.adjustAssign(fs, nvars, nexps, &e)
		c.adjustLocalVars(nvars)
	}
	// Official checktoclose(fs, toclose) (lparser.c:1719-1725), called
	// unconditionally after the scope adjustment: mark the block (block
	// exit may need CLOSE, the function's returns get k=1) and emit
	// OP_TBC at the to-be-closed variable's register. regLevel resolves
	// the variable index: the topmost non-RdkCtc variable below it plus
	// one — which is exactly the tbc variable's own register (local
	// registers are contiguous; const-folded variables occupy none).
	if toclose != -1 {
		c.markToBeClosed(fs)
		c.codeABC(fs, bytecode.OpTbc, fs.regLevel(toclose), 0, 0)
	}
}

// ---------------------------------------------------------------------------
// Conditions, blocks of tests, if (official cond/test_then_block/ifstat)
// ---------------------------------------------------------------------------

// cond compiles a loop/if condition (official cond, lparser.c:1407-1415):
// the expression, with nil normalized to false ('falses' are all equal
// here), goes through goiftrue; the returned list is the false exit.
func (c *Compiler) cond(fs *FuncState, cond ast.Expr) int {
	var v ExpDesc
	c.compileExpr(fs, cond, &v)
	if v.Kind == VNil {
		v.Kind = VFalse
	}
	c.goifTrue(fs, &v)
	return v.F
}

// ifStat compiles "if cond then ... {elseif ...} [else ...] end"
// (official ifstat, lparser.c:1676-1688): escapelist collects the jumps
// over the branches a finished part falls through to; every branch is a
// test_then_block; the else part is a plain block.
func (c *Compiler) ifStat(fs *FuncState, n *ast.IfStmt) {
	escapelist := noJump // exit list for finished parts
	// hasMore: the official checks for TK_ELSE/TK_ELSEIF after the then
	// block — whether another branch or the else follows this one. The
	// trailing ELSE belongs to the OUTERMOST IfStmt (the parser's
	// elseIfChain nodes never carry it — parser/stat.go), so every
	// branch's "has more" test is the outer node's Else.
	hasElse := n.Else != nil
	c.testThenBlock(fs, &escapelist, n.Cond, n.ThenLine, n.Then, n.ElseIf != nil || hasElse)
	for ei := n.ElseIf; ei != nil; ei = ei.ElseIf {
		c.testThenBlock(fs, &escapelist, ei.Cond, ei.ThenLine, ei.Then, ei.ElseIf != nil || hasElse)
	}
	if n.Else != nil {
		c.block(fs, n.Else) // 'else' part
	}
	// Official ifstat: check_match(TK_END) consumes 'end' before
	// patchtohere, so ls->lastline is the 'end' line for whatever emits
	// next — an enclosing loop's back jump (whilestat's luaK_jumpto runs
	// right after block(ls)) or a following lastline-riding emission
	// (lparser.c ifstat; probe F: while+if back jump carries the if's
	// 'end' line). Function bodies already do this (funcbody.go); if/do
	// were the outliers.
	c.line = n.EndLine
	c.patchToHere(fs, escapelist) // patch escape list to 'if' end
}

// testThenBlock compiles one "[IF|ELSEIF] cond THEN block" (official
// test_then_block, lparser.c:1639-1674).
//
// The official has a special path for "if x then break" (the token right
// after THEN is TK_BREAK): goiffalse emits the jump-when-true chain, the
// break goto is recorded against it (v.t), and when the break is the
// entire block the function returns early — no escape jump, no patching.
// golua54's AST makes the condition explicit: Then.Stats[0] is a
// BreakStmt. Deviation KI-018: the official distinguishes "then break"
// from "then ; break" by the token after THEN (a ';' sends it down the
// regular path); our parser drops empty statements (stat.go), so both
// forms reach the special path. The generated code is semantically
// identical (the regular path's TEST-0-0 + escape JMPs compress to the
// same control flow), only the instruction shapes differ.
//
// hasMore tells whether an ELSE/ELSEIF follows this branch (the official
// token check after the block).
func (c *Compiler) testThenBlock(fs *FuncState, escapelist *int, cond ast.Expr, thenLine int, then *ast.Block, hasMore bool) {
	var v ExpDesc
	c.compileExpr(fs, cond, &v)
	// Official lastline at the condition-test jump: checknext(TK_THEN)
	// consumed the THEN token, so goiftrue/goiffalse (and the break
	// path's goiffalse) are stamped with its line — not the condition's
	// last line (lparser.c:1639-1674 + lcode.c:389; probe db.lua:124 —
	// a 'then' on its own line carries TEST/JMP [then-line]).
	c.line = thenLine
	var bl BlockCnt
	var jf int // instruction to skip 'then' code (if condition is false)
	stats := then.Stats
	special := false
	if len(stats) > 0 {
		if brk, ok := stats[0].(*ast.BreakStmt); ok {
			// 'if x then break' ? — special path. The official fires on
			// the token right after THEN being TK_BREAK (lparser.c:1650),
			// whatever statements follow in the block; the AST equivalent
			// is Then.Stats[0] being a BreakStmt.
			special = true
			c.goiffalse(fs, &v)       // will jump if condition is true
			fs.enterBlock(&bl, false) // must enter block before 'goto'
			c.newGotoEntry("break", brk.Pos.Line, v.T)
			// Official: while (testnext(ls, ';')) {} skips no-op
			// semicolons, then block_follow(0) decides — the break is the
			// entire block iff nothing follows (end/else/elseif next). Our
			// parser drops empty statements (KI-018), so the length check
			// is the whole test.
			if len(stats) == 1 { // block_follow(0): the jump is the entire block?
				c.leaveBlock()
				return // and that is it
			}
			// Official: the escape JMP is stamped with ls->lastline — the
			// last token consumed on the special path: 'break' itself, or a
			// trailing ';' when present (lparser.c:1653-1660: testnext(';')
			// loop then luaK_jump). Semicolons are dropped from the AST
			// (KI-018), so the 'break' line is the faithful value; a ';' on
			// a different line still diverges (KI-018 family).
			c.line = brk.Pos.Line
			jf = c.jump(fs) // must skip over 'then' part if condition is false
			stats = stats[1:]
		}
	}
	if !special { // regular case (not a break)
		c.goifTrue(fs, &v) // skip over block if condition is false
		fs.enterBlock(&bl, false)
		jf = v.F
	}
	c.statList(fs, stats) // 'then' part
	c.leaveBlock()
	if hasMore {
		c.concat(fs, escapelist, c.jump(fs)) // must jump over it
	}
	c.patchToHere(fs, jf)
}

// ---------------------------------------------------------------------------
// Loops (official whilestat/repeatstat/breakstat)
// ---------------------------------------------------------------------------

// whileStat compiles "while cond do block end" (official whilestat,
// lparser.c:1469-1486): the condition is compiled outside the loop block
// (its temporaries live at the outer level), the loop block is where
// 'break' resolves, the back jump closes the loop, and the false-exit
// list is patched after the block leave.
func (c *Compiler) whileStat(fs *FuncState, n *ast.WhileStmt) {
	whileinit := fs.getLabel()
	condexit := c.cond(fs, n.Cond)
	var bl BlockCnt
	fs.enterBlock(&bl, true)
	c.block(fs, n.Body)
	c.patchList(fs, c.jump(fs), whileinit) // luaK_jumpto: back to the head
	// Official whilestat: check_match(TK_END) consumes 'end' BEFORE
	// leaveblock (lparser.c:1483-1485), so ls->lastline is the 'end' line —
	// a loop-scope CLOSE leaveblock may emit is stamped with it (same
	// mechanism as forStat's; probe db.lua:183).
	c.line = n.EndLine
	c.leaveBlock()
	c.patchToHere(fs, condexit) // false conditions finish the loop
}

// repeatStat compiles "repeat block until cond" (official repeatstat,
// lparser.c:1488-1515): two blocks — the loop block (isloop, where
// 'break' resolves) and a scope block holding the body locals AND the
// until condition (a Lua 5.4 scoping rule: the condition sees the body's
// locals). The back jump is patched from inside the scope block; when the
// scope captured upvalues, the repetition must close them first (the
// official's bl2.upval branch — unreachable in CMP-005 because nothing
// sets Upval yet; CMP-006's upvalue capture makes it live).
func (c *Compiler) repeatStat(fs *FuncState, n *ast.RepeatStmt) {
	repeatInit := fs.getLabel()
	var bl1, bl2 BlockCnt
	fs.enterBlock(&bl1, true)      // loop block
	fs.enterBlock(&bl2, false)     // scope block
	c.statList(fs, n.Body.Stats)   // official calls statlist directly
	condexit := c.cond(fs, n.Cond) // read condition (inside scope block)
	c.leaveBlock()                 // finish scope
	if bl2.Upval {                 // upvalues? (CMP-006 makes this reachable)
		exit := c.jump(fs)          // normal exit must jump over fix
		c.patchToHere(fs, condexit) // repetition must close upvalues
		c.codeABC(fs, bytecode.OpClose, fs.regLevel(bl2.Nactvar), 0, 0)
		condexit = c.jump(fs)   // repeat after closing upvalues
		c.patchToHere(fs, exit) // normal exit comes to here
	}
	c.patchList(fs, condexit, repeatInit) // close the loop
	c.leaveBlock()                        // finish loop
}

// breakStat compiles "break" (official breakstat, lparser.c:1439-1443):
// semantically a goto to the synthetic "break" label — a pending goto
// entry whose resolution leaveBlock creates for every loop block. The
// official records the line of the 'break' token; our AST carries it.
func (c *Compiler) breakStat(fs *FuncState, n *ast.BreakStmt) {
	c.newGotoEntry("break", n.Pos.Line, c.jump(fs))
}

// ---------------------------------------------------------------------------
// For loops (official forstat/fornum/forlist/forbody/fixforjump/exp1)
// ---------------------------------------------------------------------------

// forStat compiles "for ... end" (official forstat, lparser.c:1621-1637):
// the loop block (isloop=1) is the scope where 'break' resolves —
// leaveBlock creates the "break" label after the loop machinery, so a
// break jumps to the loop exit.
func (c *Compiler) forStat(fs *FuncState, n ast.Stmt) {
	var bl BlockCnt
	fs.enterBlock(&bl, true) // scope for loop and control variables
	switch s := n.(type) {
	case *ast.ForNumStmt:
		c.forNum(fs, s)
		c.line = s.EndLine
	case *ast.ForInStmt:
		c.forList(fs, s)
		c.line = s.EndLine
	}
	// The official's "'=' or 'in' expected" is a parser error; the AST
	// carries only the two resolved forms.
	//
	// Official forstat: check_match(TK_END) consumes 'end' BEFORE leaveblock
	// (lparser.c:1633-1636), so ls->lastline is the 'end' line — a
	// loop-scope CLOSE leaveblock may emit (the synthetic "break" label's
	// goto-close, or an upvalue-capturing block) is stamped with it
	// (probe db.lua:183 — CLOSE [end-line], not the body's last line).
	c.leaveBlock() // loop scope ('break' jumps to this point)
}

// exp1 reads an expression and generates code to put its result in the
// next stack slot (official exp1, lparser.c:1518-1527).
func (c *Compiler) exp1(fs *FuncState, e ast.Expr) {
	var v ExpDesc
	c.compileExpr(fs, e, &v)
	c.exp2nextReg(fs, &v)
}

// forNum compiles the numeric-for head "var = start, limit[, step]"
// (official fornum, lparser.c:1570-1591). The three hidden "(for state)"
// registers — initial value, limit, step — plus the loop variable occupy
// the registers at 'base'. PRJ-017: the semantic analysis now counts the
// same declarations toward MAXVARS at the official point (KI-009 closed),
// so the newLocalVar backstop is pure defense in the pipeline.
func (c *Compiler) forNum(fs *FuncState, n *ast.ForNumStmt) {
	base := fs.freereg
	c.newLocalVar("(for state)")
	c.newLocalVar("(for state)")
	c.newLocalVar("(for state)")
	c.newLocalVar(n.Var)
	if c.err != nil {
		return // official longjmps out of new_localvar (lparser.c:198-199)
	}
	c.exp1(fs, n.Start) // initial value
	c.exp1(fs, n.Limit) // limit
	if n.Step != nil {
		c.exp1(fs, n.Step) // optional step
	} else { // default step = 1
		c.loadInt(fs, fs.freereg, 1)
		c.reserveregs(fs, 1)
	}
	c.adjustLocalVars(3) // control variables
	c.forBody(fs, n.Body, base, n.Pos.Line, n.DoLine, 1, false)
}

// forList compiles the generic-for head "namelist in explist" (official
// forlist, lparser.c:1593-1619). Five hidden control variables (gen,
// state, control, toclose + the first declared name share the layout)
// are created; adjust_assign fixes the iterator list to exactly 4; the
// last control variable must be closed (marktobeclosed — the to-be-closed
// upvalue TFORPREP creates); checkstack reserves the generator's call
// space.
func (c *Compiler) forList(fs *FuncState, n *ast.ForInStmt) {
	base := fs.freereg
	for range 4 {
		c.newLocalVar("(for state)")
	}
	nvars := 5 // gen, state, control, toclose, 'indexname'
	c.newLocalVar(n.Names[0])
	for _, name := range n.Names[1:] {
		c.newLocalVar(name)
		nvars++
	}
	if c.err != nil {
		return // official longjmps out of new_localvar (lparser.c:198-199)
	}
	var e ExpDesc
	// Official forlist runs the SAME explist as calls/returns
	// (lparser.c forlist: `adjust_assign(ls, 4, explist(ls, &e), &e)`),
	// so an intermediate iterator placement carries its ',' line
	// (CLI-003 probe mechanism H3).
	nexps := c.explist(fs, n.Explist, n.SepLines, &e)
	c.adjustAssign(fs, 4, nexps, &e)
	c.adjustLocalVars(4) // control variables
	c.markToBeClosed(fs) // last control var. must be closed
	c.checkStack(fs, 3)  // extra space to call generator
	// Official: line = ls->linenumber right after the 'in' token — the
	// line of the first token following 'in' (lparser.c:1611-1612), which
	// the parser captures as ForInStmt.ExplistLine (stat.go forList).
	// forbody attributes TFORCALL (generic for only) and TFORLOOP to it
	// (luaK_fixline, lparser.c:1561-1566): a runtime error at the iterator
	// call reports that line (errors.lua lineerror, CONF-001/B2).
	c.forBody(fs, n.Body, base, n.ExplistLine, n.DoLine, nvars-4, true)
}

// forBody generates the loop machinery around a for body (official
// forbody, lparser.c:1545-1568). 'base' is the register holding the
// control variables; 'line' is the attribution line for TFORCALL and the
// loop instruction; 'doLine' the 'do' token's line (FORPREP/TFORPREP
// stamp); 'nvars' the declared variables; 'isgen' selects the generic-for
// opcode pair.
//
// Emission order: FORPREP/TFORPREP (Bx fixed later), the body's scope
// block (declared variables + reserved registers), the body, then
// fixforjump(prep, getlabel) — for the numeric for the VM adds +1
// (FORPREP skips past FORLOOP when the loop does not run), for the
// generic for the VM adds +0 (TFORPREP lands exactly on TFORCALL). The
// generic for emits TFORCALL (A=base, C=nvars — the B field is unused,
// lopcodes.h:298) and re-attributes it to 'line'; FORLOOP/TFORLOOP is
// fixed back to prep+1.
func (c *Compiler) forBody(fs *FuncState, body *ast.Block, base, line, doLine, nvars int, isgen bool) {
	prepOp, endforOp := bytecode.OpForprep, bytecode.OpForloop
	if isgen {
		prepOp, endforOp = bytecode.OpTforprep, bytecode.OpTforloop
	}
	// Official forbody: checknext(TK_DO) consumes 'do', then emits the prep
	// opcode — FORPREP/TFORPREP is stamped with ls->lastline == the 'do'
	// line (lparser.c:1537-1539 + lcode.c:389; probe t10: a header whose
	// 'do' sits on a different line than 'for').
	c.line = doLine
	prep := c.codeABx(fs, prepOp, base, 0)
	var bl BlockCnt
	fs.enterBlock(&bl, false) // scope for declared variables
	c.adjustLocalVars(nvars)
	c.reserveregs(fs, nvars)
	c.block(fs, body)
	c.leaveBlock() // end of scope for declared variables
	c.fixForJump(fs, prep, fs.getLabel(), false)
	if isgen { // generic for?
		c.codeABC(fs, bytecode.OpTforcall, base, 0, nvars)
		c.fixLine(fs, line)
	}
	endfor := c.codeABx(fs, endforOp, base, 0)
	c.fixForJump(fs, endfor, prep+1, true)
	c.fixLine(fs, line)
}

// fixForJump fixes the for-loop instruction at 'pc' to jump to 'dest'
// (official fixforjump, lparser.c:1531-1543). The offset is stored as a
// plain (non-biased) Bx: the VM adds it for FORPREP/TFORPREP and
// subtracts it for FORLOOP/TFORLOOP, so 'back' simply negates the stored
// offset. Only the upper bound is checked — the official raises
// "control structure too long" when offset > MAXARG_Bx; a negated
// (backward) offset is never beyond it, so the single check is faithful.
func (c *Compiler) fixForJump(fs *FuncState, pc, dest int, back bool) {
	if c.err != nil {
		return
	}
	offset := dest - (pc + 1)
	if back {
		offset = -offset
	}
	if offset > bytecode.MaxArgBx {
		c.fail("control structure too long")
		return
	}
	w := fs.f.Code[pc]
	fs.f.Code[pc] = bytecode.NewABx(w.Opcode(), w.A(), offset) // SETARG_Bx
}

// ---------------------------------------------------------------------------
// Return (official retstat, lparser.c:1814-1844)
// ---------------------------------------------------------------------------

// retStat compiles "return [explist]". The first slot is the local
// register level; a bare return (empty Values — the official's
// block_follow/';' case) returns nothing. A multi-ret last expression
// becomes an open return (setmultret), and a single call expression is
// promoted to OP_TAILCALL — unless the current block is inside a
// to-be-closed scope (generic-for control variables: the close must run
// before the call replaces the frame).
func (c *Compiler) retStat(fs *FuncState, n *ast.ReturnStmt) {
	first := fs.nvarStack() // first slot to be returned
	var nret int
	var e ExpDesc
	if len(n.Values) == 0 {
		nret = 0 // return no values
	} else {
		// Official retstat explist: an intermediate value's placement
		// carries its ',' line; the RETURN itself carries the last value's
		// end line (CLI-003 probe H2).
		nret = c.explist(fs, n.Values, n.SepLines, &e) // optional return values
		if hasmultret(e.Kind) {
			c.setMultRet(fs, &e)
			if e.Kind == VCall && nret == 1 && !fs.bl.InsideTbc { // tail call?
				// Official: SET_OPCODE(getinstruction(fs,&e), OP_TAILCALL)
				// — only the opcode changes; A/B/C/k are preserved (the
				// call was already fixed to multret: B=0, C=0).
				w := fs.f.Code[e.Info]
				fs.f.Code[e.Info] = bytecode.NewABC(bytecode.OpTailcall, w.A(), w.B(), w.C(), w.K())
				// Official lua_assert: GETARG_A == luaY_nvarstack(fs) —
				// debug-only.
			}
			nret = multRet // return all values
		} else {
			if nret == 1 { // only one single value?
				first = c.exp2anyReg(fs, &e) // can use original slot
			} else { // values must go to the top of the stack
				c.exp2nextReg(fs, &e)
			}
		}
	}
	c.ret(fs, first, nret)
	// Official: testnext(ls, ';') — parser-level, no AST node.
}

// ---------------------------------------------------------------------------
// Function statements (CMP-006): official funcstat (lparser.c:1783-1792)
// and localfunc (lparser.c:1690-1699).
// ---------------------------------------------------------------------------

// funcStat compiles "function name body" in the official order: funcname
// (the target descriptor — singlevar + fieldsel chain, base=true so no
// capture marking), body (the child prototype + CLOSURE), check_readonly
// (only a bare-name target can be read-only), storevar, and fixline —
// "definition happens in the first line" (the store is re-stamped with
// the FUNCTION keyword's line, not the closing statement's).
func (c *Compiler) funcStat(fs *FuncState, n *ast.FuncStmt) {
	if c.err != nil {
		return
	}
	var target, closure ExpDesc
	c.compileExpr(fs, n.Target, &target)      // funcname
	c.compileBody(&closure, n.Func, n.Method) // body
	c.checkReadonly(fs, &target)
	c.storeVar(fs, &target, &closure)
	c.fixLine(fs, n.Pos.Line)
}

// localFunc compiles "local function name body" (official localfunc):
// the local is created and scoped BEFORE the body — so recursive
// references inside the body resolve to it (singleVarAux finds the
// parent's local, markupval marks it, newupvalue captures it) — and the
// body's CLOSURE lands directly in the local's register: the
// statement-boundary invariant freereg == nvarstack makes codeclosure's
// exp2nextreg pick exactly that register (no storevar needed). The
// locvar startpc is fixed to the pc AFTER the body ("debug information
// will only see the variable after this point!").
func (c *Compiler) localFunc(fs *FuncState, n *ast.LocalFuncStmt) {
	if c.err != nil {
		return
	}
	fvar := fs.nactvar // function's variable index
	c.newLocalVar(n.Name)
	c.adjustLocalVars(1) // enter its scope
	var closure ExpDesc
	c.compileBody(&closure, n.Func, false)
	// Official: localdebuginfo(fs, fvar)->startpc = fs->pc — the local
	// function is VdkReg, so the debug entry always exists.
	fs.localDebugInfo(fvar).StartPc = fs.pc()
}

// labelStat compiles "::name::" (official labelstat, lparser.c:1459-1467):
// checkrepeated + createlabel(name, line, block_follow(ls, 0)). The
// duplicate-label report already comes from the semantic analysis
// (ADR-0011; semantic.DefineLabel) — findLabel here is the faithful
// backstop mirroring checkrepeated (lparser.c:1450-1457). 'last' is the
// parser's parse-time blockFollow — the same value the semantic analyzer
// received — so both layers record the identical label nactvar; the
// official greedy skip of following ';'/::' no-op statements is omitted
// (KI-008).
func (c *Compiler) labelStat(_ *FuncState, n *ast.LabelStmt) {
	if lb := c.findLabel(n.Name); lb != nil {
		c.fail(fmt.Sprintf("label '%s' already defined on line %d", n.Name, lb.Line))
		return
	}
	c.createLabel(n.Name, n.Pos.Line, n.Last)
}

// gotoStat compiles "goto name" (official gotostat, lparser.c:1417-1437):
// a forward jump (no visible label yet) records a pending goto entry over
// a fresh JMP, resolved when createlabel declares the label; a backward
// jump patches immediately — and when it leaves the scope of a variable
// (nvarstack above the label's register level) it emits CLOSE at that
// level first. The pending entry's line: the official captures the NAME
// token's line; the AST carries the GOTO token's line, which differs only
// for a goto split across lines — and both compiler consumers of the line
// (jumpScopeError, undefGoto) are backstops the semantic analysis reports
// first, with the NAME-token line (ADR-0011).
func (c *Compiler) gotoStat(fs *FuncState, n *ast.GotoStmt) {
	lb := c.findLabel(n.Name)
	if lb == nil {
		// forward jump: resolved when the label is declared
		c.newGotoEntry(n.Name, n.Pos.Line, c.jump(fs))
		return
	}
	// backward jump: resolved here
	lblevel := fs.regLevel(lb.Nactvar) // label level
	if fs.nvarStack() > lblevel {      // leaving the scope of a variable?
		c.codeABC(fs, bytecode.OpClose, lblevel, 0, 0)
	}
	c.patchList(fs, c.jump(fs), lb.Pc)
}
