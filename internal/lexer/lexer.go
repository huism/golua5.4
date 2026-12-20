// Package lexer implements the Lua 5.4 lexical analyzer.
//
// The implementation mirrors the behavior of the official Lua 5.4.9 lexer
// (src/llex.c) as established by the project's compatibility process:
// behavior was verified against the reference implementation and the
// official test suite; no upstream C code is copied. Key fidelity points:
//
//   - Source is a byte sequence (strings and identifiers are bytes, not
//     runes). Character classification follows the default (C locale)
//     ctype table baked into official lctype.c: identifiers are
//     [A-Za-z_][A-Za-z0-9_]*; bytes >= 128 are never alphanumeric and
//     never printable.
//   - Line counting accepts \n, \r, \n\r and \r\n as single line breaks
//     (official inclinenumber).
//   - Error messages, line numbers and "near X" renderings match official
//     luaX_token2str/txtToken/lexerror, including the lexer-buffer
//     semantics (partial decoded content for unfinished strings, the
//     offending character saved before escape errors, etc.).
//   - Long strings normalize embedded line breaks to '\n' and skip a
//     leading newline; short strings reject raw newlines.
//   - Shebang ("#!" first line) and BOM skipping are NOT lexer concerns:
//     official Lua performs them in the file-loading layer
//     (lauxlib.c skipBOM/skipcomment). load() over a string does not skip
//     shebangs; the loader phases own this behavior.
//   - Pumped input (NewPumped) mirrors the official ZIO stream (lzio.c):
//     when the scanner needs a byte and the collected source is exhausted,
//     the fill function supplies the next chunk (the reader protocol
//     through luaZ_fill); an empty or !ok chunk is EOZ and is remembered,
//     so the fill is never called again (the official parser stops pulling
//     at TK_EOS). Chunks are appended to one flat source, keeping the
//     line/column arithmetic exact across chunk boundaries.
//
// Not yet implemented (tracked in docs/TASKS.md / KNOWN_ISSUES):
//   - The official "lexical element too long" buffer cap (MAX_SIZE/2,
//     ~2^62 bytes on 64-bit; unreachable in practice — Go allocation
//     limits apply first). The resource-budget layer (ADR-0010) will add
//     configurable chunk-size limits.
package lexer

import (
	"fmt"

	"github.com/huism/golua54/internal/token"
)

// eof is the end-of-input sentinel returned by curr, mirroring EOZ.
const eof = -1

// maxLines mirrors official MAX_INT (llimits.h) for the line counter;
// reaching it produces "chunk has too many lines".
const maxLines = 1<<31 - 1 // math.MaxInt32

// Lexer is a Lua 5.4 lexical analyzer over a byte sequence.
//
// A Lexer is not safe for concurrent use by multiple goroutines.
type Lexer struct {
	src       []byte
	pos       int    // index of the current byte; len(src) means EOF
	line      int    // 1-based current line
	lineStart int    // byte index where the current line starts
	buff      []byte // mirrors the official Mbuffer (token text, errors)
	look      lookState
	sticky    *Error                // sticky lexical error (see Next)
	fill      func() ([]byte, bool) // pumped input (NewPumped); nil = one-shot
	maxStrLen int                   // string-token content ceiling in bytes; 0 = off (SEC-002)
}

type lookState struct {
	tok token.Token
	err *Error
	set bool
}

// New creates a Lexer over src. src is treated as opaque bytes; it is not
// copied and must not be modified while the Lexer is in use.
func New(src []byte) *Lexer {
	return &Lexer{src: src, line: 1}
}

// NewString creates a Lexer over a string source.
func NewString(s string) *Lexer { return New([]byte(s)) }

// NewPumped creates a Lexer over an already-collected source whose input
// continues from fill — the reader protocol pumped through the official
// ZIO geometry (lzio.c:23-34): when the scanner needs a byte past the
// collected source, fill supplies the next chunk (ok=true implies a
// non-empty chunk); a !ok fill (nil or empty reader result — the
// official lzio.c:31-32 maps both to EOZ) is remembered as EOZ and the
// fill is never called again, mirroring the official parser, which stops
// pulling at TK_EOS. Chunks append to one flat source, so line counting
// and columns stay exact across chunk boundaries.
func NewPumped(src []byte, fill func() ([]byte, bool)) *Lexer {
	return &Lexer{src: src, line: 1, fill: fill}
}

// LimitStringLen caps the decoded content length of string tokens
// (SEC-002, Limits.MaxStringLen): a quoted or long string whose content
// exceeds n bytes is a lexical error ("string length budget exhausted",
// registered in docs/compatibility/security.md — the official has no
// such knob). 0 (the default) removes the cap. The check fires when the
// token completes: the scan itself is bounded by the source size (host
// I/O is the caller's), the cap bounds the token the compiler would
// build. Comments are exempt — their content is discarded, never a
// token. Escape sequences count decoded (the caliber matches the token's
// Str, not the raw source span).
func (l *Lexer) LimitStringLen(n int) { l.maxStrLen = n }

// curr returns the current byte as an int, or eof (-1) at end of input.
// In pumped mode, hitting the end of the collected source runs the fill
// (the official zgetc → luaZ_fill at n==0); EOZ is sticky.
func (l *Lexer) curr() int {
	if l.pos >= len(l.src) {
		if l.fill == nil {
			return eof
		}
		chunk, ok := l.fill()
		if !ok || len(chunk) == 0 {
			l.fill = nil // sticky EOZ: never call the fill again
			return eof
		}
		l.src = append(l.src, chunk...)
	}
	return int(l.src[l.pos])
}

// next advances one byte. It does NOT update the line counter; only
// inclineNumber does (official next() likewise never counts lines).
func (l *Lexer) next() {
	if l.pos < len(l.src) {
		l.pos++
	}
}

// col returns the 1-based byte column of the current position.
func (l *Lexer) col() int { return l.pos - l.lineStart + 1 }

// isNewline reports whether the current byte is '\n' or '\r'.
func (l *Lexer) isNewline() bool {
	c := l.curr()
	return c == '\n' || c == '\r'
}

// inclineNumber increments the line counter and skips the newline
// sequence (any of \n, \r, \n\r, or \r\n), mirroring official
// inclinenumber. It returns an error when the line limit is exceeded.
func (l *Lexer) inclineNumber() *Error {
	old := l.curr()
	l.next() // skip '\n' or '\r'
	if l.isNewline() && l.curr() != old {
		l.next() // skip '\n\r' or '\r\n'
	}
	l.lineStart = l.pos
	l.line++
	if l.line >= maxLines {
		return l.newError("chunk has too many lines", "")
	}
	return nil
}

// Character classification. These mirror the default official ctype table
// (C locale semantics): ASCII-only classes; bytes >= 128 belong to no
// class (NONA entries in lctype.c).

func isDigit(c int) bool { return c >= '0' && c <= '9' }
func isAlpha(c int) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isAlnum(c int) bool { return isAlpha(c) || isDigit(c) }
func isXDigit(c int) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// isSpace mirrors lisspace: space, \t, \n, \v, \f, \r.
func isSpace(c int) bool {
	return c == ' ' || (c >= '\t' && c <= '\r')
}

func hexValue(c int) int {
	if isDigit(c) {
		return c - '0'
	}
	if c >= 'a' && c <= 'f' {
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// Lexer buffer helpers (mirror official save/save_and_next/buffremove).

func (l *Lexer) buffReset() { l.buff = l.buff[:0] }

func (l *Lexer) save(c int) { l.buff = append(l.buff, byte(c)) }

func (l *Lexer) saveAndNext() { l.save(l.curr()); l.next() }

func (l *Lexer) buffRemove(n int) {
	if n > len(l.buff) {
		n = len(l.buff)
	}
	l.buff = l.buff[:len(l.buff)-n]
}

// checkNext1 consumes the current byte if it equals c.
func (l *Lexer) checkNext1(c int) bool {
	if l.curr() == c {
		l.next()
		return true
	}
	return false
}

// checkNext2 consumes the current byte if it is one of the two characters
// in set (set must be exactly two bytes), saving it.
func (l *Lexer) checkNext2(set string) bool {
	if l.curr() == int(set[0]) || l.curr() == int(set[1]) {
		l.saveAndNext()
		return true
	}
	return false
}

// Error construction helpers.

func (l *Lexer) newError(msg, near string) *Error {
	return &Error{Msg: msg, Near: near, Line: l.line, Col: l.col()}
}

// nearBuff renders the current buffer the way official txtToken renders
// TK_NAME/TK_STRING/TK_FLT/TK_INT: the buffer content in single quotes.
func (l *Lexer) nearBuff() string { return "'" + string(l.buff) + "'" }

// escCheck mirrors official esccheck: on failure it saves the current
// character into the buffer (so error messages show the offending
// character) and returns the error.
func (l *Lexer) escCheck(ok bool, msg string) *Error {
	if !ok {
		if l.curr() != eof {
			l.saveAndNext() // add current to buffer for error message
		}
		return l.newError(msg, l.nearBuff())
	}
	return nil
}

// Next returns the next token.
//
// At end of input it returns the EOS token (official TK_EOS is a real
// token; repeated calls keep returning EOS). On lexical error it returns
// the error; the error is sticky — subsequent calls keep returning the
// same error, because official Lua discards the lexer state after a
// lexical error (LUA_ERRSYNTAX throw).
func (l *Lexer) Next() (token.Token, error) {
	if l.sticky != nil {
		return token.Token{}, l.sticky
	}
	if l.look.set {
		tok, err := l.look.tok, l.look.err
		l.look = lookState{}
		if err != nil {
			l.sticky = err
			return token.Token{}, err
		}
		return tok, nil
	}
	tok, err := l.lexToken()
	if err != nil {
		l.sticky = err
		return token.Token{}, err
	}
	return tok, nil
}

// Peek returns the next token without consuming it (single-token
// lookahead, like official luaX_lookahead). Repeated calls return the
// same token; the token is consumed by the following Next call.
func (l *Lexer) Peek() (token.Token, error) {
	if l.sticky != nil {
		return token.Token{}, l.sticky
	}
	if !l.look.set {
		tok, err := l.lexToken()
		l.look = lookState{tok: tok, err: err, set: true}
	}
	if l.look.err != nil {
		l.sticky = l.look.err
		return token.Token{}, l.look.err
	}
	return l.look.tok, nil
}

// All tokenizes the whole input, returning every token including the
// final EOS. On lexical error it returns the tokens lexed so far together
// with the error (useful for tools and tests).
func (l *Lexer) All() ([]token.Token, error) {
	var toks []token.Token
	for {
		tok, err := l.Next()
		if err != nil {
			return toks, err
		}
		toks = append(toks, tok)
		if tok.Kind == token.EOS {
			return toks, nil
		}
	}
}

// position returns the current source position (golua54 extension; the
// official lexer tracks line numbers only).
func (l *Lexer) position() token.Position {
	return token.Position{Line: l.line, Col: l.col()}
}

// lexToken reads one token, skipping whitespace and comments. It mirrors
// official llex() (llex.c).
func (l *Lexer) lexToken() (token.Token, *Error) {
	l.buffReset()
	for {
		// Token start position: captured at the beginning of every scan
		// iteration, so whitespace/comment skipping never shifts it.
		pos := l.position()
		c := l.curr()
		switch {
		case c == '\n' || c == '\r': // line breaks
			if err := l.inclineNumber(); err != nil {
				return token.Token{}, err
			}

		case c == ' ' || c == '\f' || c == '\t' || c == '\v': // spaces
			l.next()

		case c == '-': // '-' or '--' (comment)
			l.next()
			if l.curr() != '-' {
				return token.Token{Kind: token.Minus, Pos: pos}, nil
			}
			l.next()
			if l.curr() == '[' { // long comment?
				sep := l.skipSep()
				l.buffReset() // skipSep may dirty the buffer
				if sep >= 2 {
					if _, err := l.readLongString(sep, true, pos); err != nil {
						return token.Token{}, err
					}
					l.buffReset()
					continue
				}
			}
			// short comment: skip until end of line (or EOF)
			for !l.isNewline() && l.curr() != eof {
				l.next()
			}

		case c == '[': // long string or simply '['
			sep := l.skipSep()
			if sep >= 2 {
				return l.readLongString(sep, false, pos)
			} else if sep == 0 { // '[=...' missing second bracket?
				return token.Token{}, l.newError("invalid long string delimiter", l.nearBuff())
			}
			return token.Token{Kind: token.LBracket, Pos: pos}, nil

		case c == '=':
			l.next()
			if l.checkNext1('=') {
				return token.Token{Kind: token.Eq, Pos: pos}, nil
			}
			return token.Token{Kind: token.Assign, Pos: pos}, nil

		case c == '<':
			l.next()
			if l.checkNext1('=') {
				return token.Token{Kind: token.Le, Pos: pos}, nil
			}
			if l.checkNext1('<') {
				return token.Token{Kind: token.Shl, Pos: pos}, nil
			}
			return token.Token{Kind: token.Less, Pos: pos}, nil

		case c == '>':
			l.next()
			if l.checkNext1('=') {
				return token.Token{Kind: token.Ge, Pos: pos}, nil
			}
			if l.checkNext1('>') {
				return token.Token{Kind: token.Shr, Pos: pos}, nil
			}
			return token.Token{Kind: token.Greater, Pos: pos}, nil

		case c == '/':
			l.next()
			if l.checkNext1('/') {
				return token.Token{Kind: token.IDiv, Pos: pos}, nil
			}
			return token.Token{Kind: token.Slash, Pos: pos}, nil

		case c == '~':
			l.next()
			if l.checkNext1('=') {
				return token.Token{Kind: token.Ne, Pos: pos}, nil
			}
			return token.Token{Kind: token.BitXor, Pos: pos}, nil

		case c == ':':
			l.next()
			if l.checkNext1(':') {
				return token.Token{Kind: token.DColon, Pos: pos}, nil
			}
			return token.Token{Kind: token.Colon, Pos: pos}, nil

		case c == '"' || c == '\'': // short literal strings
			return l.readString(byte(c), pos)

		case c == '.': // '.', '..', '...', or number
			l.saveAndNext()
			if l.checkNext1('.') {
				if l.checkNext1('.') {
					return token.Token{Kind: token.Dots, Pos: pos}, nil
				}
				return token.Token{Kind: token.Concat, Pos: pos}, nil
			}
			if !isDigit(l.curr()) {
				return token.Token{Kind: token.Dot, Pos: pos}, nil
			}
			return l.readNumeral(pos)

		case isDigit(c):
			return l.readNumeral(pos)

		case c == eof:
			return token.Token{Kind: token.EOS, Pos: pos}, nil

		default:
			if isAlpha(c) { // identifier or reserved word?
				return l.readName(pos)
			}
			// single-char token ('+', '*', '%', '{', '}', ..., any byte)
			b := byte(c)
			l.next()
			return token.Token{Kind: token.Kind(b), Pos: pos}, nil
		}
	}
}

// readName reads an identifier or reserved word (official llex default
// branch). The caller guarantees the first byte is alphabetic.
func (l *Lexer) readName(pos token.Position) (token.Token, *Error) {
	for isAlnum(l.curr()) {
		l.saveAndNext()
	}
	name := string(l.buff)
	if k, ok := token.LookupKeyword(name); ok {
		return token.Token{Kind: k, Pos: pos, Str: name}, nil
	}
	return token.Token{Kind: token.Name, Pos: pos, Str: name}, nil
}

// skipSep reads a sequence '[=*[' or ']=*]', leaving the last bracket.
// It returns the number of '='s + 2 for a well-formed sequence, 1 for a
// single bracket, and 0 for an unfinished '[==...' form. Mirrors official
// skip_sep (llex.c).
func (l *Lexer) skipSep() int {
	s := l.curr() // '[' or ']'
	l.saveAndNext()
	count := 0
	for l.curr() == '=' {
		l.saveAndNext()
		count++
	}
	if l.curr() == int(s) {
		return count + 2
	}
	if count == 0 {
		return 1
	}
	return 0
}

// readLongString reads a long string or long comment body. sep is the
// bracket level from skipSep. Mirrors official read_long_string (llex.c):
//
//   - a newline immediately after the opening bracket is skipped;
//   - embedded line breaks (\n, \r, \r\n, \n\r) are normalized to '\n';
//   - EOF before the closing bracket is an error naming the starting line;
//   - comments discard content (buffer reset per line, as official does).
func (l *Lexer) readLongString(sep int, isComment bool, pos token.Position) (token.Token, *Error) {
	startLine := l.line // initial line (for error message)
	l.saveAndNext()     // skip 2nd '['
	if l.isNewline() {  // string starts with a newline? skip it
		if err := l.inclineNumber(); err != nil {
			return token.Token{}, err
		}
	}
loop:
	for {
		c := l.curr()
		switch {
		case c == eof:
			what := "string"
			if isComment {
				what = "comment"
			}
			msg := fmt.Sprintf("unfinished long %s (starting at line %d)", what, startLine)
			return token.Token{}, l.newError(msg, "<eof>")
		case c == ']':
			if l.skipSep() == sep {
				l.saveAndNext() // skip 2nd ']'
				break loop
			}
		case c == '\n' || c == '\r':
			l.save('\n') // normalize line breaks
			if err := l.inclineNumber(); err != nil {
				return token.Token{}, err
			}
			if isComment {
				l.buffReset() // avoid wasting space
			}
		default:
			if isComment {
				l.next()
			} else {
				l.saveAndNext()
			}
		}
	}
	if isComment {
		return token.Token{}, nil
	}
	if l.maxStrLen > 0 && len(l.buff)-2*sep > l.maxStrLen {
		return token.Token{}, l.newError("string length budget exhausted", "")
	}
	return token.Token{
		Kind: token.String,
		Pos:  pos,
		// EndLine: the closing bracket's line. inclineNumber already
		// advanced l.line per embedded newline (and for the skipped
		// leading one), mirroring official read_long_string — so this is
		// the line ls->linenumber rests on when the token finishes
		// lexing, and the value luaX_next captures into lastline
		// (CLI-003 K family, 2026-12-20).
		EndLine: l.line,
		Str:     string(l.buff[sep : len(l.buff)-sep]),
		Raw:     string(l.buff),
	}, nil
}

// Escape-handling modes for readString, mirroring the official
// read_save/only_save/no_save control flow.
const (
	escNone     = iota // utf8Esc / \z / EOF-at-escape: nothing more to do
	escSave            // buffRemove(1) drops '\\', then save the byte
	escSaveNext        // next() first, then buffRemove(1), then save
)

// readString reads a short (quoted) string literal. Mirrors official
// read_string (llex.c), including buffer semantics used by error
// messages: the buffer holds delimiter + decoded content + delimiter.
func (l *Lexer) readString(delim byte, pos token.Position) (token.Token, *Error) {
	l.buffReset()
	l.saveAndNext() // keep delimiter (for error messages)
	for l.curr() != int(delim) {
		c := l.curr()
		switch {
		case c == eof:
			return token.Token{}, l.newError("unfinished string", "<eof>")
		case c == '\n' || c == '\r':
			return token.Token{}, l.newError("unfinished string", l.nearBuff())
		case c == '\\': // escape sequence
			l.saveAndNext() // keep '\\' for error messages
			var (
				ch   byte
				mode int
			)
			switch l.curr() {
			case 'a':
				ch, mode = '\a', escSaveNext
			case 'b':
				ch, mode = '\b', escSaveNext
			case 'f':
				ch, mode = '\f', escSaveNext
			case 'n':
				ch, mode = '\n', escSaveNext
			case 'r':
				ch, mode = '\r', escSaveNext
			case 't':
				ch, mode = '\t', escSaveNext
			case 'v':
				ch, mode = '\v', escSaveNext
			case 'x':
				v, err := l.readHexaEsc()
				if err != nil {
					return token.Token{}, err
				}
				ch, mode = v, escSaveNext
			case 'u':
				if err := l.utf8Esc(); err != nil {
					return token.Token{}, err
				}
				mode = escNone
			case '\n', '\r': // line continuation: yields '\n'
				if err := l.inclineNumber(); err != nil {
					return token.Token{}, err
				}
				ch, mode = '\n', escSave
			case '\\', '"', '\'':
				ch, mode = byte(l.curr()), escSaveNext
			case eof:
				mode = escNone // will raise "unfinished string" next loop
			case 'z': // zap following span of spaces
				l.buffRemove(1) // remove '\\'
				l.next()        // skip the 'z'
				for isSpace(l.curr()) {
					if l.isNewline() {
						if err := l.inclineNumber(); err != nil {
							return token.Token{}, err
						}
					} else {
						l.next()
					}
				}
				mode = escNone
			default:
				if !isDigit(l.curr()) {
					if err := l.escCheck(false, "invalid escape sequence"); err != nil {
						return token.Token{}, err
					}
				}
				v, err := l.readDecEsc()
				if err != nil {
					return token.Token{}, err
				}
				ch, mode = v, escSave
			}
			switch mode {
			case escSaveNext:
				l.next()
				l.buffRemove(1) // remove '\\'
				l.save(int(ch))
			case escSave:
				l.buffRemove(1) // remove '\\'
				l.save(int(ch))
			}
		default:
			l.saveAndNext()
		}
	}
	l.saveAndNext() // skip delimiter
	if l.maxStrLen > 0 && len(l.buff)-2 > l.maxStrLen {
		return token.Token{}, l.newError("string length budget exhausted", "")
	}
	// EndLine: the line lexing completed on. A '\' line continuation or a
	// '\z' zap advances l.line via inclineNumber (mirroring official
	// read_string, llex.c:406-407/415), so a multi-line short string
	// carries its END line into every stamp that follows — the CLI-003
	// caliber (review L1, 2026-12-20; official probes cont2/cont4/cont6:
	// LOADK stamped [2], golua54 previously [1]). Single-line short strings
	// leave it 0 like every other single-line kind.
	endLine := 0
	if l.line > pos.Line {
		endLine = l.line
	}
	return token.Token{
		Kind:    token.String,
		Pos:     pos,
		EndLine: endLine,
		Str:     string(l.buff[1 : len(l.buff)-1]),
		Raw:     string(l.buff),
	}, nil
}

// getHexa saves the current byte, requires the next byte to be a hex
// digit, and returns its value WITHOUT consuming it (current stays on the
// digit). Mirrors official gethexa (llex.c).
func (l *Lexer) getHexa() (int, *Error) {
	l.saveAndNext()
	if err := l.escCheck(isXDigit(l.curr()), "hexadecimal digit expected"); err != nil {
		return 0, err
	}
	return hexValue(l.curr()), nil
}

// readHexaEsc reads a \xXX escape (exactly two hex digits).
func (l *Lexer) readHexaEsc() (byte, *Error) {
	r, err := l.getHexa()
	if err != nil {
		return 0, err
	}
	r2, err := l.getHexa()
	if err != nil {
		return 0, err
	}
	l.buffRemove(2) // remove saved chars from buffer ('x' and first digit)
	return byte((r << 4) + r2), nil
}

// readDecEsc reads a \ddd escape (up to three digits, value <= 255).
func (l *Lexer) readDecEsc() (byte, *Error) {
	r := 0
	i := 0
	for i < 3 && isDigit(l.curr()) { // read up to 3 digits
		r = 10*r + int(l.curr()-'0')
		l.saveAndNext()
		i++
	}
	if err := l.escCheck(r <= 255, "decimal escape too large"); err != nil {
		return 0, err
	}
	l.buffRemove(i) // remove read digits from buffer
	return byte(r), nil
}

// readUTF8Esc reads a \u{XXX} escape: requires braces, at least one hex
// digit, value <= 0x7FFFFFFF. Mirrors official readutf8esc (llex.c),
// including the buffer-removal count used by error messages.
func (l *Lexer) readUTF8Esc() (uint32, *Error) {
	var r uint32
	i := 4          // chars to be removed: '\', 'u', '{', and first digit
	l.saveAndNext() // skip 'u'
	if err := l.escCheck(l.curr() == '{', "missing '{'"); err != nil {
		return 0, err
	}
	v, err := l.getHexa() // must have at least one digit
	if err != nil {
		return 0, err
	}
	r = uint32(v)
	for {
		l.saveAndNext()
		if !isXDigit(l.curr()) {
			break
		}
		i++
		if err := l.escCheck(r <= 0x07FFFFFF, "UTF-8 value too large"); err != nil {
			return 0, err
		}
		r = (r << 4) + uint32(hexValue(l.curr()))
	}
	if err := l.escCheck(l.curr() == '}', "missing '}'"); err != nil {
		return 0, err
	}
	l.next() // skip '}'
	l.buffRemove(i)
	return r, nil
}

// utf8Esc encodes the pending \u{XXX} value as UTF-8 bytes into the
// buffer. Mirrors official utf8esc (llex.c).
func (l *Lexer) utf8Esc() *Error {
	r, err := l.readUTF8Esc()
	if err != nil {
		return err
	}
	for _, b := range utf8EscBytes(r) {
		l.save(int(b))
	}
	return nil
}

// utf8EscBytes ports official luaO_utf8esc (lobject.c): mechanical UTF-8
// encoding for code points up to 0x7FFFFFFF. Official Lua does not
// validate Unicode ranges — values above U+10FFFF are encoded anyway —
// so this must NOT be replaced by unicode/utf8.EncodeRune (which rejects
// them). Verified against reference: \u{110000} -> F4 90 80 80,
// \u{7FFFFFFF} -> 6 bytes (FF BF BF BF BF BF).
func utf8EscBytes(x uint32) []byte {
	if x < 0x80 { // ascii?
		return []byte{byte(x)}
	}
	var buff [6]byte // UTF8BUFFSZ
	n := 1           // number of bytes put in buffer (backwards)
	mfb := uint32(0x3f)
	for {
		// add continuation bytes
		buff[len(buff)-n] = byte(0x80 | (x & 0x3f))
		x >>= 6   // remove added bits
		mfb >>= 1 // one less bit available in first byte
		n++
		if x <= mfb {
			break
		}
	}
	buff[len(buff)-n] = byte((^mfb << 1) | x) // add first byte
	return buff[len(buff)-n:]
}
