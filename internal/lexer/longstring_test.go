package lexer

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/token"
)

// expectLongString checks a long-string token. Raw is the official lexer
// buffer: opening delimiter + NORMALIZED content + closing delimiter.
// A leading newline after the opening bracket is skipped without being
// saved, and embedded breaks are stored as '\n' — so Raw can differ from
// the source text.
func expectLongString(t *testing.T, src, str, raw string) {
	t.Helper()
	expectToks(t, src, tokExp{kind: token.String, s: str, raw: raw})
}

func TestLongStrings(t *testing.T) {
	expectLongString(t, "[[]]", "", "[[]]")
	expectLongString(t, "[[abc]]", "abc", "[[abc]]")
	expectLongString(t, "[==[abc]==]", "abc", "[==[abc]==]")
	expectLongString(t, "[====[abc]====]", "abc", "[====[abc]====]")
	expectLongString(t, "[[a b c]]", "a b c", "[[a b c]]")
	// embedded brackets that are not the closer
	expectLongString(t, "[[a]b[c]]", "a]b[c", "[[a]b[c]]")
	expectLongString(t, "[==[a]=]b]==]", "a]=]b", "[==[a]=]b]==]") // verified vs reference
	expectLongString(t, "[==[a]]b]==]", "a]]b", "[==[a]]b]==]")    // ']]' != ']==]' at level 2
	expectLongString(t, "[=[a]]b]=]", "a]]b", "[=[a]]b]=]")        // ']]' != ']=] at level 1
	// a level-1 string closes at the FIRST ']=]'; anything after it is
	// separate tokens (verified vs reference: print([=[a]=]b]=]) ->
	// ')' expected near 'b')
	expectToks(t, "[=[a]=]b]=]",
		tokExp{kind: token.String, s: "a", raw: "[=[a]=]"},
		tokExp{kind: token.Name, s: "b"},
		tokExp{kind: token.RBracket},
		tokExp{kind: token.Assign},
		tokExp{kind: token.RBracket})
	// [[[]]] -> String("[") followed by ONE RBracket: the string consumes
	// '[', '[', '[', ']', ']' and the sixth ']' is a stray token (verified
	// vs reference: "unexpected symbol near ']'")
	expectToks(t, "[[[]]]",
		tokExp{kind: token.String, s: "[", raw: "[[[]]"},
		tokExp{kind: token.RBracket})
	// long string among other tokens
	expectToks(t, "f[[x]]",
		tokExp{kind: token.Name, s: "f"},
		tokExp{kind: token.String, s: "x", raw: "[[x]]"})
}

func TestLongStringLeadingNewline(t *testing.T) {
	// a newline immediately after the opening bracket is skipped — and
	// NOT saved into the buffer (Raw differs from source)
	expectLongString(t, "[[\nabc]]", "abc", "[[abc]]")
	expectLongString(t, "[[\r\nabc]]", "abc", "[[abc]]")
	expectLongString(t, "[[\rabc]]", "abc", "[[abc]]")
	// only the FIRST newline is skipped
	expectLongString(t, "[[\n\nabc]]", "\nabc", "[[\nabc]]")
	// the skip advances the line counter (verified vs reference: the token
	// after the long string lands on line 3); the token keeps its start line
	expectToks(t, "[[\nx]]\ny",
		tokExp{kind: token.String, s: "x", raw: "[[x]]", line: 1},
		tokExp{kind: token.Name, s: "y", line: 3})
}

func TestLongStringNormalization(t *testing.T) {
	// embedded breaks are normalized to '\n' in the value AND in Raw
	expectLongString(t, "[[a\nb]]", "a\nb", "[[a\nb]]")
	expectLongString(t, "[[a\r\nb]]", "a\nb", "[[a\nb]]")
	expectLongString(t, "[[a\rb]]", "a\nb", "[[a\nb]]")
	// inclinenumber skips a PAIRED break: '\n\r' is ONE break (one '\n'
	// saved), '\r\r' is two (verified vs reference: #s == 3 for [[a\n\rb]])
	expectLongString(t, "[[a\n\rb]]", "a\nb", "[[a\nb]]")
	expectLongString(t, "[[a\r\rb]]", "a\n\nb", "[[a\n\nb]]")
	// multi-line content: positions stay exact
	// "[[\nab\ncd]]\nx": line1 "[[", line2 "ab", line3 "cd]]", line4 "x"
	expectToks(t, "[[\nab\ncd]]\nx",
		tokExp{kind: token.String, s: "ab\ncd", line: 1},
		tokExp{kind: token.Name, s: "x", line: 4})
}

func TestLongStringBinary(t *testing.T) {
	expectLongString(t, "[[a\x00b]]", "a\x00b", "[[a\x00b]]")
	expectLongString(t, "[[\xff\xfe]]", "\xff\xfe", "[[\xff\xfe]]")
	// control bytes other than newline are kept verbatim
	expectLongString(t, "[[a\x01b]]", "a\x01b", "[[a\x01b]]")
}

func TestLongStringErrors(t *testing.T) {
	expectErr(t, "[[abc", "unfinished long string (starting at line 1)", "<eof>", 1)
	expectErr(t, "[==[abc", "unfinished long string (starting at line 1)", "<eof>", 1)
	// starting line is the line of the opening bracket; the reported line
	// is where EOF was reached (official lexerror uses the current line)
	expectErr(t, "x = 1\ny = 2\nz = [[abc\n", "unfinished long string (starting at line 3)", "<eof>", 4)
	expectErr(t, "[[\n\nabc", "unfinished long string (starting at line 1)", "<eof>", 3)
	// a shorter closing bracket does not close a higher level
	expectErr(t, "[==[abc]]", "unfinished long string (starting at line 1)", "<eof>", 1)
	expectErr(t, "[=[abc]", "unfinished long string (starting at line 1)", "<eof>", 1)
}

func TestLongComments(t *testing.T) {
	// long comments produce no tokens
	expectToks(t, "--[[x]]")
	expectToks(t, "--[==[a]=]b]==]")
	expectToks(t, "--[[x]]\ny", tokExp{kind: token.Name, s: "y", line: 2})
	expectToks(t, "--[==[a]=]b]==]\nx", tokExp{kind: token.Name, s: "x", line: 2})
	// leading newline skip + line tracking
	expectToks(t, "--[[\nx]]\ny", tokExp{kind: token.Name, s: "y", line: 3})
	// ']]' does not close level 2
	expectToks(t, "--[==[a]]b]==]\nx", tokExp{kind: token.Name, s: "x", line: 2})
	// comment between tokens
	expectToks(t, "1 --[[c]] + 2",
		tokExp{kind: token.Int, i: 1},
		tokExp{kind: token.Plus},
		tokExp{kind: token.Int, i: 2})
	// "--=[" is a short comment (skip_sep fails inside a comment)
	expectToks(t, "--=[x\ny", tokExp{kind: token.Name, s: "y", line: 2})
	// closing bracket run longer than needed
	expectToks(t, "--[[a]]]]",
		tokExp{kind: token.RBracket},
		tokExp{kind: token.RBracket})
}

func TestLongCommentErrors(t *testing.T) {
	expectErr(t, "--[[x", "unfinished long comment (starting at line 1)", "<eof>", 1)
	expectErr(t, "--[==[x", "unfinished long comment (starting at line 1)", "<eof>", 1)
	expectErr(t, "x = 1\n--[[y\nz", "unfinished long comment (starting at line 2)", "<eof>", 3)
	expectErr(t, "--[==[x]]", "unfinished long comment (starting at line 1)", "<eof>", 1)
}

func TestLongStringLevels(t *testing.T) {
	// every level 0..6 works symmetrically
	for level := 0; level <= 6; level++ {
		eq := strings.Repeat("=", level)
		src := "[" + eq + "[x]" + eq + "]"
		t.Run(src, func(t *testing.T) {
			expectLongString(t, src, "x", src)
		})
		// a truncated closing bracket does not close the string
		bad := "[" + eq + "[x]" + eq
		expectErr(t, bad, "unfinished long string (starting at line 1)", "<eof>", 1)
	}
}

// TestLongStringEndLine pins Token.EndLine: the line the official lexer's
// ls->linenumber rests on when the token's lexing completes.
// read_long_string advances the line counter per embedded newline
// (inclinenumber, llex.c), so a multi-line long string carries its
// CLOSING line; luaX_next captures that into ls->lastline (CLI-003 K
// family, 2026-12-20). Pos.Line stays the START line for diagnostics;
// only long strings set EndLine (every other kind is single-line and
// leaves it 0, so EndLineOrStart falls back to Pos.Line).
func TestLongStringEndLine(t *testing.T) {
	// multi-line: Pos.Line is the start, EndLine the closing line
	toks := lexAll(t, "x = [[a\nb]]\n")
	if toks[2].Kind != token.String {
		t.Fatalf("token 2 = %v, want String", lastKind(toks))
	}
	if toks[2].Pos.Line != 1 {
		t.Errorf("Pos.Line = %d, want 1 (start line)", toks[2].Pos.Line)
	}
	if toks[2].EndLine != 2 {
		t.Errorf("EndLine = %d, want 2 (closing line)", toks[2].EndLine)
	}
	if got := toks[2].EndLineOrStart(); got != 2 {
		t.Errorf("EndLineOrStart = %d, want 2", got)
	}
	// a leading newline is skipped but still counts toward the line
	toks = lexAll(t, "[[\n\nab\ncd]]\n")
	if toks[0].Pos.Line != 1 || toks[0].EndLine != 4 {
		t.Errorf("leading-newline string: Pos.Line=%d EndLine=%d, want 1/4",
			toks[0].Pos.Line, toks[0].EndLine)
	}
	// \r\n counts as ONE line (official inclinenumber pairs the break)
	toks = lexAll(t, "[[a\r\nb]]")
	if toks[0].EndLine != 2 {
		t.Errorf("CRLF EndLine = %d, want 2", toks[0].EndLine)
	}
	// single-line long string: EndLine equals the start line
	toks = lexAll(t, "[[abc]]")
	if toks[0].EndLine != toks[0].Pos.Line {
		t.Errorf("single-line EndLine = %d, want Pos.Line = %d",
			toks[0].EndLine, toks[0].Pos.Line)
	}
	// non-long-string tokens leave EndLine zero
	toks = lexAll(t, `"s" xyz`)
	if toks[0].EndLine != 0 || toks[1].EndLine != 0 {
		t.Errorf("short string/name EndLine = %d/%d, want 0/0",
			toks[0].EndLine, toks[1].EndLine)
	}
	if got := toks[0].EndLineOrStart(); got != toks[0].Pos.Line {
		t.Errorf("EndLineOrStart = %d, want Pos.Line = %d", got, toks[0].Pos.Line)
	}
}
