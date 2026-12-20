package parser

import "fmt"

// Error is a syntax (parse-time) error.
//
// Field semantics mirror official Lua 5.4.9 (lparser.c + llex.c):
//
//   - Msg is the message without chunk prefix ("'end' expected",
//     "unexpected symbol", "syntax error", "C stack overflow", ...).
//   - Near is the rendered "near X" fragment, following the official
//     txtToken rules (see token.Token.Near). It is empty for the
//     semantic-error family, which official Lua raises through
//     luaK_semerror after clearing the current token (lcode.c:
//     "remove 'near <token>' from final message"), and for
//     "C stack overflow", which carries no token at all.
//   - Line is the line number at detection time: official lexerror uses
//     ls->linenumber, i.e. the lexer's current line — for a token spanning
//     several lines (a long string, or a short string whose '\'
//     continuation / '\z' zap crossed lines) that is the token's END line.
//     golua54 matches on both channels: lexer errors use the live line
//     counter; parser errors stamp Token.EndLineOrStart (CLI-003 caliber,
//     review L1/F3, 2026-12-20).
//     For "C stack overflow" official luaG_runerror adds no position, so
//     Line is 0 and Error renders the bare message.
//   - Col is a golua54 extension (1-based byte column at detection).
//     Official Lua reports lines only; Col never changes Lua-visible
//     messages.
type Error struct {
	Msg  string
	Near string
	Line int
	Col  int
}

// Error implements the error interface, rendering the message without the
// chunk-name prefix:
//
//	"LINE: MSG near X"   (with position and token)
//	"LINE: MSG"          (with position, no token — semantic-error family)
//	"MSG"                (no position — e.g. "C stack overflow")
func (e *Error) Error() string {
	if e.Line == 0 && e.Near == "" {
		return e.Msg
	}
	if e.Near != "" {
		return fmt.Sprintf("%d: %s near %s", e.Line, e.Msg, e.Near)
	}
	return fmt.Sprintf("%d: %s", e.Line, e.Msg)
}

// FormatChunked renders the full official-style message
// "chunkID:LINE: MSG near X", matching how official Lua composes
// luaG_addinfo output (the chunk identifier itself — e.g.
// `[string "..."]`, `@file.lua`, `=name` — is the caller's responsibility;
// see docs/compatibility/). The bare form (Line == 0 && Near == "") is
// returned unchanged, matching official "C stack overflow" output, which
// carries no chunk prefix.
func (e *Error) FormatChunked(chunkID string) string {
	if e.Line == 0 && e.Near == "" {
		return e.Msg
	}
	if e.Near != "" {
		return fmt.Sprintf("%s:%d: %s near %s", chunkID, e.Line, e.Msg, e.Near)
	}
	return fmt.Sprintf("%s:%d: %s", chunkID, e.Line, e.Msg)
}
