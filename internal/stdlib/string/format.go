package string

// string.format (str_format, lstrlib.c:1272-1377) — the conversion engine of
// the STD-002 commit C. The port mirrors the C structure item by item: the
// main loop over the format string, getformat's specification capture, the
// per-conversion check ORDER (checkformat before/after the value check
// exactly as the C switch does), and the error vocabulary split — argument
// errors through argError ("bad argument #N to 'string.format' (...)"),
// specification errors through libError (the where(1) decoration, bare under
// a pcall C caller).
//
// The C side hands each specification to snprintf; the Go port parses the
// specification (parseSpec mirrors checkformat, lstrlib.c:1224-1237) and
// renders it directly. Two C buffer-size artifacts are deliberately NOT
// ported: MAX_ITEMF's extra '%f' headroom and the %s "l >= 100 without
// precision" guard (both exist to keep long strings out of the fixed
// luaL_Buffer slots). In Go the normal path yields identical bytes: a width
// of at most 99 never pads a >= 100-byte string, and truncation only happens
// with precision (probed: %99s of 150 chars -> 150, %99.2s -> 99).
//
// Float rendering relies on strconv.FormatFloat matching glibc for f/e/g
// (round-half-to-even ties: 0.125 -> "0.12", 0.135 -> "0.14", -0.5 -> "-0",
// 2.5 -> "2" — verified against the official and the C probes). Go's strconv
// has no 'a' verb, so %a extracts the IEEE-754 bits directly (renderHex).
// The %g rule is the rounding-aware exponent form (renderG): P = precision
// (6 default, 1 when zero), X = the exponent of the P-1-digit 'e' rendering;
// X < -4 or X >= P -> E style, else F style at p-1-X decimals (the cprobe3
// g01-g35 battery pins every branch, including the '#' dot forms "1.e+03").

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// ---- lstrlib.c constants (1070-1119) ----

// maxFormat is MAX_FORMAT (lstrlib.c:1119). getformat rejects a captured
// specification length of MAX_FORMAT-10 = 22 or more ("invalid format (too
// long)", probed: 25 digits + 'd').
const (
	maxFormat        = 32
	tooLongThreshold = maxFormat - 10
)

// specChars is getformat's strspn set (L_FMTFLAGSF "123456789.",
// lstrlib.c:1247): the full float flag set plus digits plus the point. '0'
// is captured here as a character; whether it is a VALID flag depends on the
// conversion's set (parseSpec).
const specChars = "-+#0 123456789."

// The valid flag sets (L_FMTFLAGSF/X/I/U/C, lstrlib.c:1101-1112). The
// official comment lists 'F' among the float conversions, but str_format's
// switch has no 'F' case ("%F" falls to default: invalid conversion).
const (
	fmtFlagsF = "-+#0 " // a A e E f g G
	fmtFlagsX = "-#0"   // o x X
	fmtFlagsI = "-+0 "  // d i
	fmtFlagsU = "-0"    // u
	fmtFlagsC = "-"     // c p s
)

// spec is a parsed conversion specification (checkformat's output: the flags
// and the width/precision numbers sprintf would have used).
type spec struct {
	left, zero, plus, space, alt bool
	hasWidth                     bool
	width                        int
	hasPrec                      bool
	prec                         int
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// ---- FormatNative (str_format, lstrlib.c:1272-1377) ----

// FormatNative mirrors str_format: lua_gettop captured up front, the format
// string through checkString (the official luaL_checklstring — number slots
// are replaced, unobservable from Lua), then the loop: literal bytes pass
// through, "%%" emits one '%', and every other '%' opens a format item whose
// argument is checked for existence FIRST ("no value" argerror at the failing
// conversion's index — probed: "%q%d" with one argument errors at #3).
func FormatNative(L *runtime.State) (int, error) {
	top := L.GetTop()
	arg := 1
	strfrmt, err := checkString(L, arg, "format")
	if err != nil {
		return 0, err
	}
	var b strings.Builder
	b.Grow(len(strfrmt))
	i := 0
	for i < len(strfrmt) {
		if strfrmt[i] != '%' {
			b.WriteByte(strfrmt[i])
			i++
			continue
		}
		i++ // past '%'
		if i < len(strfrmt) && strfrmt[i] == '%' {
			b.WriteByte('%') // "%%"
			i++
			continue
		}
		// Format item: the argument existence check precedes getformat.
		arg++
		if arg > top {
			return 0, argError(L, arg, "format", "no value")
		}
		form, conv, next, err := getFormat(L, strfrmt[i:])
		if err != nil {
			return 0, err
		}
		i += next
		switch conv {
		case 'c':
			// checkformat FIRST, then the value (lstrlib.c:1289-1293).
			sp, ok := parseSpec(form, fmtFlagsC, false)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			n, err := checkInteger(L, arg, "format")
			if err != nil {
				return 0, err
			}
			// (int) cast then %c: the low byte of the integer.
			b.WriteString(field(sp, "", "", string([]byte{byte(n)}), false))
		case 'd', 'i':
			n, err := checkInteger(L, arg, "format")
			if err != nil {
				return 0, err
			}
			sp, ok := parseSpec(form, fmtFlagsI, true)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			b.WriteString(renderInt(n, sp))
		case 'u':
			n, err := checkInteger(L, arg, "format")
			if err != nil {
				return 0, err
			}
			sp, ok := parseSpec(form, fmtFlagsU, true)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			b.WriteString(renderUint(uint64(n), sp, conv))
		case 'o', 'x', 'X':
			n, err := checkInteger(L, arg, "format")
			if err != nil {
				return 0, err
			}
			sp, ok := parseSpec(form, fmtFlagsX, true)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			b.WriteString(renderUint(uint64(n), sp, conv))
		case 'a', 'A':
			// checkformat FIRST, then the value (lstrlib.c:1310-1315).
			sp, ok := parseSpec(form, fmtFlagsF, true)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			f, err := checkNumber(L, arg, "format")
			if err != nil {
				return 0, err
			}
			b.WriteString(renderHex(f, sp, conv == 'A'))
		case 'f', 'e', 'E', 'g', 'G':
			f, err := checkNumber(L, arg, "format")
			if err != nil {
				return 0, err
			}
			sp, ok := parseSpec(form, fmtFlagsF, true)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			b.WriteString(renderFloat(f, sp, conv))
		case 'p':
			sp, ok := parseSpec(form, fmtFlagsC, false)
			if !ok {
				return 0, invalidSpec(L, form)
			}
			// NULL pointers format as the string "(null)" (the C rewrites the
			// conversion to 's'; the width/flags still apply).
			body := topPointer(L, arg)
			if body == "" {
				body = "(null)"
			}
			b.WriteString(field(sp, "", "", body, false))
		case 'q':
			// No checkformat: any modifier is rejected outright.
			if len(form) > 2 { // the C tests form[2] != '\0'
				return 0, libError(L, "specifier '%%q' cannot have modifiers")
			}
			s, err := addLiteral(L, arg)
			if err != nil {
				return 0, err
			}
			b.WriteString(s)
		case 's':
			// tolstring FIRST (it can raise through __tostring), then the
			// bare-spec check, then the zero check, then checkformat.
			s, err := tolString(L, arg)
			if err != nil {
				return 0, err
			}
			if len(form) == 2 { // bare "%s": the entire string, no checks
				b.WriteString(s)
			} else {
				if strings.IndexByte(s, 0) >= 0 {
					return 0, argError(L, arg, "format", "string contains zeros")
				}
				sp, ok := parseSpec(form, fmtFlagsC, true)
				if !ok {
					return 0, invalidSpec(L, form)
				}
				out := s
				if sp.hasPrec && sp.prec < len(out) {
					out = out[:sp.prec] // precision truncates BYTES
				}
				b.WriteString(field(sp, "", "", out, false))
			}
		default:
			// Also '\0' (the format ends at '%': form is just "%") and the
			// length-modifier letters 'l', 'n', 'h', 'p', 'L', 'z'.
			return 0, libError(L, "invalid conversion '%s' to 'format'", form)
		}
	}
	// SEC-002: the result-length gate before the push — the ceiling and the
	// memory probe on the builder length. The width parse is bounded to two
	// digits (no padding bomb through the format string); this gates the
	// accumulated result itself.
	if err := L.CheckStringBuild(int64(b.Len())); err != nil {
		return 0, err
	}
	return 1, L.Push(L.NewString(b.String())) // GC-008
}

// invalidSpec mirrors checkformat's luaL_error (lstrlib.c:1235): the where(1)
// decoration, bare under a pcall C caller (probed: t02 g36 and the pfmt5
// battery).
func invalidSpec(L *runtime.State, form string) error {
	return libError(L, "invalid conversion specification: '%s'", form)
}

// ---- getformat (lstrlib.c:1244-1256) ----

// getFormat captures the specification: strspn over specChars, plus one for
// the conversion character. form is "%" + the captured characters; conv is
// the conversion byte (0 when the format string ends at '%', where the C
// memcpy copies the NUL terminator and form becomes just "%"); next is the
// number of source characters consumed. The captured length must stay below
// tooLongThreshold.
func getFormat(L *runtime.State, s string) (form string, conv byte, next int, err error) {
	j := 0
	for j < len(s) && strings.IndexByte(specChars, s[j]) >= 0 {
		j++
	}
	length := j + 1
	if length >= tooLongThreshold {
		return "", 0, 0, libError(L, "invalid format (too long)")
	}
	if j < len(s) {
		form = "%" + s[:j+1] // the j spec characters + the conversion char
		conv = s[j]
	} else {
		form = "%" + s[:j] // trailing '%': the C form is "%" + NUL == "%"
	}
	return form, conv, length, nil
}

// ---- checkformat (lstrlib.c:1224-1237) ----

// parseSpec validates and extracts the specification. Flags are consumed
// first over the conversion's accepted set — note '0' IS a flag for the
// F/X/I/U sets but NOT for C, so "%05c"/"%05s"/"%05p" are invalid while
// "%05d"/"%020a" are not. A width cannot start with '0' (the C guard); width
// and precision take at most two digits each; precision is accepted only
// when the conversion allows it. The specification must end exactly at the
// conversion character (isalpha), else invalid (probed: '%+s', '%200s',
// '%100d', '%-+s', '%05c', '%05s', '%100d').
func parseSpec(form, flags string, precOK bool) (spec, bool) {
	var sp spec
	s := form[1:] // skip '%'
	i := 0
	for i < len(s) && strings.IndexByte(flags, s[i]) >= 0 {
		switch s[i] {
		case '-':
			sp.left = true
		case '+':
			sp.plus = true
		case ' ':
			sp.space = true
		case '#':
			sp.alt = true
		case '0':
			sp.zero = true
		}
		i++
	}
	if i < len(s) && s[i] != '0' { // a width cannot start with '0'
		if i < len(s) && isDigit(s[i]) {
			w := int(s[i] - '0')
			i++
			if i < len(s) && isDigit(s[i]) {
				w = w*10 + int(s[i]-'0')
				i++
			}
			sp.hasWidth, sp.width = true, w
		}
		if i < len(s) && s[i] == '.' && precOK {
			i++
			// A '.' with no digits means precision 0 (C99/glibc; the official
			// checkformat accepts it and hands the form to sprintf — probed:
			// %+.a 1.5 -> "+0x2p+0", i.e. precision-0 rounding applied).
			sp.hasPrec = true
			if i < len(s) && isDigit(s[i]) {
				p := int(s[i] - '0')
				i++
				if i < len(s) && isDigit(s[i]) {
					p = p*10 + int(s[i]-'0')
					i++
				}
				sp.prec = p
			}
		}
	}
	if i >= len(s) || !isAlpha(s[i]) {
		return sp, false
	}
	return sp, true
}

// ---- field padding (the sprintf field semantics str_format relies on) ----

// field applies the width/flag padding around sign+prefix+digits: the left
// flag right-pads with spaces; the zero flag zero-pads AFTER sign+prefix
// (probed: %#08x 255 -> "0x0000ff", %010.2f 3.14159 -> "0000003.14"); else
// left-pads with spaces (probed: %20a 1.5 -> 12 spaces + "0x1.8p+0").
func field(sp spec, sign, prefix, digits string, zero bool) string {
	body := sign + prefix + digits
	if sp.hasWidth && len(body) < sp.width {
		pad := sp.width - len(body)
		switch {
		case sp.left:
			return body + strings.Repeat(" ", pad)
		case zero:
			return sign + prefix + strings.Repeat("0", pad) + digits
		default:
			return strings.Repeat(" ", pad) + body
		}
	}
	return body
}

// ---- integer conversions (d i u o x X) ----

// renderInt mirrors d/i: a signed decimal with the sign separated from the
// magnitude, so precision zero-pads the magnitude and the '0' flag places
// zeros after the sign. MinInt64's magnitude is 2^63, one past int64 —
// rendered through uint64 (probed: %d MinInt64 -> "-9223372036854775808").
// The '0' flag is IGNORED when a precision is present (glibc: %05.2d 42 ->
// "   42", probed).
func renderInt(n int64, sp spec) string {
	var sign, digits string
	if n < 0 {
		sign = "-"
		digits = strconv.FormatUint(uint64(-(n+1))+1, 10)
	} else {
		digits = strconv.FormatInt(n, 10)
		switch {
		case sp.plus:
			sign = "+"
		case sp.space:
			sign = " "
		}
	}
	// C99 7.19.6.1: with an explicit precision, a zero value contributes no
	// digits ("%.0d" of 0 -> ""); the sign and the field width still apply.
	// The official (glibc snprintf) probe: %+.0d 0 -> "+", % .0d 0 -> " ",
	// %5.0d 0 -> five spaces. (strings.lua:350; CONF-001.)
	if sp.hasPrec && sp.prec == 0 && n == 0 {
		digits = ""
	}
	if sp.hasPrec && sp.prec > len(digits) {
		digits = strings.Repeat("0", sp.prec-len(digits)) + digits
	}
	return field(sp, sign, "", digits, sp.zero && !sp.hasPrec)
}

// renderUint mirrors u/o/x/X: the unsigned reinterpretation of the int64
// (probed: %u -1 -> "18446744073709551615", %u/%X MinInt64 ->
// "9223372036854775808"/"8000000000000000"). The '#' prefix appears only for
// a non-zero value (probed: %#x 0 -> "0", %#o 0 -> "0", %#X 255 -> "0XFF").
func renderUint(u uint64, sp spec, conv byte) string {
	var prefix, digits string
	switch conv {
	case 'u':
		digits = strconv.FormatUint(u, 10)
	case 'o':
		digits = strconv.FormatUint(u, 8)
		if sp.alt && u != 0 {
			prefix = "0"
		}
	case 'x':
		digits = strconv.FormatUint(u, 16)
		if sp.alt && u != 0 {
			prefix = "0x"
		}
	case 'X':
		digits = strings.ToUpper(strconv.FormatUint(u, 16))
		if sp.alt && u != 0 {
			prefix = "0X"
		}
	}
	// C99 7.19.6.1: explicit precision 0 + zero value -> no digits (the '#'
	// prefix is already suppressed for u == 0 above). Probe: %.0u/%.0o/%.0x/
	// %.0X of 0 -> "", %05.0u 0 -> five spaces. (strings.lua:350; CONF-001.)
	if sp.hasPrec && sp.prec == 0 && u == 0 {
		digits = ""
	}
	if sp.hasPrec && sp.prec > len(digits) {
		digits = strings.Repeat("0", sp.prec-len(digits)) + digits
	}
	return field(sp, "", prefix, digits, sp.zero && !sp.hasPrec)
}

// ---- float conversions (f e E g G) ----

// renderFloat mirrors f/e/E/g/G. Non-finite values bypass strconv (Go
// renders "+Inf"): the word inf/nan takes the sign from the signbit or the
// +/space flags and is uppercased for E/G (probed: %E inf -> "INF", %G (0/0)
// -> "-NAN", %+f (0/0) -> "-nan", % f inf -> " inf"); width pads with spaces
// only — the zero flag never zero-pads a non-finite (probed: %010f inf ->
// "       inf").
func renderFloat(f float64, sp spec, conv byte) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return renderNonFinite(f, sp, conv == 'E' || conv == 'G')
	}
	prec := 6
	if sp.hasPrec {
		prec = sp.prec
	}
	var body string
	switch conv {
	case 'f':
		body = strconv.FormatFloat(f, 'f', prec, 64)
		// '#' (alt) forces the decimal point even when no fractional digit
		// follows (C99 7.19.6.1; glibc %#.0f 100 -> "100."). Probe: official
		// %#.0f 100 -> "100.", %+#014.0f 100 -> "+000000000100."
		// (strings.lua:351; CONF-001). Only fires when strconv emitted no
		// point (precision 0); a positive precision already carries it.
		if sp.alt && !strings.Contains(body, ".") {
			body += "."
		}
	case 'e':
		body = strconv.FormatFloat(f, 'e', prec, 64)
		if sp.alt && !strings.Contains(body, ".") {
			// precision 0 -> single mantissa digit before 'e'; force the
			// point (%#.0e 100 -> "1.e+02", official probe).
			body = body[:1] + "." + body[1:]
		}
	case 'E':
		body = strconv.FormatFloat(f, 'E', prec, 64)
		if sp.alt && !strings.Contains(body, ".") {
			body = body[:1] + "." + body[1:]
		}
	default: // g, G
		body = renderG(f, sp, conv == 'G')
	}
	var sign string
	if strings.HasPrefix(body, "-") {
		sign = "-"
		body = body[1:]
	} else {
		switch {
		case sp.plus:
			sign = "+"
		case sp.space:
			sign = " "
		}
	}
	return field(sp, sign, "", body, sp.zero)
}

// renderNonFinite renders inf/nan for the float conversions: the word, then
// the flag sign, uppercased for A/E/G (the whole word including any suffix —
// probe ps10: %G(-nan-ind) -> "-NAN(IND)"). Width pads with spaces only (the
// zero flag is ignored — probed f01-f03).
//
// The NaN word and sign ride platform.PrintfNaN (the host printf's
// special-value channel — glibc "-nan"/"nan", macOS strips the sign
// entirely, the MSVC CRT adds the "(ind)"/"(snan)" word forms and carries
// the signbit's "-", probe battery 2026-12-21). The +/-/space flags apply
// to the sign-clear NaN only — the signbit suppresses them (glibc probe:
// %+f(0/0) -> "-nan"; MSVC probe ps10: %+f(-nan-ind) -> "-nan(ind)",
// %+f(+nan) -> "+nan"; macOS: "%+f"(±nan) -> "nan"). Infinities keep their
// sign and flags on every host ("%+f"(+inf) -> "+inf", probed).
func renderNonFinite(f float64, sp spec, upper bool) string {
	word := "inf"
	if math.IsNaN(f) {
		word = platform.PrintfNaN(f)
	}
	var sign string
	switch {
	case math.IsNaN(f):
		if platform.NaNPrintfHasSign && !math.Signbit(f) {
			switch {
			case sp.plus:
				sign = "+"
			case sp.space:
				sign = " "
			}
		}
	case math.Signbit(f):
		sign = "-"
	case sp.plus:
		sign = "+"
	case sp.space:
		sign = " "
	}
	body := sign + word
	if upper {
		body = strings.ToUpper(body)
	}
	if sp.hasWidth && len(body) < sp.width {
		pad := sp.width - len(body)
		if sp.left {
			body += strings.Repeat(" ", pad)
		} else {
			body = strings.Repeat(" ", pad) + body
		}
	}
	return body
}

// renderG mirrors g/G through the rounding-aware exponent rule (the cprobe3
// g01-g35 battery pins every branch): P = precision (6 when absent, 1 when
// the precision is 0); X = the exponent of the P-1-digit 'e' rendering.
// X < -4 or X >= P -> E style (trim the mantissa; '#' keeps the point and
// trims zeros to one digit — "%#.0g 1234.5678" -> "1.e+03", "%#g 999999.5"
// -> "1.e+06"); else F style at p-1-X decimals (trim, or '#' keeps the zeros
// and forces a point — "%#.4g 1234.5678" -> "1235."). G uppercases the
// result.
func renderG(f float64, sp spec, upper bool) string {
	p := 6
	if sp.hasPrec {
		p = sp.prec
	}
	if p == 0 {
		p = 1
	}
	eForm := strconv.FormatFloat(f, 'e', p-1, 64)
	ei := strings.IndexByte(eForm, 'e')
	mant, expPart := eForm[:ei], eForm[ei:]
	x := 0
	es := expPart[1:]
	neg := false
	if es[0] == '-' {
		neg = true
		es = es[1:]
	} else if es[0] == '+' {
		es = es[1:]
	}
	for j := 0; j < len(es); j++ {
		x = x*10 + int(es[j]-'0')
	}
	if neg {
		x = -x
	}
	var body string
	if x < -4 || x >= p {
		if sp.alt {
			m := strings.TrimRight(mant, "0")
			if !strings.Contains(m, ".") {
				m += "."
			}
			mant = m
		} else {
			mant = strings.TrimRight(strings.TrimRight(mant, "0"), ".")
		}
		body = mant + expPart
	} else {
		body = strconv.FormatFloat(f, 'f', p-1-x, 64)
		if sp.alt {
			if !strings.Contains(body, ".") {
				body += "."
			}
		} else {
			// C99: "any trailing zeros are removed from the FRACTIONAL
			// portion" — an integral F-style result keeps its trailing zeros
			// (probed: %.10g 1234567890 -> "1234567890", pfmt10 L181).
			if i := strings.IndexByte(body, '.'); i >= 0 {
				frac := strings.TrimRight(body[i+1:], "0")
				if frac == "" {
					body = body[:i]
				} else {
					body = body[:i+1] + frac
				}
			}
		}
	}
	if upper {
		body = strings.ToUpper(body)
	}
	return body
}

// ---- the a/A conversion (renderHex) ----

// renderHex mirrors a/A (the C hands the spec to snprintf's %a; Go's strconv
// has no 'a' verb, so the port extracts the IEEE-754 bits directly). The
// mantissa is the leading bit ('1' for normals, '0' for subnormals — the
// exponent is UNCHANGED on carry-out, probed: %.0a 1.99 -> "0x2p+0", the
// subnormal carry -> "0x1p-1022") plus 13 fraction nibbles, rounded at the
// precision with ties-to-even and a sticky bit; precision > 13 appends zero
// nibbles. The default (no precision) trims trailing zero nibbles (all
// trimmed -> no radix point: 1.0 -> "0x1p+0"). Zero is special: "0x0" with
// exponent "+0" (probed: %a 0.0 -> "0x0p+0", %.3a -> "0x0.000p+0", and the
// sign comes from the signbit: -0.0 -> "-0x0p+0"). A uppercases the whole
// body (probed: %A 1.0 -> "0X1P+0"). Width/zero padding goes through field —
// the zero flag zero-pads AFTER the "0x" prefix (probed: %020a 1.5 ->
// "0x0000000000001.8p+0", %020.4a -> "0x0000000001.8000p+0").
func renderHex(f float64, sp spec, upper bool) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return renderNonFinite(f, sp, upper)
	}
	bits := math.Float64bits(f)
	neg := bits>>63 != 0
	exp := int32((bits >> 52) & 0x7FF)
	frac := bits & 0xFFFFFFFFFFFFF

	var sign string
	if neg {
		sign = "-"
	} else {
		switch {
		case sp.plus:
			sign = "+"
		case sp.space:
			sign = " "
		}
	}

	if f == 0 { // zero (including -0.0): leading '0', exponent +0
		mant := "0"
		if sp.hasPrec && sp.prec > 0 {
			mant += "." + strings.Repeat("0", sp.prec)
		}
		return assembleHex(sign, mant, 0, sp, upper)
	}

	var lead byte
	var e int
	if exp == 0 {
		lead = '0' // subnormal
		e = -1022
	} else {
		lead = '1'
		e = int(exp) - 1023
	}
	var d [13]byte
	for i := 0; i < 13; i++ {
		d[i] = byte((frac >> ((12 - i) * 4)) & 0xF)
	}

	carryOut := false
	if sp.hasPrec {
		p := sp.prec
		switch {
		case p > 0 && p <= 13:
			nd := d[p]
			sticky := false
			for i := p + 1; i < 13; i++ {
				if d[i] != 0 {
					sticky = true
					break
				}
			}
			up := nd > 8 || (nd == 8 && (sticky || d[p-1]&1 != 0))
			if up {
				j := p - 1
				for j >= 0 && d[j] == 15 {
					d[j] = 0
					j--
				}
				if j >= 0 {
					d[j]++
				} else {
					carryOut = true // past every kept nibble
				}
			}
		case p == 0:
			// Round at the leading digit; the tie keeps the even leading bit
			// ('1' odd for normals, '0' even for subnormals — probed).
			nd := d[0]
			sticky := false
			for i := 1; i < 13; i++ {
				if d[i] != 0 {
					sticky = true
					break
				}
			}
			if nd > 8 || (nd == 8 && (sticky || exp != 0)) {
				carryOut = true
			}
		}
		// p > 13: no rounding — 13 nibbles plus (p-13) zeros below.
	}

	if carryOut {
		// The leading digit becomes lead+1 ('1'->'2', '0'->'1'), the exponent
		// is unchanged, and the fraction is all zeros at the requested
		// precision (probed: %.1a 1.99 -> "0x2.0p+0", %.0a -> "0x2p+0").
		leadCh := string(rune(lead + 1))
		if sp.hasPrec && sp.prec > 0 && sp.prec <= 13 {
			return assembleHex(sign, leadCh+"."+strings.Repeat("0", sp.prec), e, sp, upper)
		}
		return assembleHex(sign, leadCh, e, sp, upper)
	}

	var fracStr string
	if sp.hasPrec {
		p := sp.prec
		if p > 13 {
			fracStr = nibbles(d, 13) + strings.Repeat("0", p-13)
		} else {
			fracStr = nibbles(d, p)
		}
	} else {
		n := 13
		for n > 0 && d[n-1] == 0 {
			n--
		}
		fracStr = nibbles(d, n)
	}
	mant := string(rune(lead))
	if fracStr != "" {
		mant += "." + fracStr
	}
	return assembleHex(sign, mant, e, sp, upper)
}

func nibbles(d [13]byte, n int) string {
	var b [13]byte
	for i := 0; i < n; i++ {
		b[i] = hexDigit(d[i])
	}
	return string(b[:n])
}

func hexDigit(v byte) byte {
	if v < 10 {
		return '0' + v
	}
	return 'a' + v - 10
}

func assembleHex(sign, mant string, e int, sp spec, upper bool) string {
	prefix := "0x"
	digits := mant + fmt.Sprintf("p%+d", e)
	if upper {
		prefix = "0X"
		digits = strings.ToUpper(digits)
	}
	return field(sp, sign, prefix, digits, sp.zero)
}

// ---- the q conversion (addliteral, lstrlib.c:1174-1204) ----

// addLiteral mirrors addliteral: strings take addquoted over their raw bytes
// (lua_tolstring — no __tostring dispatch); integers render decimal except
// MinInt64, which takes the hex corner case (probed: t02 g29 ->
// "0x8000000000000000"); floats take quoteFloat; nil and booleans take their
// tostring forms (probed: "%q" true/false/nil -> "true"/"false"/"nil");
// everything else is "value has no literal form" (probed: %q {} and %q of a
// function carrying __tostring both error).
func addLiteral(L *runtime.State, arg int) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok { // unreachable: the no-value check precedes every conversion
		return "", typeError(L, arg, "format", "value", "no value")
	}
	switch v.Kind() {
	case value.KindString:
		return addQuoted(v.Str()), nil
	case value.KindInt:
		n := v.Int()
		if n == math.MinInt64 {
			return "0x" + strconv.FormatUint(uint64(n), 16), nil
		}
		return strconv.FormatInt(n, 10), nil
	case value.KindFloat:
		return quoteFloat(v.Float()), nil
	case value.KindNil, value.KindBool:
		return value.ToString(v), nil
	default:
		return "", argError(L, arg, "format", "value has no literal form")
	}
}

// quoteFloat mirrors quotefloat (lstrlib.c:1149-1172): inf/-inf render as
// "1e9999"/"-1e9999" and NaN as "(0/0)" (probed: t02 g13-g14); every other
// float takes the default %a hex rendering, which round-trips (probed: 3.0
// -> "0x1.8p+1", -0.0 -> "-0x0p+0", -2^63 -> "-0x1p+63").
func quoteFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "1e9999"
	case math.IsInf(f, -1):
		return "-1e9999"
	case math.IsNaN(f):
		return "(0/0)"
	default:
		return renderHex(f, spec{}, false)
	}
}

// addQuoted mirrors addquoted (lstrlib.c:1121-1141): a double-quoted Lua
// literal. '"'/'\\'/'\n' take a backslash plus the RAW character (so '\n'
// emits a backslash and a real newline byte — probed: t02 g9/g10). Control
// bytes (<= 0x1F or 0x7F) become \%d, or \%03d when the NEXT byte is a digit
// (probed: "\7" -> "\7", "a\tb" -> "a\9b", "\127" -> "\127"). Every other
// byte passes through raw, including the high bytes (probed: "\128" -> raw
// 0x80; "\127\200" -> "\127 + raw 0xC8").
func addQuoted(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\' || c == '\n':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c <= 0x1F || c == 0x7F: // iscntrl
			if i+1 < len(s) && isDigit(s[i+1]) {
				fmt.Fprintf(&b, "\\%03d", c)
			} else {
				fmt.Fprintf(&b, "\\%d", c)
			}
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ---- the s conversion support (luaL_tolstring, lauxlib.c:911-941) ----

// tolString mirrors luaL_tolstring: the __tostring metafield when present
// (callmeta — a non-function field fails inside the call machinery; the
// official lua_isstring accepts numbers from __tostring, probed: returning 5
// -> "5"; anything else is "'__tostring' must return a string" through
// libError — bare under pcall, probed). Otherwise the default arm: strings
// pass, numbers take value.NumberToString (the shortest round-trip
// tostringbuff form — probed: %s 3.14 -> "3.14", %s (1/3) ->
// "0.33333333333333", %s 100.0 -> "100.0"), booleans and nil take their
// literals, and reference kinds take "__name or typename: pointer" (probed:
// %s {} -> "table: 0x...", %s of {__name="foo"} -> "foo: 0x...").
func tolString(L *runtime.State, arg int) (string, error) {
	v, ok := stackArg(L, arg)
	if !ok { // unreachable: the no-value check precedes every conversion
		return "", typeError(L, arg, "format", "string", "no value")
	}
	if field := getMetaField(L, v, "__tostring"); !field.IsNil() {
		base := L.Top()
		if err := L.Push(field); err != nil {
			return "", err
		}
		if err := L.Push(v); err != nil {
			return "", err
		}
		if err := L.CallNoYield(base, 1); err != nil {
			return "", err
		}
		res := L.Get(base)
		if err := L.SetTop(base); err != nil { // pop field, argument, result
			return "", err
		}
		switch {
		case res.IsString():
			return res.Str(), nil
		case res.IsNumber():
			return value.NumberToString(res), nil
		default:
			return "", libError(L, "'__tostring' must return a string")
		}
	}
	switch v.Kind() {
	case value.KindString:
		return v.Str(), nil
	case value.KindInt, value.KindFloat:
		return value.NumberToString(v), nil
	case value.KindBool:
		if v.IsTrue() {
			return "true", nil
		}
		return "false", nil
	case value.KindNil:
		return "nil", nil
	default:
		kind := v.TypeName()
		if nm := getMetaField(L, v, "__name"); nm.IsString() {
			kind = nm.Str()
		}
		return kind + ": " + topPointerVal(v), nil
	}
}

// ---- the p conversion support (lua_topointer, lapi.c:475-488) ----

// topPointer mirrors lua_topointer: a pointer for the collectable kinds
// (string, table, function, thread, userdata — strings included, probed:
// %p "s" -> "0x...") and NULL for nil, booleans, and numbers (probed: %p nil
// / %p 42 -> "(null)"). The address itself is not diffable across
// implementations; the tests shape-pin it.
func topPointer(L *runtime.State, arg int) string {
	v, ok := stackArg(L, arg)
	if !ok {
		return ""
	}
	return topPointerVal(v)
}

func topPointerVal(v value.Value) string {
	switch v.Kind() {
	case value.KindNil, value.KindBool, value.KindInt, value.KindFloat:
		return "" // not collectable -> NULL
	default:
		if o := v.Object(); o != nil {
			return fmt.Sprintf("%p", o)
		}
		return ""
	}
}

// ---- luaL_checknumber (lauxlib.c:434-443) ----

// checkNumber mirrors luaL_checknumber for the float conversions: numbers
// pass (an int widens), numeric strings coerce through the full-consumption
// Str2Num (probed: %f "1e2" -> "100.000000"), anything else is "number
// expected, got X" (probed: %a "x").
func checkNumber(L *runtime.State, arg int, fname string) (float64, error) {
	v, ok := stackArg(L, arg)
	if !ok {
		return 0, typeError(L, arg, fname, "number", "no value")
	}
	return checkNumberVal(L, arg, fname, v)
}

func checkNumberVal(L *runtime.State, arg int, fname string, v value.Value) (float64, error) {
	switch v.Kind() {
	case value.KindInt:
		return float64(v.Int()), nil
	case value.KindFloat:
		return v.Float(), nil
	case value.KindString:
		nv, ok := value.Str2Num(v.Str())
		if !ok {
			return 0, typeError(L, arg, fname, "number", "string")
		}
		return checkNumberVal(L, arg, fname, nv)
	default:
		return 0, typeError(L, arg, fname, "number", v.TypeName())
	}
}
