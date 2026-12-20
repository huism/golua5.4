package parser

import (
	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/semantic"
	"github.com/huism/golua54/internal/token"
)

// binPrio holds the official binding powers (lparser.c 'priority'),
// indexed by ast.BinaryOp. right < left marks the right-associative
// operators ('^' and '..'): the RHS recursion passes 'right', which is
// lower than 'left', so an equal-precedence operator to the right stops
// the recursion and chains to the left instead.
//
// Official enumeration order differs (OPR_ADD, OPR_SUB, OPR_MUL, OPR_MOD,
// OPR_POW, OPR_DIV, OPR_IDIV, ...); values are taken per operator, not
// per index.
var binPrio = [numBinOps]struct{ left, right uint8 }{
	ast.OpAdd:    {10, 10}, // +
	ast.OpSub:    {10, 10}, // -
	ast.OpMul:    {11, 11}, // *
	ast.OpDiv:    {11, 11}, // /
	ast.OpIDiv:   {11, 11}, // //
	ast.OpMod:    {11, 11}, // %
	ast.OpPow:    {14, 13}, // ^  (right associative)
	ast.OpConcat: {9, 8},   // .. (right associative)
	ast.OpShl:    {7, 7},   // <<
	ast.OpShr:    {7, 7},   // >>
	ast.OpBand:   {6, 6},   // &
	ast.OpBor:    {4, 4},   // |
	ast.OpBXor:   {5, 5},   // ~
	ast.OpEq:     {3, 3},   // ==
	ast.OpNe:     {3, 3},   // ~=
	ast.OpLt:     {3, 3},   // <
	ast.OpLe:     {3, 3},   // <=
	ast.OpGt:     {3, 3},   // >
	ast.OpGe:     {3, 3},   // >=
	ast.OpAnd:    {2, 2},   // and (short-circuit; jump threading is a
	ast.OpOr:     {1, 1},   // or  compiler concern)
}

// numBinOps is the number of binary operators (array size for binPrio).
const numBinOps = int(ast.OpOr) + 1

// unaryPriority is the official UNARY_PRIORITY (lparser.c): a unary
// operand binds tighter than every binary operator except '^'.
const unaryPriority = 12

// getUnopr maps a token kind to a unary operator (official getunopr).
func getUnopr(k token.Kind) (ast.UnaryOp, bool) {
	switch k {
	case token.Not:
		return ast.OpNot, true
	case token.Minus:
		return ast.OpMinus, true
	case token.BitXor: // '~' is unary bitwise negation here
		return ast.OpBNot, true
	case token.Hash:
		return ast.OpLen, true
	}
	return ast.OpNot, false
}

// getBinopr maps a token kind to a binary operator (official getbinopr).
func getBinopr(k token.Kind) (ast.BinaryOp, bool) {
	switch k {
	case token.Plus:
		return ast.OpAdd, true
	case token.Minus:
		return ast.OpSub, true
	case token.Star:
		return ast.OpMul, true
	case token.Percent:
		return ast.OpMod, true
	case token.Caret:
		return ast.OpPow, true
	case token.Slash:
		return ast.OpDiv, true
	case token.IDiv:
		return ast.OpIDiv, true
	case token.BitAnd:
		return ast.OpBand, true
	case token.BitOr:
		return ast.OpBor, true
	case token.BitXor:
		return ast.OpBXor, true
	case token.Shl:
		return ast.OpShl, true
	case token.Shr:
		return ast.OpShr, true
	case token.Concat:
		return ast.OpConcat, true
	case token.Eq:
		return ast.OpEq, true
	case token.Ne:
		return ast.OpNe, true
	case token.Less:
		return ast.OpLt, true
	case token.Le:
		return ast.OpLe, true
	case token.Greater:
		return ast.OpGt, true
	case token.Ge:
		return ast.OpGe, true
	case token.And:
		return ast.OpAnd, true
	case token.Or:
		return ast.OpOr, true
	}
	return ast.OpAdd, false
}

// expr -> subExpr with limit 0 (official expr).
func (p *Parser) expr() ast.Expr {
	return p.subExpr(0)
}

// subExpr -> (simpleExpr | unop subExpr) { binop subExpr }, where a
// binary operator is consumed only while its left priority exceeds
// 'limit' (official subexpr). Each call is one enterlevel site — the
// recursion depth is part of the observable "C stack overflow"
// thresholds (verified: not^197 errors, not^196 passes).
//
// The official subexpr also returns the first untreated operator (for
// short-circuit code generation); the AST records and/or as ordinary
// BinaryExpr nodes and the compiler performs the jump threading.
func (p *Parser) subExpr(limit uint8) ast.Expr {
	p.enterLevel()
	defer p.leaveLevel()
	if p.err != nil {
		return nil
	}
	var v ast.Expr
	if uop, ok := getUnopr(p.tok.Kind); ok {
		pos := ast.Pos(p.tok.Pos) // operator token: UnaryExpr.Pos (see ast.go)
		p.next()
		x := p.subExpr(unaryPriority)
		if p.err != nil {
			return nil
		}
		v = &ast.UnaryExpr{Pos: pos, Op: uop, X: x}
	} else {
		v = p.simpleExpr()
	}
	for {
		if p.err != nil {
			return nil
		}
		op, ok := getBinopr(p.tok.Kind)
		if !ok || binPrio[op].left <= limit {
			break
		}
		pos := ast.Pos(p.tok.Pos) // operator token: BinaryExpr.Pos (see ast.go)
		p.next()
		right := p.subExpr(binPrio[op].right)
		if p.err != nil {
			return nil
		}
		v = &ast.BinaryExpr{Pos: pos, Op: op, L: v, R: right}
	}
	return v
}

// simpleExpr -> FLT | INT | STRING | NIL | TRUE | FALSE | ... |
//
//	constructor | FUNCTION body | suffixedexp   (official simpleexp)
func (p *Parser) simpleExpr() ast.Expr {
	if p.err != nil {
		return nil
	}
	switch p.tok.Kind {
	case token.Flt:
		e := &ast.FloatExpr{Pos: ast.Pos(p.tok.Pos), Value: p.tok.Float}
		p.next()
		return e
	case token.Int:
		e := &ast.IntExpr{Pos: ast.Pos(p.tok.Pos), Value: p.tok.Int}
		p.next()
		return e
	case token.String:
		e := &ast.StringExpr{Pos: ast.Pos(p.tok.Pos), Value: p.tok.Str, EndLine: p.tok.EndLine}
		p.next()
		return e
	case token.Nil:
		e := &ast.NilExpr{Pos: ast.Pos(p.tok.Pos)}
		p.next()
		return e
	case token.True:
		e := &ast.BoolExpr{Pos: ast.Pos(p.tok.Pos), Value: true}
		p.next()
		return e
	case token.False:
		e := &ast.BoolExpr{Pos: ast.Pos(p.tok.Pos), Value: false}
		p.next()
		return e
	case token.Dots:
		// official: check_condition(fs->f->is_vararg, ...) — the '...'
		// must belong to the function currently being parsed; the main
		// chunk is always vararg (funcs[0]).
		p.checkCondition(p.curFunc().varParam,
			"cannot use '...' outside a vararg function")
		e := &ast.VarargExpr{Pos: ast.Pos(p.tok.Pos)}
		p.next()
		return e
	case token.LBrace:
		return p.constructor()
	case token.Function:
		funcPos := ast.Pos(p.tok.Pos)
		p.next() // skip FUNCTION
		// official: body(ls, v, 0, ls->linenumber) — 'where' is the line
		// of the token AFTER the 'function' keyword; anonymous functions
		// are never methods.
		return p.funcBody(funcPos, p.tok.Pos.Line, false)
	default:
		return p.suffixedExpr()
	}
}

// primaryExpr -> NAME | '(' expr ')'  (official primaryexp).
func (p *Parser) primaryExpr() ast.Expr {
	if p.err != nil {
		return nil
	}
	switch p.tok.Kind {
	case token.LParen:
		open := ast.Pos(p.tok.Pos)
		line := p.tok.Pos.Line
		p.next()
		e := p.expr()
		p.checkMatch(token.RParen, token.LParen, line)
		// Official primaryexp discharges the inner value AFTER consuming
		// ')' (check_match advances lastline to the ')' line), so a
		// deferred discharge carries that line (CLI-003 probe H10).
		return &ast.ParenExpr{Pos: open, X: e, EndLine: p.lastLine}
	case token.Name:
		return p.singleVar()
	default:
		p.syntaxError("unexpected symbol")
		return nil
	}
}

// suffixedExpr -> primaryExpr { '.' NAME | '[' exp ']' | ':' NAME funcArgs |
//
//	funcArgs }   (official suffixedexp)
//
// Each suffix node's Pos is the position of the token that introduced it
// ('.', '[', ':' or the call's '(' / STRING / '{'); see the Pos
// conventions in ast.go.
func (p *Parser) suffixedExpr() ast.Expr {
	if p.err != nil {
		return nil
	}
	v := p.primaryExpr()
	if p.err != nil {
		return nil
	}
	for {
		switch p.tok.Kind {
		case token.Dot: // fieldsel: '.' NAME
			pos := ast.Pos(p.tok.Pos)
			p.next()
			name, _ := p.strCheckname()
			// Official fieldsel's codename advances lastline past the
			// base (to the NAME line) before luaK_indexed — the deferred
			// field emission carries that line (CLI-003 probe H6/P9).
			v = &ast.SelectorExpr{Pos: pos, X: v, Sel: name, EndLine: p.lastLine}
		case token.LBracket: // '[' exp ']' (official yindex)
			pos := ast.Pos(p.tok.Pos)
			p.next()
			key := p.expr()
			p.checkNext(token.RBracket)
			// Official yindex consumes ']' after fixing the key, so the
			// indexed-form emission carries that line (probe H11/P13).
			v = &ast.IndexExpr{Pos: pos, X: v, Key: key, EndLine: p.lastLine}
		case token.Colon: // ':' NAME funcargs (method call)
			pos := ast.Pos(p.tok.Pos)
			p.next()
			name, _ := p.strCheckname()
			// Official codename advances lastline to the NAME line before
			// luaK_self — SELF stamps there (probe H7). p.tok is now the
			// funcargs opener: official funcargs captures `line =
			// ls->linenumber` at entry — the opener line, NOT the ':'
			// line — for the CALL fixline. A multi-line long-string
			// opener is already lexed, so ls->linenumber is its END line
			// (probe K12).
			nameLine := p.lastLine
			openLine := p.tok.EndLineOrStart()
			args, seps := p.funcArgsList()
			// After funcargs the lastline is the closer line (check_match
			// consumed it) — the trailing lastline for the statement.
			v = &ast.MethodCallExpr{Pos: pos, Obj: v, Name: name, Args: args,
				NameLine: nameLine, OpenLine: openLine, SepLines: seps, EndLine: p.lastLine}
		case token.LParen, token.String, token.LBrace: // funcargs
			pos := ast.Pos(p.tok.Pos)
			// Official funcargs captures `line = ls->linenumber` at entry
			// with the opener current — for the STRING sugar an
			// already-lexed multi-line long string, that is its END line
			// (the CALL fixline; probe K11).
			openLine := p.tok.EndLineOrStart()
			args, seps := p.funcArgsList()
			v = &ast.CallExpr{Pos: pos, Fn: v, Args: args, OpenLine: openLine,
				SepLines: seps, EndLine: p.lastLine}
		default:
			return v
		}
		if p.err != nil {
			return nil
		}
	}
}

// funcArgsList parses the argument forms of a call: '(' [explist] ')',
// a table constructor, or a string literal (official funcargs). The
// sugar forms become single-element argument lists — the AST does not
// record the sugar (see ast.CallExpr docs).
//
// The returned list is nil for the empty-paren form. The separator
// lines follow explist's contract: seps[i] is the line of the ','
// separating args[i] from args[i+1] (len == len(args)-1).
func (p *Parser) funcArgsList() ([]ast.Expr, []int) {
	if p.err != nil {
		return nil, nil
	}
	line := p.tok.Pos.Line // official: check_match uses the '(' line
	switch p.tok.Kind {
	case token.LParen:
		p.next()
		var args []ast.Expr
		var seps []int
		if p.tok.Kind != token.RParen {
			args, seps = p.explist()
		}
		// official: check_match(')', '(', line) sits OUTSIDE the
		// empty/non-empty branch — ')' is consumed in both paths.
		p.checkMatch(token.RParen, token.LParen, line)
		return args, seps
	case token.LBrace:
		e := p.constructor()
		return []ast.Expr{e}, nil
	case token.String:
		e := &ast.StringExpr{Pos: ast.Pos(p.tok.Pos), Value: p.tok.Str, EndLine: p.tok.EndLine}
		p.next() // official comment: must use seminfo before next
		return []ast.Expr{e}, nil
	default:
		// Official raises "function arguments expected" here. The
		// suffixedexp/funcname dispatch only routes '(' / STRING / '{'
		// into funcArgs, so the branch is unreachable — kept for
		// message-parity with the official default case.
		p.syntaxError("function arguments expected")
		return nil, nil
	}
}

// constructor -> '{' [ field { sep field } [sep] ] '}', sep -> ',' | ';'
// (official constructor). The check_match line is the '{' line (official
// reads ls->linenumber before consuming '{').
//
// FieldSeps[i] is the line of the separator following Fields[i]; a
// trailing separator records one extra entry (len == len(Fields) then).
// The official do-while consumes the separator BEFORE the next '}' test
// and closelistfield places the previous field after that consumption,
// so an intermediate placement carries the separator line; the last
// placement falls to lastlistfield after check_match('}') — the '}'
// line (CLI-003 probes P4/P14/P19, H4).
func (p *Parser) constructor() ast.Expr {
	if p.err != nil {
		return nil
	}
	line := p.tok.Pos.Line
	open := ast.Pos(p.tok.Pos)
	p.checkNext(token.LBrace)
	node := &ast.TableExpr{Pos: open}
	for {
		if p.err != nil {
			return nil
		}
		if p.tok.Kind == token.RBrace {
			break
		}
		node.Fields = append(node.Fields, p.field())
		if p.err != nil {
			return nil
		}
		if !(p.testNext(token.Comma) || p.testNext(token.Semicolon)) {
			break
		}
		// The separator was consumed: lastline is its line, which is
		// where the previous field's placement is stamped.
		node.FieldSeps = append(node.FieldSeps, p.lastLine)
	}
	p.checkMatch(token.RBrace, token.LBrace, line)
	// check_match consumed '}': the last placement + SETLIST (lastlistfield,
	// official, runs after it) carry that line (ast.TableExpr.EndLine).
	node.EndLine = p.lastLine
	return node
}

// field -> listfield | recfield (official field). A NAME is a record
// key only when '=' follows (official luaX_lookahead disambiguation);
// '[' is always a record key; anything else is a positional field.
func (p *Parser) field() ast.Field {
	pos := ast.Pos(p.tok.Pos) // leftmost token of the field
	switch p.tok.Kind {
	case token.Name:
		if p.lookahead().Kind != token.Assign {
			return p.listField(pos)
		}
		return p.recField(pos)
	case token.LBracket:
		return p.recField(pos)
	default:
		return p.listField(pos)
	}
}

// listField -> exp (a positional field; Key stays nil).
func (p *Parser) listField(pos ast.Pos) ast.Field {
	e := p.expr()
	return ast.Field{Pos: pos, Val: e}
}

// recField -> (NAME | '[' exp ']') '=' exp  (official recfield).
// A NAME key becomes a StringExpr key (see ast.Field docs).
func (p *Parser) recField(pos ast.Pos) ast.Field {
	var key ast.Expr
	if p.tok.Kind == token.Name {
		keyPos := ast.Pos(p.tok.Pos)
		name := p.tok.Str
		p.next()
		key = &ast.StringExpr{Pos: keyPos, Value: name}
	} else { // '[' exp ']'
		p.next()
		key = p.expr()
		p.checkNext(token.RBracket)
	}
	p.checkNext(token.Assign)
	val := p.expr()
	return ast.Field{Pos: pos, Key: key, Val: val}
}

// explist -> expr { ',' expr }  (official explist). The separator lines
// follow the official mechanism: explist fixes expression i to the next
// register AFTER consuming the ',' that follows it, so seps[i] is the
// line of that ',' — where the placement of expression i is stamped
// (lparser.c explist; CLI-003 probe H3/P18).
func (p *Parser) explist() ([]ast.Expr, []int) {
	if p.err != nil {
		return nil, nil
	}
	list := []ast.Expr{p.expr()}
	var seps []int
	for p.testNext(token.Comma) {
		seps = append(seps, p.lastLine)
		list = append(list, p.expr())
	}
	return list, seps
}

// funcBody -> '(' parlist ')' statlist END  (official body).
//
// funcPos is the position of the 'function' keyword (FuncExpr.Pos).
// 'where' is the line official body() passes to check_match, which
// decides between the simple and the complex "expected" form:
//
//   - funcstat:      the FUNCTION keyword's line (statement line)
//   - localfunc:     the line of the token AFTER the name
//   - anonymous:     the line of the token AFTER 'function'
//
// The implicit 'self' parameter of methods (official body(ismethod)) is
// a semantic/compiler concern — the AST keeps the source shape (see
// ast.FuncExpr docs).
func (p *Parser) funcBody(funcPos ast.Pos, where int, ismethod bool) *ast.FuncExpr {
	if p.err != nil {
		return nil
	}
	// official body(): open_func enters the function state and its
	// outermost scope block BEFORE the parameter list is read. The
	// function's linedefined (which MAXVARS reports as "function at line
	// N") is the 'line' argument official body() receives — the same value
	// passed as 'where' here — not the 'function' keyword's position.
	p.analyzer.PushFunc(where)
	p.analyzer.EnterBlock(false)
	p.checkNext(token.LParen)
	// DefLine is official body()'s 'line' argument (the value 'where'
	// carries): it becomes the compiled Proto's linedefined.
	node := &ast.FuncExpr{Pos: funcPos, DefLine: where}
	if ismethod {
		// official body(): new_localvarliteral(ls, "self") before parlist.
		p.analyzer.DeclareLocal("self", semantic.KindReg, p.spos(), p.tok.Near())
	}
	params, varParam, varLine := p.parlist()
	node.Params = params
	node.VarParam = varParam
	node.VarLine = varLine
	p.checkNext(token.RParen)
	// '...' inside the body is valid iff THIS function is vararg
	// (official simpleexp TK_DOTS checks fs->f->is_vararg, set by
	// parlist/setvararg before the body is parsed).
	p.pushFunc(funcState{varParam: varParam})
	defer p.popFunc()
	// The body statlist sits directly in the function's outermost block
	// (official body() calls statlist, not a nested block()).
	node.Body = p.statList(funcPos)
	// official body(): lastlinedefined = ls->linenumber at check_match(END)
	// — the 'end' token is current here (statlist stopped at it without
	// consuming), and the CLOSURE / final return are stamped with its line.
	node.End = ast.Pos(p.tok.Pos)
	p.checkMatch(token.End, token.Function, where)
	// official close_func: leaveblock (reports unresolved gotos at the
	// function's outermost block), then pop the function state.
	p.analyzer.LeaveBlock(p.spos())
	p.analyzer.PopFunc()
	return node
}

// parlist -> [ {NAME ','} (NAME | '...') ]  (official parlist).
// Returns the parameters, whether the list ends with '...', and the line
// of that '...' (0 when absent). Official parlist consumes TK_DOTS
// (luaX_next) BEFORE setvararg emits VARARGPREP, so the entry opcode is
// stamped with that line (lparser.c parlist/setvararg; CLI-003 probe
// fn-method-vararg family).
//
// The official MAXVARS limit on parameters (new_localvar checklimit)
// belongs to semantic analysis (PAR-006): it needs scope tracking.
func (p *Parser) parlist() ([]*ast.Param, bool, int) {
	if p.err != nil {
		return nil, false, 0
	}
	var params []*ast.Param
	varParam := false
	varLine := 0
	if p.tok.Kind != token.RParen {
		for {
			switch p.tok.Kind {
			case token.Name:
				pos := ast.Pos(p.tok.Pos)
				name := p.tok.Str
				p.next()
				// official parlist → new_localvar per parameter; the MAXVARS
				// check fires with the token AFTER the name current.
				p.analyzer.DeclareLocal(name, semantic.KindReg, p.spos(), p.tok.Near())
				params = append(params, &ast.Param{Pos: pos, Name: name})
			case token.Dots:
				p.next()
				varParam = true
				varLine = p.lastLine
			default:
				p.syntaxError("<name> or '...' expected")
				return nil, false, 0
			}
			// official: while (!isvararg && testnext(','))
			if varParam || !p.testNext(token.Comma) {
				break
			}
		}
	}
	return params, varParam, varLine
}

// strCheckname -> NAME (official str_checkname: check, take, skip).
// Returns the name and the token position.
func (p *Parser) strCheckname() (string, ast.Pos) {
	if p.err != nil {
		return "", ast.Pos{}
	}
	p.check(token.Name)
	name := p.tok.Str
	pos := ast.Pos(p.tok.Pos)
	p.next()
	return name, pos
}

// singleVar -> NAME (official singlevar). Name resolution (local vs
// upvalue vs global) is a semantic concern; the AST keeps the source
// name.
func (p *Parser) singleVar() ast.Expr {
	name, pos := p.strCheckname()
	return &ast.NameExpr{Pos: pos, Name: name}
}
