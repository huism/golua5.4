package lexer

import "fmt"

// Error is a lexical error.
//
// Field semantics mirror official Lua 5.4.9:
//
//   - Msg is the message without chunk prefix ("malformed number",
//     "unfinished string", ...).
//   - Near is the rendered "near X" fragment (empty when official Lua
//     passes token 0 to lexerror, e.g. "chunk has too many lines").
//     It follows the official txtToken rules; see token.Token.Near.
//   - Line is the line number at detection time. Official luaG_addinfo
//     uses the lexer's current line (after the offending text was
//     consumed), NOT the line where the token started; we match that.
//   - Col is a golua54 extension (1-based byte column at detection).
//     Official Lua does not report columns; this field never changes
//     Lua-visible messages.
type Error struct {
	Msg  string
	Near string
	Line int
	Col  int
}

// Error implements the error interface, rendering the message without the
// chunk-name prefix: "LINE: MSG near X" (or "LINE: MSG").
func (e *Error) Error() string {
	if e.Near != "" {
		return fmt.Sprintf("%d: %s near %s", e.Line, e.Msg, e.Near)
	}
	return fmt.Sprintf("%d: %s", e.Line, e.Msg)
}

// FormatChunked renders the full official-style message
// "chunkID:LINE: MSG near X", matching how official Lua composes
// luaG_addinfo output (the chunk identifier itself — e.g. `[string "..."]`,
// `@file.lua`, `=name` — is the caller's responsibility; see the
// compatibility docs).
func (e *Error) FormatChunked(chunkID string) string {
	if e.Near != "" {
		return fmt.Sprintf("%s:%d: %s near %s", chunkID, e.Line, e.Msg, e.Near)
	}
	return fmt.Sprintf("%s:%d: %s", chunkID, e.Line, e.Msg)
}
