package value

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/platform"
)

// This file mirrors the official number conversion and formatting code:
//
//   - Str2Num        <- lobject.c luaO_str2num (l_str2int + l_str2d +
//                      lua_strx2number), verified against the reference:
//                      decimal integers overflow to float, hex integers wrap
//                      mod 2^64, "inf"/"nan" strings are rejected, hex floats
//                      use C99 strtod semantics with the 30-significant-digit
//                      cap, surrounding spaces are allowed.
//   - NumberToString <- lobject.c tostringbuff (lua_integer2str /
//                      lua_number2str + the ".0" suffix rule), with the
//                      official "inf"/"-inf"/"nan"/"-nan" rendering.
//   - FltToInt       <- lvm.c luaV_flttointeger + luaconf.h
//                      lua_numbertointeger.
//
// Locale caveats (documented deviations): the official code uses the C
// locale for the decimal point (lua_getlocaledecpoint) and isspace; we
// always use '.' and the C isspace set {' ', '\t', '\n', '\v', '\f', '\r'},
// which matches the reference build's default C locale.

// F2Imode selects the rounding applied when converting a float to an
// integer (official lvm.h F2Imod).
type F2Imode int

const (
	// F2Ieq accepts only exact integral values (official F2Ieq /
	// LUA_FLOORN2I — the default for bitwise ops and luaV_tointegerns).
	F2Ieq F2Imode = iota
	// F2Ifloor takes the floor of the value.
	F2Ifloor
	// F2Iceil takes the ceiling of the value.
	F2Iceil
)

// FltToInt converts a float to an integer following luaV_flttointeger:
// floor the value, apply the mode rounding (F2Ieq rejects non-integral
// values, F2Iceil bumps floor+1 when non-integral), then require the range
// [-2^63, 2^63) per lua_numbertointeger.
func FltToInt(f float64, mode F2Imode) (int64, bool) {
	fl := math.Floor(f)
	if f != fl { // not an integral value?
		switch mode {
		case F2Ieq:
			return 0, false
		case F2Iceil:
			fl += 1 // convert floor to ceil (remember: f != fl)
		}
	}
	// lua_numbertointeger: n >= (lua_Number)LUA_MININTEGER &&
	//                     n < -(lua_Number)LUA_MININTEGER
	if fl >= minIntAsFloat && fl < maxIntPlus1AsFloat {
		return int64(fl), true
	}
	return 0, false
}

const (
	minIntAsFloat      = -9.223372036854775808e18 // -2^63, exact
	maxIntPlus1AsFloat = 9.223372036854775808e18  //  2^63, exact
)

// ToInt converts v to an integer following luaV_tointegerns (no string
// coercion): integers pass through, floats convert per mode, everything
// else fails.
func (v Value) ToInt(mode F2Imode) (int64, bool) {
	switch v.t {
	case KindInt:
		return v.i, true
	case KindFloat:
		return FltToInt(v.f, mode)
	default:
		return 0, false
	}
}

// intFitsFloat reports official l_intfitsf: whether i converts to a float
// without rounding (double mantissa = 53 bits, so |i| <= 2^53). Used by
// the int/float comparison rules.
func intFitsFloat(i int64) bool {
	const maxIntFitSF uint64 = 1 << 53
	u := uint64(i)
	return maxIntFitSF+u <= 2*maxIntFitSF
}

// NumberToString formats a number value exactly as the official
// tostringbuff: integers as decimal; floats as C "%.14g" with the official
// inf/nan rendering and the rule that an all-digits result gains a ".0"
// suffix (so 3.0 prints "3.0" while 1e+14 prints "1e+14").
// Precondition: v is a number.
func NumberToString(v Value) string {
	if v.t == KindInt {
		return strconv.FormatInt(v.i, 10)
	}
	return numberToString(v.f)
}

func numberToString(f float64) string {
	if math.IsNaN(f) {
		// Host printf convention (platform.NaNPrintfHasSign): glibc prints a
		// sign-bit-set NaN "-nan"; macOS strips the sign at every conversion
		// ("nan"). The official's tostringbuff goes through the host printf,
		// so the renderer must mirror it.
		if platform.NaNPrintfHasSign && math.Signbit(f) {
			return "-nan"
		}
		return "nan"
	}
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', 14, 64) // C "%.14g"
	// Official: if (buff[strspn(buff, "-0123456789")] == '\0') adds ".0".
	if isIntegerLike(s) {
		s += ".0"
	}
	return s
}

// isIntegerLike reports whether s consists solely of '-', '0'-'9'
// (official strspn(buff, "-0123456789") == full length).
func isIntegerLike(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '-' && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Str2Num converts s to a Lua number following the official luaO_str2num
// grammar. It returns the value and true on success; on failure the nil
// value and false (the official tonumber() rejection semantics).
//
// Grammar (verified against Lua 5.4.9):
//
//   - optional surrounding spaces (C isspace set), optional '+'/'-' sign;
//   - integer attempt first (l_str2int): decimal digits with int64 overflow
//     detection (overflow makes it fall through to float), or 0x/0X hex
//     digits accumulating with mod-2^64 wraparound (no overflow rejection —
//     "0x10000000000000000" is the integer 0);
//   - otherwise float (l_str2d): a string whose first special character
//     from ".xXnN" is 'n'/'N' is rejected outright ("inf"/"nan" are not
//     numbers); 'x'/'X' selects the C99 hex-float form
//     0x[hex][.hex][p[sign]digits] (30 significant digits, exponent
//     correction); '.' or no special character selects decimal strtod form
//     [digits][.digits][e[sign]digits] (at least one digit overall).
func Str2Num(s string) (Value, bool) {
	if v, ok := str2int(s); ok {
		return v, true
	}
	if v, ok := str2float(s); ok {
		return v, true
	}
	return Nil(), false
}

// isSpaceC reports the C locale isspace set.
func isSpaceC(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

func skipSpace(s string, i int) int {
	for i < len(s) && isSpaceC(s[i]) {
		i++
	}
	return i
}

// isneg mirrors official isneg: consumes '+'/'-' and reports negativity.
func isneg(s string, i int) (neg bool, next int) {
	if i < len(s) && s[i] == '-' {
		return true, i + 1
	}
	if i < len(s) && s[i] == '+' {
		return false, i + 1
	}
	return false, i
}

func isDigitC(c byte) bool { return c >= '0' && c <= '9' }

func isXDigit(c byte) bool {
	return isDigitC(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default: // 'A'-'F'
		return int(c-'A') + 10
	}
}

// str2int mirrors l_str2int: returns the integer value and true when the
// whole string (modulo surrounding spaces) is a decimal or hex integer.
const (
	maxBy10  = uint64(math.MaxInt64) / 10 // 922337203685477580
	maxLastD = int(math.MaxInt64 % 10)    // 7
)

func str2int(s string) (Value, bool) {
	var a uint64
	empty := true
	i := skipSpace(s, 0)
	neg, i := isneg(s, i)
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		i += 2 // skip '0x'; hex accumulates with wraparound (no overflow check)
		for ; i < len(s) && isXDigit(s[i]); i++ {
			a = a*16 + uint64(hexValue(s[i]))
			empty = false
		}
	} else {
		for ; i < len(s) && isDigitC(s[i]); i++ {
			d := int(s[i] - '0')
			// Official overflow check; for negatives the allowed last digit
			// extends by one (range reaches -2^63).
			if a >= maxBy10 && (a > maxBy10 || d > maxLastD+boolInt(neg)) {
				return Nil(), false // do not accept it (as integer)
			}
			a = a*10 + uint64(d)
			empty = false
		}
	}
	i = skipSpace(s, i)
	if empty || i != len(s) {
		return Nil(), false
	}
	if neg {
		return Int(int64(0 - a)), true // l_castU2S: two's-complement wrap
	}
	return Int(int64(a)), true
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// str2float mirrors l_str2d + l_str2dloc.
func str2float(s string) (Value, bool) {
	// mode from the first special character in ".xXnN" (official strpbrk).
	mode := byte(0)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '.', 'x', 'X', 'n', 'N':
			mode = c
		}
		if mode != 0 {
			break
		}
	}
	// The official code lowercases the mode char and tests 'n'/'x'; both
	// spellings are handled explicitly here (equivalent).
	switch mode {
	case 'n', 'N':
		return Nil(), false // reject 'inf' and 'nan'
	case 'x', 'X':
		f, end, ok := strx2number(s)
		if !ok {
			return Nil(), false
		}
		return Float(f), atEnd(s, end)
	default: // '.' or no special char: decimal strtod form
		f, ok := decimalStrtod(s)
		if !ok {
			return Nil(), false
		}
		return Float(f), true
	}
}

// atEnd mirrors l_str2dloc's tail: skip spaces; success iff end of string.
func atEnd(s string, i int) bool {
	i = skipSpace(s, i)
	return i == len(s)
}

// maxSigDig mirrors official MAXSIGDIG (30): hex-float digits beyond this
// are ignored for the mantissa but still count toward the exponent.
const maxSigDig = 30

// strx2number mirrors lua_strx2number (C99 strtod hex-float semantics).
// It returns the value and the index parsing stopped at (the official
// endptr); ok is false when nothing valid was recognized (endptr == s).
func strx2number(s string) (float64, int, bool) {
	i := skipSpace(s, 0)
	neg, i := isneg(s, i)
	if i+1 >= len(s) || s[i] != '0' || (s[i+1] != 'x' && s[i+1] != 'X') {
		return 0, i, false // invalid format (no '0x'); endptr stays at start
	}
	i += 2 // skip '0x' and read numeral
	var r float64
	sigdig, nosigdig := 0, 0
	var e int64
	hasdot := false
	for ; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if hasdot {
				break // second dot? stop loop
			}
			hasdot = true
		} else if isXDigit(c) {
			if sigdig == 0 && c == '0' {
				nosigdig++ // non-significant digit (zero)
			} else if sigdig++; sigdig <= maxSigDig {
				r = r*16 + float64(hexValue(c))
			} else {
				e++ // too many digits; ignore, but still count for exponent
			}
			if hasdot {
				e-- // decimal digit? correct exponent
			}
		} else {
			break // neither a dot nor a digit
		}
	}
	if nosigdig+sigdig == 0 {
		return 0, skipSpace(s, 0), false // no digits? invalid format
	}
	end := i // official: *endptr valid up to here
	e *= 4   // each digit multiplies/divides value by 2^4
	if i < len(s) && (s[i] == 'p' || s[i] == 'P') {
		i++
		neg1, i := isneg(s, i)
		if i >= len(s) || !isDigitC(s[i]) {
			// Invalid exponent: official leaves endptr at 'p', so the tail
			// check ("no trailing chars") always rejects this string.
			return 0, end, false
		}
		var exp1 int64
		for ; i < len(s) && isDigitC(s[i]); i++ {
			d := int64(s[i] - '0')
			// KI-005: the official int32 accumulator has signed-overflow UB;
			// the reference (gcc -O2 + glibc) observably behaves as an
			// unbounded accumulator with ldexp saturation (0x1p2147483648,
			// 0x1p4294967296, 0x1p9223372036854775808 and
			// 0x1p99999999999999999999 all evaluate to +/-inf; the
			// negative-exponent mirrors to +/-0 — probe p25 against the
			// reference, 2026-12-12). Saturate at 2^62 exactly like the
			// lexer's satExp so both packages share one documented policy.
			if exp1 > (maxSatExp-d)/10 {
				exp1 = maxSatExp
				i++
				for i < len(s) && isDigitC(s[i]) {
					i++ // consume the rest; value already saturated
				}
				break
			}
			exp1 = exp1*10 + d
		}
		if neg1 {
			exp1 = -exp1
		}
		e += exp1
		end = i
	}
	if neg {
		r = -r
	}
	return ldexpSat(r, e), end, true
}

// maxSatExp bounds the hexadecimal-float exponent accumulator (2^62), the
// same saturation policy as the lexer's satExp (KI-005).
const maxSatExp = int64(1) << 62

// maxLdexpExp clamps the exponent before the math.Ldexp int conversion so
// the saturation policy is portable to 32-bit platforms: any |e| beyond
// 2^20 overflows or underflows a double identically (the largest double
// exponent is 1023; the smallest subnormal step is 2^-1074).
const maxLdexpExp = int64(1) << 20

// ldexpSat scales r by 2^e with saturation: exponents beyond the double
// range yield +/-inf (or signed zero on underflow, preserving r's sign),
// matching glibc ldexp and the reference build's observed behavior.
func ldexpSat(r float64, e int64) float64 {
	if e > maxLdexpExp {
		e = maxLdexpExp
	} else if e < -maxLdexpExp {
		e = -maxLdexpExp
	}
	return math.Ldexp(r, int(e))
}

// decimalStrtod parses the official decimal strtod subset: optional spaces,
// sign, a numeral with at least one digit (integer, "12.", ".5", "1.5"),
// optional exponent, optional trailing spaces. Rounding is correctly-rounded
// (Go strconv), matching glibc strtod. The official locale-retry path
// (decimal-point replacement) is skipped: we always use '.'.
func decimalStrtod(s string) (float64, bool) {
	i := skipSpace(s, 0)
	_, i = isneg(s, i)
	digits := 0
	for i < len(s) && isDigitC(s[i]) {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigitC(s[i]) {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, false // no digits at all
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j >= len(s) || !isDigitC(s[j]) {
			return 0, false // exponent requires at least one digit
		}
		for j < len(s) && isDigitC(s[j]) {
			j++
		}
		i = j
	}
	i = skipSpace(s, i)
	if i != len(s) {
		return 0, false // trailing characters
	}
	// Validation above guarantees s[:i] is exactly [spaces][sign]numeral
	// [spaces] over ASCII-only characters, so trimming the C-space set
	// yields a string Go's ParseFloat accepts (correctly rounded, like
	// glibc strtod).
	f, err := strconv.ParseFloat(strings.Trim(s[:i], " \t\n\v\f\r"), 64)
	if err != nil {
		// ErrRange means the value overflows to ±Inf (official strtod
		// returns HUGE_VAL) — verified: tonumber("9e999") is inf.
		// Underflow already yields 0 without an error, matching the
		// official tonumber("1e-999") == 0.0.
		if !errors.Is(err, strconv.ErrRange) {
			return 0, false
		}
	}
	return f, true
}
