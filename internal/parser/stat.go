package parser

import (
	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/semantic"
	"github.com/huism/golua54/internal/token"
)

// Parse parses a complete Lua chunk from src and returns its AST.
//
// The recursion depth starts at 1, matching the official CLI: lua.c and
// luac.c wrap the whole compilation in lua_pcall(pmain), so the
// interpreter C-call counter (which the parser's enterlevel shares) is
// already 1 when parsing begins. An embedder that calls the load API
// directly would officially start at 0 — a one-level deviation,
// documented in docs/KNOWN_ISSUES.md.
//
// The main chunk is always a vararg function (official mainfunc:
// setvararg(fs, 0)), so '...' is valid at the top level.
func Parse(src TokenSource) (*ast.Block, error) { return ParseWithDepth(src, 0) }

// ParseWithDepth parses a chunk with a configured recursion ceiling
// (SEC-002, Limits.MaxParseDepth): maxDepth <= 0 selects the official
// DefaultMaxDepth (and its "C stack overflow" message); a limit equal to
// DefaultMaxDepth keeps the official wording; any other configured limit
// reports the registered "parse depth budget exhausted" when it fires —
// the official depth is a compile-time constant, so a configured ceiling
// is a golua54 extension (registered in docs/compatibility/security.md).
func ParseWithDepth(src TokenSource, maxDepth int) (*ast.Block, error) {
	if maxDepth < 0 {
		maxDepth = 0
	}
	p := &Parser{
		src:        src,
		depth:      1,
		depthLimit: maxDepth,
		funcs:      []funcState{{varParam: true}},
		// Official ls->lastline starts at its initialization value
		// (llex.c:176) — an empty chunk's final RETURN carries line 1.
		lastLine: 1,
	}
	// The semantic analyzer reports the first Diagnostic through this sink,
	// stored as the parser's sticky error (ADR-0011). A semantic error thus
	// stops parsing exactly like a syntax error.
	p.analyzer = semantic.NewAnalyzer(func(d semantic.Diagnostic) {
		p.setErr(&Error{Msg: d.Msg, Near: d.Near, Line: d.Line, Col: d.Col})
	})
	// The main chunk is a function (official mainfunc: open_func with
	// linedefined 0 → "main function" in limit messages) and always
	// vararg, wrapped in its outermost scope block.
	p.analyzer.PushFunc(0)
	p.analyzer.EnterBlock(false)

	p.next() // prime: read the first token (official luaX_next in mainfunc)
	blk := p.statList(ast.Pos{})
	p.check(token.EOS)
	// close_func: leave the outermost block (reports unresolved gotos),
	// then pop the function state.
	p.analyzer.LeaveBlock(p.spos())
	p.analyzer.PopFunc()

	if p.err != nil {
		return nil, p.err
	}
	return blk, nil
}

// block -> statlist (official block). The fallback position is used for
// an empty block (ast.Block: Pos = first statement, or the enclosing
// construct when there is none).
func (p *Parser) block(fallback ast.Pos) *ast.Block {
	if p.err != nil {
		return nil
	}
	// official block(): enterblock(0), statlist, leaveblock(0) — a scope
	// block for the statements inside.
	p.analyzer.EnterBlock(false)
	blk := p.statList(fallback)
	p.analyzer.LeaveBlock(p.spos())
	return blk
}

// statList -> { stat [';'] }  (official statlist).
//
// 'return' ends the list: after parsing it the loop returns, so any
// following statement surfaces as the caller's expected-token error
// (official statlist has no explicit "return must be last" message;
// verified: "return 1 print(2)" reports "<eof> expected near 'print'"
// at the top level, or the enclosing construct's expected token).
//
// The returned block's Pos is its first statement's Pos, or the
// fallback when the block is empty.
func (p *Parser) statList(fallback ast.Pos) *ast.Block {
	blk := &ast.Block{Pos: fallback, Stats: []ast.Stmt{}}
	// The official ls->lastline at block end (the line of the last
	// consumed token) rides out on every exit path — the main chunk's
	// final RETURN is stamped with it (ast.Block.LastLine).
	defer func() { blk.LastLine = p.lastLine }()
	for !p.blockFollow(true) {
		// The token at dispatch start IS the statement's Pos (every
		// statement node records its introducing token — see the Pos
		// conventions in ast.go), so capturing it here yields the first
		// statement's position without a Stmt.Pos accessor. Empty
		// statements (';') produce no node and do not consume the slot.
		startPos := ast.Pos(p.tok.Pos)
		if p.tok.Kind == token.Return {
			if st := p.statement(); st != nil {
				if len(blk.Stats) == 0 {
					blk.Pos = startPos
				}
				blk.Stats = append(blk.Stats, st)
			}
			return blk // 'return' must be last statement
		}
		if st := p.statement(); st != nil {
			if len(blk.Stats) == 0 {
				blk.Pos = startPos
			}
			blk.Stats = append(blk.Stats, st)
		}
		// Drain the labels consumed by labelStat's official greedy skip
		// (nested '::label::' no-ops). They were prepended (the recursion
		// completes innermost-first), so appending in queue order puts
		// them back in source order for the compiler. Empty for every
		// other statement.
		if len(p.pendingLabels) > 0 {
			blk.Stats = append(blk.Stats, p.pendingLabels...)
			p.pendingLabels = nil
		}
		if p.err != nil {
			return blk
		}
	}
	return blk
}

// blockFollow reports whether the current token ends a statement list
// (official block_follow). withUntil is true for ordinary blocks (the
// UNTIL of a repeat terminates the body's list) and false where UNTIL
// must not terminate (official labelstat/test_then_block use 0).
func (p *Parser) blockFollow(withUntil bool) bool {
	switch p.tok.Kind {
	case token.Else, token.Elseif, token.End, token.EOS:
		return true
	case token.Until:
		return withUntil
	}
	return false
}

// statement parses one statement (official statement). The enterlevel
// brackets the whole dispatch, matching official lparser.c; sequential
// statements balance through leavelevel, so depth grows only through
// nesting (verified: ';'×500 never overflows).
func (p *Parser) statement() ast.Stmt {
	if p.err != nil {
		return nil
	}
	p.enterLevel()
	defer p.leaveLevel()
	switch p.tok.Kind {
	case token.Semicolon: // empty statement: no AST node (official emits none)
		p.next()
		return nil
	case token.If:
		return p.ifStat()
	case token.While:
		return p.whileStat()
	case token.Do:
		return p.doStat()
	case token.For:
		return p.forStat()
	case token.Repeat:
		return p.repeatStat()
	case token.Function:
		return p.funcStat()
	case token.Local:
		return p.localStat()
	case token.DColon:
		return p.labelStat()
	case token.Return:
		return p.retStat()
	case token.Break:
		return p.breakStat()
	case token.Goto:
		return p.gotoStat()
	default:
		return p.exprStat()
	}
}

// doStat -> DO block END.
func (p *Parser) doStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip DO
	body := p.block(pos)
	// Official do-stat's check_match(TK_END) consumes 'end', advancing
	// ls->lastline to it for the next emission (an enclosing loop's back
	// jump attributes to it — probe G). Capture before checkMatch.
	endLine := p.tok.Pos.Line
	p.checkMatch(token.End, token.Do, pos.Line)
	return &ast.DoStmt{Pos: pos, Body: body, EndLine: endLine}
}

// whileStat -> WHILE cond DO block END. The condition is read BEFORE
// 'do' is consumed (official whilestat).
func (p *Parser) whileStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip WHILE
	// official whilestat: cond is read BEFORE enterblock(1); the loop block
	// then wraps DO + block(). 'break' resolves at the loop's LeaveBlock.
	cond := p.expr()
	p.analyzer.EnterBlock(true)
	p.checkNext(token.Do)
	body := p.block(pos) // scope block for the body
	// Official whilestat: check_match(TK_END) consumes 'end' — advancing
	// ls->lastline to its line — BEFORE leaveblock, so a loop-scope CLOSE
	// leaveblock may emit is stamped with the 'end' line (WhileStmt.EndLine).
	endLine := p.tok.Pos.Line
	p.checkMatch(token.End, token.While, pos.Line)
	p.analyzer.LeaveBlock(p.spos())
	return &ast.WhileStmt{Pos: pos, Cond: cond, Body: body, EndLine: endLine}
}

// repeatStat -> REPEAT block UNTIL cond (official repeatstat). The official
// enters the loop block (isloop) and a scope block BEFORE skipping 'repeat',
// calls statlist directly (no extra block), reads the until-condition INSIDE
// the scope block (so body locals are visible there), then leaves the scope
// block and the loop block.
func (p *Parser) repeatStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.analyzer.EnterBlock(true)  // bl1: loop block ('break' resolves here)
	p.analyzer.EnterBlock(false) // bl2: scope block for body declarations
	p.next()                     // skip REPEAT
	body := p.statList(pos)      // official statlist, not block()
	p.checkMatch(token.Until, token.Repeat, pos.Line)
	cond := p.expr()                // inside bl2: body locals visible in the condition
	p.analyzer.LeaveBlock(p.spos()) // finish bl2 (scope)
	p.analyzer.LeaveBlock(p.spos()) // finish bl1 (loop)
	return &ast.RepeatStmt{Pos: pos, Body: body, Cond: cond}
}

// forStat -> FOR (fornum | forlist) END (official forstat). The official
// enters the loop block (isloop) BEFORE skipping 'for', dispatches to
// fornum/forlist, then check_match(END) and leaveblock — the loop scope
// ('break' jumps to this point). check_match and the loop LeaveBlock live
// here, not in fornum/forlist.
func (p *Parser) forStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.analyzer.EnterBlock(true) // loop scope for 'break' and control variables
	p.next()                    // skip FOR
	name, _ := p.strCheckname()
	var st ast.Stmt
	switch p.tok.Kind {
	case token.Assign:
		st = p.forNum(pos, name)
	case token.Comma, token.In:
		st = p.forList(pos, name)
	default:
		p.syntaxError("'=' or 'in' expected")
	}
	p.checkMatch(token.End, token.For, pos.Line)
	p.analyzer.LeaveBlock(p.spos()) // loop scope: 'break' resolves here
	return st
}

// forNum -> '=' exp ',' exp [',' exp] DO block END (official fornum).
// A missing step stays nil: later passes resolve the default of 1 (see
// ast.ForNumStmt).
//
// Official fornum (lparser.c:1570-1590) declares three hidden
// "(for state)" locals plus the visible control variable BEFORE the '='
// check (1574-1577), so the MAXVARS check fires with '=' current; the
// declarations become visible only via adjustlocalvars in forbody
// (1588-1589), so the control variable is NOT resolvable in the bound
// expressions. The analyzer mirrors that two-phase split (PRJ-017):
// DeclareForHead counts all four at the official point, ActivateForVar
// makes the control variable visible after the bounds.
func (p *Parser) forNum(pos ast.Pos, name string) ast.Stmt {
	// Hidden x3 + the control variable, declared with '=' current
	// (official lparser.c:1574-1578: the new_localvar* calls all precede
	// checknext('=')).
	p.analyzer.DeclareForHead(4, p.spos(), p.tok.Near())
	p.checkNext(token.Assign)
	start := p.expr()
	p.checkNext(token.Comma)
	limit := p.expr()
	var step ast.Expr
	if p.testNext(token.Comma) {
		step = p.expr()
	}
	// Official adjustlocalvars(ls, 3) + forbody's adjustlocalvars(ls, 1)
	// (lparser.c:1588-1589): the control variable becomes body-visible
	// here, after the bounds.
	p.analyzer.ActivateForVar(name, semantic.KindReg)
	// Official fornum hands 'do' to forbody, which consumes it right before
	// emitting FORPREP — prep is stamped with the 'do' line (ForNumStmt.DoLine).
	doLine := p.tok.Pos.Line
	p.checkNext(token.Do)
	body := p.block(pos)
	// Official forstat consumes 'end' (check_match) before leaveblock — a
	// loop-scope CLOSE is stamped with that line (ForNumStmt.EndLine).
	endLine := p.tok.Pos.Line
	return &ast.ForNumStmt{Pos: pos, Var: name, Start: start, Limit: limit, Step: step, Body: body,
		DoLine: doLine, EndLine: endLine}
}

// forList -> {',' NAME} IN explist DO block END (official forlist).
//
// Official forlist (lparser.c:1593-1617) declares four hidden
// "(for state)" locals plus the index name and each extra name BEFORE the
// 'in' check (1601-1611), each declaration's MAXVARS check firing with
// the token after the preceding name current; the declarations become
// visible only via adjustlocalvars in forbody (1614-1617), so the control
// variables are NOT resolvable in the iterator expressions. The analyzer
// mirrors that two-phase split (PRJ-017): DeclareForHead counts the
// registers and names at the official declaration points, ActivateForVar
// makes them body-visible after the explist.
func (p *Parser) forList(pos ast.Pos, firstName string) ast.Stmt {
	// Hidden x4 + the index name, declared with the token AFTER firstName
	// current (official lparser.c:1601-1606: the four new_localvarliteral
	// calls plus the index name, all before the ','/'in' lookahead).
	p.analyzer.DeclareForHead(5, p.spos(), p.tok.Near())
	names := []string{firstName}
	for p.testNext(token.Comma) {
		n, _ := p.strCheckname()
		// Official 1607-1610: each extra name is declared while the token
		// AFTER it is current (',' for the next name, 'in' for the last).
		p.analyzer.DeclareForHead(1, p.spos(), p.tok.Near())
		names = append(names, n)
	}
	p.checkNext(token.In)
	// Official forlist (lparser.c:1611-1612): `line = ls->linenumber` right
	// after consuming 'in' — the line the lexer reached reading the NEXT
	// token, i.e. the first token of the iterator expression list (the head
	// may span lines; 'for' and the explist need not share one). forbody
	// attributes TFORCALL/TFORLOOP to it (luaK_fixline). EndLineOrStart is
	// the CLI-003 caliber: the lexing-COMPLETION line — a multi-line first
	// token (e.g. a long string) carries its end line (review F2, 2026-12-20;
	// official probe /tmp/fl.lua: TFORCALL/TFORLOOP stamped [2], golua54 [1]).
	explistLine := p.tok.EndLineOrStart()
	exprs, seps := p.explist()
	// Official adjustlocalvars(ls, 4) + forbody's per-name activation
	// (lparser.c:1614-1617): the control variables become body-visible
	// here, after the explist.
	for _, n := range names {
		p.analyzer.ActivateForVar(n, semantic.KindReg)
	}
	// Official forlist hands 'do' to forbody, which consumes it right before
	// emitting TFORPREP — prep is stamped with the 'do' line (ForInStmt.DoLine).
	doLine := p.tok.Pos.Line
	p.checkNext(token.Do)
	body := p.block(pos)
	// Official forstat consumes 'end' (check_match) before leaveblock — a
	// loop-scope CLOSE is stamped with that line (ForInStmt.EndLine).
	endLine := p.tok.Pos.Line
	return &ast.ForInStmt{Pos: pos, Names: names, Explist: exprs, Body: body, ExplistLine: explistLine,
		SepLines: seps, DoLine: doLine, EndLine: endLine}
}

// ifStat -> IF cond THEN block {ELSEIF cond THEN block} [ELSE block] END.
//
// AST shape (see ast.IfStmt): the OUTERMOST node carries Else; each
// ELSEIF becomes a nested IfStmt in the ElseIf field. The official
// "if x then break" jump-threading special case (test_then_block) is a
// compiler optimization only — at the AST level it is an ordinary IfStmt
// whose Then block holds a BreakStmt.
func (p *Parser) ifStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip IF
	return p.ifBody(pos)
}

// ifBody parses "cond THEN block {ELSEIF ...} [ELSE block] END" after
// the IF/ELSEIF keyword has been consumed.
func (p *Parser) ifBody(pos ast.Pos) ast.Stmt {
	cond := p.expr()
	// Official lastline at the condition-test jump: checknext(TK_THEN)
	// consumes the THEN token, so ls->lastline is its line when
	// test_then_block emits goiftrue/goiffalse (lparser.c:1639-1674 +
	// lcode.c:389; probe db.lua:124 — TEST/JMP carry the 'then' line).
	thenLine := p.tok.Pos.Line
	p.checkNext(token.Then)
	then := p.block(pos)
	node := &ast.IfStmt{Pos: pos, Cond: cond, Then: then, ThenLine: thenLine}
	if p.err == nil && p.tok.Kind == token.Elseif {
		node.ElseIf = p.elseIfChain()
	}
	if p.testNext(token.Else) {
		node.Else = p.block(pos)
	}
	// Official ifstat's check_match(TK_END) consumes 'end', advancing
	// ls->lastline to it; an enclosing loop's back jump or a following
	// lastline-riding emission attributes to that line (probe F). Capture
	// it before checkMatch consumes the token (same pattern as while/for).
	endLine := p.tok.Pos.Line
	p.checkMatch(token.End, token.If, pos.Line)
	node.EndLine = endLine
	return node
}

// elseIfChain parses the ELSEIF branches following the first branch.
// The chain's nodes never carry Else — a trailing ELSE belongs to the
// outermost node, handled by the caller (official ifstat: while ELSEIF
// test_then_block; then testnext(ELSE) block).
func (p *Parser) elseIfChain() *ast.IfStmt {
	if p.err != nil {
		return nil
	}
	pos := ast.Pos(p.tok.Pos) // ELSEIF
	p.next()
	cond := p.expr()
	thenLine := p.tok.Pos.Line // the branch's own THEN token (ifBody)
	p.checkNext(token.Then)
	then := p.block(pos)
	node := &ast.IfStmt{Pos: pos, Cond: cond, Then: then, ThenLine: thenLine}
	if p.err == nil && p.tok.Kind == token.Elseif {
		node.ElseIf = p.elseIfChain()
	}
	return node
}

// localStat handles "local": either "local function Name body" or
// "local Name ATTR {',' NAME ATTR} ['=' explist]" (official statement
// TK_LOCAL case).
func (p *Parser) localStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // LOCAL
	p.next()
	funcPos := ast.Pos(p.tok.Pos) // position of FUNCTION, if present
	if p.testNext(token.Function) {
		return p.localFunc(pos, funcPos)
	}
	return p.localAssign(pos)
}

// localFunc -> FUNCTION Name body (official localfunc). The official
// body() call passes where = the line of the token AFTER the name —
// only the complex check_match form depends on it.
func (p *Parser) localFunc(localPos, funcPos ast.Pos) ast.Stmt {
	name, _ := p.strCheckname()
	// official localfunc: new_localvar(name) BEFORE body() — the name is in
	// scope inside the body, so recursive references resolve to it. The
	// MAXVARS check fires with the token after the name current.
	p.analyzer.DeclareLocal(name, semantic.KindReg, p.spos(), p.tok.Near())
	fe := p.funcBody(funcPos, p.tok.Pos.Line, false)
	return &ast.LocalFuncStmt{Pos: localPos, Name: name, Func: fe}
}

// localAssign -> NAME ATTR {',' NAME ATTR} ['=' explist] (official
// localstat). Attribute ENFORCEMENT (const assignment, close restrictions)
// is semantic analysis (PAR-006); the parser only rejects a second
// <close> in one list (official luaK_semerror — no "near" token).
func (p *Parser) localAssign(pos ast.Pos) ast.Stmt {
	var vars []ast.LocalVar
	toclose := false
	for {
		if p.err != nil {
			return nil
		}
		vpos := ast.Pos(p.tok.Pos)
		name, _ := p.strCheckname()
		posAfter := p.spos()      // token after the name: MAXVARS check position
		nearAfter := p.tok.Near() // and its rendered "near X" fragment
		attr, unknown := p.localAttr()
		// official localstat: new_localvar (MAXVARS) BEFORE getlocalattribute.
		p.analyzer.DeclareLocal(name, attrKind(attr), posAfter, nearAfter)
		if unknown != "" {
			p.semError("unknown attribute '" + unknown + "'")
		}
		if attr == ast.AttrClose {
			if toclose {
				p.semError("multiple to-be-closed variables in local list")
				return nil
			}
			toclose = true
		}
		vars = append(vars, ast.LocalVar{Pos: vpos, Name: name, Attr: attr})
		if !p.testNext(token.Comma) {
			break
		}
	}
	var values []ast.Expr
	var seps []int
	eqLine := 0
	if p.testNext(token.Assign) {
		// Official localstat's testnext('=') advances lastline to the '='
		// line before the explist runs — a value constructor's NEWTABLE
		// entry carries that line (ast.LocalAssignStmt.EqLine; probe H9
		// family).
		eqLine = p.lastLine
		values, seps = p.explist()
	}
	return &ast.LocalAssignStmt{Pos: pos, Vars: vars, Values: values, EqLine: eqLine, SepLines: seps}
}

// localAttr -> ['<' NAME '>']  (official getlocalattribute). It does NOT
// raise the unknown-attribute error itself: it returns the attribute and,
// when the name is unrecognized, that name, so the caller can order the
// error AFTER the MAXVARS check (official localstat runs new_localvar —
// which enforces MAXVARS — before getlocalattribute).
func (p *Parser) localAttr() (ast.Attr, string) {
	if p.err != nil {
		return ast.AttrNone, ""
	}
	if !p.testNext(token.Less) {
		return ast.AttrNone, ""
	}
	name, _ := p.strCheckname()
	p.checkNext(token.Greater)
	switch name {
	case "const":
		return ast.AttrConst, ""
	case "close":
		return ast.AttrClose, ""
	default:
		return ast.AttrNone, name
	}
}

// attrKind maps a parsed local attribute to its analyzer VarKind.
func attrKind(attr ast.Attr) semantic.VarKind {
	switch attr {
	case ast.AttrConst:
		return semantic.KindConst
	case ast.AttrClose:
		return semantic.KindClose
	default:
		return semantic.KindReg
	}
}

// funcStat -> FUNCTION funcname body (official funcstat). The official
// body() call passes where = the FUNCTION keyword's line (the statement
// line). check_readonly on the target is semantic analysis (PAR-006).
func (p *Parser) funcStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // FUNCTION
	p.next()
	target, method := p.funcName()
	fe := p.funcBody(pos, pos.Line, method)
	// official funcstat: check_readonly AFTER the body (the current token
	// is then the one after 'end'). Only a bare-name target can be
	// read-only; an indexed/selected target (function a.b()) is never.
	p.analyzer.CheckAssignTarget(target, p.spos())
	return &ast.FuncStmt{Pos: pos, Target: target, Method: method, Func: fe}
}

// funcName -> NAME {'.' NAME} [':' NAME]  (official funcname).
// Returns the target expression and whether it is a method. Both '.'
// and ':' produce SelectorExpr; Method records the ':' form (the
// implicit self parameter is a semantic/compiler concern — see
// ast.FuncStmt).
//
// Official funcname runs the SAME fieldsel per '.'/':' (lparser.c
// funcname), whose codename advances lastline to the NAME line — the
// SelectorExpr records it (EndLine), so the compiler's c.line after the
// funcname equals the official lastline (the body's VARARGPREP and the
// CLOSURE chain inherit from it).
func (p *Parser) funcName() (ast.Expr, bool) {
	if p.err != nil {
		return nil, false
	}
	v := p.singleVar()
	for p.err == nil && p.tok.Kind == token.Dot {
		pos := ast.Pos(p.tok.Pos)
		p.next()
		name, _ := p.strCheckname()
		v = &ast.SelectorExpr{Pos: pos, X: v, Sel: name, EndLine: p.lastLine}
	}
	method := false
	if p.err == nil && p.tok.Kind == token.Colon {
		method = true
		pos := ast.Pos(p.tok.Pos)
		p.next()
		name, _ := p.strCheckname()
		v = &ast.SelectorExpr{Pos: pos, X: v, Sel: name, EndLine: p.lastLine}
	}
	return v, method
}

// labelStat -> '::' NAME '::' (official labelstat; statement dispatches
// on the opening '::').
//
// The official labelstat (lparser.c:1459-1467) greedily skips the
// following ';' and '::' no-op statements — `while (t==';' ||
// t==TK_DBCOLON) statement(ls)` — before checkrepeated + createlabel.
// The skip is observable in two ways:
//   - block_follow (the 'last' arg) must see the real block terminator:
//     a label followed by no-ops then 'end'/'else' IS end-of-block, so
//     a goto may jump over locals declared before it (goto.lua:72-77,
//     :89-95 — golua rejected those valid jumps when 'last' was read at
//     the ';' or a nested '::' token instead of the terminator).
//   - the skip recurses through statement() (enterlevel, lparser.c:
//     1848), so N consecutive labels deepen the parse exactly like the
//     official C-call counter (LUAI_MAXCCALLS=200).
//
// golua routes the skip through statement() as the official does. A
// skipped nested '::label::' runs its own labelStat (DefineLabel
// innermost-first, matching the official createlabel order); its node
// is queued on pendingLabels (prepended) so statList drains it into
// Stats in source order for the compiler (ADR-0011). ';' yields no node.
// The label checks themselves belong to semantic analysis (PAR-006).
func (p *Parser) labelStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // opening '::'
	p.next()                  // skip opening '::' → current = NAME
	name, _ := p.strCheckname()
	p.checkNext(token.DColon) // skip closing '::' → current = token after label
	// Official greedy skip of following ';'/::' no-op statements
	// (lparser.c:1462-1465), routed through statement() so the recursion
	// and enterlevel depth match the official. ';' -> statement()
	// consumes it and yields no node; '::label::' -> statement()
	// dispatches to a nested labelStat (DefineLabel innermost-first),
	// whose node is prepended to pendingLabels for statList to drain.
	// block_follow below then sees the real terminator.
	for p.err == nil && (p.tok.Kind == token.Semicolon || p.tok.Kind == token.DColon) {
		if nested := p.statement(); nested != nil {
			p.pendingLabels = append([]ast.Stmt{nested}, p.pendingLabels...)
		}
	}
	// 'last' = block_follow(0): whether the label ends its block, which
	// sets the label's nactvar for the goto-scope check. The AST node
	// carries the same value so the compiler's createlabel records the
	// identical nactvar (CMP-007).
	last := p.blockFollow(false)
	p.analyzer.DefineLabel(name, pos.Line, p.spos(), last)
	return &ast.LabelStmt{Pos: pos, Name: name, Last: last}
}

// breakStat -> BREAK (official breakstat; label resolution is PAR-006).
func (p *Parser) breakStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next()
	// official breakstat: line = the BREAK token's line; resolves to the
	// enclosing loop's "break" label (or "break outside loop" if none).
	p.analyzer.AddBreak(pos.Line)
	return &ast.BreakStmt{Pos: pos}
}

// gotoStat -> GOTO NAME (official gotostat; forward/backward jump
// resolution is PAR-006).
func (p *Parser) gotoStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // GOTO (statement Pos)
	p.next()                  // skip GOTO → current = NAME
	// official gotostat captures line = the NAME token's line (statement
	// skipped 'goto' before gotostat runs).
	nameLine := p.tok.Pos.Line
	name, _ := p.strCheckname()
	p.analyzer.AddGoto(name, nameLine)
	return &ast.GotoStmt{Pos: pos, Name: name}
}

// retStat -> RETURN [explist] [';']  (official retstat; statement
// dispatch consumes nothing here — the RETURN token is current).
// Tail-call detection (official SET_OPCODE OP_TAILCALL) is a compiler
// concern.
func (p *Parser) retStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // RETURN
	p.next()
	var values []ast.Expr
	var seps []int
	if !p.blockFollow(true) && p.tok.Kind != token.Semicolon {
		values, seps = p.explist()
	}
	// Official retstat runs luaK_ret BEFORE testnext(';') — the RETURN
	// stamp is the last value's end line, not a ';' line (verified:
	// lparser.c retstat). The ';' consumption here is parse-side only.
	p.testNext(token.Semicolon) // optional trailing ';'
	return &ast.ReturnStmt{Pos: pos, Values: values, SepLines: seps}
}

// exprStat -> suffixedexp {',' suffixedexp} '=' explist | call
// (official exprstat).
func (p *Parser) exprStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // leftmost token of the expression statement
	e := p.suffixedExpr()
	if p.err != nil {
		return nil
	}
	if p.tok.Kind == token.Assign || p.tok.Kind == token.Comma {
		tail := p.restAssign(e)
		if p.err != nil {
			return nil
		}
		return &ast.AssignStmt{Pos: pos, Targets: tail.targets, Values: tail.values,
			EqLine: tail.eqLine, SepLines: tail.seps}
	}
	// Bare expression statement: must be a call (official
	// check_condition(v.v.k == VCALL, "syntax error")). Method calls are
	// desugared to calls officially; both node types qualify.
	switch e.(type) {
	case *ast.CallExpr, *ast.MethodCallExpr:
		return &ast.ExprStmt{Pos: pos, X: e}
	default:
		p.syntaxError("syntax error")
		return nil
	}
}

// restAssign parses the tail of an assignment after the first target:
//
//	restAssign -> ',' suffixedexp restAssign | '=' explist
//
// (official restassign). The recursion is STRUCTURALLY preserved
// because its enterlevel sites are part of the observable "C stack
// overflow" thresholds (verified: N comma targets error at N=198).
//
// Each target must be an lvalue (official check_condition(vkisvar,
// "syntax error")): names, field selections and indexing only. A
// parenthesized target is rejected because official luaK_dischargevars
// turns the parenthesized value into a non-variable ("(a) = 2" is a
// syntax error — verified). check_readonly on targets is semantic
// analysis (PAR-006); check_conflict is a compiler concern.
// assignTail carries the result of restAssign: the full target/value
// lists plus the lines the official parser's lastline reached at the
// emission points the compiler needs (ast.AssignStmt.EqLine/SepLines).
type assignTail struct {
	targets []ast.Expr
	values  []ast.Expr
	eqLine  int
	seps    []int
}

func (p *Parser) restAssign(first ast.Expr) assignTail {
	if p.err != nil {
		return assignTail{}
	}
	if !isLvalue(first) {
		p.syntaxError("syntax error")
		return assignTail{}
	}
	// official restassign: check_readonly per target, with the current
	// token (after the target) supplying the error line.
	p.analyzer.CheckAssignTarget(first, p.spos())
	if p.testNext(token.Comma) {
		next := p.suffixedExpr()
		if p.err != nil {
			return assignTail{}
		}
		// official: check_conflict (compiler); enterlevel around the
		// recursion; the recursive call re-checks its own target.
		p.enterLevel()
		tail := p.restAssign(next)
		p.leaveLevel()
		if p.err != nil {
			return assignTail{}
		}
		tail.targets = append([]ast.Expr{first}, tail.targets...)
		return tail
	}
	p.checkNext(token.Assign)
	// official restassign's checknext('=') advances lastline to the '='
	// line before the RHS explist runs — a RHS constructor's NEWTABLE
	// entry carries that line (ast.AssignStmt.EqLine; CLI-003 probe
	// H9/P20).
	eqLine := p.lastLine
	values, seps := p.explist()
	return assignTail{targets: []ast.Expr{first}, values: values, eqLine: eqLine, seps: seps}
}

// isLvalue reports whether e is a valid assignment target (official
// vkisvar: local/upvalue/global variable or indexed field). ParenExpr
// and calls never are (verified: "(a) = 2", "(f()) = 2" and "f() = 1"
// are all syntax errors).
func isLvalue(e ast.Expr) bool {
	switch e.(type) {
	case *ast.NameExpr, *ast.IndexExpr, *ast.SelectorExpr:
		return true
	}
	return false
}
