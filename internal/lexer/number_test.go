package lexer

import (
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/token"
)

// TestNumeralTokens checks numeral lexing end-to-end (collection pattern +
// conversion + token kind), against expectations verified with the official
// Lua 5.4.9 reference and derived from llex.c read_numeral / lobject.c
// luaO_str2num.
func TestNumeralTokens(t *testing.T) {
	const m63 = int64(math.MaxInt64)
	tests := []struct {
		src  string
		exps []tokExp
	}{
		// integers
		{"0", []tokExp{{kind: token.Int, i: 0, raw: "0"}}},
		{"123", []tokExp{{kind: token.Int, i: 123, raw: "123"}}},
		{"00", []tokExp{{kind: token.Int, i: 0, raw: "00"}}},
		{"007", []tokExp{{kind: token.Int, i: 7, raw: "007"}}},
		{"9223372036854775807", []tokExp{{kind: token.Int, i: m63, raw: "9223372036854775807"}}},
		// decimal integer overflow -> float
		{"9223372036854775808", []tokExp{{kind: token.Flt, f: 9.223372036854776e18, raw: "9223372036854775808"}}},
		// hexadecimal integers (wrap modulo 2^64, no overflow check)
		{"0x10", []tokExp{{kind: token.Int, i: 16, raw: "0x10"}}},
		{"0X10", []tokExp{{kind: token.Int, i: 16, raw: "0X10"}}},
		{"0xff", []tokExp{{kind: token.Int, i: 255, raw: "0xff"}}},
		{"0xFF", []tokExp{{kind: token.Int, i: 255, raw: "0xFF"}}},
		{"0x7fffffffffffffff", []tokExp{{kind: token.Int, i: m63, raw: "0x7fffffffffffffff"}}},
		{"0x8000000000000000", []tokExp{{kind: token.Int, i: math.MinInt64, raw: "0x8000000000000000"}}},
		{"0xffffffffffffffff", []tokExp{{kind: token.Int, i: -1, raw: "0xffffffffffffffff"}}},
		{"0x1ffffffffffffffff", []tokExp{{kind: token.Int, i: -1, raw: "0x1ffffffffffffffff"}}},
		// floats
		{"1.5", []tokExp{{kind: token.Flt, f: 1.5, raw: "1.5"}}},
		{".5", []tokExp{{kind: token.Flt, f: 0.5, raw: ".5"}}},
		{"5.", []tokExp{{kind: token.Flt, f: 5, raw: "5."}}},
		{"1e3", []tokExp{{kind: token.Flt, f: 1000, raw: "1e3"}}},
		{"1E3", []tokExp{{kind: token.Flt, f: 1000, raw: "1E3"}}},
		{"1e+3", []tokExp{{kind: token.Flt, f: 1000, raw: "1e+3"}}},
		{"1e-3", []tokExp{{kind: token.Flt, f: 0.001, raw: "1e-3"}}},
		{"1.5e2", []tokExp{{kind: token.Flt, f: 150, raw: "1.5e2"}}},
		{"0x1p3", []tokExp{{kind: token.Flt, f: 8, raw: "0x1p3"}}},
		{"0x1P3", []tokExp{{kind: token.Flt, f: 8, raw: "0x1P3"}}},
		{"0x.8", []tokExp{{kind: token.Flt, f: 0.5, raw: "0x.8"}}},
		{"0x0.1p4", []tokExp{{kind: token.Flt, f: 1, raw: "0x0.1p4"}}},
		{"0x1.5", []tokExp{{kind: token.Flt, f: 1.3125, raw: "0x1.5"}}},
		{"0x1.8p1", []tokExp{{kind: token.Flt, f: 3, raw: "0x1.8p1"}}},
		// float range semantics
		{"1e999", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "1e999"}}},
		{"1e-999", []tokExp{{kind: token.Flt, f: 0, raw: "1e-999"}}},
		{"0x1p1023", []tokExp{{kind: token.Flt, f: 8.9884656743115795e307, raw: "0x1p1023"}}},
		{"0x1p1024", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p1024"}}},
		{"0x1p-1074", []tokExp{{kind: token.Flt, f: 5e-324, raw: "0x1p-1074"}}},
		{"0x1p-1075", []tokExp{{kind: token.Flt, f: 0, raw: "0x1p-1075"}}},
		// hexadecimal-float exponent saturation (reference: gcc -O2 + glibc;
		// the C source's int32 exp1 overflow is UB — see satExp comment)
		{"0x1p2147483648", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p2147483648"}}},
		{"0x1p4294967296", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p4294967296"}}},
		{"0x1p9223372036854775808", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p9223372036854775808"}}},
		{"0x1p99999999999999999999", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p99999999999999999999"}}},
		{"0x1p00000000000000000001024", []tokExp{{kind: token.Flt, f: math.Inf(1), raw: "0x1p00000000000000000001024"}}},
		{"0x1p-2147483648", []tokExp{{kind: token.Flt, f: 0, raw: "0x1p-2147483648"}}},
		{"0x1p-4294967296", []tokExp{{kind: token.Flt, f: 0, raw: "0x1p-4294967296"}}},
		// signs are NOT part of numeral tokens (parser handles unary minus)
		{"-1", []tokExp{{kind: token.Minus}, {kind: token.Int, i: 1, raw: "1"}}},
		{"-1.5", []tokExp{{kind: token.Minus}, {kind: token.Flt, f: 1.5, raw: "1.5"}}},
		{"-0x1p2", []tokExp{{kind: token.Minus}, {kind: token.Flt, f: 4, raw: "0x1p2"}}},
		{"3-4", []tokExp{{kind: token.Int, i: 3, raw: "3"}, {kind: token.Minus}, {kind: token.Int, i: 4, raw: "4"}}},
		{"0xe+1", []tokExp{{kind: token.Int, i: 14, raw: "0xe"}, {kind: token.Plus}, {kind: token.Int, i: 1, raw: "1"}}},
		{"1 ..2", []tokExp{{kind: token.Int, i: 1, raw: "1"}, {kind: token.Concat}, {kind: token.Int, i: 2, raw: "2"}}},
		// exponent directly after the marks; dot-leading float with exponent
		// (verified vs reference: .1e2 -> 10.0, 1.e5 -> 100000.0, 00.1 -> 0.1)
		{"1.e5", []tokExp{{kind: token.Flt, f: 100000, raw: "1.e5"}}},
		{".1e2", []tokExp{{kind: token.Flt, f: 10, raw: ".1e2"}}},
		{"00.1", []tokExp{{kind: token.Flt, f: 0.1, raw: "00.1"}}},
		// '.' dispatch: name followed by a dot-leading float (the '.1' in
		// "a.1" is ONE float token, which is why the parser reports
		// "syntax error near '.1'" for that source)
		{"a.1", []tokExp{{kind: token.Name, s: "a"}, {kind: token.Flt, f: 0.1, raw: ".1"}}},
		{"1 . 5", []tokExp{{kind: token.Int, i: 1, raw: "1"}, {kind: token.Dot}, {kind: token.Int, i: 5, raw: "5"}}},
		// numerals adjacent to other tokens
		{"0x0", []tokExp{{kind: token.Int, i: 0, raw: "0x0"}}},
		{"1 2", []tokExp{{kind: token.Int, i: 1, raw: "1"}, {kind: token.Int, i: 2, raw: "2"}}},
	}
	for _, tt := range tests {
		src := tt.src
		t.Run(src, func(t *testing.T) {
			// For sources where a leading '-' is a separate token, the
			// expectation already lists it.
			expectToks(t, src, tt.exps...)
		})
	}
}

func TestNumeralErrors(t *testing.T) {
	tests := []struct {
		src  string
		msg  string
		near string
	}{
		{"1..2", "malformed number", "'1..2'"},
		{"1ez", "malformed number", "'1ez'"},
		{"0xg", "malformed number", "'0xg'"},
		{"1.2e3e4", "malformed number", "'1.2e3e4'"},
		{"0b101", "malformed number", "'0b101'"},
		{"0x", "malformed number", "'0x'"},
		{"0x.", "malformed number", "'0x.'"},
		{"1e", "malformed number", "'1e'"},
		{"1e+", "malformed number", "'1e+'"},
		// dot-leading / dot-after-exponent forms (verified vs reference)
		{".0x1p2", "malformed number", "'.0x1p2'"}, // hex needs '0' as the FIRST buffer char
		{".1.2", "malformed number", "'.1.2'"},
		{"1e5.5", "malformed number", "'1e5.5'"}, // the dot after the exponent is collected
		{"1a", "malformed number", "'1a'"},       // 'a' IS a hex digit: collected, str2num fails
		{"0x1G", "malformed number", "'0x1G'"},   // 'G' is not a hex digit; the letter check collects it
		// 'x' is NOT a hex digit: collection stops, the letter check saves
		// it, buffer '00x' fails str2num (verified vs reference)
		{"00x10", "malformed number", "'00x'"},
		{"0x1p3.5", "malformed number", "'0x1p3.5'"},
		{"1.2.3", "malformed number", "'1.2.3'"},
		{"1and", "malformed number", "'1an'"}, // 'a' is a hex digit; one letter forced
		{"0x1and", "malformed number", "'0x1an'"},
		{"1x", "malformed number", "'1x'"}, // 'x' is not a hex digit; the letter check collects it
		{"9223372036854775808x", "malformed number", "'9223372036854775808x'"},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			expectErr(t, tt.src, tt.msg, tt.near, 1)
		})
	}
	// error on a later line keeps the offending text
	expectErr(t, "x = 1\ny = 2z", "malformed number", "'2z'", 2)
}

// TestStr2NumDirect exercises the conversion function table (the same code
// path the future tonumber()/base libraries will use).
func TestStr2NumDirect(t *testing.T) {
	const m63 = int64(math.MaxInt64)
	tests := []struct {
		s    string
		kind token.Kind // 0 => failure expected
		i    int64
		f    float64
	}{
		// integers
		{"0", token.Int, 0, 0},
		{"42", token.Int, 42, 0},
		{" 42 ", token.Int, 42, 0}, // surrounding spaces (reference: 42)
		{"42 ", token.Int, 42, 0},  // trailing spaces
		{"  0x10  ", token.Int, 16, 0},
		{"+5", token.Int, 5, 0},
		{"-5", token.Int, -5, 0},
		{"-0", token.Int, 0, 0},
		{"0x0", token.Int, 0, 0},
		{"0X10", token.Int, 16, 0},
		{strings.Repeat("0", 40) + "1", token.Int, 1, 0},
		{"9223372036854775807", token.Int, m63, 0},
		{"-9223372036854775808", token.Int, math.MinInt64, 0},
		{"0x7fffffffffffffff", token.Int, m63, 0},
		{"0x8000000000000000", token.Int, math.MinInt64, 0},
		{"0xffffffffffffffff", token.Int, -1, 0},
		{"0x1ffffffffffffffff", token.Int, -1, 0},
		// decimal overflow -> float
		{"9223372036854775808", token.Flt, 0, 9.223372036854776e18},
		{"-9223372036854775809", token.Flt, 0, -9.223372036854776e18},
		// floats
		{"1.5", token.Flt, 0, 1.5},
		{".5", token.Flt, 0, 0.5},
		{"5.", token.Flt, 0, 5},
		{"1e3", token.Flt, 0, 1000},
		{"  1.5e3  ", token.Flt, 0, 1500},
		{"+1.5", token.Flt, 0, 1.5},
		{"1e999", token.Flt, 0, math.Inf(1)},
		{"1e-999", token.Flt, 0, 0},
		{"-1e999", token.Flt, 0, math.Inf(-1)},
		{"1e99999999999999999999", token.Flt, 0, math.Inf(1)},
		{"1e-99999999999999999999", token.Flt, 0, 0},
		// hex floats
		{"0x1p3", token.Flt, 0, 8},
		{"0X1P3", token.Flt, 0, 8},
		{"0x.8", token.Flt, 0, 0.5},
		{"0x0.1p4", token.Flt, 0, 1},
		{"0x1.8p1", token.Flt, 0, 3},
		{"-0x1p2", token.Flt, 0, -4},
		{"0x1p1023", token.Flt, 0, 8.9884656743115795e307},
		{"0x1p1024", token.Flt, 0, math.Inf(1)},
		{"0x1p-1074", token.Flt, 0, 5e-324},
		{"0x1p-1075", token.Flt, 0, 0},
		{"0x1p2147483648", token.Flt, 0, math.Inf(1)},
		{"0x1p4294967295", token.Flt, 0, math.Inf(1)},
		{"0x1p4294967296", token.Flt, 0, math.Inf(1)},
		{"0x1p9223372036854775807", token.Flt, 0, math.Inf(1)},
		{"0x1p9223372036854775808", token.Flt, 0, math.Inf(1)},
		{"0x1p99999999999999999999", token.Flt, 0, math.Inf(1)},
		{"0x1p-2147483648", token.Flt, 0, 0},
		{"0x1p-4294967296", token.Flt, 0, 0},
		{"0x1p-99999999999999999999", token.Flt, 0, 0},
		// rejections
		{"", 0, 0, 0},
		{" ", 0, 0, 0},
		{"abc", 0, 0, 0},
		{"1_0", 0, 0, 0},  // Go literal underscore; Lua rejects
		{"1__0", 0, 0, 0}, //
		{"Inf", 0, 0, 0},  // mode 'n' rejection
		{"inf", 0, 0, 0},
		{"NaN", 0, 0, 0},
		{"-Inf", 0, 0, 0},
		{"0x", 0, 0, 0},
		{"0x.", 0, 0, 0},
		{"0x.p1", 0, 0, 0},
		{"0x1p", 0, 0, 0},
		{"0x1p+", 0, 0, 0},
		{"0xg", 0, 0, 0},
		{"00x10", 0, 0, 0},
		{"1e", 0, 0, 0},
		{"1e+", 0, 0, 0},
		{"1.2.3", 0, 0, 0},
		{"x1.5", 0, 0, 0},
		{"0x1.2.3", 0, 0, 0}, // second dot stops; trailing fails
		{"  ", 0, 0, 0},
	}
	for _, tt := range tests {
		s := tt.s
		t.Run(quoteForName(s), func(t *testing.T) {
			kind, i, f, ok := str2Num(s)
			if !ok {
				if tt.kind != 0 {
					t.Fatalf("str2Num(%q): want (%v %d/%v), got failure", s, tt.kind, tt.i, tt.f)
				}
				return
			}
			if kind != tt.kind {
				t.Fatalf("str2Num(%q): kind = %v, want %v", s, kind, tt.kind)
			}
			if kind == token.Int && i != tt.i {
				t.Errorf("str2Num(%q): Int = %d, want %d", s, i, tt.i)
			}
			if kind == token.Flt && f != tt.f {
				t.Errorf("str2Num(%q): Float = %v (%#016x), want %v (%#016x)",
					s, f, math.Float64bits(f), tt.f, math.Float64bits(tt.f))
			}
		})
	}
}

func quoteForName(s string) string {
	if s == "" {
		return "<empty>"
	}
	if len(s) > 30 {
		s = s[:12] + "..." + s[len(s)-6:]
	}
	return strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`, `"`, `\"`).Replace(s)
}

// TestMaxSigDig covers the >30 significant hex digit path (official
// MAXSIGDIG): extra digits are dropped from the mantissa but still count
// toward the exponent.
func TestMaxSigDig(t *testing.T) {
	// '8' followed by 31 zeros = 32 significant digits: the first 30 are
	// accumulated exactly (r = 8*16^29 = 2^119), the extra 2 bump e by 2,
	// then e *= 4 -> 8. Result: 2^127 exactly. A bare 32-digit hex string
	// would wrap in str2int and succeed as an integer (official behavior),
	// so the 'p0' exponent routes it through lua_strx2number instead.
	s := "0x8" + strings.Repeat("0", 31) + "p0"
	kind, _, f, ok := str2Num(s)
	if !ok || kind != token.Flt {
		t.Fatalf("str2Num(0x8 0x31 p0): ok=%v kind=%v", ok, kind)
	}
	if want := math.Ldexp(1, 127); f != want {
		t.Errorf("value = %v (%#016x), want 2^127 = %v", f, math.Float64bits(f), want)
	}
	// 34 digits after the dot: e-- per digit; value must stay finite
	s2 := "0x0." + strings.Repeat("0", 40) + "1"
	kind2, _, f2, ok2 := str2Num(s2)
	if !ok2 || kind2 != token.Flt {
		t.Fatalf("str2Num(0x0.000..1): ok=%v kind=%v", ok2, kind2)
	}
	if f2 <= 0 || math.IsInf(f2, 0) {
		t.Fatalf("value out of expected range: %v", f2)
	}
	// reference cross-check value for the 31-digit case is verified in the
	// differential harness; here only structural properties are asserted.
}

// TestStrx2NumberInternal pins the ported lua_strx2number structure.
func TestStrx2NumberInternal(t *testing.T) {
	// no '0x' prefix -> invalid
	if _, ok := strx2Number("1.5"); ok {
		t.Error("strx2Number(\"1.5\"): want failure")
	}
	// no digits -> invalid
	if _, ok := strx2Number("0x"); ok {
		t.Error("strx2Number(\"0x\"): want failure")
	}
	if _, ok := strx2Number("0x."); ok {
		t.Error("strx2Number(\"0x.\"): want failure")
	}
	if _, ok := strx2Number("0xp1"); ok {
		t.Error("strx2Number(\"0xp1\"): want failure")
	}
	// exponent without digits -> invalid
	if _, ok := strx2Number("0x1p"); ok {
		t.Error("strx2Number(\"0x1p\"): want failure")
	}
	// trailing chars -> invalid
	if _, ok := strx2Number("0x1p3z"); ok {
		t.Error("strx2Number(\"0x1p3z\"): want failure")
	}
	if _, ok := strx2Number("0x1p3.5"); ok {
		t.Error("strx2Number(\"0x1p3.5\"): want failure")
	}
	// second dot stops the digit loop; trailing dot fails
	if _, ok := strx2Number("0x1.2.3"); ok {
		t.Error("strx2Number(\"0x1.2.3\"): want failure")
	}
	// spaces are allowed around the numeral (strtod semantics)
	v, ok := strx2Number("  0x1p3  ")
	if !ok || v != 8 {
		t.Errorf("strx2Number(\"  0x1p3  \") = %v %v", v, ok)
	}
	// sign handling
	v, ok = strx2Number("-0x10")
	if !ok || v != -16 {
		t.Errorf("strx2Number(\"-0x10\") = %v %v", v, ok)
	}
	v, ok = strx2Number("+0x10")
	if !ok || v != 16 {
		t.Errorf("strx2Number(\"+0x10\") = %v %v", v, ok)
	}
}

func TestLdexpSat(t *testing.T) {
	tests := []struct {
		r    float64
		e    int64
		want float64
	}{
		{1, 0, 1},
		{1, 1023, 8.9884656743115795e307},
		{1, 1024, math.Inf(1)},
		{1, 2000, math.Inf(1)},
		{1, math.MaxInt64, math.Inf(1)},
		{-1, 2000, math.Inf(-1)},
		{1, -1074, 5e-324},
		{1, -1075, 0},
		{1, -2000, 0},
		{1, math.MinInt64, 0},
		{-1, -2000, math.Copysign(0, -1)},
		{1.5, -1074, 1e-323}, // rounds to 2*2^-1074 (ties-to-even)
		{3, -1074, 1.5e-323}, // exact
		{math.MaxFloat64, 1, math.Inf(1)},
		{math.MaxFloat64, -1, 8.988465674311579e307}, // exact: MaxFloat64 / 2
		{5e-324, math.MaxInt64, math.Inf(1)},
		{0, 100, 0},
		{math.Copysign(0, -1), 100, math.Copysign(0, -1)},
		{math.Inf(1), 5, math.Inf(1)},
		{math.NaN(), 5, math.NaN()},
	}
	for _, tt := range tests {
		got := ldexpSat(tt.r, tt.e)
		if math.IsNaN(tt.want) {
			if !math.IsNaN(got) {
				t.Errorf("ldexpSat(%v, %d) = %v, want NaN", tt.r, tt.e, got)
			}
			continue
		}
		if got != tt.want {
			t.Errorf("ldexpSat(%v, %d) = %v (%#016x), want %v (%#016x)",
				tt.r, tt.e, got, math.Float64bits(got), tt.want, math.Float64bits(tt.want))
		}
	}
}

func TestFloorLog2(t *testing.T) {
	tests := []struct {
		f    float64
		want int
	}{
		{1, 0},
		{2, 1},
		{1.5, 0},
		{math.MaxFloat64, 1023},
		{5e-324, -1074},               // smallest denormal
		{1.5e-323, -1073},             // 3*2^-1074
		{math.Ldexp(1, -1022), -1022}, // smallest normal
		{math.Ldexp(1, 100), 100},
	}
	for _, tt := range tests {
		if got := floorLog2(tt.f); got != tt.want {
			t.Errorf("floorLog2(%v) = %d, want %d", tt.f, got, tt.want)
		}
	}
}
