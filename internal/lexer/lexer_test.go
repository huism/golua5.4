package lexer

import (
	"testing"

	"github.com/huism/golua54/internal/token"
)

// tokExp describes an expected token in a stream.
type tokExp struct {
	kind token.Kind
	i    int64   // Int payload (Kind == Int)
	f    float64 // Float payload (Kind == Flt)
	s    string  // Str payload (Name/String)
	raw  string  // Raw payload (when non-empty)
	line int     // Pos.Line (when non-zero)
	col  int     // Pos.Col (when non-zero)
}

// lexAll tokenizes src; fails the test on error.
func lexAll(t *testing.T, src string) []token.Token {
	t.Helper()
	toks, err := NewString(src).All()
	if err != nil {
		t.Fatalf("lex %q: unexpected error: %v", src, err)
	}
	if len(toks) == 0 || toks[len(toks)-1].Kind != token.EOS {
		t.Fatalf("lex %q: last token = %v, want EOS", src, lastKind(toks))
	}
	return toks
}

func lastKind(toks []token.Token) token.Kind {
	if len(toks) == 0 {
		return token.NUL
	}
	return toks[len(toks)-1].Kind
}

// expectToks checks the full token stream (excluding the final EOS).
func expectToks(t *testing.T, src string, exps ...tokExp) {
	t.Helper()
	toks := lexAll(t, src)
	if len(toks)-1 != len(exps) {
		t.Fatalf("lex %q: got %d tokens (+EOS), want %d (+EOS): %v",
			src, len(toks)-1, len(exps), describe(toks))
	}
	for i, e := range exps {
		tok := toks[i]
		if tok.Kind != e.kind {
			t.Fatalf("lex %q: token %d kind = %v, want %v (full: %v)",
				src, i, tok.Kind, e.kind, describe(toks))
		}
		switch e.kind {
		case token.Int:
			if tok.Int != e.i {
				t.Errorf("lex %q: token %d Int = %d, want %d", src, i, tok.Int, e.i)
			}
		case token.Flt:
			if tok.Float != e.f {
				t.Errorf("lex %q: token %d Float = %v, want %v", src, i, tok.Float, e.f)
			}
		case token.Name, token.String:
			if tok.Str != e.s {
				t.Errorf("lex %q: token %d Str = %q, want %q", src, i, tok.Str, e.s)
			}
		}
		if e.raw != "" && tok.Raw != e.raw {
			t.Errorf("lex %q: token %d Raw = %q, want %q", src, i, tok.Raw, e.raw)
		}
		if e.line != 0 && tok.Pos.Line != e.line {
			t.Errorf("lex %q: token %d Line = %d, want %d", src, i, tok.Pos.Line, e.line)
		}
		if e.col != 0 && tok.Pos.Col != e.col {
			t.Errorf("lex %q: token %d Col = %d, want %d", src, i, tok.Pos.Col, e.col)
		}
	}
}

func describe(toks []token.Token) []string {
	out := make([]string, len(toks))
	for i, tok := range toks {
		out[i] = tok.Kind.String()
	}
	return out
}

// lexErr tokenizes src and returns the lexical error.
func lexErr(t *testing.T, src string) *Error {
	t.Helper()
	_, err := NewString(src).All()
	if err == nil {
		t.Fatalf("lex %q: want error, got none", src)
	}
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("lex %q: error type %T, want *lexer.Error", src, err)
	}
	return e
}

// expectErr checks the error message, near fragment and line.
func expectErr(t *testing.T, src, msg, near string, line int) {
	t.Helper()
	e := lexErr(t, src)
	if e.Msg != msg {
		t.Errorf("lex %q: Msg = %q, want %q", src, e.Msg, msg)
	}
	if e.Near != near {
		t.Errorf("lex %q: Near = %q, want %q", src, e.Near, near)
	}
	if e.Line != line {
		t.Errorf("lex %q: Line = %d, want %d", src, e.Line, line)
	}
}

func TestOperators(t *testing.T) {
	expectToks(t, "=", tokExp{kind: token.Assign})
	expectToks(t, "==", tokExp{kind: token.Eq})
	expectToks(t, "+", tokExp{kind: token.Plus})
	expectToks(t, "-", tokExp{kind: token.Minus})
	expectToks(t, "*", tokExp{kind: token.Star})
	expectToks(t, "/", tokExp{kind: token.Slash})
	expectToks(t, "//", tokExp{kind: token.IDiv})
	expectToks(t, "%", tokExp{kind: token.Percent})
	expectToks(t, "^", tokExp{kind: token.Caret})
	expectToks(t, "#", tokExp{kind: token.Hash})
	expectToks(t, "&", tokExp{kind: token.BitAnd})
	expectToks(t, "|", tokExp{kind: token.BitOr})
	expectToks(t, "~", tokExp{kind: token.BitXor})
	expectToks(t, "~=", tokExp{kind: token.Ne})
	expectToks(t, "<<", tokExp{kind: token.Shl})
	expectToks(t, ">>", tokExp{kind: token.Shr})
	expectToks(t, "<", tokExp{kind: token.Less})
	expectToks(t, "<=", tokExp{kind: token.Le})
	expectToks(t, ">", tokExp{kind: token.Greater})
	expectToks(t, ">=", tokExp{kind: token.Ge})
	expectToks(t, ":", tokExp{kind: token.Colon})
	expectToks(t, "::", tokExp{kind: token.DColon})
	expectToks(t, "(", tokExp{kind: token.LParen})
	expectToks(t, ")", tokExp{kind: token.RParen})
	expectToks(t, "{", tokExp{kind: token.LBrace})
	expectToks(t, "}", tokExp{kind: token.RBrace})
	expectToks(t, "[", tokExp{kind: token.LBracket})
	expectToks(t, "]", tokExp{kind: token.RBracket})
	expectToks(t, ";", tokExp{kind: token.Semicolon})
	expectToks(t, ",", tokExp{kind: token.Comma})
	expectToks(t, ".", tokExp{kind: token.Dot})
	expectToks(t, "..", tokExp{kind: token.Concat})
	expectToks(t, "...", tokExp{kind: token.Dots})
	// greedy matching
	expectToks(t, "<<=", tokExp{kind: token.Shl}, tokExp{kind: token.Assign})
	expectToks(t, ">>=", tokExp{kind: token.Shr}, tokExp{kind: token.Assign})
	expectToks(t, "...=", tokExp{kind: token.Dots}, tokExp{kind: token.Assign})
	expectToks(t, "..=", tokExp{kind: token.Concat}, tokExp{kind: token.Assign})
	expectToks(t, "....", tokExp{kind: token.Dots}, tokExp{kind: token.Dot})
	expectToks(t, "= =", tokExp{kind: token.Assign}, tokExp{kind: token.Assign})
	expectToks(t, "- -", tokExp{kind: token.Minus}, tokExp{kind: token.Minus})
	// realistic mix
	expectToks(t, "a=b", tokExp{kind: token.Name, s: "a"},
		tokExp{kind: token.Assign}, tokExp{kind: token.Name, s: "b"})
	expectToks(t, "if a<=b then end",
		tokExp{kind: token.If},
		tokExp{kind: token.Name, s: "a"},
		tokExp{kind: token.Le},
		tokExp{kind: token.Name, s: "b"},
		tokExp{kind: token.Then},
		tokExp{kind: token.End})
}

func TestKeywords(t *testing.T) {
	kws := []struct {
		src  string
		kind token.Kind
	}{
		{"and", token.And}, {"break", token.Break}, {"do", token.Do},
		{"else", token.Else}, {"elseif", token.Elseif}, {"end", token.End},
		{"false", token.False}, {"for", token.For}, {"function", token.Function},
		{"goto", token.Goto}, {"if", token.If}, {"in", token.In},
		{"local", token.Local}, {"nil", token.Nil}, {"not", token.Not},
		{"or", token.Or}, {"repeat", token.Repeat}, {"return", token.Return},
		{"then", token.Then}, {"true", token.True}, {"until", token.Until},
		{"while", token.While},
	}
	for _, kw := range kws {
		expectToks(t, kw.src, tokExp{kind: kw.kind})
	}
	// keywords are case-sensitive; near-misses are names
	expectToks(t, "And", tokExp{kind: token.Name, s: "And"})
	expectToks(t, "END", tokExp{kind: token.Name, s: "END"})
	expectToks(t, "andy", tokExp{kind: token.Name, s: "andy"})
	expectToks(t, "ifx", tokExp{kind: token.Name, s: "ifx"})
	expectToks(t, "local2", tokExp{kind: token.Name, s: "local2"})
	expectToks(t, "xandx", tokExp{kind: token.Name, s: "xandx"})
}

func TestNames(t *testing.T) {
	expectToks(t, "abc", tokExp{kind: token.Name, s: "abc"})
	expectToks(t, "_", tokExp{kind: token.Name, s: "_"})
	expectToks(t, "_x", tokExp{kind: token.Name, s: "_x"})
	expectToks(t, "x1", tokExp{kind: token.Name, s: "x1"})
	expectToks(t, "a_b_c9", tokExp{kind: token.Name, s: "a_b_c9"})
	expectToks(t, "__________________________", tokExp{kind: token.Name, s: "__________________________"})
	// name followed immediately by operator
	expectToks(t, "a=b", tokExp{kind: token.Name, s: "a"},
		tokExp{kind: token.Assign}, tokExp{kind: token.Name, s: "b"})
	expectToks(t, "print(x)", tokExp{kind: token.Name, s: "print"},
		tokExp{kind: token.LParen}, tokExp{kind: token.Name, s: "x"},
		tokExp{kind: token.RParen})
}

func TestSingleCharTokens(t *testing.T) {
	// Any byte that is not part of a name/number/string becomes a
	// single-character token with its byte value (official llex default).
	expectToks(t, "?", tokExp{kind: token.Kind('?')})
	expectToks(t, "!", tokExp{kind: token.Kind('!')})
	expectToks(t, "$", tokExp{kind: token.Kind('$')})
	expectToks(t, "@", tokExp{kind: token.Kind('@')})
	expectToks(t, "`", tokExp{kind: token.Kind('`')})
	expectToks(t, "\\", tokExp{kind: token.Kind('\\')})
	expectToks(t, "\x00", tokExp{kind: token.NUL})
	expectToks(t, "\x01", tokExp{kind: token.Kind(1)})
	expectToks(t, "\x7f", tokExp{kind: token.Kind(127)})
	// bytes >= 128 are never alphabetic: each becomes its own token
	expectToks(t, "\xc3\xa9", tokExp{kind: token.Kind(0xc3)}, tokExp{kind: token.Kind(0xa9)})
	expectToks(t, "\xff", tokExp{kind: token.Kind(255)})
	// mixed with names
	expectToks(t, "a?", tokExp{kind: token.Name, s: "a"}, tokExp{kind: token.Kind('?')})
}

func TestPositions(t *testing.T) {
	// line/col of each token
	toks := lexAll(t, "a\n  b\n\n\tc")
	for i, w := range []struct{ line, col int }{
		{1, 1}, {2, 3}, {4, 2}, // "\tc": tab is col 1, 'c' col 2
	} {
		if toks[i].Pos.Line != w.line || toks[i].Pos.Col != w.col {
			t.Errorf("token %d pos = %v, want line %d col %d", i, toks[i].Pos, w.line, w.col)
		}
	}
	// col after spaces and comments
	expectToks(t, "  x", tokExp{kind: token.Name, s: "x", col: 3})
	expectToks(t, "a  +  b",
		tokExp{kind: token.Name, s: "a", col: 1},
		tokExp{kind: token.Plus, col: 4},
		tokExp{kind: token.Name, s: "b", col: 7})
	// comments do not shift the next token's position
	expectToks(t, "-- c\nx", tokExp{kind: token.Name, s: "x", line: 2, col: 1})
	expectToks(t, "x --[[ c ]]\ny",
		tokExp{kind: token.Name, s: "x", col: 1},
		tokExp{kind: token.Name, s: "y", line: 2, col: 1})
}

func TestLineCounting(t *testing.T) {
	// \n, \r, \r\n, \n\r are each ONE line break; \n\n and \r\r are two.
	expectToks(t, "a\nb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 2})
	expectToks(t, "a\rb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 2})
	expectToks(t, "a\r\nb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 2})
	expectToks(t, "a\n\rb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 2})
	expectToks(t, "a\r\rb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 3})
	expectToks(t, "a\n\nb", tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 3})
	// col restarts after each break
	expectToks(t, "ab\r\ncd",
		tokExp{kind: token.Name, s: "ab", col: 1},
		tokExp{kind: token.Name, s: "cd", line: 2, col: 1})
}

func TestEOS(t *testing.T) {
	// empty source: exactly one EOS token
	toks := lexAll(t, "")
	if len(toks) != 1 || toks[0].Kind != token.EOS {
		t.Fatalf("lex \"\": got %v, want [EOS]", describe(toks))
	}
	// whitespace only
	toks = lexAll(t, "  \t\n\r\n")
	if len(toks) != 1 || toks[0].Kind != token.EOS {
		t.Fatalf("lex whitespace: got %v, want [EOS]", describe(toks))
	}
	// EOS is stable: repeated Next keeps returning it
	l := NewString("x")
	if tok, err := l.Next(); err != nil || tok.Kind != token.Name {
		t.Fatalf("first Next = %v %v", tok, err)
	}
	for i := 0; i < 3; i++ {
		tok, err := l.Next()
		if err != nil {
			t.Fatalf("Next after EOS: %v", err)
		}
		if tok.Kind != token.EOS {
			t.Fatalf("Next #%d after EOS = %v, want EOS", i, tok.Kind)
		}
	}
	// Peek at EOS
	l = NewString("")
	tok, err := l.Peek()
	if err != nil || tok.Kind != token.EOS {
		t.Fatalf("Peek on empty = %v %v", tok, err)
	}
	tok, err = l.Next()
	if err != nil || tok.Kind != token.EOS {
		t.Fatalf("Next after Peek(EOS) = %v %v", tok, err)
	}
}

func TestPeek(t *testing.T) {
	l := NewString("a b")
	// repeated Peek returns the same token without consuming
	for i := 0; i < 3; i++ {
		tok, err := l.Peek()
		if err != nil {
			t.Fatalf("Peek #%d: %v", i, err)
		}
		if tok.Kind != token.Name || tok.Str != "a" {
			t.Fatalf("Peek #%d = %v(%q), want Name(a)", i, tok.Kind, tok.Str)
		}
	}
	// Next consumes the peeked token
	tok, err := l.Next()
	if err != nil || tok.Kind != token.Name || tok.Str != "a" {
		t.Fatalf("Next after Peek = %v(%q) %v", tok.Kind, tok.Str, err)
	}
	tok, err = l.Next()
	if err != nil || tok.Kind != token.Name || tok.Str != "b" {
		t.Fatalf("Next = %v(%q) %v", tok.Kind, tok.Str, err)
	}
	// Peek error becomes sticky
	l = NewString("1..2")
	if _, err := l.Peek(); err == nil {
		t.Fatal("Peek on malformed number: want error")
	}
	if _, err := l.Peek(); err == nil {
		t.Fatal("second Peek: want sticky error")
	}
	if _, err := l.Next(); err == nil {
		t.Fatal("Next after failed Peek: want sticky error")
	}
}

func TestStickyError(t *testing.T) {
	src := "x = 1..2"
	l := NewString(src)
	// first two tokens lex fine
	if tok, err := l.Next(); err != nil || tok.Kind != token.Name {
		t.Fatalf("token0 = %v %v", tok, err)
	}
	if tok, err := l.Next(); err != nil || tok.Kind != token.Assign {
		t.Fatalf("token1 = %v %v", tok, err)
	}
	// error is returned and sticky
	_, err1 := l.Next()
	if err1 == nil {
		t.Fatal("want malformed number error")
	}
	_, err2 := l.Next()
	if err1 != err2 {
		t.Fatalf("error not sticky: %v vs %v", err1, err2)
	}
	// All returns partial tokens + error
	toks, err := NewString(src).All()
	if err == nil {
		t.Fatal("All: want error")
	}
	if len(toks) != 2 || toks[0].Kind != token.Name || toks[1].Kind != token.Assign {
		t.Fatalf("All partial = %v, want [Name Assign]", describe(toks))
	}
}

func TestComments(t *testing.T) {
	// short comment
	expectToks(t, "-- comment\nx", tokExp{kind: token.Name, s: "x", line: 2})
	expectToks(t, "x -- trailing", tokExp{kind: token.Name, s: "x"})
	expectToks(t, "--")
	expectToks(t, "-- no newline")
	expectToks(t, "-x", tokExp{kind: token.Minus}, tokExp{kind: token.Name, s: "x"})
	expectToks(t, "- -", tokExp{kind: token.Minus}, tokExp{kind: token.Minus})
	expectToks(t, "a -b", tokExp{kind: token.Name, s: "a"}, tokExp{kind: token.Minus},
		tokExp{kind: token.Name, s: "b"})
	// comment between tokens does not merge them
	expectToks(t, "a--c\n--d\nb",
		tokExp{kind: token.Name, s: "a", line: 1},
		tokExp{kind: token.Name, s: "b", line: 3})
	// long comment
	expectToks(t, "--[[x]]\ny", tokExp{kind: token.Name, s: "y", line: 2})
	expectToks(t, "--[==[a]=]b]==]\nx", tokExp{kind: token.Name, s: "x", line: 2})
	expectToks(t, "--[[\nx]]\ny", tokExp{kind: token.Name, s: "y", line: 3})
	expectToks(t, "--[[a]]]]",
		tokExp{kind: token.RBracket}, tokExp{kind: token.RBracket})
	// "--=[" is NOT a long comment (skip_sep fails) -> short comment
	expectToks(t, "--=[x\ny", tokExp{kind: token.Name, s: "y", line: 2})
	// comment inside expression
	expectToks(t, "1 --[[c]] + 2",
		tokExp{kind: token.Int, i: 1},
		tokExp{kind: token.Plus},
		tokExp{kind: token.Int, i: 2})
}

func TestShebangAndBOM(t *testing.T) {
	// The lexer does NOT skip shebangs or BOMs: official Lua performs
	// that in the file-loading layer (lauxlib.c skipBOM/skipcomment).
	// The lexer sees the raw bytes: '#', '!' and '/' are single-char
	// tokens and 'usr', 'bin', 'lua' are names.
	expectToks(t, "#!/usr/bin/lua\nx",
		tokExp{kind: token.Hash},
		tokExp{kind: token.Kind('!')},
		tokExp{kind: token.Kind('/')},
		tokExp{kind: token.Name, s: "usr"},
		tokExp{kind: token.Kind('/')},
		tokExp{kind: token.Name, s: "bin"},
		tokExp{kind: token.Kind('/')},
		tokExp{kind: token.Name, s: "lua"},
		tokExp{kind: token.Name, s: "x", line: 2})
	// UTF-8 BOM bytes become three single-char tokens
	expectToks(t, "\xef\xbb\xbfx",
		tokExp{kind: token.Kind(0xef)},
		tokExp{kind: token.Kind(0xbb)},
		tokExp{kind: token.Kind(0xbf)},
		tokExp{kind: token.Name, s: "x"})
}

func TestInvalidLongDelimiters(t *testing.T) {
	expectErr(t, "[=abc", "invalid long string delimiter", "'[='", 1)
	expectErr(t, "[==abc", "invalid long string delimiter", "'[=='", 1)
	// skip_sep saves only '[' and the '=' run; the space is never saved
	expectErr(t, "[= x", "invalid long string delimiter", "'[='", 1)
	expectErr(t, "x = 1\ny = [=z", "invalid long string delimiter", "'[='", 2)
}

func TestTooManyLines(t *testing.T) {
	// White-box: drive the line counter to the official MAX_INT limit.
	// Official inclinenumber: ++linenumber >= MAX_INT -> error, no near.
	l := NewString("\n\n")
	l.line = maxLines - 1 // one break away from the limit
	_, err := l.Next()
	if err == nil {
		t.Fatal("want too-many-lines error")
	}
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("error type %T", err)
	}
	if e.Msg != "chunk has too many lines" {
		t.Errorf("Msg = %q", e.Msg)
	}
	if e.Near != "" {
		t.Errorf("Near = %q, want empty (official passes token 0)", e.Near)
	}
	if e.Line != maxLines {
		t.Errorf("Line = %d, want %d", e.Line, maxLines)
	}
	// Error() renders without a near part (official passes token 0)
	if got := e.Error(); got != "2147483647: chunk has too many lines" {
		t.Errorf("Error() = %q", got)
	}
}

func TestAllPartialOnError(t *testing.T) {
	// tokens before the error are still returned
	src := "local x = 1\nlocal y = \"abc\n"
	toks, err := NewString(src).All()
	if err == nil {
		t.Fatal("want unfinished string error")
	}
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("error type %T", err)
	}
	if e.Msg != "unfinished string" {
		t.Errorf("Msg = %q", e.Msg)
	}
	// local x = 1 local y =  then the string prefix
	if len(toks) != 7 {
		t.Fatalf("partial tokens = %d (%v), want 7", len(toks), describe(toks))
	}
}

func TestNewLexerDoesNotCopy(t *testing.T) {
	// documented contract: src must not be modified while in use
	src := []byte("x = 1")
	l := New(src)
	if _, err := l.Next(); err != nil {
		t.Fatal(err)
	}
	if string(src) != "x = 1" {
		t.Fatal("lexer modified src")
	}
}

// TestPumpedLexer covers the ZIO-mirroring pumped input (NewPumped, the
// KI-031 closure): the fill call counts, the sticky EOZ, tokens split
// across chunks, and line/col continuity across chunk boundaries — the
// official geometry the loader's reader pump rides (lzio.c:23-34; probe
// p36 s4 pins it end-to-end).
func TestPumpedLexer(t *testing.T) {
	t.Run("split-token", func(t *testing.T) {
		// The primed chunk ends mid-identifier: the name scan peeks past the
		// end (fill #1), continues in the appended chunk, and the number's
		// end-peek exhausts the second chunk (fill #2 = EOZ). Exactly two
		// fills, then EOS — the official's "retur"+"n 1" shape.
		calls := 0
		l := NewPumped([]byte("retur"), func() ([]byte, bool) {
			calls++
			switch calls {
			case 1:
				return []byte("n 1"), true
			default:
				return nil, false
			}
		})
		toks, err := l.All()
		if err != nil {
			t.Fatalf("All: %v", err)
		}
		if len(toks) != 3 { // NAME "return", NUMBER 1, EOS
			t.Fatalf("got %d tokens, want 3: %v", len(toks), describe(toks))
		}
		if toks[0].Kind != token.Return || toks[0].Str != "return" {
			t.Errorf("tok0 = %v %q, want the Return keyword \"return\"", toks[0].Kind, toks[0].Str)
		}
		if toks[1].Kind != token.Int || toks[1].Int != 1 {
			t.Errorf("tok1 = %v %d, want Int 1", toks[1].Kind, toks[1].Int)
		}
		if toks[2].Kind != token.EOS {
			t.Errorf("tok2 = %v, want EOS", toks[2].Kind)
		}
		if calls != 2 {
			t.Errorf("fill calls = %d, want 2", calls)
		}
	})

	t.Run("sticky-eoz", func(t *testing.T) {
		// After EOZ the fill is never called again (the official parser stops
		// pulling at TK_EOS): repeated Next calls keep returning EOS without
		// touching the reader.
		calls := 0
		l := NewPumped([]byte("x"), func() ([]byte, bool) {
			calls++
			return nil, false
		})
		for i := 0; i < 3; i++ {
			tok, err := l.Next()
			if err != nil {
				t.Fatalf("Next %d: %v", i, err)
			}
			if i == 0 {
				if tok.Kind != token.Name || tok.Str != "x" {
					t.Fatalf("tok0 = %v %q, want Name \"x\"", tok.Kind, tok.Str)
				}
			} else if tok.Kind != token.EOS {
				t.Fatalf("tok%d = %v, want EOS", i, tok.Kind)
			}
		}
		if calls != 1 {
			t.Errorf("fill calls = %d, want 1 (EOZ is sticky)", calls)
		}
	})

	t.Run("empty-chunk-is-eoz", func(t *testing.T) {
		// An ok=true fill returning an empty chunk is EOZ as well (the
		// official lzio.c:31-32 `size == 0` arm): an empty primed source with
		// an empty fill yields EOS only, one fill call.
		calls := 0
		l := NewPumped(nil, func() ([]byte, bool) {
			calls++
			return []byte{}, true
		})
		toks, err := l.All()
		if err != nil {
			t.Fatalf("All: %v", err)
		}
		if len(toks) != 1 || toks[0].Kind != token.EOS {
			t.Fatalf("got %v, want EOS only", describe(toks))
		}
		if calls != 1 {
			t.Errorf("fill calls = %d, want 1", calls)
		}
	})

	t.Run("line-col-across-chunks", func(t *testing.T) {
		// Chunks append to one flat source: the line counter and the column
		// stay exact across the boundary (the official sees one continuous
		// stream through ZIO).
		calls := 0
		l := NewPumped([]byte("a\nb "), func() ([]byte, bool) {
			calls++
			if calls == 1 {
				return []byte("c"), true
			}
			return nil, false
		})
		toks, err := l.All()
		if err != nil {
			t.Fatalf("All: %v", err)
		}
		if len(toks) != 4 { // a, b, c, EOS
			t.Fatalf("got %d tokens, want 4: %v", len(toks), describe(toks))
		}
		if toks[1].Pos.Line != 2 || toks[1].Pos.Col != 1 {
			t.Errorf("b at %d:%d, want 2:1", toks[1].Pos.Line, toks[1].Pos.Col)
		}
		if toks[2].Pos.Line != 2 || toks[2].Pos.Col != 3 {
			t.Errorf("c at %d:%d, want 2:3 (continues the primed line)", toks[2].Pos.Line, toks[2].Pos.Col)
		}
		// Two fills: the name scan's end-peek past "c" exhausts the appended
		// chunk (fill #2 = EOZ, sticky).
		if calls != 2 {
			t.Errorf("fill calls = %d, want 2", calls)
		}
	})
}
