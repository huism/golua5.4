// Package parser turns a token stream into the Lua 5.4 abstract syntax
// tree defined in internal/ast.
//
// The parser mirrors the recursive-descent structure of official Lua
// 5.4.9's parser (src/lparser.c): the same non-terminals (statement,
// simpleexp, suffixedexp, primaryexp, constructor, subexpr, ...), the
// same operator priority table (lparser.c 'priority'), the same error
// messages and the same recursion-depth guard ("C stack overflow",
// LUAI_MAXCCALLS = 200). Where official Lua interleaves code generation
// into parsing, golua54 separates the stages: this package produces a
// pure AST, and all compile-time analysis lives in internal/semantic
// and internal/compiler.
//
// Error discipline: the first error is sticky. Every method checks
// p.err on entry and returns immediately once an error is set, so a
// failed sub-parse unwinds without cascading diagnostics — the same
// observable behavior as official Lua's longjmp-based error handling.
package parser

import (
	"fmt"

	"github.com/huism/golua54/internal/ast"
	"github.com/huism/golua54/internal/semantic"
	"github.com/huism/golua54/internal/token"
)

// DefaultMaxDepth is LUAI_MAXCCALLS (llimits.h): the parser
// recursion-depth limit. Official Lua increments the interpreter C-call
// counter at three recursion sites (subexpr, the restassign recursion,
// statement) and raises "C stack overflow" when the counter reaches 200.
// ParseWithDepth (SEC-002) may configure a different ceiling; 200 is
// the official value and the default.
const DefaultMaxDepth = 200

// TokenSource is the lexical interface consumed by a Parser.
//
// *lexer.Lexer satisfies it directly. Next returns the EOS token at the
// end of the source (end of source is not an error); a lexical error is
// reported as a non-nil error and stops parsing. Peek returns the token
// that follows the one Next would return without consuming it, mirroring
// official luaX_lookahead (used by constructor field disambiguation).
type TokenSource interface {
	Next() (token.Token, error)
	Peek() (token.Token, error)
}

// funcState records what the parser needs to know about the function it
// is currently inside. Official Lua tracks the same facts in FuncState
// (lparser.c); the only parser-visible one here is 'is_vararg', which
// gates '...' inside function bodies.
type funcState struct {
	varParam bool // official fs->f->is_vararg
}

// Parser is a recursive-descent parser for Lua 5.4.
type Parser struct {
	src TokenSource // token source (the lexer)
	tok token.Token // current token (result of the last successful next)
	err error       // first error; sticky

	// lastLine mirrors the official ls->lastline: the line of the last
	// CONSUMED token (luaX_next records ls->linenumber before the
	// lookahead advances, llex.c:565-573). Every instruction is stamped
	// with it (lcode.c:389 savelineinfo(fs, f, fs->ls->lastline)), so
	// the compiler's c.line must land on the same values. It starts at
	// the official initialization (llex.c:176: lastline = 1).
	lastLine int

	depth      int         // parser recursion depth; Parse starts it at 1
	depthLimit int         // configured recursion ceiling; 0 = DefaultMaxDepth (SEC-002)
	funcs      []funcState // function stack; funcs[0] is the main chunk

	// analyzer performs compile-time semantic analysis, driven at the
	// official check points (ADR-0011). It reports the first Diagnostic
	// through a sink that stores it as this parser's sticky *Error, so a
	// semantic error stops parsing exactly like a syntax error.
	analyzer *semantic.Analyzer

	// pendingLabels queues the LabelStmt nodes consumed by labelStat's
	// official greedy skip of following ';'/::' no-op statements
	// (lparser.c:1462-1465: `while (t==';' || t==TK_DBCOLON) statement(ls)`).
	// The official compiles directly, so a skipped nested label is simply
	// createlabel'd there (innermost first); golua needs each label's AST
	// node to reach the compiler, so statList drains this queue right after
	// the label statement that produced it. Nested labels are prepended
	// (they complete innermost-first as the recursion unwinds), which
	// restores source order in the block's Stats. Empty between statements.
	pendingLabels []ast.Stmt
}

// spos returns the current token position as a semantic.Pos — the position
// the official Lua would have current when a check fires. The line is
// ls->linenumber: the lexing-completion line (the END line for a
// multi-line long string). Col stays the start column — a tooling-only
// extension (official reporting has no columns).
func (p *Parser) spos() semantic.Pos {
	return semantic.Pos{Line: p.tok.EndLineOrStart(), Col: p.tok.Pos.Col}
}

// setErr stores err unless an error is already set (first error wins,
// mirroring official Lua's single longjmp per parse).
func (p *Parser) setErr(err error) {
	if p.err == nil {
		p.err = err
	}
}

// next advances to the next token (official luaX_next). A lexical error
// is stored sticky; p.tok keeps its previous value in that case, but
// every entry point checks p.err first, so the stale token is never read.
func (p *Parser) next() {
	if p.err != nil {
		return
	}
	// Official luaX_next: ls->lastline = ls->linenumber — the consumed
	// token's line becomes lastline before the lookahead advances. The
	// zero-value token (before the first prime) is not a consumed token;
	// lastLine keeps its initialization value then (llex.c:176). A raw
	// NUL byte (Kind 0) never reaches code generation — the statement
	// dispatch rejects it as an unexpected symbol before any emission.
	// ls->linenumber is the line the token's lexing COMPLETED on: a
	// multi-line long string advances it per embedded newline
	// (read_long_string -> inclinenumber), so its END line becomes
	// lastline (CLI-003 K family); EndLineOrStart == Pos.Line for every
	// single-line token.
	if p.tok.Kind != 0 {
		p.lastLine = p.tok.EndLineOrStart()
	}
	tok, err := p.src.Next()
	if err != nil {
		p.setErr(err)
		return
	}
	p.tok = tok
}

// testNext skips the current token if it is k (official testnext).
func (p *Parser) testNext(k token.Kind) bool {
	if p.err != nil {
		return false
	}
	if p.tok.Kind == k {
		p.next()
		return true
	}
	return false
}

// check raises "'k' expected" unless the current token is k (official
// check + error_expected). The token name renders via token.TokenText,
// mirroring luaX_token2str: quoted for operators/reserved words ('end'),
// bare for <eof>/<name>/<number>/...
func (p *Parser) check(k token.Kind) {
	if p.err != nil {
		return
	}
	if p.tok.Kind != k {
		p.errorExpected(k)
	}
}

// checkNext checks that the current token is k and skips it (official
// checknext).
func (p *Parser) checkNext(k token.Kind) {
	if p.err != nil {
		return
	}
	p.check(k)
	p.next()
}

// lookahead returns the token after the current one without consuming it
// (official luaX_lookahead). On error it returns the zero token.
func (p *Parser) lookahead() token.Token {
	if p.err != nil {
		return token.Token{}
	}
	tok, err := p.src.Peek()
	if err != nil {
		p.setErr(err)
		return token.Token{}
	}
	return tok
}

// syntaxError raises an error attached to the current token (official
// luaX_syntaxerror: lexerror with ls->t.token, so the message gets a
// "near X" suffix rendering the current token). The reported line is
// ls->linenumber — the line the current token's lexing COMPLETED on, so
// a multi-line long string reports its END line (CLI-003 K family).
func (p *Parser) syntaxError(msg string) {
	if p.err != nil {
		return
	}
	p.setErr(&Error{
		Msg:  msg,
		Near: p.tok.Near(),
		Line: p.tok.EndLineOrStart(),
		Col:  p.tok.Pos.Col,
	})
}

// semError raises an error with no "near" token (official luaK_semerror,
// lcode.c: it clears ls->t.token first "to remove 'near <token>' from
// final message"). Used for the semantic-error family that official Lua
// raises from parser code: unknown attribute, multiple to-be-closed
// variables, and (in internal/semantic) label/const/goto diagnostics.
func (p *Parser) semError(msg string) {
	if p.err != nil {
		return
	}
	p.setErr(&Error{Msg: msg, Line: p.tok.EndLineOrStart(), Col: p.tok.Pos.Col})
}

// errorExpected raises "'k' expected" (official error_expected).
func (p *Parser) errorExpected(k token.Kind) {
	p.syntaxError(token.TokenText(k) + " expected")
}

// checkCondition raises msg unless cond holds (official check_condition).
func (p *Parser) checkCondition(cond bool, msg string) {
	if p.err != nil {
		return
	}
	if !cond {
		p.syntaxError(msg)
	}
}

// checkMatch skips the current token if it is 'what', otherwise raises
// the official check_match error. When 'where' — the line the opening
// token appeared on — differs from the current line, the message takes
// the complex form: "'what' expected (to close 'who' at line N)".
// The comparison uses the current token's line (official ls->linenumber:
// the lexing-completion line, the END line for a multi-line long string;
// CLI-003 K family probe km).
func (p *Parser) checkMatch(what, who token.Kind, where int) {
	if p.err != nil {
		return
	}
	if p.testNext(what) {
		return
	}
	if where == p.tok.EndLineOrStart() {
		p.errorExpected(what)
	} else {
		p.syntaxError(fmt.Sprintf("%s expected (to close %s at line %d)",
			token.TokenText(what), token.TokenText(who), where))
	}
}

// enterLevel increments the parser recursion depth and raises "C stack
// overflow" once the depth reaches the limit (official enterlevel ->
// luaE_incCstack; LUAI_MAXCCALLS = 200). The official message carries
// neither a line number nor a "near" token. A configured ceiling
// (ParseWithDepth, SEC-002) has no official counterpart — the official
// depth is a compile-time constant with no knob — so a limit other than
// DefaultMaxDepth reports the registered budget wording instead, still
// bare (the same decoration-free shape as the official message).
//
// Call sites match official lparser.c exactly: subexpr, the restassign
// recursion, and statement. Sequential statements do NOT accumulate:
// leaveLevel balances each enterLevel as the parser unwinds, so depth
// grows only through nesting (verified: ';'×500 never overflows).
func (p *Parser) enterLevel() {
	p.depth++
	limit := p.depthLimit
	if limit <= 0 {
		limit = DefaultMaxDepth
	}
	if p.depth >= limit {
		msg := "C stack overflow"
		if limit != DefaultMaxDepth {
			msg = "parse depth budget exhausted"
		}
		p.setErr(&Error{Msg: msg})
	}
}

// leaveLevel decrements the parser recursion depth (official leavelevel:
// a bare decrement, no check).
func (p *Parser) leaveLevel() {
	p.depth--
}

// pushFunc pushes a function state onto the function stack.
func (p *Parser) pushFunc(fs funcState) {
	p.funcs = append(p.funcs, fs)
}

// popFunc pops the innermost function state.
func (p *Parser) popFunc() {
	p.funcs = p.funcs[:len(p.funcs)-1]
}

// curFunc returns the current function state. The main chunk occupies
// funcs[0] and is always vararg, so this is never empty while parsing.
func (p *Parser) curFunc() funcState {
	return p.funcs[len(p.funcs)-1]
}
