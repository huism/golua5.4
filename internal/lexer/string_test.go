package lexer

import (
	"testing"

	"github.com/huism/golua54/internal/token"
)

// expectString checks a string-literal token. Raw (the official lexer
// buffer) is delimiter + DECODED content + delimiter — not the source
// text — so it is computed from the expected value and delimiter.
func expectString(t *testing.T, src, str string) {
	t.Helper()
	delim := src[0]
	raw := string([]byte{delim}) + str + string([]byte{delim})
	expectToks(t, src, tokExp{kind: token.String, s: str, raw: raw})
}

func TestShortStrings(t *testing.T) {
	expectString(t, `""`, "")
	expectString(t, `"" `, "")
	expectString(t, `'a'`, "a")
	expectString(t, `"abc"`, "abc")
	expectString(t, `'abc'`, "abc")
	// escaped delimiters
	expectString(t, "\"a\\\"b\"", `a"b`)
	expectString(t, `'a\'b'`, `a'b`)
	expectString(t, "\"\\'\"", `'`)
	// `"\"'"` decodes to: escaped double-quote then a single quote
	expectString(t, "\"\\\"'\"", "\"'")
	// escaped backslash: `\\n` decodes to backslash + 'n'
	expectString(t, "\"\\\\n\"", `\n`)
	expectString(t, "\"\\\\\"", `\`)
	expectString(t, "\"\\\"\"", `"`)
	// decoded content stays in Raw (official buffer semantics)
	expectString(t, "\"\\n\"", "\n")
	expectString(t, "\"\\t\"", "\t")
	// strings adjacent to other tokens
	expectToks(t, `"a".."b"`,
		tokExp{kind: token.String, s: "a", raw: `"a"`},
		tokExp{kind: token.Concat},
		tokExp{kind: token.String, s: "b", raw: `"b"`})
}

func TestEscapeSequences(t *testing.T) {
	tests := []struct {
		src  string // Go source of the literal
		str  string // expected decoded value
		what string
	}{
		{"\"\\a\"", "\a", ` \a`},
		{"\"\\b\"", "\b", ` \b`},
		{"\"\\f\"", "\f", ` \f`},
		{"\"\\n\"", "\n", ` \n`},
		{"\"\\r\"", "\r", ` \r`},
		{"\"\\t\"", "\t", ` \t`},
		{"\"\\v\"", "\v", ` \v`},
		{"\"\\x41\"", "A", ` \x41`},
		{"\"\\x00\"", "\x00", ` \x00`},
		{"\"\\xff\"", "\xff", ` \xff`},
		{"\"\\x0a\"", "\n", ` \x0a`},
		{"\"\\x0A\"", "\n", ` \x0A`},
		{"\"\\65\"", "A", ` \65`},
		{"\"\\0\"", "\x00", ` \0`},
		{"\"\\007\"", "\a", ` \007`},
		{"\"\\000\"", "\x00", ` \000`},
		{"\"\\255\"", "\xff", ` \255`},
		{"\"\\1234\"", "{4", ` \1234 (max 3 digits, then literal '4')`},
		{"\"\\9\"", "\t", ` \9 (single digit)`},
		{"\"\\8\"", "\x08", ` \8 (single digit, <= 255)`},
		{"\"\\u{41}\"", "A", ` \u{41}`},
		{"\"\\u{0}\"", "\x00", ` \u{0}`},
		{"\"\\u{1F600}\"", "\U0001F600", ` \u{1F600}`},
		// mechanical UTF-8 encoding (NOT Unicode validation): values above
		// U+10FFFF are encoded anyway, matching luaO_utf8esc's do/mfb loop.
		// 0x7FFFFFFF needs five continuation bytes and first byte
		// (~0x1 << 1) | 0x1 = 0xFD — verified vs reference (253 191 ...).
		{"\"\\u{110000}\"", "\xf4\x90\x80\x80", ` \u{110000} -> F4 90 80 80`},
		{"\"\\u{7FFFFFFF}\"", "\xfd\xbf\xbf\xbf\xbf\xbf", ` \u{7FFFFFFF} -> FD BF BF BF BF BF`},
		{"\"\\u{D800}\"", "\xed\xa0\x80", ` \u{D800} (surrogate encoded mechanically)`},
	}
	for _, tt := range tests {
		t.Run(tt.what, func(t *testing.T) {
			expectString(t, tt.src, tt.str)
		})
	}
}

func TestEscapeErrors(t *testing.T) {
	// Payload tokens render their lexer buffer wrapped in single quotes
	// (official txtToken: "'%s'"), and esccheck saves the offending byte
	// into the buffer before erroring (EOZ never). Every near below was
	// verified against the reference (differential corpus + luac probes).
	tests := []struct {
		src  string
		msg  string
		near string
		line int
	}{
		// invalid escape: the offending char is saved into the buffer
		{"\"\\q\"", "invalid escape sequence", `'"\q'`, 1},
		{"\"\\ \"", "invalid escape sequence", `'"\ '`, 1},
		{"\"\\Z\"", "invalid escape sequence", `'"\Z'`, 1},
		// \x: both digits required (the offending byte is saved)
		{"\"\\x4\"", "hexadecimal digit expected", `'"\x4"'`, 1},
		{"\"\\x\"", "hexadecimal digit expected", `'"\x"'`, 1},
		{"\"\\x4z\"", "hexadecimal digit expected", `'"\x4z'`, 1},
		// decimal escapes
		{"\"\\256\"", "decimal escape too large", `'"\256"'`, 1},
		{"\"\\999\"", "decimal escape too large", `'"\999"'`, 1},
		{"\"\\400\"", "decimal escape too large", `'"\400"'`, 1},
		// \u{...}
		{"\"\\u\"", "missing '{'", `'"\u"'`, 1},
		{"\"\\u0041\"", "missing '{'", `'"\u0'`, 1},
		{"\"\\u{\"", "hexadecimal digit expected", `'"\u{"'`, 1},
		{"\"\\u{x}\"", "hexadecimal digit expected", `'"\u{x'`, 1},
		{"\"\\u{4\"", "missing '}'", `'"\u{4"'`, 1},
		{"\"\\u{41x}\"", "missing '}'", `'"\u{41x'`, 1},
		{"\"\\u{41\"", "missing '}'", `'"\u{41"'`, 1},
		{"\"\\u{80000000}\"", "UTF-8 value too large", `'"\u{80000000'`, 1},
		{"\"\\u{100000000}\"", "UTF-8 value too large", `'"\u{100000000'`, 1},
		// line tracking through errors
		{"x = 1\ny = \"\\q\"", "invalid escape sequence", `'"\q'`, 2},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			expectErr(t, tt.src, tt.msg, tt.near, tt.line)
		})
	}
}

func TestEscapeEOF(t *testing.T) {
	// backslash at EOF: official `case EOZ: goto no_save`, then the loop
	// raises "unfinished string" with TK_EOS -> near <eof>
	expectErr(t, "\"abc\\", "unfinished string", "<eof>", 1)
	// escape errors at EOF: EOZ is not saved into the buffer
	expectErr(t, "\"\\x4", "hexadecimal digit expected", `'"\x4'`, 1)
	expectErr(t, "\"\\x", "hexadecimal digit expected", `'"\x'`, 1)
	expectErr(t, "\"\\u", "missing '{'", `'"\u'`, 1)
	expectErr(t, "\"\\u{", "hexadecimal digit expected", `'"\u{'`, 1)
	expectErr(t, "\"\\u{4", "missing '}'", `'"\u{4'`, 1)
	// \z at EOF: nothing left to skip; the loop then hits EOZ
	expectErr(t, "\"a\\z", "unfinished string", "<eof>", 1)
}

func TestUnfinishedStrings(t *testing.T) {
	// EOF without closing quote -> near <eof>
	expectErr(t, "\"abc", "unfinished string", "<eof>", 1)
	expectErr(t, "'abc", "unfinished string", "<eof>", 1)
	// raw newline: official errors with TK_STRING -> near = '<buffer>'
	expectErr(t, "\"abc\n", "unfinished string", `'"abc'`, 1)
	expectErr(t, "\"abc\r", "unfinished string", `'"abc'`, 1)
	expectErr(t, "x = 1\ny = \"abc\nnext", "unfinished string", `'"abc'`, 2)
	// decoded content (spaces etc.) stays in the error buffer
	expectErr(t, "\"a b\nc", "unfinished string", `'"a b'`, 1)
	// a decoded newline inside the buffer is part of the near rendering
	expectErr(t, "\"a\\nb\n", "unfinished string", "'\"a\nb'", 1)
	// but at EOF the near is always <eof>, whatever the buffer holds
	expectErr(t, "\"a\\nb", "unfinished string", "<eof>", 1)
}

func TestLineContinuation(t *testing.T) {
	// \<newline> yields '\n'; \<CR><LF> and \<CR> also yield '\n'
	expectString(t, "\"a\\\nb\"", "a\nb")
	expectString(t, "\"a\\\r\nb\"", "a\nb")
	expectString(t, "\"a\\\rb\"", "a\nb")
	// line counting: a continuation advances the line counter (verified
	// vs reference: the token after the string lands on line 3)
	expectToks(t, "\"a\\\nb\"\nx",
		tokExp{kind: token.String, s: "a\nb", line: 1},
		tokExp{kind: token.Name, s: "x", line: 3})
	// multiple continuations
	expectString(t, "\"a\\\nb\\\nc\"", "a\nb\nc")
	// continuation at the very start
	expectString(t, "\"\\\n\"", "\n")
}

func TestZapEscape(t *testing.T) {
	// \z skips the following span of spaces (incl. newlines); skipped
	// whitespace never enters the buffer
	expectString(t, "\"a\\z   b\"", "ab")
	expectString(t, "\"a\\z\n\nb\"", "ab")
	expectString(t, "\"a\\z \t\v\f\n\r b\"", "ab")
	// \z before the closing quote
	expectString(t, "\"a\\z\"", "a")
	// line counter advances over skipped newlines (verified vs reference)
	expectToks(t, "\"a\\z\n\nb\"\nx",
		tokExp{kind: token.String, s: "ab", line: 1},
		tokExp{kind: token.Name, s: "x", line: 4})
	// \z at EOF handled in TestEscapeEOF
}

func TestBinaryContent(t *testing.T) {
	// raw control bytes (other than newline) are allowed in strings
	expectString(t, "\"a\x01b\"", "a\x01b")
	// NUL bytes are preserved (Lua strings are clean byte sequences)
	expectString(t, "\"a\x00b\"", "a\x00b")
	expectString(t, "\"\x00\"", "\x00")
	// bytes >= 128: no UTF-8 validation
	expectString(t, "\"\xc3\xa9\"", "\xc3\xa9")
	expectString(t, "\"\xff\xfe\"", "\xff\xfe")
	// \0 escape produces a real NUL
	expectString(t, "\"a\\0b\"", "a\x00b")
}
