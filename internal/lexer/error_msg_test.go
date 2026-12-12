package lexer

import "testing"

// TestErrorRendering checks the official message composition:
// luaG_addinfo produces "chunk:line: msg" and lexerror appends
// " near X" only when a token is passed (token 0 -> no near part).
func TestErrorRendering(t *testing.T) {
	e := &Error{Msg: "malformed number", Near: "'1..2'", Line: 3, Col: 7}
	if got := e.Error(); got != "3: malformed number near '1..2'" {
		t.Errorf("Error() = %q", got)
	}
	if got := e.FormatChunked("t.lua"); got != "t.lua:3: malformed number near '1..2'" {
		t.Errorf("FormatChunked = %q", got)
	}
	if got := e.FormatChunked(`[string "..."]`); got != `[string "..."]:3: malformed number near '1..2'` {
		t.Errorf("FormatChunked = %q", got)
	}
	// no near part (official passes token 0, e.g. "chunk has too many lines")
	e2 := &Error{Msg: "chunk has too many lines", Line: 2147483647}
	if got := e2.Error(); got != "2147483647: chunk has too many lines" {
		t.Errorf("Error() = %q", got)
	}
	if got := e2.FormatChunked("@file.lua"); got != "@file.lua:2147483647: chunk has too many lines" {
		t.Errorf("FormatChunked = %q", got)
	}
}

// TestAllLexerMessages verifies every official lexer error message exists
// with the exact official wording (llex.c), each triggered once. Payload
// tokens (strings/numbers) render their lexer buffer wrapped in single
// quotes (txtToken "'%s'"); TK_EOS renders unquoted "<eof>"; token 0
// renders nothing at all.
func TestAllLexerMessages(t *testing.T) {
	tests := []struct {
		src  string
		msg  string
		near string
	}{
		{"1..2", "malformed number", "'1..2'"},
		{"\"abc", "unfinished string", "<eof>"},
		{"[=x", "invalid long string delimiter", "'[='"},
		{"\"\\q\"", "invalid escape sequence", `'"\q'`},
		{"\"\\x4\"", "hexadecimal digit expected", `'"\x4"'`},
		{"\"\\256\"", "decimal escape too large", `'"\256"'`},
		{"\"\\u\"", "missing '{'", `'"\u"'`},
		{"\"\\u{4\"", "missing '}'", `'"\u{4"'`},
		{"\"\\u{80000000}\"", "UTF-8 value too large", `'"\u{80000000'`},
		{"[[x", "unfinished long string (starting at line 1)", "<eof>"},
		{"--[[x", "unfinished long comment (starting at line 1)", "<eof>"},
	}
	for _, tt := range tests {
		t.Run(tt.msg, func(t *testing.T) {
			expectErr(t, tt.src, tt.msg, tt.near, 1)
		})
	}
	// "chunk has too many lines" is covered by TestTooManyLines (needs
	// 2^31-1 lines to trigger naturally).
}

// TestErrorNearVariants checks the near-fragment rendering rules that
// official txtToken applies per error class: payloads (strings/numbers)
// render the lexer buffer quoted; EOF renders unquoted; token 0 renders
// nothing at all.
func TestErrorNearVariants(t *testing.T) {
	// string payload: buffer content (delimiter + decoded so far)
	e := lexErr(t, "\"ab\ncd") // raw newline closes the buffer at "ab
	if e.Near != `'"ab'` {
		t.Errorf("near = %q, want %q", e.Near, `'"ab'`)
	}
	// number payload: the collected numeral text
	e = lexErr(t, "1.2.3")
	if e.Near != "'1.2.3'" {
		t.Errorf("near = %q, want '1.2.3'", e.Near)
	}
	// delimiter payload for invalid long string delimiter
	e = lexErr(t, "[==x")
	if e.Near != "'[=='" {
		t.Errorf("near = %q, want '[=='", e.Near)
	}
}
