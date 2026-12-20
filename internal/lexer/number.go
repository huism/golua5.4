package lexer

import (
	"errors"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/token"
)

// maxSigDig mirrors official MAXSIGDIG (lobject.c): maximum number of
// significant hex digits accumulated before the exponent takes over.
const maxSigDig = 30

// readNumeral reads a numeral and converts it, mirroring official
// read_numeral (llex.c) + luaO_str2num (lobject.c). The caller guarantees
// the current byte is a digit; for '.N' forms the leading '.' was already
// saved into the buffer by the caller.
//
// Collection pattern (official comment):
//
//	%d(%x|%.|([Ee][+-]?))* | 0[Xx](%x|%.|([Pp][+-]?))*
//
// The sign is accepted only directly after a valid exponent mark, so
// '3-4' and '0xe+1' are not read as single numbers. A numeral touching a
// letter consumes one extra byte to force the "malformed number" error.
func (l *Lexer) readNumeral(pos token.Position) (token.Token, *Error) {
	first := l.curr() // digit (guaranteed)
	l.saveAndNext()
	expo := "Ee"
	if first == '0' && l.checkNext2("xX") { // hexadecimal?
		expo = "Pp"
	}
	for {
		if l.checkNext2(expo) { // exponent mark?
			l.checkNext2("-+") // optional exponent sign
		} else if isXDigit(l.curr()) || l.curr() == '.' {
			l.saveAndNext()
		} else {
			break
		}
	}
	if isAlpha(l.curr()) { // is numeral touching a letter?
		l.saveAndNext() // force an error
	}
	text := string(l.buff)
	kind, i, f, ok := str2Num(text)
	if !ok { // format error?
		return token.Token{}, l.newError("malformed number", "'"+text+"'")
	}
	tok := token.Token{Kind: kind, Pos: pos, Raw: text}
	if kind == token.Int {
		tok.Int = i
	} else {
		tok.Float = f
	}
	return tok, nil
}

// NumberFromString converts a numeral string to a Lua number, mirroring
// official luaO_str2num (lobject.c): the integer path (l_str2int) is tried
// first, then the float path (l_str2d). It returns the token kind and the
// value in the matching field. Exported for consumers outside the lexer —
// the test harness's error() level coercion (VM-009: the official
// lua_tointegerx string path goes through l_strton -> luaO_str2num) and,
// in Phase 8, the base library's tonumber.
func NumberFromString(s string) (kind token.Kind, i int64, f float64, ok bool) {
	return str2Num(s)
}

// str2Num converts a numeral string to a Lua number, mirroring official
// luaO_str2num (lobject.c): the integer path (l_str2int) is tried first,
// then the float path (l_str2d). It returns the token kind and value.
// This function is also the basis for tonumber() in the string/base
// libraries (Phase 8).
func str2Num(s string) (kind token.Kind, i int64, f float64, ok bool) {
	if iv, ok := str2int(s); ok {
		return token.Int, iv, 0, true
	}
	if fv, ok := str2d(s); ok {
		return token.Flt, 0, fv, true
	}
	return 0, 0, 0, false
}

// str2int ports official l_str2int (lobject.c): pure integer numerals
// (decimal or hexadecimal, optional sign, surrounding spaces allowed).
//
// Decimal overflow falls through to the float path. Hexadecimal performs
// NO overflow check — it wraps modulo 2^64 (verified against reference:
// 0x1ffffffffffffffff evaluates to -1).
func str2int(s string) (int64, bool) {
	i := 0
	for i < len(s) && isSpace(int(s[i])) {
		i++ // skip initial spaces
	}
	neg := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		neg = s[i] == '-'
		i++
	}
	var a uint64
	empty := true
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		i += 2 // skip '0x'
		for i < len(s) && isXDigit(int(s[i])) {
			a = a*16 + uint64(hexValue(int(s[i]))) // wraps, as official
			empty = false
			i++
		}
	} else { // decimal
		const maxBy10 = uint64(math.MaxInt64 / 10)
		const maxLastD = uint64(math.MaxInt64 % 10)
		dAllow := maxLastD
		if neg {
			dAllow = maxLastD + 1 // -2^63 (LUA_MININTEGER) is representable
		}
		for i < len(s) && isDigit(int(s[i])) {
			d := uint64(s[i] - '0')
			if a >= maxBy10 && (a > maxBy10 || d > dAllow) {
				return 0, false // overflow: do not accept as integer
			}
			a = a*10 + d
			empty = false
			i++
		}
	}
	for i < len(s) && isSpace(int(s[i])) {
		i++ // skip trailing spaces
	}
	if empty || i != len(s) {
		return 0, false // something wrong in the numeral
	}
	if neg {
		return int64(0 - a), true // two's-complement wrap (l_castU2S(0u - a))
	}
	return int64(a), true
}

// firstSpecial mirrors official strpbrk(s, ".xXnN"): returns the
// lowercased first occurrence of any special character, or 0.
func firstSpecial(s string) byte {
	for j := 0; j < len(s); j++ {
		switch s[j] {
		case '.', 'x', 'X', 'n', 'N':
			return lowerByte(s[j])
		}
	}
	return 0
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// str2d ports official l_str2d (lobject.c) for the C locale: mode 'n'
// (inf/nan forms) is rejected; mode 'x' uses the hexadecimal float
// parser; otherwise decimal conversion.
//
// The official locale-decimal-point retry is intentionally omitted:
// golua54 accepts only '.' as the radix mark, matching the default C
// locale behavior of the reference build (recorded in the compatibility
// docs; a host that changes locale affects official Lua but not golua54).
func str2d(s string) (float64, bool) {
	mode := firstSpecial(s)
	if mode == 'n' { // reject 'inf' and 'nan'
		return 0, false
	}
	return str2dLoc(s, mode)
}

// str2dLoc mirrors l_str2dloc: convert and require full consumption
// (trailing spaces allowed, as official skips them after strtod).
func str2dLoc(s string, mode byte) (float64, bool) {
	if mode == 'x' {
		return strx2Number(s)
	}
	// strtod skips leading spaces; l_str2dloc skips trailing ones.
	t := strings.Trim(s, " \t\n\v\f\r")
	if t == "" {
		return 0, false // nothing recognized (endptr == s)
	}
	// Underscores are Go-literal syntax, never Lua numeral syntax.
	if strings.ContainsRune(t, '_') {
		return 0, false
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && ne.Err == strconv.ErrRange {
			// C strtod returns ±HUGE_VAL (overflow) or 0/denormal
			// (underflow) with ERANGE; Lua does not check errno, so
			// the value is accepted.
			return f, true
		}
		return 0, false
	}
	return f, true
}

// satExp bounds the hexadecimal-float exponent accumulator. The official C
// code accumulates `int exp1` (32-bit) with signed overflow UB; the
// reference binary (gcc -O2 + glibc) observably behaves as an unbounded
// accumulator followed by ldexp saturation: 0x1p2147483648, 0x1p4294967296,
// 0x1p9223372036854775808 and 0x1p99999999999999999999 all evaluate to
// +inf, and the mirror negatives to 0 (verified against Lua 5.4.9 on
// 2026-12-12). Saturating at 2^62 reproduces every observed behavior while
// staying portable; exponents beyond any meaningful double exponent only
// reach ldexpSat, which saturates identically.
const satExp = int64(1) << 62

// strx2Number ports official lua_strx2number (lobject.c): hexadecimal
// float conversion following C99 strtod hex semantics.
func strx2Number(s string) (float64, bool) {
	r := 0.0                 // result accumulator
	sigdig, nosigdig := 0, 0 // digit counts
	var e int64              // exponent correction
	i := 0
	for i < len(s) && isSpace(int(s[i])) {
		i++ // skip initial spaces
	}
	neg := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		neg = s[i] == '-'
		i++
	}
	if i+1 >= len(s) || s[i] != '0' || (s[i+1] != 'x' && s[i+1] != 'X') {
		return 0, false // invalid format (no '0x')
	}
	i += 2 // skip '0x'
	hasdot := false
	for ; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if hasdot {
				break // second dot? stop loop
			}
			hasdot = true
		} else if isXDigit(int(c)) {
			if sigdig == 0 && c == '0' {
				nosigdig++ // non-significant digit (zero)?
			} else {
				sigdig++
				if sigdig <= maxSigDig {
					r = r*16 + float64(hexValue(int(c)))
				} else {
					e++ // too many digits; ignore, but count for exponent
				}
			}
			if hasdot {
				e-- // decimal digit? correct exponent
			}
		} else {
			break // neither a dot nor a digit
		}
	}
	if sigdig+nosigdig == 0 {
		return 0, false // no digits? invalid format
	}
	e *= 4 // each digit multiplies/divides value by 2^4
	if i < len(s) && (s[i] == 'p' || s[i] == 'P') {
		i++ // skip 'p'
		neg1 := false
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			neg1 = s[i] == '-'
			i++
		}
		if i >= len(s) || !isDigit(int(s[i])) {
			return 0, false // invalid; must have at least one digit
		}
		var exp1 int64
		for i < len(s) && isDigit(int(s[i])) {
			d := int64(s[i] - '0')
			if exp1 > (satExp-d)/10 {
				exp1 = satExp // saturate (see satExp comment)
				i++
				for i < len(s) && isDigit(int(s[i])) {
					i++ // consume the rest, value already saturated
				}
				break
			}
			exp1 = exp1*10 + d
			i++
		}
		if neg1 {
			exp1 = -exp1
		}
		e += exp1
	}
	for i < len(s) && isSpace(int(s[i])) {
		i++ // skip trailing spaces (l_str2dloc)
	}
	if i != len(s) {
		return 0, false // trailing chars
	}
	if neg {
		r = -r
	}
	return ldexpSat(r, e), true
}

// ldexpSat ports C99 ldexp for arbitrary (even int64-range) exponents:
// exact scaling when the result is representable, ±Inf on overflow, ±0 on
// underflow. math.Ldexp is used for the non-saturating middle range, where
// it is exact (including correctly rounded denormals, verified against the
// reference). Portable to 32-bit int platforms: after the saturation
// checks |e| < 2100 always fits in int.
func ldexpSat(r float64, e int64) float64 {
	if r == 0 || math.IsInf(r, 0) || math.IsNaN(r) {
		return r // ldexp(±0, e) = ±0; ldexp(±Inf, e) = ±Inf; NaN propagates
	}
	rExp := floorLog2(r) // floor(log2 |r|), in [-1074, 1023]
	if e >= int64(1024)-int64(rExp) {
		// |r| * 2^e >= 2^1024 > DBL_MAX: overflow.
		if math.Signbit(r) {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	if e <= int64(-1076)-int64(rExp) {
		// |r| * 2^e < 2^-1075 (half of the smallest denormal): rounds to
		// zero under round-to-nearest-even. The boundary case (e ==
		// -1075-rExp) can round up and is left to math.Ldexp.
		if math.Signbit(r) {
			return math.Copysign(0, -1)
		}
		return 0
	}
	return math.Ldexp(r, int(e))
}

// floorLog2 returns floor(log2 |r|) for a nonzero finite float64.
func floorLog2(r float64) int {
	fb := math.Float64bits(r)
	field := int((fb >> 52) & 0x7FF)
	if field != 0 {
		return field - 1023 // normal number
	}
	// Denormal: r = m * 2^-1074 with 1 <= m < 2^52.
	m := fb & 0xFFFFFFFFFFFFF
	return -1074 + bits.Len64(m) - 1
}
