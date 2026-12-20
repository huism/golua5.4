package iolib

// The read family: g_read (liolib.c:569-617) and its format helpers
// (read_line/read_all/read_chars/read_number/test_eof, liolib.c:480-566), the
// io_read/f_read natives and the io_readline generic-for iterator (liolib.c:
// 620-659).

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// eofC is the getc EOF sentinel (the official's getc returns EOF == -1).
const eofC = -1

// gRead mirrors g_read (liolib.c:569-617). first is the index of the first
// format argument: io_read's handle sits above the arguments (gettop-1 counts
// formats; first=1), f_read's self occupies index 1 (first=2), io_readline
// pushes a dummy slot + the formats (first=2). The return is the result count
// (n - first); the ferror arm takes precedence over the !success arm (a false
// last result becomes nil).
func gRead(L *runtime.State, s *Stream, first int, fb string) (int, error) {
	nargs := L.GetTop() - 1
	s.clearErr()
	success := true
	n := first
	if nargs == 0 {
		ok, err := readLine(L, s, true)
		if err != nil {
			return 0, err
		}
		success = ok
		n = first + 1
	} else {
		// The official reserves nargs+LUA_MINSTACK for the results + the
		// auxlib buffer (liolib.c:580); golua54's Push grows explicitly, so
		// the reserve is absorbed (a stack-overflow error surfaces from Push).
		for nargs > 0 && success {
			v := L.Get(L.Ci().Func + n)
			if v.IsNumber() {
				l, err := checkIntegerVal(L, n, fb, v)
				if err != nil {
					return 0, err
				}
				if l == 0 {
					success, err = testEof(L, s)
				} else {
					success, err = readChars(L, s, uint64(l))
				}
				if err != nil {
					return 0, err
				}
			} else {
				p, err := checkString(L, n, fb)
				if err != nil {
					return 0, err
				}
				if len(p) > 0 && p[0] == '*' {
					p = p[1:] // skip optional '*' (for compatibility)
				}
				var first byte
				if len(p) > 0 {
					first = p[0]
				}
				var ok bool
				switch first {
				case 'n':
					ok, err = readNumber(L, s)
				case 'l':
					ok, err = readLine(L, s, true)
				case 'L':
					ok, err = readLine(L, s, false)
				case 'a':
					err = readAll(L, s)
					ok = true // always success
				default:
					return 0, argError(L, n, fb, "invalid format")
				}
				if err != nil {
					return 0, err
				}
				success = ok
			}
			nargs--
			n++
		}
	}
	// ferror takes precedence over the !success arm (liolib.c:610-612).
	if s.readErr != nil {
		return fileResult(L, false, "", errnoOf(s.readErr))
	}
	if !success {
		// Replace the last result with nil (the official's pop + pushfail).
		L.Set(L.Top()-1, value.Nil())
	}
	return n - first, nil
}

// readLine mirrors read_line (liolib.c:522-540): accumulate until '\n' or EOF;
// keep the newline when !chop. The official reads in LUAL_BUFFERSIZE chunks
// through getc (the chunking is unobservable — accumulate directly). Returns
// whether a line was read (a newline or at least one char) — the g_read tail
// turns a false into a nil result.
func readLine(L *runtime.State, s *Stream, chop bool) (bool, error) {
	var out []byte
	c := eofC
	for {
		b, ok := s.getc()
		if !ok {
			c = eofC
			break
		}
		c = int(b)
		if c == '\n' {
			break
		}
		out = append(out, byte(c))
	}
	if !chop && c == '\n' {
		out = append(out, '\n')
	}
	if err := L.Push(L.NewString(string(out))); err != nil {
		return false, err
	}
	return c == '\n' || len(out) > 0, nil
}

// readAll mirrors read_all (liolib.c:543-553): read to EOF in lualBufferSize
// chunks (the chunking is unobservable). Always succeeds (the official's 'a'
// format).
func readAll(L *runtime.State, s *Stream) error {
	var out []byte
	chunk := make([]byte, lualBufferSize)
	for {
		n, _ := s.read(chunk)
		out = append(out, chunk[:n]...)
		if n < len(chunk) {
			break // short read = EOF or error
		}
	}
	return L.Push(L.NewString(string(out)))
}

// readChars mirrors read_chars (liolib.c:556-566): read up to n chars
// (chunked — the official's luaL_prepbuffsize allocates n up front, which OOMs
// on huge n; golua54 streams instead — registered deviation). Pushes the chars
// read; returns whether anything was read (nr > 0).
func readChars(L *runtime.State, s *Stream, n uint64) (bool, error) {
	var out []byte
	remaining := n
	for remaining > 0 {
		want := min(remaining, lualBufferSize)
		tmp := make([]byte, want)
		m, _ := s.read(tmp)
		out = append(out, tmp[:m]...)
		remaining -= uint64(m)
		if uint64(m) < want {
			break // short read = EOF or error
		}
	}
	if err := L.Push(L.NewString(string(out))); err != nil {
		return false, err
	}
	return len(out) > 0, nil
}

// testEof mirrors test_eof (liolib.c:514-519): probe one char (pushed back),
// push "" and report whether the probe hit content (the read(0) format).
func testEof(L *runtime.State, s *Stream) (bool, error) {
	b, ok := s.getc()
	if ok {
		s.ungetc(b, true)
	}
	// ungetc on EOF is a no-op (the official's ungetc(c, f) with c == EOF).
	if err := L.Push(L.NewString("")); err != nil {
		return false, err
	}
	return ok, nil
}

// readNumber mirrors read_number (liolib.c:480-511) + its RN helpers (nextc/
// test2/readdigits, liolib.c:441-472). The numeral grammar is the official's:
// optional sign, optional 0x/0X hex prefix, integral/fractional digits,
// optional exponent (eE for decimal, pP for hex). The buffer holds at most
// L_MAXLENNUM (200) chars — overflow invalidates the result (nil).
//
// Deviation: the official reads the decimal point from the locale
// (lua_getlocaledecpoint, liolib.c:486); golua54 accepts '.' only (no locale
// layer — registered deviation).
func readNumber(L *runtime.State, s *Stream) (bool, error) {
	rn := newReadNum(s)
	// Skip spaces (C locale isspace: space, \t, \n, \v, \f, \r).
	for {
		rn.c = rn.read()
		if !isSpaceC(rn.c) {
			break
		}
	}
	rn.test2('-', '+') // optional sign
	if rn.test2('0', '0') {
		if rn.test2('x', 'X') {
			rn.hex = true // numeral is hexadecimal
		} else {
			rn.count = 1 // count initial '0' as a valid digit
		}
	}
	rn.count += rn.readdigits(rn.hex) // integral part
	if rn.test2('.', '.') {           // decimal point (golua54: '.' only)
		rn.count += rn.readdigits(rn.hex) // fractional part
	}
	// Exponent mark: 'p'/'P' for hex, 'e'/'E' for decimal (liolib.c:498's
	// (hex ? "pP" : "eE")) — hex floats carry a binary exponent (probe i04:
	// -0x1p4 -> -16.0).
	if rn.count > 0 {
		lo, hi := byte('e'), byte('E')
		if rn.hex {
			lo, hi = 'p', 'P'
		}
		if rn.test2(lo, hi) {
			rn.test2('-', '+')   // exponent sign
			rn.readdigits(false) // exponent digits
		}
	}
	rn.ungetc() // unread look-ahead char

	str := string(rn.buff)
	if num, ok := value.Str2Num(str); ok {
		if err := L.Push(num); err != nil {
			return false, err
		}
		return true, nil
	}
	// Invalid format: push nil ("result" to be removed) and fail.
	if err := L.Push(value.Nil()); err != nil {
		return false, err
	}
	return false, nil
}

// lMaxLenNum is L_MAXLENNUM (liolib.c:425): the maximum length of a numeral.
const lMaxLenNum = 200

// readNum is the RN mirror (liolib.c:430-435): the read_number auxiliary
// structure (the stream, the current look-ahead char, the buffer fill count
// and the buffer).
type readNum struct {
	s     *Stream
	c     int    // current character (look ahead), eofC = EOF
	n     int    // number of elements in buff
	hex   bool   // the 0x/0X prefix was seen
	count int    // valid-digit count
	buff  []byte // up to lMaxLenNum chars
}

func newReadNum(s *Stream) *readNum {
	return &readNum{s: s, c: eofC, buff: make([]byte, 0, lMaxLenNum+1)}
}

// read mirrors l_getc as an int (EOF == -1).
func (rn *readNum) read() int {
	b, ok := rn.s.getc()
	if !ok {
		return eofC
	}
	return int(b)
}

// nextc mirrors nextc (liolib.c:441-451): save the current look-ahead char
// into the buffer and read the next one. Buffer overflow invalidates the
// result (the official's buff[0] = '\0' — golua54 empties the buffer, so the
// final string is empty -> Str2Num fails -> nil).
func (rn *readNum) nextc() bool {
	if rn.n >= lMaxLenNum {
		rn.buff = rn.buff[:0] // invalidate result
		return false
	}
	rn.buff = append(rn.buff, byte(rn.c))
	rn.n++
	rn.c = rn.read()
	return true
}

// test2 mirrors test2 (liolib.c:457-461): accept the current char if it is in
// the 2-char set (nextc on a match).
func (rn *readNum) test2(a, b byte) bool {
	if rn.c == int(a) || rn.c == int(b) {
		return rn.nextc()
	}
	return false
}

// readdigits mirrors readdigits (liolib.c:467-472): read a sequence of
// (hex)digits, returning the count.
func (rn *readNum) readdigits(hex bool) int {
	count := 0
	for {
		if hex {
			if !isxdigitC(rn.c) {
				break
			}
		} else {
			if !isdigitC(rn.c) {
				break
			}
		}
		if !rn.nextc() {
			break
		}
		count++
	}
	return count
}

// ungetc mirrors the read_number tail's ungetc (liolib.c:502): push the
// look-ahead char back (EOF is a no-op).
func (rn *readNum) ungetc() {
	if rn.c != eofC {
		rn.s.ungetc(byte(rn.c), true)
	}
}

// isSpaceC is the C locale isspace set (space, \t, \n, \v, \f, \r).
func isSpaceC(c int) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

// isdigitC is the C locale isdigit set.
func isdigitC(c int) bool { return c >= '0' && c <= '9' }

// isxdigitC is the C locale isxdigit set.
func isxdigitC(c int) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// ioReadNative mirrors io_read (liolib.c:620-622): getiofile pushes the
// default input handle above the arguments (the geometry g_read's gettop-1
// nargs arithmetic relies on), then g_read with first=1.
func ioReadNative(L *runtime.State) (int, error) {
	s, err := getIoFile(L, ioInput)
	if err != nil {
		return 0, err
	}
	return gRead(L, s, 1, "io.read")
}

// fReadNative mirrors f_read (liolib.c:625-627): self at index 1, no handle
// push, first=2.
func fReadNative(L *runtime.State) (int, error) {
	s, err := tofile(L, 1, "?")
	if err != nil {
		return 0, err
	}
	return gRead(L, s, 2, "?")
}

// ioReadline mirrors io_readline (liolib.c:633-659): the generic-for iterator
// for 'lines'. Upvalues: 1=file, 2=n (format count), 3=toclose, 4+=formats.
// Returns the line(s) read, or — at EOF with toclose — closes the generator-
// created file and returns 0 results (the official's settop(0) + pushvalue +
// aux_close + return 0; the aux_close results are discarded garbage).
func ioReadline(L *runtime.State) (int, error) {
	f, _ := runtime.AsFunction(L.Get(L.Ci().Func))
	if f == nil || f.Closure == nil || len(f.Closure.Upvalues) < 3 {
		return 0, raiseIoError(L, "io.lines: malformed iterator closure") // defensive
	}
	uvs := f.Closure.Upvalues
	hv := uvs[0].Value
	s, ok := filePayload(L, hv)
	if !ok {
		return 0, raiseIoError(L, "io.lines: malformed iterator closure") // defensive
	}
	n := int(uvs[1].Value.Int())
	toclose := !uvs[2].Value.IsNil() && !uvs[2].Value.IsFalse()

	if s.isClosed() {
		return 0, raiseIoError(L, "file is already closed")
	}
	// lua_settop(L, 1): keep one dummy slot (the official's state argument),
	// clear the rest. Frame-relative: (func+1) + 1.
	if err := L.SetTop(L.Ci().Func + 2); err != nil {
		return 0, err
	}
	if err := L.CheckStack(n); err != nil {
		return 0, err
	}
	for i := 1; i <= n; i++ {
		if err := L.Push(uvs[2+i].Value); err != nil {
			return 0, err
		}
	}
	nres, err := gRead(L, s, 2, "?")
	if err != nil {
		return 0, err
	}
	// The official's lua_assert(n > 0) holds: g_read always returns >= 1.
	first := L.Get(L.Top() - nres)
	if !first.IsNil() && !first.IsFalse() {
		return nres, nil // read at least one value
	}
	// First result false: EOF or error.
	if nres > 1 {
		// The 2nd result is the error message (the ferror path: fileresult
		// pushed (nil, msg, errno)).
		return 0, raiseIoError(L, msgString(L.Get(L.Top()-nres+1)))
	}
	if toclose {
		// The generator created the file: close it, return 0 results.
		if err := L.SetTop(L.Ci().Func + 1); err != nil { // lua_settop(L, 0)
			return 0, err
		}
		if err := L.Push(hv); err != nil {
			return 0, err
		}
		if _, cerr := s.auxClose(L); cerr != nil {
			return 0, cerr
		}
		return 0, nil
	}
	return 0, nil
}
