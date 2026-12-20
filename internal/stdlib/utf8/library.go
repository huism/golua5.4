// Package utf8 implements the official UTF-8 library (STD-005) — a verbatim
// mirror of lutf8lib.c (Lua 5.4.9, 293 lines): offset/codepoint/char/len/codes
// in the official funcs[] registration order, plus the charpattern constant
// (UTF8PATT, lutf8lib.c:272 — a 14-byte pattern string with an embedded NUL).
//
// Semantics (every shape below probe-verified against the official 5.4.9
// reference BEFORE implementation, 2026-12-16, /tmp/std005p u01-u08):
//
//   - char: the argument passes through the lua_Unsigned cast, so -1 and
//     mininteger wrap to huge values and fail "value out of range" at the
//     MAXUTF (0x7FFFFFFF) gate; everything at or below the gate encodes as-is
//     through the luaO_utf8esc machinery (lobject.c:323-338, "%U" in
//     lua_pushfstring, lobject.c:525-529) — surrogates (char(0xD800) =
//     ED A0 80) and above-U+10FFFF values (char(0x110000) = F4 90 80 80,
//     char(0x7FFFFFFF) = FD BF BF BF BF BF, 6 bytes) are LEGAL. The encoder
//     does not validate Unicode ranges. Zero arguments produce "" (the
//     buffer loop runs zero times); multi-argument calls accumulate through
//     the luaL_Buffer path.
//   - len: counts characters that START in [i,j]; an ill-formed sequence in
//     the interval returns fail + the 1-based position of the first invalid
//     byte. The official luaL_pushfail is lua_pushnil (lauxlib.h:166) — fail
//     is plain nil in 5.4.9. 'lax' relaxes ONLY the code-point-range checks
//     (>U+10FFFF, surrogates); structural ill-formedness (overlong forms,
//     missing continuations, bare continuation leads, c >= 0xFE) is rejected
//     in both modes (the limits table, lutf8lib.c:62-63/79-80). Probed:
//     len("\xC0\xAF",nil,nil,true) -> nil (overlong rejected even lax),
//     len("\xF4\x90\x80\x80",nil,nil,true) -> 1.
//   - codepoint: the same START semantics for [i,j] (probed:
//     codepoint("中文",1,2) -> 20013 only — 文 starts at byte 4, outside);
//     an empty interval (posi > pose) returns no values; j defaults to i.
//     The INT_MAX guard ("string slice too long") is mirrored — unreachable
//     below a 2GB string.
//   - offset: the index where the n-th character counting from i starts
//     (n=0: the character at i, walked back to its sequence start; negative
//     n: counting from the end). The official walk yields one-past-the-end
//     positions as-is (probed: offset("abc",4) = 4, offset("a\xC2\xA2",3) =
//     4) — mirrored exactly, not clamped; i = len+1 is accepted (the bounds
//     check is --posi <= len, so the NUL-terminator slot is legal: probed
//     offset("abc",1,4) = 4, offset("",1) = 1). A start position on a
//     continuation byte raises "initial position is a continuation byte"
//     (bare luaL_error, no argument name).
//   - codes: returns the iterator + the string + 0. The first byte must not
//     be a continuation byte (argcheck at call time; the empty string passes
//     — its NUL read is not a continuation). An ill-formed sequence raises
//     "invalid UTF-8 code" mid-iteration in BOTH modes (structural). The
//     control variable is read through lua_tointeger, not checkinteger: a
//     non-numeric state reads 0 (restart), a negative wraps to huge unsigned
//     and ends the iteration (the official's own comment, lutf8lib.c:237).
//   - u_posrelat (lutf8lib.c:47-51) differs from lstrlib's posrelat: 0 and
//     out-of-range negatives clip to 0 (not 1), so the callers' bounds checks
//     reject them ("initial position out of bounds" for i=0, probed).
//
// Error decoration follows the official two-channel rule through the same
// lauxlib mirrors as the math/string/table libraries (see lauxlib.go): a Lua
// caller frame yields "file:line: " + the call-site name (the STD-007
// resolver — equal to the registered name for direct utf8.X calls; VM-010
// closed the local-alias arm, err1 (D) 'it2'/'len2' pin); any other caller
// yields the undecorated "utf8.<name>" package.loaded-scan fallback
// (deterministic here — each function is a distinct value under exactly one
// field, unlike math's dual-registered atan2/atan, KI-028). luaL_error paths
// (MSGInvalid, the continuation-byte error, "string slice too long") carry
// the where prefix only, no argument name.
//
// Registered deviations:
//
//   - (Closed 2026-12-20, VM-010) The method-self arm ("calling '%s' on bad
//     self", lauxlib.c:181-186) and the local-alias call-site names: the
//     STD-007 seam reproduces both (lauxlib.go argError; n05/n06 battery;
//     err1 (D) segment pins 'it2'/'len2' — the earlier u08 line 3 probe
//     shape is superseded). utf8 functions are still never invoked as
//     methods in practice.
//   - The codes iterator closure reports "?" at the C boundary (the
//     transient closure is in no loaded module — the scan fails,
//     lauxlib.c:187-188; n09/err1 (C) pin) and the call-site binding name
//     from a Lua frame (reproduced since VM-010 — the resolver's local
//     arm, err1 (D) 'it2').
package utf8

import (
	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// maxUnicode is MAXUNICODE (lutf8lib.c:24): the largest valid Unicode code
// point. Strict mode rejects anything above it and the surrogates; it is the
// only extra gate 'lax' lifts.
const maxUnicode = 0x10FFFF

// maxUTF is MAXUTF (lutf8lib.c:26): the utf8.char range gate. Values above
// it fail "value out of range"; values at or below it (surrogates and
// above-U+10FFFF included) encode as-is.
const maxUTF = 0x7FFFFFFF

// msgInvalid is MSGInvalid (lutf8lib.c:29).
const msgInvalid = "invalid UTF-8 code"

// utf8Patt is the UTF8PATT literal (lutf8lib.c:272) — the value of
// utf8.charpattern: a single-UTF-8-character Lua pattern. The official pushes
// it with an explicit length (sizeof(UTF8PATT)/sizeof(char) - 1 = 14 bytes,
// NUL at offset 1); the Go string carries the NUL with length semantics.
const utf8Patt = "[\x00-\x7F\xC2-\xFD][\x80-\xBF]*"

// ---- lutf8lib.c:41-43 byte predicates ----

// isCont mirrors iscont (lutf8lib.c:41): a UTF-8 continuation byte.
func isCont(c byte) bool {
	return c&0xC0 == 0x80
}

// readByte mirrors the official's NUL-terminated string reads: the C decoder
// reads continuation bytes past the logical end and hits the terminating
// '\0' (iscont fails -> invalid; the byteoffset inner do-while "cannot pass
// final '\0'"). Go slices carry no terminator, so out-of-range reads see
// byte 0 — the same rejection, the same stop.
func readByte(b []byte, i int) byte {
	if i >= 0 && i < len(b) {
		return b[i]
	}
	return 0
}

// ---- lobject.c:323-338 (the "%U" encoder behind pushutfchar) ----

// utf8Esc ports official luaO_utf8esc (lobject.c:323-338) — the encoder
// behind lua_pushfstring's "%U" (lobject.c:525-529), used by pushutfchar.
// The lexer carries an independently verified copy of the same loop for
// \u{XXX} escapes (internal/lexer utf8EscBytes, itself probe-verified:
// \u{110000} -> F4 90 80 80); the two are byte-identical by construction.
// The encoder does NOT validate Unicode ranges: values above U+10FFFF and
// surrogates encode as-is (probed: char(0x110000), char(0xD800),
// char(0x7FFFFFFF) -> 6 bytes), so this must NOT be replaced by
// unicode/utf8.EncodeRune (which rejects them).
func utf8Esc(x uint32) []byte {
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

// ---- lutf8lib.c:61-90 (the decoder) ----

// utf8Limits is the official limits table (lutf8lib.c:62-63): the minimum
// value for each sequence length, rejecting overlong representations. The
// first entry (~0) forces an error for non-ascii bytes with no continuation
// bytes (count == 0 — a bare continuation lead: res = c & 0x7F < ~0).
var utf8Limits = [6]uint32{0xFFFFFFFF, 0x80, 0x800, 0x10000, 0x200000, 0x4000000}

// utf8Decode decodes one UTF-8 sequence starting at b[start], mirroring
// lutf8lib.c:61-90 verbatim. The structural checks (continuation bytes,
// limits/overlong, c >= 0xFE) are mode-independent; strict additionally
// rejects code points above U+10FFFF and the surrogates — the only thing
// 'lax' relaxes. Returns the code point and the index just past the sequence
// (the official returns the pointer s + count + 1, or NULL).
//
// The res accumulator is uint32 like the official utfint (unsigned int on
// every platform taking the UINT_MAX>>30 branch): the worst-case 5-
// continuation accumulation tops out at exactly maxUTF, so the res > maxUTF
// check is dead in both implementations — kept for faithfulness.
func utf8Decode(b []byte, start int, strict bool) (code uint32, next int, ok bool) {
	c := uint32(readByte(b, start))
	var res uint32 // final result
	next = start + 1
	if c < 0x80 { // ascii?
		res = c
	} else if c >= 0xfe { // c >= 1111 1110b ?
		return 0, 0, false // would need six or more continuation bytes
	} else {
		count := 0        // to count number of continuation bytes
		for c&0x40 != 0 { // while it needs continuation bytes...
			cc := readByte(b, start+count+1) // read next byte
			if !isCont(cc) {                 // not a continuation byte?
				return 0, 0, false // invalid byte sequence
			}
			res = (res << 6) | (uint32(cc) & 0x3F) // add lower 6 bits
			c <<= 1
			count++
		}
		res |= (c & 0x7F) << (count * 5) // add first byte
		if res > maxUTF || res < utf8Limits[count] {
			return 0, 0, false // invalid byte sequence
		}
		next = start + count + 1 // skip continuation bytes read, +1 first byte
	}
	if strict {
		// check for invalid code points; too large or surrogates
		if res > maxUnicode || (0xD800 <= res && res <= 0xDFFF) {
			return 0, 0, false
		}
	}
	return res, next, true
}

// ---- utflen (lutf8lib.c:98-121) ----

// LenNative mirrors utf8.len: the number of characters that start in [i,j];
// on an ill-formed sequence in the interval it returns fail (nil — the
// official luaL_pushfail is lua_pushnil, lauxlib.h:166) plus the 1-based
// position of the first invalid byte.
func LenNative(L *runtime.State) (int, error) {
	s, err := checkString(L, 1, "len")
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	length := int64(len(b))
	n := int64(0) // counter for the number of characters
	posi, err := optInteger(L, 2, 1, "len")
	if err != nil {
		return 0, err
	}
	posi = posRelat(posi, length)
	posj, err := optInteger(L, 3, -1, "len")
	if err != nil {
		return 0, err
	}
	posj = posRelat(posj, length)
	lax := toBoolean(L, 4)
	// luaL_argcheck(L, 1 <= posi && --posi <= len, 2, "initial position out
	// of bounds") — the C && short-circuits the decrement; the Go form
	// splits the two arms with the same observable behavior.
	if posi < 1 {
		return 0, argError(L, 2, "len", "initial position out of bounds")
	}
	posi--
	if posi > length {
		return 0, argError(L, 2, "len", "initial position out of bounds")
	}
	// luaL_argcheck(L, --posj < len, 3, "final position out of bounds")
	posj--
	if posj >= length {
		return 0, argError(L, 3, "len", "final position out of bounds")
	}
	for posi <= posj {
		_, next, ok := utf8Decode(b, int(posi), !lax)
		if !ok {
			// conversion error? return fail ... and current position
			return 2, L.PushMany([]value.Value{value.Nil(), value.Int(posi + 1)})
		}
		posi = int64(next)
		n++
	}
	return 1, L.Push(value.Int(n))
}

// ---- codepoint (lutf8lib.c:128-154) ----

// CodepointNative mirrors utf8.codepoint: the code points for all characters
// that START in [i,j]. An empty interval (posi > pose) returns no values.
func CodepointNative(L *runtime.State) (int, error) {
	s, err := checkString(L, 1, "codepoint")
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	length := int64(len(b))
	posi, err := optInteger(L, 2, 1, "codepoint")
	if err != nil {
		return 0, err
	}
	posi = posRelat(posi, length)
	pose, err := optInteger(L, 3, posi, "codepoint") // default: j = i
	if err != nil {
		return 0, err
	}
	pose = posRelat(pose, length)
	lax := toBoolean(L, 4)
	// luaL_argcheck(L, posi >= 1, 2, "out of bounds")
	if posi < 1 {
		return 0, argError(L, 2, "codepoint", "out of bounds")
	}
	// luaL_argcheck(L, pose <= len, 3, "out of bounds")
	if pose > length {
		return 0, argError(L, 3, "codepoint", "out of bounds")
	}
	if posi > pose { // empty interval; return no values
		return 0, nil
	}
	if pose-posi >= intMax { // (lua_Integer -> int) overflow?
		return 0, libError(L, "string slice too long")
	}
	n := int(pose-posi) + 1 // upper bound for number of returns
	// luaL_checkstack(L, n, "string slice too long"): the official raises
	// "stack overflow (string slice too long)" through luaL_error when the
	// request fails (lauxlib.c luaL_checkstack). golua54's stack grows and
	// fails beyond MaxStack; the official message shape is reproduced.
	if err := L.CheckStack(n); err != nil {
		return 0, libError(L, "stack overflow (%s)", "string slice too long")
	}
	results := make([]value.Value, 0, n)
	end := int(pose) // s + pose — string end (exclusive, 0-based)
	for idx := int(posi - 1); idx < end; {
		code, next, ok := utf8Decode(b, idx, !lax)
		if !ok {
			return 0, libError(L, "%s", msgInvalid)
		}
		results = append(results, value.Int(int64(code)))
		idx = next
	}
	return len(results), L.PushMany(results)
}

// intMax is the official INT_MAX (limits.h) guard bound for the codepoint
// slice length (lutf8lib.c:139).
const intMax = 0x7FFFFFFF

// ---- pushutfchar / utfchar (lutf8lib.c:157-182) ----

// utfCharBytes mirrors pushutfchar's check-and-encode (lutf8lib.c:157-161):
// the argument passes through the lua_Unsigned cast (a negative wraps to a
// huge value), is gated at MAXUTF ("value out of range"), and encodes
// through the luaO_utf8esc machinery (utf8Esc).
func utfCharBytes(L *runtime.State, arg int) ([]byte, error) {
	n, err := checkInteger(L, arg, "char")
	if err != nil {
		return nil, err
	}
	code := uint64(n) // (lua_Unsigned)(lua_Integer)
	if code > maxUTF {
		return nil, argError(L, arg, "char", "value out of range")
	}
	return utf8Esc(uint32(code)), nil
}

// CharNative mirrors utf8.char: char(n1)..char(n2)... The official's
// single-argument fast path pushes directly; the multi-argument path
// accumulates through luaL_Buffer. Both are observationally identical to
// check-and-encode each argument in order and concatenate (the official's
// buffer is discarded when an argument fails — only the error is observable;
// probed: char(65, nil, 66) -> "bad argument #2 ... got nil").
func CharNative(L *runtime.State) (int, error) {
	n := L.GetTop() // number of arguments (lua_gettop)
	if n == 1 {     // optimize common case of single char
		b, err := utfCharBytes(L, 1)
		if err != nil {
			return 0, err
		}
		return 1, L.Push(L.NewString(string(b))) // GC-010: the official pushlstring creation charges
	}
	var buf []byte // luaL_Buffer accumulation (luaL_addvalue per argument)
	for i := 1; i <= n; i++ {
		b, err := utfCharBytes(L, i)
		if err != nil {
			return 0, err
		}
		buf = append(buf, b...)
	}
	return 1, L.Push(L.NewString(string(buf))) // GC-010: the official pushlstring creation charges
}

// ---- byteoffset (lutf8lib.c:189-227) ----

// OffsetNative mirrors utf8.offset: the index where the n-th character
// counting from position i starts (0 means the character at i; a negative n
// counts from the end). When the target character does not exist, returns
// fail (nil). The official walk yields one-past-the-end positions as-is
// (probed: offset("abc",4) = 4, offset("a\xC2\xA2",3) = 4) — mirrored
// exactly, not clamped; i = len+1 is legal (the bounds check is --posi <=
// len, so the NUL slot passes: probed offset("abc",1,4) = 4, offset("",1)
// = 1).
func OffsetNative(L *runtime.State) (int, error) {
	s, err := checkString(L, 1, "offset")
	if err != nil {
		return 0, err
	}
	n, err := checkInteger(L, 2, "offset")
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	length := int64(len(b))
	posi := int64(1)
	if n < 0 {
		posi = length + 1 // default: count from the end backwards
	}
	iposi, err := optInteger(L, 3, posi, "offset")
	if err != nil {
		return 0, err
	}
	posi = posRelat(iposi, length)
	// luaL_argcheck(L, 1 <= posi && --posi <= len, 3, "position out of bounds")
	if posi < 1 {
		return 0, argError(L, 3, "offset", "position out of bounds")
	}
	posi--
	if posi > length {
		return 0, argError(L, 3, "offset", "position out of bounds")
	}
	isContAt := func(i int64) bool { return isCont(readByte(b, int(i))) }
	if n == 0 {
		// find beginning of current byte sequence
		for posi > 0 && isContAt(posi) {
			posi--
		}
	} else {
		if isContAt(posi) {
			return 0, libError(L, "initial position is a continuation byte")
		}
		if n < 0 {
			for n < 0 && posi > 0 { // move back
				// find beginning of previous character
				posi--
				for posi > 0 && isContAt(posi) {
					posi--
				}
				n++
			}
		} else {
			n-- // do not move for 1st character
			for n > 0 && posi < length {
				// find beginning of next character. The official's inner
				// do-while carries no bounds guard — it "cannot pass final
				// '\0'"; readByte's NUL mirror stops it at the same point.
				posi++
				for isContAt(posi) {
					posi++
				}
				n--
			}
		}
	}
	if n == 0 { // did it find given character?
		return 1, L.Push(value.Int(posi + 1))
	}
	return 1, L.Push(value.Nil()) // no such character: fail
}

// ---- iter_codes / iter_aux (lutf8lib.c:230-268) ----

// iterAux mirrors iter_aux (lutf8lib.c:230-248): the codes iterator. The
// control variable is read through lua_tointeger (lapi.c lua_tointegerx ->
// the tointeger macro): a failed conversion reads 0 (restart), a negative
// wraps to huge unsigned and ends the iteration. A decoded sequence followed
// by another continuation byte means the previous sequence was truncated —
// "invalid UTF-8 code" (bare luaL_error; both modes: the check is
// structural).
func iterAux(L *runtime.State, strict bool) (int, error) {
	// The official checkString error name here is the unnamed-closure "?"
	// at the C boundary (see funcName); from a Lua frame the resolver names
	// the call-site binding instead (VM-010 — err1 (D) 'it2' pin).
	s, err := checkString(L, 1, "?")
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	length := int64(len(b))
	var n uint64 // (lua_Unsigned)lua_tointeger(L, 2)
	if v, ok := stackArg(L, 2); ok {
		if i, ok2 := toIntegerValue(v); ok2 {
			n = uint64(i)
		}
	}
	if n < uint64(length) {
		// go to next character (the NUL mirror stops the walk at len)
		for isCont(readByte(b, int(n))) {
			n++
		}
	}
	if n >= uint64(length) {
		return 0, nil // no more codepoints (also handles negative 'n')
	}
	code, next, ok := utf8Decode(b, int(n), strict)
	if !ok || isCont(readByte(b, next)) {
		return 0, libError(L, "%s", msgInvalid)
	}
	return 2, L.PushMany([]value.Value{
		value.Int(int64(n) + 1), // 1-based byte position
		value.Int(int64(code)),
	})
}

// IterAuxStrictNative is iter_auxstrict (lutf8lib.c:251-253).
func IterAuxStrictNative(L *runtime.State) (int, error) {
	return iterAux(L, true)
}

// IterAuxLaxNative is iter_auxlax (lutf8lib.c:255-257).
func IterAuxLaxNative(L *runtime.State) (int, error) {
	return iterAux(L, false)
}

// CodesNative mirrors iter_codes (lutf8lib.c:260-268): the iterator (strict
// or lax), the string, and 0. The first byte must not be a continuation byte
// (argcheck at call time); the empty string passes — its NUL read is not a
// continuation byte.
func CodesNative(L *runtime.State) (int, error) {
	// The official reads lax before the string check (lutf8lib.c:261-262) —
	// observationally identical (toBoolean cannot fail); mirrored for
	// verbatim fidelity.
	lax := toBoolean(L, 2)
	s, err := checkString(L, 1, "codes")
	if err != nil {
		return 0, err
	}
	b := []byte(s)
	if len(b) > 0 && isCont(b[0]) {
		return 0, argError(L, 1, "codes", msgInvalid)
	}
	iter := IterAuxLaxNative
	if !lax {
		iter = IterAuxStrictNative
	}
	return 3, L.PushMany([]value.Value{
		runtime.WrapFunction(&runtime.Function{Native: iter}),
		// GC-010 not wired: the official iter_codes pushes the ORIGINAL string
		// (lua_pushvalue, lutf8lib.c:265 — zero creation, zero charge); this
		// extraction copy stays unbilled, matching the official per-call zero.
		value.Str(s),
		value.Int(0),
	})
}

// ---- luaopen_utf8 (lutf8lib.c:275-292) ----

// utf8Funcs is the official funcs[] table (lutf8lib.c:275-284) in
// registration order. The official's charpattern placeholder
// ({"charpattern", NULL}) transiently stores false through luaL_setfuncs
// (lauxlib.c:955-969) and is overwritten by the pattern string in
// luaopen_utf8 — unobservable, so the field is set directly here.
var utf8Funcs = []struct {
	name string
	fn   runtime.NativeFunc
}{
	{"offset", OffsetNative},
	{"codepoint", CodepointNative},
	{"char", CharNative},
	{"len", LenNative},
	{"codes", CodesNative},
}

// NewLib mirrors luaopen_utf8 (lutf8lib.c:287-292): luaL_newlib builds the
// library table and registers the functions, then charpattern is set to
// UTF8PATT (pushed with the explicit 14-byte length). The natives are
// state-free; the State parameter is the GC-010 charge channel — the
// registration keys go through L.NewString (the official lua_pushstring
// bills on intern miss, lauxlib.c:344-352).
func NewLib(L *runtime.State) (value.Value, error) {
	tbl := luaTable.New()
	for _, r := range utf8Funcs {
		if err := tbl.Set(L.NewString(r.name),
			runtime.WrapFunction(&runtime.Function{Native: r.fn})); err != nil {
			return value.Nil(), err
		}
	}
	if err := tbl.Set(L.NewString("charpattern"), L.NewString(utf8Patt)); err != nil { // GC-010
		return value.Nil(), err
	}
	return tbl.Wrap(), nil
}
