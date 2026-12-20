// Package token defines the lexical token set of Lua 5.4.
//
// Token kinds mirror the official Lua 5.4.9 lexer (src/llex.h):
//
//   - Single-character tokens are represented by their byte value (0..255),
//     exactly like official Lua, where FIRST_RESERVED is 257. This lets the
//     lexer return any byte (including control characters and bytes >= 128)
//     as a single-character token, and lets error rendering distinguish
//     printable characters ('X') from control/high bytes ('<\NNN>').
//   - Reserved words occupy 257..278 in the official enumeration order.
//   - Multi-character operators/symbols occupy 279..288.
//   - EOS (end of source) is 289; payload kinds (number/integer/name/string)
//     are 290..293.
//
// The numeric layout is not required by any Go code path, but matching the
// official ordering keeps cross-referencing with the C source and the
// compatibility documentation straightforward.
package token

import (
	"fmt"
	"strconv"
)

// Kind identifies a lexical token.
type Kind int

// Single-character token kinds are byte values. Named constants are provided
// for the characters that carry meaning in Lua; any other byte reaching the
// lexer's default branch is represented as Kind(b) directly.
const (
	NUL       Kind = 0   // raw NUL byte in source (renders as '<\0>')
	Assign    Kind = '=' // =
	Plus      Kind = '+' // +
	Minus     Kind = '-' // -
	Star      Kind = '*' // *
	Slash     Kind = '/' // /
	Percent   Kind = '%' // %
	Caret     Kind = '^' // ^
	Hash      Kind = '#' // # (length operator)
	BitAnd    Kind = '&' // &
	BitOr     Kind = '|' // |
	BitXor    Kind = '~' // ~ (binary xor; unary bitwise not)
	Less      Kind = '<' // <
	Greater   Kind = '>' // >
	LParen    Kind = '(' // (
	RParen    Kind = ')' // )
	LBrace    Kind = '{' // {
	RBrace    Kind = '}' // }
	LBracket  Kind = '[' // [
	RBracket  Kind = ']' // ]
	Semicolon Kind = ';' // ;
	Colon     Kind = ':' // :
	Comma     Kind = ',' // ,
	Dot       Kind = '.' // .
)

// firstReserved is the kind value of the first reserved word, matching
// official Lua's FIRST_RESERVED (UCHAR_MAX + 1 = 257).
const firstReserved Kind = 257

// Reserved words, in official enumeration order (enum RESERVED, llex.h).
const (
	And Kind = iota + firstReserved
	Break
	Do
	Else
	Elseif
	End
	False
	For
	Function
	Goto
	If
	In
	Local
	Nil
	Not
	Or
	Repeat
	Return
	Then
	True
	Until
	While
)

// numReserved is the number of reserved words (official NUM_RESERVED).
const numReserved = int(While) - int(firstReserved) + 1

// Multi-character operators and symbols, in official enumeration order
// (TK_IDIV .. TK_DBCOLON).
const (
	IDiv   Kind = iota + While + 1 // //
	Concat                         // ..
	Dots                           // ...
	Eq                             // ==
	Ge                             // >=
	Le                             // <=
	Ne                             // ~=
	Shl                            // <<
	Shr                            // >>
	DColon                         // ::
)

// EOS is the end-of-source token (official TK_EOS). It is a real token:
// the parser checks for it explicitly.
const EOS Kind = iota + DColon + 1

// Payload kinds carry a value in the Token (official TK_FLT, TK_INT,
// TK_NAME, TK_STRING — same relative order).
const (
	Flt    Kind = iota + EOS + 1 // floating-point numeral
	Int                          // integer numeral
	Name                         // identifier (non-reserved)
	String                       // string literal
)

// lastFixed is the largest kind whose rendering is fixed text (official
// rule: token < TK_EOS renders as "'<fixed>'").
const lastFixed = EOS

// keywords maps reserved words to their kinds.
var keywords = map[string]Kind{
	"and": And, "break": Break, "do": Do, "else": Else, "elseif": Elseif,
	"end": End, "false": False, "for": For, "function": Function,
	"goto": Goto, "if": If, "in": In, "local": Local, "nil": Nil,
	"not": Not, "or": Or, "repeat": Repeat, "return": Return,
	"then": Then, "true": True, "until": Until, "while": While,
}

// LookupKeyword reports whether s is a Lua 5.4 reserved word and returns
// its kind.
func LookupKeyword(s string) (Kind, bool) {
	k, ok := keywords[s]
	return k, ok
}

// fixedText returns the canonical fixed text for kinds whose rendering does
// not depend on token payload (reserved words, multi-char operators, EOS,
// and the payload-kind placeholder names used by official luaX_tokens).
// For single-character kinds it returns the character itself (printable) or
// a "<\NNN>" form (non-printable), without surrounding quotes.
func fixedText(k Kind) string {
	switch {
	case k < firstReserved:
		if isPrintByte(byte(k)) {
			return string([]byte{byte(k)})
		}
		return fmt.Sprintf(`<\%d>`, int(k))
	case k <= lastFixed:
		// Reserved words and multi-char operators, official order.
		// The range is guaranteed by the case condition: fixedNames has
		// exactly numReserved + 10 + 1 (EOS) entries.
		return fixedNames[int(k)-int(firstReserved)]
	default:
		// Payload kinds: placeholder names from official luaX_tokens.
		switch k {
		case Flt:
			return "<number>"
		case Int:
			return "<integer>"
		case Name:
			return "<name>"
		case String:
			return "<string>"
		default:
			return "?" // out-of-range kind (tooling safety)
		}
	}
}

// fixedNames lists the fixed texts for reserved words and multi-character
// operators in official luaX_tokens order (llex.c).
var fixedNames = []string{
	"and", "break", "do", "else", "elseif",
	"end", "false", "for", "function", "goto", "if",
	"in", "local", "nil", "not", "or", "repeat",
	"return", "then", "true", "until", "while",
	"//", "..", "...", "==", ">=", "<=", "~=",
	"<<", ">>", "::", "<eof>",
}

// String returns the canonical text of the kind (used by tooling,
// disassemblers and error rendering). It never includes the surrounding
// quotes that official error messages add; see Near for that.
func (k Kind) String() string { return fixedText(k) }

// TokenText returns the rendering of a kind as used by official Lua 5.4.9
// parser error messages ("%s expected" via error_expected, and the
// check_match complex form), mirroring luaX_token2str (llex.c):
//
//   - Kinds below EOS render quoted: printable single characters as 'c',
//     non-printable ones as '<\NNN>', reserved words and multi-character
//     operators as 'and', '..', '::'.
//   - EOS and the payload kinds render bare: <eof>, <number>, <integer>,
//     <name>, <string>.
//
// The quoted/bare split is observable: the official parser reports
// "<eof> expected" for a missing end-of-source token but "'end' expected"
// for a missing 'end' (verified against reference probes). TokenText is
// distinct from Token.Near: Near renders a specific token (payload tokens
// show their source text), TokenText renders a kind alone.
func TokenText(k Kind) string {
	if k < 0 || int(k) > int(String) {
		return "?" // out-of-range kind (tooling safety; the lexer never produces one)
	}
	if k < EOS {
		return "'" + fixedText(k) + "'"
	}
	return fixedText(k)
}

// IsReserved reports whether k is one of the 22 reserved words.
func (k Kind) IsReserved() bool {
	return k >= firstReserved && k <= firstReserved+Kind(numReserved-1)
}

// IsSingleChar reports whether k is a single-character token (byte value).
func (k Kind) IsSingleChar() bool { return k < firstReserved }

// Position is a source location. Lines and columns are 1-based.
//
// Official Lua reports line numbers only; the column is a golua54 extension
// for tooling and diagnostics. It never changes user-visible Lua error
// messages (which keep the official "chunk:line: msg" layout).
type Position struct {
	Line int
	Col  int
}

// Token is a single lexical token.
type Token struct {
	Kind Kind
	Pos  Position // start position of the token
	// EndLine is the source line at which the token's lexing COMPLETED —
	// for a multi-line long string, the line of its closing bracket; for a
	// short string, the line lexing finished on when a '\' continuation or
	// '\z' zap crossed lines. The official lexer advances ls->linenumber
	// per embedded newline (read_long_string / read_string -> inclinenumber,
	// llex.c), and luaX_next captures that value into ls->lastline when the
	// token is consumed, so the "line" of a multi-line token for
	// line-attribution purposes is its END line (CLI-003 K family + review
	// L1, 2026-12-20). Long strings always set it; short strings set it
	// only when they crossed lines; every other kind is single-line and
	// leaves it 0, so EndLineOrStart falls back to Pos.Line.
	EndLine int

	// Payload (valid per Kind):
	Int   int64   // Kind == Int
	Float float64 // Kind == Flt
	Str   string  // Kind == Name: identifier; Kind == String: decoded value
	Raw   string  // Kind == Int/Flt: source text of the numeral;
	// Kind == String: the full literal text between and including
	// delimiters, with decoded content (official lexer buffer), e.g.
	// `"a\nb"` or `[==[a]==]`. Used for official-style error rendering.
}

// EndLineOrStart returns the line the official ls->linenumber rests on
// once the token has been lexed: EndLine for string tokens that completed
// on a later line (multi-line long strings; short strings whose '\'
// continuation or '\z' zap crossed lines), Pos.Line for every other token.
// This is the value luaX_next records into ls->lastline when the token is
// consumed (llex.c:566), and the line official Lua reports for errors
// raised while the token is current (luaX_syntaxerror).
func (t Token) EndLineOrStart() int {
	if t.EndLine != 0 {
		return t.EndLine
	}
	return t.Pos.Line
}

// Near renders the token the way official Lua renders it inside error
// messages ("... near X"), mirroring luaX_token2str/txtToken (llex.c):
//
//   - EOS renders as <eof> (unquoted).
//   - Name/String/Int/Flt render as '<payload text>': for strings, Raw is
//     the lexer buffer content (delimiters + decoded content), exactly
//     what official txtToken prints.
//   - Reserved words, multi-char operators and printable single characters
//     render quoted: 'and', '..', '$'.
//   - Non-printable single characters (control bytes, bytes >= 128) render
//     quoted in '<\NNN>' decimal form: '<\197>', '<\0>'.
func (t Token) Near() string {
	switch t.Kind {
	case EOS:
		return "<eof>"
	case Name, String, Int, Flt:
		if t.Kind == Name {
			return "'" + t.Str + "'"
		}
		return "'" + t.Raw + "'"
	default:
		if t.Kind.IsSingleChar() && !isPrintByte(byte(t.Kind)) {
			return fmt.Sprintf("'<\\%d>'", int(t.Kind))
		}
		return "'" + t.Kind.String() + "'"
	}
}

// isPrintByte reports whether b is printable in the C locale sense used by
// official Lua's lisprint (0x20..0x7E). Bytes >= 128 are never printable
// (the default ctype table marks them NONA/non-print).
func isPrintByte(b byte) bool { return b >= 0x20 && b <= 0x7E }

// QuoteEscape returns s quoted with Go-style escaping for use in test
// failures and diagnostics (not part of Lua semantics).
func QuoteEscape(s string) string { return strconv.Quote(s) }
