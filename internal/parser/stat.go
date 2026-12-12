package parser

import (
	"golua54/internal/ast"
	"golua54/internal/token"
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
func Parse(src TokenSource) (*ast.Block, error) {
	p := &Parser{
		src:   src,
		depth: 1,
		funcs: []funcState{{varParam: true}},
	}
	p.next() // prime: read the first token (official luaX_next in mainfunc)
	blk := p.statList(ast.Pos{})
	p.check(token.EOS)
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
	return p.statList(fallback)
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
	p.checkMatch(token.End, token.Do, pos.Line)
	return &ast.DoStmt{Pos: pos, Body: body}
}

// whileStat -> WHILE cond DO block END. The condition is read BEFORE
// 'do' is consumed (official whilestat).
func (p *Parser) whileStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip WHILE
	cond := p.expr()
	p.checkNext(token.Do)
	body := p.block(pos)
	p.checkMatch(token.End, token.While, pos.Line)
	return &ast.WhileStmt{Pos: pos, Cond: cond, Body: body}
}

// repeatStat -> REPEAT block UNTIL cond. The condition is parsed after
// 'until' (official repeatstat); scoping it inside the body's local
// scope is a semantic concern (PAR-006).
func (p *Parser) repeatStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip REPEAT
	body := p.block(pos)
	p.checkMatch(token.Until, token.Repeat, pos.Line)
	cond := p.expr()
	return &ast.RepeatStmt{Pos: pos, Body: body, Cond: cond}
}

// forStat -> FOR (fornum | forlist) END.
func (p *Parser) forStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next() // skip FOR
	name, _ := p.strCheckname()
	switch p.tok.Kind {
	case token.Assign:
		return p.forNum(pos, name)
	case token.Comma, token.In:
		return p.forList(pos, name)
	default:
		p.syntaxError("'=' or 'in' expected")
		return nil
	}
}

// forNum -> '=' exp ',' exp [',' exp] DO block END (official fornum).
// A missing step stays nil: later passes resolve the default of 1 (see
// ast.ForNumStmt).
func (p *Parser) forNum(pos ast.Pos, name string) ast.Stmt {
	p.checkNext(token.Assign)
	start := p.expr()
	p.checkNext(token.Comma)
	limit := p.expr()
	var step ast.Expr
	if p.testNext(token.Comma) {
		step = p.expr()
	}
	p.checkNext(token.Do)
	body := p.block(pos)
	p.checkMatch(token.End, token.For, pos.Line)
	return &ast.ForNumStmt{Pos: pos, Var: name, Start: start, Limit: limit, Step: step, Body: body}
}

// forList -> {',' NAME} IN explist DO block END (official forlist).
func (p *Parser) forList(pos ast.Pos, firstName string) ast.Stmt {
	names := []string{firstName}
	for p.testNext(token.Comma) {
		n, _ := p.strCheckname()
		names = append(names, n)
	}
	p.checkNext(token.In)
	exprs := p.explist()
	p.checkNext(token.Do)
	body := p.block(pos)
	p.checkMatch(token.End, token.For, pos.Line)
	return &ast.ForInStmt{Pos: pos, Names: names, Explist: exprs, Body: body}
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
	p.checkNext(token.Then)
	then := p.block(pos)
	node := &ast.IfStmt{Pos: pos, Cond: cond, Then: then}
	if p.err == nil && p.tok.Kind == token.Elseif {
		node.ElseIf = p.elseIfChain()
	}
	if p.testNext(token.Else) {
		node.Else = p.block(pos)
	}
	p.checkMatch(token.End, token.If, pos.Line)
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
	p.checkNext(token.Then)
	then := p.block(pos)
	node := &ast.IfStmt{Pos: pos, Cond: cond, Then: then}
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
	fe := p.funcBody(funcPos, p.tok.Pos.Line)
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
		attr := p.localAttr()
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
	if p.testNext(token.Assign) {
		values = p.explist()
	}
	return &ast.LocalAssignStmt{Pos: pos, Vars: vars, Values: values}
}

// localAttr -> ['<' NAME '>']  (official getlocalattribute).
func (p *Parser) localAttr() ast.Attr {
	if p.err != nil {
		return ast.AttrNone
	}
	if !p.testNext(token.Less) {
		return ast.AttrNone
	}
	name, _ := p.strCheckname()
	p.checkNext(token.Greater)
	switch name {
	case "const":
		return ast.AttrConst
	case "close":
		return ast.AttrClose
	default:
		p.semError("unknown attribute '" + name + "'")
		return ast.AttrNone
	}
}

// funcStat -> FUNCTION funcname body (official funcstat). The official
// body() call passes where = the FUNCTION keyword's line (the statement
// line). check_readonly on the target is semantic analysis (PAR-006).
func (p *Parser) funcStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // FUNCTION
	p.next()
	target, method := p.funcName()
	fe := p.funcBody(pos, pos.Line)
	return &ast.FuncStmt{Pos: pos, Target: target, Method: method, Func: fe}
}

// funcName -> NAME {'.' NAME} [':' NAME]  (official funcname).
// Returns the target expression and whether it is a method. Both '.'
// and ':' produce SelectorExpr; Method records the ':' form (the
// implicit self parameter is a semantic/compiler concern — see
// ast.FuncStmt).
func (p *Parser) funcName() (ast.Expr, bool) {
	if p.err != nil {
		return nil, false
	}
	v := p.singleVar()
	for p.err == nil && p.tok.Kind == token.Dot {
		pos := ast.Pos(p.tok.Pos)
		p.next()
		name, _ := p.strCheckname()
		v = &ast.SelectorExpr{Pos: pos, X: v, Sel: name}
	}
	method := false
	if p.err == nil && p.tok.Kind == token.Colon {
		method = true
		pos := ast.Pos(p.tok.Pos)
		p.next()
		name, _ := p.strCheckname()
		v = &ast.SelectorExpr{Pos: pos, X: v, Sel: name}
	}
	return v, method
}

// labelStat -> '::' NAME '::' (official labelstat; statement dispatches
// on the opening '::').
//
// The official labelstat greedily skips following ';' and '::' no-op
// statements, then runs checkrepeated/createlabel. The skips are
// AST-observationally equivalent (those statements land in Stats in
// source order either way — for 199+ consecutive label statements the
// official greedy recursion would add depth, a documented edge
// deviation), and the label checks belong to semantic analysis
// (PAR-006).
func (p *Parser) labelStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos) // opening '::'
	p.next()
	name, _ := p.strCheckname()
	p.checkNext(token.DColon) // closing '::'
	return &ast.LabelStmt{Pos: pos, Name: name}
}

// breakStat -> BREAK (official breakstat; label resolution is PAR-006).
func (p *Parser) breakStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next()
	return &ast.BreakStmt{Pos: pos}
}

// gotoStat -> GOTO NAME (official gotostat; forward/backward jump
// resolution is PAR-006).
func (p *Parser) gotoStat() ast.Stmt {
	pos := ast.Pos(p.tok.Pos)
	p.next()
	name, _ := p.strCheckname()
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
	if !p.blockFollow(true) && p.tok.Kind != token.Semicolon {
		values = p.explist()
	}
	p.testNext(token.Semicolon) // optional trailing ';'
	return &ast.ReturnStmt{Pos: pos, Values: values}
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
		targets, values := p.restAssign(e)
		if p.err != nil {
			return nil
		}
		return &ast.AssignStmt{Pos: pos, Targets: targets, Values: values}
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
func (p *Parser) restAssign(first ast.Expr) ([]ast.Expr, []ast.Expr) {
	if p.err != nil {
		return nil, nil
	}
	if !isLvalue(first) {
		p.syntaxError("syntax error")
		return nil, nil
	}
	if p.testNext(token.Comma) {
		next := p.suffixedExpr()
		if p.err != nil {
			return nil, nil
		}
		// official: check_conflict (compiler); enterlevel around the
		// recursion; the recursive call re-checks its own target.
		p.enterLevel()
		targets, values := p.restAssign(next)
		p.leaveLevel()
		if p.err != nil {
			return nil, nil
		}
		return append([]ast.Expr{first}, targets...), values
	}
	p.checkNext(token.Assign)
	values := p.explist()
	return []ast.Expr{first}, values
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
