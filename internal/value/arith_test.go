package value

import (
	"errors"
	"math"
	stdruntime "runtime"
	"testing"

	"github.com/huism/golua54/internal/platform"
)

// Goldens verified against the official Lua 5.4.9 reference (probes
// 2026-12-12) and the lvm.c op_arith / luaV_idiv / luaV_mod sources.
func TestArithIntWrap(t *testing.T) {
	cases := []struct {
		name string
		a, b Value
		op   func(Value, Value) Value
		want Value
	}{
		{"maxint+1 wraps", Int(math.MaxInt64), Int(1), Add, Int(math.MinInt64)},
		{"minint-1 wraps", Int(math.MinInt64), Int(1), Sub, Int(math.MaxInt64)},
		{"maxint*2 wraps", Int(math.MaxInt64), Int(2), Mul, Int(-2)},
		// MinInt * -1 = 2^63 wraps back to MinInt (verified: reference
		// prints -9223372036854775808).
		{"minint*-1 wraps", Int(math.MinInt64), Int(-1), Mul, Int(math.MinInt64)},
		{"2^62*2^62 wraps", Int(1 << 62), Int(1 << 62), Mul, Int(0)},
		{"unm minint", Int(math.MinInt64), Int(0), nil, Int(math.MinInt64)},
	}
	for _, c := range cases {
		var got Value
		if c.op == nil {
			got = Unm(c.a)
		} else {
			got = c.op(c.a, c.b)
		}
		if !Equal(got, c.want) || got.Kind() != c.want.Kind() {
			t.Errorf("%s: got %v, want %v", c.name, ToString(got), ToString(c.want))
		}
	}
}

func TestArithMixedAndFloat(t *testing.T) {
	// Domain-caliber NaN values (host-conditional — probe 2026-12-21): the
	// MSVC CRT renders the pow/log/trig domain NaN as its negative
	// indefinite and the fmod domain NaN unsigned; glibc the sign-bit-set
	// "-nan" for both (platform.DomainNaN / FmodDomainNaN carry the arms).
	powDomainNaN := math.Copysign(math.NaN(), -1)
	fmodDomainNaN := math.Copysign(math.NaN(), -1)
	if stdruntime.GOOS == "windows" {
		powDomainNaN = math.Float64frombits(0xFFF8000000000000)
		fmodDomainNaN = math.NaN()
	}
	cases := []struct {
		name string
		got  Value
		want Value
	}{
		{"1+0.5", Add(Int(1), Float(0.5)), Float(1.5)},
		{"1.5+1", Add(Float(1.5), Int(1)), Float(2.5)},
		{"3//1.5 float", mustIDiv(Int(3), Float(1.5)), Float(2)},
		{"5%1.5 float", mustMod(Int(5), Float(1.5)), Float(0.5)},
		{"2^2.0", Pow(Int(2), Float(2)), Float(4)},
		{"2^10 float", Pow(Int(2), Int(10)), Float(1024)},
		{"2^0.5", Pow(Int(2), Float(0.5)), Float(math.Sqrt2)},
		{"2^-1", Pow(Int(2), Int(-1)), Float(0.5)},
		// The pow domain error: the host-caliber NaN (powDomainNaN above);
		// see TestPowNaNAndInfinitySigns for the full table.
		{"(-8)^(1/3) domain NaN", Pow(Int(-8), Float(1.0/3.0)), Float(powDomainNaN)},
		{"0^0", Pow(Float(0), Float(0)), Float(1)},
		{"1/0 inf", Div(Int(1), Float(0)), Float(math.Inf(1))},
		{"-1/0 -inf", Div(Int(-1), Float(0)), Float(math.Inf(-1))},
		// The fmod domain family: the host-caliber NaN (fmodDomainNaN above).
		{"1.0%0 domain NaN", mustMod(Float(1), Float(0)), Float(fmodDomainNaN)},
		{"1.0//0 inf... floor(inf)", mustIDiv(Float(1), Float(0)), Float(math.Inf(1))},
		{"-7.5%2", mustMod(Float(-7.5), Float(2)), Float(0.5)},
		{"7.0%-2", mustMod(Float(7), Float(-2)), Float(-1)},
		{"-7.0%2", mustMod(Float(-7), Float(2)), Float(1)},
		{"-7.5%-2", mustMod(Float(-7.5), Float(-2)), Float(-1.5)},
		{"7.0//2", mustIDiv(Float(7), Float(2)), Float(3)},
		{"7.0//-2", mustIDiv(Float(7), Float(-2)), Float(-4)},
		{"-7.0//2", mustIDiv(Float(-7), Float(2)), Float(-4)},
	}
	for _, c := range cases {
		// Compare via the official tostring rendering: catches NaN sign
		// ("nan" vs "-nan"), negative zero and float formatting at once.
		if got, want := ToString(c.got), ToString(c.want); got != want {
			t.Errorf("%s: got %v, want %v", c.name, got, want)
		}
	}
}

func TestIDivModInt(t *testing.T) {
	cases := []struct {
		name string
		a, b Value
		idiv Value // expected a//b
		mod  Value // expected a%b
	}{
		{"7//2", Int(7), Int(2), Int(3), Int(1)},
		{"7//-2", Int(7), Int(-2), Int(-4), Int(-1)},
		{"-7//2", Int(-7), Int(2), Int(-4), Int(1)},
		{"-7//-2", Int(-7), Int(-2), Int(3), Int(-1)},
		{"minint//-1", Int(math.MinInt64), Int(-1), Int(math.MinInt64), Int(0)},
		{"minint//1", Int(math.MinInt64), Int(1), Int(math.MinInt64), Int(0)},
		{"minint%2", Int(math.MinInt64), Int(2), Int(math.MinInt64 / 2), Int(0)},
		{"maxint//-1", Int(math.MaxInt64), Int(-1), Int(-math.MaxInt64), Int(0)},
		{"9//2", Int(9), Int(2), Int(4), Int(1)},
		{"-9//2", Int(-9), Int(2), Int(-5), Int(1)},
		{"-9%2", Int(-9), Int(2), Int(-5), Int(1)},
	}
	for _, c := range cases {
		gotIDiv, err := IDiv(c.a, c.b)
		if err != nil {
			t.Errorf("%s: IDiv error: %v", c.name, err)
			continue
		}
		gotMod, err := Mod(c.a, c.b)
		if err != nil {
			t.Errorf("%s: Mod error: %v", c.name, err)
			continue
		}
		if !Equal(gotIDiv, c.idiv) {
			t.Errorf("%s: // = %v, want %v", c.name, ToString(gotIDiv), ToString(c.idiv))
		}
		if !Equal(gotMod, c.mod) {
			t.Errorf("%s: %% = %v, want %v", c.name, ToString(gotMod), ToString(c.mod))
		}
	}
}

func TestDivModByZero(t *testing.T) {
	_, err := IDiv(Int(5), Int(0))
	var opErr *OpError
	if !errors.As(err, &opErr) || opErr.Kind != OpDivByZero {
		t.Errorf("IDiv by zero: err = %v, want OpDivByZero", err)
	} else if got := opErr.Error(); got != "attempt to divide by zero" {
		t.Errorf("message = %q", got)
	}
	_, err = IDiv(Float(5), Float(0))
	if err != nil {
		t.Errorf("float IDiv by zero should not error (floor(5/0)=floor(inf)=inf): %v", err)
	}
	_, err = Mod(Int(5), Int(0))
	if !errors.As(err, &opErr) || opErr.Kind != OpModByZero {
		t.Errorf("Mod by zero: err = %v, want OpModByZero", err)
	} else if got := opErr.Error(); got != "attempt to perform 'n%0'" {
		t.Errorf("message = %q", got)
	}
	// Float mod by zero: official fmod(x, 0) = NaN, no error.
	got, err := Mod(Float(5), Float(0))
	if err != nil {
		t.Fatalf("float Mod by zero errored: %v", err)
	}
	if !math.IsNaN(got.Float()) {
		t.Errorf("float mod zero = %v, want NaN", ToString(got))
	}
}

func TestUnmSign(t *testing.T) {
	// Float negation flips the zero sign (matching C luai_numunm):
	// -(-0.0) = +0.0 and -(+0.0) = -0.0 (official: print(-0.0) is "-0.0").
	got := Unm(Float(math.Copysign(0, -1))) // -(-0.0) -> +0.0
	if got.Kind() != KindFloat || math.Signbit(got.Float()) {
		t.Errorf("Unm(-0.0) = signbit %v, want +0.0 (signbit false)",
			math.Signbit(got.Float()))
	}
	neg := Unm(Float(0)) // -(+0.0) -> -0.0
	if !math.Signbit(neg.Float()) {
		t.Error("Unm(0.0) should be -0.0 (signbit true)")
	}
}

// TestPowNaNAndInfinitySigns pins the pow NaN rules of both reference hosts
// (glibc probes p16-p24, 2026-12-12; the MSVC CRT probe battery 2026-12-21):
// a NaN base with an odd integral exponent renders unsigned on both, other
// NaN operands propagate their bits, the C99 domain error carries the
// host-caliber word, and pow(x, ±0) stays 1 for any base. Compared through
// ToString so NaN/zero signs are part of the assertion.
func TestPowNaNAndInfinitySigns(t *testing.T) {
	nan := math.NaN()
	nanNeg := math.Copysign(math.NaN(), -1)
	pinf := math.Inf(1)
	ninf := math.Inf(-1)
	nzero := math.Copysign(0, -1)
	// The hardware indefinite — the only NaN a Lua program can construct
	// (0/0): x86's QNaN indefinite carries the sign bit, ARM's does not;
	// hwWord renders it through the host printf channel.
	z := 0.0
	hwNeg := z / z
	hwWord := platform.PrintfNaN(hwNeg)
	// Host printf NaN convention (platform.NaNPrintfHasSign): macOS strips
	// the sign at every conversion (C probe 2026-12-20), so the negative-
	// NaN renders below collapse to "nan" there. The domain word: the MSVC
	// CRT renders its negative-indefinite domain NaN "-nan(ind)" (probe
	// 2026-12-21); glibc the sign-bit-set "-nan".
	negNaN := "-nan"
	if !platform.NaNPrintfHasSign {
		negNaN = "nan"
	}
	domainWord := negNaN
	if stdruntime.GOOS == "windows" {
		domainWord = "-nan(ind)"
	}
	cases := []struct {
		name string
		got  Value
		want string
	}{
		// C99 domain error: finite negative base, non-integral exponent —
		// the host-caliber NaN (platform.DomainNaN).
		{"(-8)^(1/3)", Pow(Int(-8), Float(1.0/3.0)), domainWord},
		{"(-2)^0.5", Pow(Int(-2), Float(0.5)), domainWord},
		{"(-8)^2.5", Pow(Int(-8), Float(2.5)), domainWord},
		{"(-1)^0.5", Pow(Int(-1), Float(0.5)), domainWord},
		{"(-8)^(-0.5)", Pow(Int(-8), Float(-0.5)), domainWord},
		// NaN exponent: propagates the exponent operand's bits (the
		// sign-bit-set synthetic; the hardware form rides the (0/0)^· cases).
		{"2^nan", Pow(Int(2), Float(nanNeg)), negNaN},
		{"(-8)^nan", Pow(Int(-8), Float(nanNeg)), negNaN},
		{"nan^nan", Pow(Float(nanNeg), Float(nanNeg)), negNaN},
		{"(-0)^nan", Pow(Float(nzero), Float(nanNeg)), negNaN},
		// The hardware indefinite (the Lua-constructible NaN): odd integral
		// exponents render unsigned on both hosts; the others propagate.
		{"(0/0)^1", Pow(Float(hwNeg), Int(1)), "nan"},
		{"(0/0)^3", Pow(Float(hwNeg), Int(3)), "nan"},
		{"(0/0)^-1", Pow(Float(hwNeg), Int(-1)), "nan"},
		{"(0/0)^4", Pow(Float(hwNeg), Int(4)), hwWord},
		{"(0/0)^0.5", Pow(Float(hwNeg), Float(0.5)), hwWord},
		{"(0/0)^(1/0)", Pow(Float(hwNeg), Float(pinf)), hwWord},
		{"2^(0/0)", Pow(Int(2), Float(hwNeg)), hwWord},
		{"(-8)^(0/0)", Pow(Int(-8), Float(hwNeg)), hwWord},
		// NaN base (sign-bit-set synthetic): unsigned for odd integral
		// exponents (glibc's pow returns +nan; the MSVC CRT likewise), the
		// propagated bits otherwise.
		{"nan^1", Pow(Float(nan), Int(1)), "nan"},
		{"nan^3", Pow(Float(nan), Int(3)), "nan"},
		{"nan^-1", Pow(Float(nan), Int(-1)), "nan"},
		{"nan^4", Pow(Float(nanNeg), Int(4)), negNaN},
		{"nan^0.5", Pow(Float(nanNeg), Float(0.5)), negNaN},
		{"nan^inf", Pow(Float(nanNeg), Float(pinf)), negNaN},
		{"nan^-inf", Pow(Float(nanNeg), Float(ninf)), negNaN},
		{"nan^0", Pow(Float(nan), Int(0)), "1.0"},
		{"(-nan)^2 via x*x", Pow(Float(nanNeg), Int(2)), negNaN},
		// Negative zero base (x < 0 is false for -0.0; math.Pow matches).
		{"(-0)^0.5", Pow(Float(nzero), Float(0.5)), "0.0"},
		{"(-0)^3", Pow(Float(nzero), Int(3)), "-0.0"},
		{"(-0)^2", Pow(Float(nzero), Int(2)), "0.0"},
		// Infinite bases: math.Pow already matches glibc.
		{"(-inf)^0.5", Pow(Float(ninf), Float(0.5)), "inf"},
		{"(-inf)^3", Pow(Float(ninf), Int(3)), "-inf"},
		{"(-inf)^-3", Pow(Float(ninf), Int(-3)), "-0.0"},
		{"(-2)^inf", Pow(Int(-2), Float(pinf)), "inf"},
		{"(-2)^-inf", Pow(Int(-2), Float(ninf)), "0.0"},
		// Integral exponents on negative bases stay plain math.Pow.
		{"(-8)^2", Pow(Int(-8), Int(2)), "64.0"},
		{"(-8)^3", Pow(Int(-8), Int(3)), "-512.0"},
		{"(-8)^-2", Pow(Int(-8), Int(-2)), "0.015625"},
	}
	for _, c := range cases {
		if got := ToString(c.got); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func mustIDiv(a, b Value) Value {
	v, err := IDiv(a, b)
	if err != nil {
		panic(err)
	}
	return v
}

func mustMod(a, b Value) Value {
	v, err := Mod(a, b)
	if err != nil {
		panic(err)
	}
	return v
}
