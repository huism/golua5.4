package value

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/platform"
)

// Str2Num goldens verified against the official Lua 5.4.9 reference via
// tonumber() probes (2026-12-12) and the lobject.c source.
func TestStr2Num(t *testing.T) {
	cases := []struct {
		in   string
		want Value // compared via Equal + kind
		bad  bool
	}{
		// integers (decimal)
		{"0", Int(0), false},
		{"7", Int(7), false},
		{"  12  ", Int(12), false},
		{"+12", Int(12), false},
		{"-12", Int(-12), false},
		{"9223372036854775807", Int(math.MaxInt64), false},
		{"-9223372036854775808", Int(math.MinInt64), false},
		// decimal overflow -> float (exact nearest doubles: 2^64, 2^63)
		{"18446744073709551615", Float(1.8446744073709552e19), false},
		{"18446744073709551616", Float(1.8446744073709552e19), false},
		{"9223372036854775808", Float(9.223372036854775808e18), false},
		// hex integers wrap mod 2^64 (no overflow rejection)
		{"0x10", Int(16), false},
		{"0X10", Int(16), false},
		{"0x7fffffffffffffff", Int(math.MaxInt64), false},
		{"0x8000000000000000", Int(math.MinInt64), false},
		{"-0x8000000000000000", Int(math.MinInt64), false},
		{"-0x8000000000000001", Int(math.MaxInt64), false}, // wraps!
		{"0x10000000000000000", Int(0), false},             // wraps to 0
		{"0xFFFFFFFFFFFFFFFFFFFFFFFF", Int(-1), false},     // 2^88-1 mod 2^64
		{"0xffffffffffffffff", Int(-1), false},
		// floats (decimal)
		{"1.5", Float(1.5), false},
		{"12.", Float(12), false},
		{".5", Float(0.5), false},
		{"1e3", Float(1000), false},
		{"1E3", Float(1000), false},
		{"1e+3", Float(1000), false},
		{"1e-3", Float(0.001), false},
		{"9e999", Float(math.Inf(1)), false},
		{"-9e999", Float(math.Inf(-1)), false},
		{"1e-999", Float(0), false},
		{"-0.0", Float(math.Copysign(0, -1)), false},
		// hex floats (C99 strtod form)
		{"0x1p3", Float(8), false},
		{"0x.8", Float(0.5), false},
		{"0x1.8p1", Float(3), false},
		{"0X1P3", Float(8), false},
		{"0x0p0", Float(0), false},
		// KI-005 saturation policy: huge hex-float exponents behave as an
		// unbounded accumulator with ldexp saturation (probe p25 against
		// the reference, 2026-12-12; shared with the lexer's satExp).
		{"0x1p2147483648", Float(math.Inf(1)), false},
		{"0x1p-2147483648", Float(0), false},
		{"0x1p4294967296", Float(math.Inf(1)), false},
		{"0x1p9223372036854775808", Float(math.Inf(1)), false},
		{"-0x1p9223372036854775808", Float(math.Inf(-1)), false},
		{"0x1p99999999999999999999", Float(math.Inf(1)), false},
		{"-0x1p99999999999999999999", Float(math.Inf(-1)), false},
		{"0x1p-99999999999999999999", Float(0), false},
		{"-0x1p-99999999999999999999", Float(math.Copysign(0, -1)), false},
		// rejections (official tonumber -> nil)
		{"", Nil(), true},
		{"   ", Nil(), true},
		{"inf", Nil(), true},
		{"INF", Nil(), true},
		{"nan", Nil(), true},
		{"NaN", Nil(), true},
		{"- 12", Nil(), true},
		{"1 2", Nil(), true},
		{"1.2.3", Nil(), true},
		{"0x", Nil(), true},
		{"0x1p", Nil(), true},    // exponent requires a digit
		{"x1.5", Nil(), true},    // no 0x prefix
		{"1e", Nil(), true},      // exponent requires a digit
		{"1.5n", Nil(), true},    // trailing junk
		{"n1.5", Nil(), true},    // 'n' anywhere rejects
		{"0x1.2.3", Nil(), true}, // second dot stops; trailing char rejects
	}
	for _, c := range cases {
		got, ok := Str2Num(c.in)
		if c.bad {
			if ok {
				t.Errorf("Str2Num(%q) = %v, want rejection", c.in, ToString(got))
			}
			continue
		}
		if !ok {
			t.Errorf("Str2Num(%q): unexpected rejection", c.in)
			continue
		}
		if got.Kind() != c.want.Kind() || !Equal(got, c.want) {
			t.Errorf("Str2Num(%q) = %s (%v), want %s (%v)",
				c.in, got.TypeName(), ToString(got),
				c.want.TypeName(), ToString(c.want))
		}
	}
}

func TestStr2NumNegativeZero(t *testing.T) {
	v, ok := Str2Num("-0.0")
	if !ok || v.Kind() != KindFloat {
		t.Fatalf("Str2Num(-0.0) = %v, %v", v, ok)
	}
	if !math.Signbit(v.Float()) {
		t.Error("-0.0 did not produce negative zero")
	}
	// Zero sign under KI-005 exponent saturation (probe p25): the official
	// underflow keeps the significand's sign.
	v, ok = Str2Num("-0x1p-99999999999999999999")
	if !ok || v.Kind() != KindFloat || !math.Signbit(v.Float()) {
		t.Errorf("Str2Num(-0x1p-999...) = %v, %v; want negative zero", v, ok)
	}
	v, ok = Str2Num("0x1p-99999999999999999999")
	if !ok || v.Kind() != KindFloat || math.Signbit(v.Float()) {
		t.Errorf("Str2Num(0x1p-999...) = %v, %v; want positive zero", v, ok)
	}
}

func TestNumberToStringFloats(t *testing.T) {
	// Official tostringbuff output verified via reference print() probes.
	// Host printf NaN convention (platform.NaNPrintfHasSign): macOS strips
	// the sign at every conversion, so the sign-bit-set NaN renders "nan"
	// there (C probe 2026-12-20).
	negNaNWant := "-nan"
	if !platform.NaNPrintfHasSign {
		negNaNWant = "nan"
	}
	cases := []struct {
		f    float64
		want string
	}{
		{1, "1.0"},
		{3, "3.0"},
		{0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{0.1, "0.1"},
		{1.0 / 3, "0.33333333333333"},
		{1e13, "10000000000000.0"},
		{1e14, "1e+14"},
		{1e-4, "0.0001"},
		{1e-5, "1e-05"},
		{1.5, "1.5"},
		{100, "100.0"},
		{9007199254740992, "9.007199254741e+15"},
		{18446744073709551616, "1.844674407371e+19"},
		{123456789012345, "1.2345678901234e+14"},
		{0.00012345678901234567890, "0.00012345678901235"},
		{1234567890123456, "1.2345678901235e+15"},
		{math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"},
		{math.NaN(), "nan"},
		{math.Copysign(math.NaN(), -1), negNaNWant},
		{-2.5, "-2.5"},
		{1234567890123456789.0, "1.2345678901235e+18"},
	}
	for _, c := range cases {
		if got := numberToString(c.f); got != c.want {
			t.Errorf("numberToString(%v) = %q, want %q", c.f, got, c.want)
		}
	}
}

func TestNumberToStringInts(t *testing.T) {
	cases := []struct {
		i    int64
		want string
	}{
		{0, "0"},
		{-1, "-1"},
		{math.MaxInt64, "9223372036854775807"},
		{math.MinInt64, "-9223372036854775808"},
		{42, "42"},
		{-9223372036854775807, "-9223372036854775807"},
	}
	for _, c := range cases {
		if got := NumberToString(Int(c.i)); got != c.want {
			t.Errorf("NumberToString(Int(%d)) = %q, want %q", c.i, got, c.want)
		}
	}
}

func TestFltToInt(t *testing.T) {
	cases := []struct {
		f    float64
		mode F2Imode
		want int64
		ok   bool
	}{
		{1, F2Ieq, 1, true},
		{1.0, F2Ieq, 1, true},
		{-1.5, F2Ieq, 0, false},
		{1.5, F2Ieq, 0, false},
		{1.5, F2Ifloor, 1, true},
		{-1.5, F2Ifloor, -2, true},
		{1.5, F2Iceil, 2, true},
		{-1.5, F2Iceil, -1, true},
		{2.0, F2Iceil, 2, true},                                // already integral: ceil == value
		{math.MaxInt64, F2Ieq, 0, false},                       // not exactly representable as integral float...
		{9.223372036854775808e18, F2Ieq, 0, false},             // 2^63 out of range
		{-9.223372036854775808e18, F2Ieq, math.MinInt64, true}, // -2^63 in range
		{9223372036854773760.0, F2Ieq, 9223372036854773760, true},
		{math.Inf(1), F2Ieq, 0, false},
		{math.Inf(-1), F2Ieq, 0, false},
		{math.NaN(), F2Ieq, 0, false},
		{math.NaN(), F2Ifloor, 0, false},
		{math.NaN(), F2Iceil, 0, false},
		{0.5, F2Iceil, 1, true},
		{-0.5, F2Ifloor, -1, true},
		{-0.4, F2Ifloor, -1, true},
	}
	for _, c := range cases {
		got, ok := FltToInt(c.f, c.mode)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("FltToInt(%v, mode %d) = (%d, %v), want (%d, %v)",
				c.f, c.mode, got, ok, c.want, c.ok)
		}
	}
}

func TestIntFitsFloat(t *testing.T) {
	// l_intfitsf: |i| <= 2^53 converts without rounding.
	if !intFitsFloat(1 << 53) {
		t.Error("2^53 should fit in a float")
	}
	if !intFitsFloat(-(1 << 53)) {
		t.Error("-2^53 should fit in a float")
	}
	if intFitsFloat((1 << 53) + 1) {
		t.Error("2^53+1 should not fit in a float")
	}
	if intFitsFloat(math.MaxInt64) {
		t.Error("MaxInt64 should not fit in a float")
	}
	if intFitsFloat(math.MinInt64) {
		t.Error("MinInt64 should not fit in a float")
	}
}

func TestValueToInt(t *testing.T) {
	if i, ok := Int(7).ToInt(F2Ieq); !ok || i != 7 {
		t.Errorf("Int(7).ToInt = (%d, %v)", i, ok)
	}
	if _, ok := Str("7").ToInt(F2Ieq); ok {
		t.Error("string ToInt should fail (no string coercion at this layer)")
	}
	if _, ok := Nil().ToInt(F2Ifloor); ok {
		t.Error("nil ToInt should fail")
	}
}
