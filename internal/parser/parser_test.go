package parser

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/token"
)

// fakeSource is a scripted TokenSource for core-primitive tests.
type fakeSource struct {
	toks []token.Token
	pos  int
	// failAt makes Next/Peek return a sentinel error from that token
	// index onward (lexical-error propagation test). Construct sources
	// with newFake; a bare zero value would mean "fail from token 0".
	failAt int
}

var errLex = errors.New("lexical failure")

func newFake(toks ...token.Token) *fakeSource {
	return &fakeSource{toks: toks, failAt: -1}
}

func (f *fakeSource) Next() (token.Token, error) {
	if f.failAt >= 0 && f.pos >= f.failAt {
		return token.Token{}, errLex
	}
	if f.pos >= len(f.toks) {
		return token.Token{Kind: token.EOS, Pos: token.Position{Line: 1, Col: 1}}, nil
	}
	t := f.toks[f.pos]
	f.pos++
	return t, nil
}

func (f *fakeSource) Peek() (token.Token, error) {
	if f.failAt >= 0 && f.pos >= f.failAt {
		return token.Token{}, errLex
	}
	if f.pos >= len(f.toks) {
		return token.Token{Kind: token.EOS, Pos: token.Position{Line: 1, Col: 1}}, nil
	}
	return f.toks[f.pos], nil
}

func tok(k token.Kind, line int) token.Token {
	return token.Token{Kind: k, Pos: token.Position{Line: line, Col: 1}}
}

func nameTok(s string, line int) token.Token {
	return token.Token{Kind: token.Name, Str: s, Raw: s, Pos: token.Position{Line: line, Col: 1}}
}

func strTok(raw string, line int) token.Token {
	return token.Token{Kind: token.String, Str: "decoded", Raw: raw, Pos: token.Position{Line: line, Col: 1}}
}

func intTok(raw string, i int64, line int) token.Token {
	return token.Token{Kind: token.Int, Int: i, Raw: raw, Pos: token.Position{Line: line, Col: 1}}
}

// newTestParser primes a parser over the given tokens (first token loaded,
// as Parse does).
func newTestParser(toks ...token.Token) *Parser {
	p := &Parser{src: newFake(toks...), depth: 1, funcs: []funcState{{varParam: true}}}
	p.next()
	return p
}

func TestErrorRendering(t *testing.T) {
	tests := []struct {
		name string
		e    Error
		want string
	}{
		{
			"line+near",
			Error{Msg: "'end' expected", Near: "'x'", Line: 3, Col: 5},
			"3: 'end' expected near 'x'",
		},
		{
			"line,no-near (semantic family)",
			Error{Msg: "unknown attribute 'foo'", Line: 1, Col: 9},
			"1: unknown attribute 'foo'",
		},
		{
			"bare (C stack overflow)",
			Error{Msg: "C stack overflow"},
			"C stack overflow",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.e.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
	// FormatChunked adds the caller-provided chunk id; the bare form
	// stays bare (official "C stack overflow" carries no chunk prefix).
	e := Error{Msg: "syntax error", Near: "<eof>", Line: 1}
	if got, want := e.FormatChunked(`[string "case.lua"]`), `[string "case.lua"]:1: syntax error near <eof>`; got != want {
		t.Errorf("FormatChunked = %q, want %q", got, want)
	}
	bare := Error{Msg: "C stack overflow"}
	if got := bare.FormatChunked("@case.lua"); got != "C stack overflow" {
		t.Errorf("bare FormatChunked = %q, want %q", got, "C stack overflow")
	}
}

func TestNextAdvances(t *testing.T) {
	src := newFake(
		tok(token.Assign, 1),
		tok(token.Int, 1),
		tok(token.EOS, 1),
	)
	p := &Parser{src: src, depth: 1, funcs: []funcState{{varParam: true}}}
	p.next() // prime: Assign
	if p.tok.Kind != token.Assign {
		t.Fatalf("prime token = %v, want Assign", p.tok.Kind)
	}
	p.next()
	if p.tok.Kind != token.Int {
		t.Fatalf("after next = %v, want Int", p.tok.Kind)
	}
	p.next()
	if p.tok.Kind != token.EOS {
		t.Fatalf("after next = %v, want EOS", p.tok.Kind)
	}
	// Past the end the fake yields EOS again (the real lexer behaves the
	// same: end of source is not an error).
	p.next()
	if p.tok.Kind != token.EOS {
		t.Fatalf("past end = %v, want EOS", p.tok.Kind)
	}
}

func TestLexicalErrorPropagatesAsIs(t *testing.T) {
	// The parser stores the source error unchanged (no wrapping): the
	// sentinel error itself becomes the sticky error.
	src := newFake(tok(token.Assign, 1))
	src.failAt = 1
	p := &Parser{src: src, depth: 1, funcs: []funcState{{varParam: true}}}
	p.next()
	p.next() // hits failAt
	if p.err != errLex {
		t.Fatalf("err = %v, want errLex", p.err)
	}
	tokBefore := p.tok
	// Sticky: further operations are no-ops and never clear the error.
	p.next()
	if p.testNext(token.Assign) {
		t.Fatal("testNext succeeded after error")
	}
	p.check(token.End)
	if la := p.lookahead(); la.Kind != 0 {
		t.Fatalf("lookahead after error = %+v, want zero token", la)
	}
	if p.err != errLex {
		t.Fatalf("sticky err changed: %v", p.err)
	}
	if p.tok != tokBefore {
		t.Fatal("current token mutated after error")
	}
}

func TestTestNextCheckCheckNext(t *testing.T) {
	p := newTestParser(tok(token.Do, 1), tok(token.End, 1), tok(token.EOS, 1))
	if !p.testNext(token.Do) {
		t.Fatal("testNext(Do) = false, want true")
	}
	if p.tok.Kind != token.End {
		t.Fatalf("after testNext = %v, want End", p.tok.Kind)
	}
	if !p.testNext(token.End) {
		t.Fatal("testNext(End) = false, want true")
	}
	if p.testNext(token.Until) {
		t.Fatal("testNext(Until) = true, want false (mismatch, no consume)")
	}
	if p.tok.Kind != token.EOS {
		t.Fatalf("token changed on failed testNext: %v", p.tok.Kind)
	}
	// check on mismatch raises "'until' expected" near <eof>
	// (official: error_expected -> luaX_token2str(Until) = 'until').
	p.check(token.Until)
	pe, ok := p.err.(*Error)
	if !ok {
		t.Fatalf("err = %v (%T), want *parser.Error", p.err, p.err)
	}
	if pe.Msg != "'until' expected" || pe.Near != "<eof>" || pe.Line != 1 {
		t.Errorf("err = %+v, want {'until' expected near <eof>, line 1}", pe)
	}
	// checkNext consumes on match.
	p2 := newTestParser(tok(token.Assign, 2), tok(token.Int, 2), tok(token.EOS, 2))
	p2.checkNext(token.Assign)
	if p2.tok.Kind != token.Int {
		t.Fatalf("after checkNext = %v, want Int", p2.tok.Kind)
	}
}

func TestErrorMessages(t *testing.T) {
	tests := []struct {
		name     string
		toks     []token.Token
		act      func(p *Parser)
		wantMsg  string
		wantNear string
		wantLine int
	}{
		{
			// official probe: 'goto 1' -> "<name> expected near '1'"
			// (token2str renders TK_NAME bare: <name>). The parser is
			// primed with the first token, so the script starts at the
			// numeral that is current when check runs.
			name:     "name expected near numeral",
			toks:     []token.Token{intTok("1", 1, 1), tok(token.EOS, 1)},
			act:      func(p *Parser) { p.check(token.Name) },
			wantMsg:  "<name> expected",
			wantNear: "'1'",
			wantLine: 1,
		},
		{
			name:     "end expected near name",
			toks:     []token.Token{nameTok("x", 1), tok(token.EOS, 1)},
			act:      func(p *Parser) { p.check(token.End) },
			wantMsg:  "'end' expected",
			wantNear: "'x'",
			wantLine: 1,
		},
		{
			name:     "end expected near eof (bare)",
			toks:     []token.Token{tok(token.EOS, 1)},
			act:      func(p *Parser) { p.check(token.End) },
			wantMsg:  "'end' expected",
			wantNear: "<eof>",
			wantLine: 1,
		},
		{
			name:     "comma expected near dots",
			toks:     []token.Token{tok(token.Dots, 2), tok(token.EOS, 2)},
			act:      func(p *Parser) { p.check(token.Comma) },
			wantMsg:  "',' expected",
			wantNear: "'...'",
			wantLine: 2,
		},
		{
			// official txtToken prints the lexer buffer for strings:
			// delimiters included -> near '"s"'
			name:     "syntax error near string literal",
			toks:     []token.Token{strTok(`"s"`, 1), tok(token.EOS, 1)},
			act:      func(p *Parser) { p.syntaxError("syntax error") },
			wantMsg:  "syntax error",
			wantNear: `'"s"'`,
			wantLine: 1,
		},
		{
			name:     "check condition (vararg)",
			toks:     []token.Token{tok(token.Dots, 1), tok(token.EOS, 1)},
			act:      func(p *Parser) { p.checkCondition(false, "cannot use '...' outside a vararg function") },
			wantMsg:  "cannot use '...' outside a vararg function",
			wantNear: "'...'",
			wantLine: 1,
		},
		{
			name:     "sem error has no near",
			toks:     []token.Token{nameTok("x", 4), tok(token.EOS, 4)},
			act:      func(p *Parser) { p.semError("unknown attribute 'foo'") },
			wantMsg:  "unknown attribute 'foo'",
			wantNear: "",
			wantLine: 4,
		},
		{
			// official complex form: 'do' opened on line 1, error seen at
			// 'print' on line 3. The parser is primed with the first
			// token, so the script starts at 'print' (checkMatch only
			// needs 'where' as a parameter).
			name: "check match complex form",
			toks: []token.Token{nameTok("print", 3), tok(token.EOS, 3)},
			act:  func(p *Parser) { p.checkMatch(token.End, token.Do, 1) },
			// testNext(End) fails at 'print', so the error carries the
			// CURRENT line (3), not 'do's line (1)
			wantMsg:  "'end' expected (to close 'do' at line 1)",
			wantNear: "'print'",
			wantLine: 3,
		},
		{
			name: "check match simple form (same line)",
			toks: []token.Token{tok(token.End, 1), tok(token.EOS, 1)},
			act:  func(p *Parser) { p.checkMatch(token.End, token.Do, 1) },
			// success: testNext(End) consumes, no error
		},
		{
			name: "check match complex form, reserved words both sides",
			// 'if' opened on line 1; the current token ('end') sits on
			// line 2, so where != current line -> complex form.
			toks:     []token.Token{tok(token.End, 2), tok(token.EOS, 2)},
			act:      func(p *Parser) { p.checkMatch(token.Else, token.If, 1) },
			wantMsg:  "'else' expected (to close 'if' at line 1)",
			wantNear: "'end'",
			wantLine: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestParser(tt.toks...)
			tt.act(p)
			if tt.wantMsg == "" {
				if p.err != nil {
					t.Fatalf("unexpected error: %v", p.err)
				}
				return
			}
			if p.err == nil {
				t.Fatal("no error raised")
			}
			pe, ok := p.err.(*Error)
			if !ok {
				t.Fatalf("err type = %T, want *parser.Error", p.err)
			}
			if pe.Msg != tt.wantMsg {
				t.Errorf("Msg = %q, want %q", pe.Msg, tt.wantMsg)
			}
			if pe.Near != tt.wantNear {
				t.Errorf("Near = %q, want %q", pe.Near, tt.wantNear)
			}
			if pe.Line != tt.wantLine {
				t.Errorf("Line = %d, want %d", pe.Line, tt.wantLine)
			}
		})
	}
}

// TestLookaheadDoesNotConsume verifies lookahead peeks without advancing.
func TestLookaheadDoesNotConsume(t *testing.T) {
	p := newTestParser(tok(token.Name, 1), nameTok("x", 1), tok(token.EOS, 1))
	la := p.lookahead()
	if la.Kind != token.Name || la.Str != "x" {
		t.Fatalf("lookahead = %+v, want name 'x'", la)
	}
	if p.tok.Kind != token.Name || p.tok.Str != "" {
		t.Fatalf("current token changed by lookahead: %+v", p.tok)
	}
}

func TestDepthGuard(t *testing.T) {
	p := newTestParser(tok(token.EOS, 1))
	if p.depth != 1 {
		t.Fatalf("base depth = %d, want 1", p.depth)
	}
	// 198 increments -> depth 199: still fine (the official counter
	// errors exactly when it reaches LUAI_MAXCCALLS = 200).
	for i := 0; i < 198; i++ {
		p.enterLevel()
	}
	if p.err != nil {
		t.Fatalf("error before reaching limit: %v", p.err)
	}
	if p.depth != 199 {
		t.Fatalf("depth = %d, want 199", p.depth)
	}
	p.enterLevel() // depth 200 -> "C stack overflow"
	if p.err == nil {
		t.Fatal("no error at depth 200")
	}
	pe, ok := p.err.(*Error)
	if !ok {
		t.Fatalf("err type = %T", p.err)
	}
	if pe.Msg != "C stack overflow" || pe.Near != "" || pe.Line != 0 || pe.Col != 0 {
		t.Errorf("depth error = %+v, want bare 'C stack overflow'", pe)
	}
	// leaveLevel/enterLevel keep the arithmetic balanced (official
	// leavelevel is a bare decrement); the error itself stays sticky.
	p.leaveLevel()
	p.enterLevel()
	if p.depth != 200 {
		t.Fatalf("depth = %d, want 200", p.depth)
	}
	if p.err == nil {
		t.Fatal("sticky error cleared")
	}
}

// TestDepthModelMatchesOfficial pins the thresholds verified against the
// official reference (run.sh probes):
//
//	do^198 ... end    -> ok      depth 1+198 = 199
//	do^199 ... end    -> error   depth 1+199 = 200
//	return not^196 1  -> ok      depth 1+1+197 = 199
//	return not^197 1  -> error   depth 1+1+198 = 200
//
// ('not^N 1' needs N+1 subexpr enterlevels: one per 'not' plus the
// innermost one that reads '1'; the statement adds one more.)
func TestDepthModelMatchesOfficial(t *testing.T) {
	cases := []struct {
		name    string
		levels  int // enterLevel calls on top of base depth 1
		wantErr bool
	}{
		{"do x198 / not^196", 198, false},
		{"do x199 / not^197", 199, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newTestParser(tok(token.EOS, 1))
			for i := 0; i < c.levels; i++ {
				p.enterLevel()
			}
			if (p.err != nil) != c.wantErr {
				t.Errorf("levels=%d: err=%v, wantErr=%v", c.levels, p.err, c.wantErr)
			}
		})
	}
}

func TestFuncStack(t *testing.T) {
	p := newTestParser(tok(token.EOS, 1))
	if !p.curFunc().varParam {
		t.Fatal("main chunk should be vararg (official mainfunc: setvararg)")
	}
	p.pushFunc(funcState{varParam: false})
	if p.curFunc().varParam {
		t.Fatal("pushed function should be non-vararg")
	}
	p.pushFunc(funcState{varParam: true})
	if !p.curFunc().varParam {
		t.Fatal("pushed function should be vararg")
	}
	p.popFunc()
	p.popFunc()
	if len(p.funcs) != 1 || !p.curFunc().varParam {
		t.Fatal("func stack not restored to main chunk")
	}
}
