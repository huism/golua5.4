package value

import (
	"errors"
	"math"
	"testing"
)

// Goldens verified against the official Lua 5.4.9 reference (probes
// 2026-12-12) and the lvm.c LTnum/LEnum/LTintfloat/... sources.
func TestCompareNumbers(t *testing.T) {
	inf := math.Inf(1)
	ninf := math.Inf(-1)
	nan := math.NaN()
	cases := []struct {
		name   string
		a, b   Value
		lt, le bool
	}{
		{"1<2", Int(1), Int(2), true, true},
		{"2<1", Int(2), Int(1), false, false},
		{"1<=1", Int(1), Int(1), false, true},
		{"1.5<2.5", Float(1.5), Float(2.5), true, true},
		{"2.5<1.5", Float(2.5), Float(1.5), false, false},
		{"1<1.5", Int(1), Float(1.5), true, true},
		{"1.5<2", Float(1.5), Int(2), true, true},
		{"1<1.0", Int(1), Float(1), false, true},
		{"1.0<1", Float(1), Int(1), false, true},
		// 2^53 boundary: 2^53 is exactly representable, so the int side
		// takes the direct float comparison path (l_intfitsf).
		{"2^53<2^53+2", Int(1 << 53), Float(9007199254740994.0), true, true},
		{"2^53+1 vs 2^53.0", Int((1 << 53) + 1), Float(1 << 53), false, false},
		// int not exactly representable: compare via ceil/floor of the float.
		{"maxint<2^63f", Int(math.MaxInt64), Float(9.223372036854775808e18), true, true},
		{"minint==... -2^63f", Int(math.MinInt64), Float(-9.223372036854775808e18), false, true},
		{"maxint>...", Int(math.MaxInt64), Float(-9.223372036854775808e18), false, false},
		// infinities vs integers (out-of-range floats -> sign rule).
		{"maxint<inf", Int(math.MaxInt64), Float(inf), true, true},
		{"inf>maxint", Float(inf), Int(math.MaxInt64), false, false},
		{"minint<ninf", Int(math.MinInt64), Float(ninf), false, false},
		{"ninf<minint", Float(ninf), Int(math.MinInt64), true, true},
		// NaN: every ordering comparison is false.
		{"nan<1", Float(nan), Int(1), false, false},
		{"1<nan", Int(1), Float(nan), false, false},
		{"nan<nan", Float(nan), Float(nan), false, false},
		{"nan<=1", Float(nan), Int(1), false, false},
		{"1<=nan", Int(1), Float(nan), false, false},
		{"nan<inf", Float(nan), Float(inf), false, false},
		{"inf<nan", Float(inf), Float(nan), false, false},
		// huge ints vs floats beyond exact range.
		{"maxint<1e300", Int(math.MaxInt64), Float(1e300), true, true},
		{"1e300>maxint", Float(1e300), Int(math.MaxInt64), false, false},
		{"-maxint... ninf", Float(ninf), Int(math.MaxInt64), true, true},
	}
	for _, c := range cases {
		lt, err := Less(c.a, c.b)
		if err != nil {
			t.Errorf("%s: Less error: %v", c.name, err)
			continue
		}
		le, err := LessEqual(c.a, c.b)
		if err != nil {
			t.Errorf("%s: LessEqual error: %v", c.name, err)
			continue
		}
		if lt != c.lt {
			t.Errorf("%s: Less = %v, want %v", c.name, lt, c.lt)
		}
		if le != c.le {
			t.Errorf("%s: LessEqual = %v, want %v", c.name, le, c.le)
		}
	}
}

func TestCompareStrings(t *testing.T) {
	cases := []struct {
		a, b   string
		lt, le bool
	}{
		{"a", "b", true, true},
		{"b", "a", false, false},
		{"a", "a", false, true},
		{"abc", "abd", true, true},
		{"abc", "ab", false, false}, // longer with equal prefix is greater
		{"ab", "abc", true, true},   // shorter prefix is less
		{"", "a", true, true},
		{"", "", false, true},
		{"9", "10", false, false}, // byte-wise: '9' > '1'
		{"a\x00b", "a\x00c", true, true},
		{"a", "a\x00b", true, true},
		{"a\x00b", "a", false, false},
		{"\x00", "\x01", true, true},
		{"A", "a", true, true}, // byte-wise: 'A'(65) < 'a'(97)
	}
	for _, c := range cases {
		lt, err := Less(Str(c.a), Str(c.b))
		if err != nil {
			t.Errorf("Less(%q,%q): %v", c.a, c.b, err)
			continue
		}
		le, err := LessEqual(Str(c.a), Str(c.b))
		if err != nil {
			t.Errorf("LessEqual(%q,%q): %v", c.a, c.b, err)
			continue
		}
		if lt != c.lt || le != c.le {
			t.Errorf("compare(%q,%q) = (%v,%v), want (%v,%v)",
				c.a, c.b, lt, le, c.lt, c.le)
		}
	}
}

func TestCompareOrderError(t *testing.T) {
	_, err := Less(Int(1), Str("a"))
	var opErr *OpError
	if !errors.As(err, &opErr) || opErr.Kind != OpNoOrder {
		t.Fatalf("Less(int, string): err = %v, want OpNoOrder", err)
	}
	// Official message shape: "attempt to compare <type> with <type>".
	if got, want := opErr.Error(), "attempt to compare number with string"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if _, err := LessEqual(Nil(), Bool(true)); err == nil {
		t.Error("LessEqual(nil, bool): want error")
	}
	// luaG_ordererror (ldebug.c) switches to the "two <type> values" form
	// when both operands report the same type name (verified against the
	// reference: nil < nil -> "attempt to compare two nil values").
	sameType := [][2]Value{{Nil(), Nil()}, {Bool(true), Bool(false)}}
	for _, pair := range sameType {
		_, err := Less(pair[0], pair[1])
		var sameOpErr *OpError
		if !errors.As(err, &sameOpErr) || sameOpErr.Kind != OpNoOrder {
			t.Fatalf("Less(%v, %v): err = %v, want OpNoOrder", pair[0], pair[1], err)
		}
		want := "attempt to compare two " + pair[0].TypeName() + " values"
		if got := sameOpErr.Error(); got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	}
}

func TestCompareFloatIntPrecision(t *testing.T) {
	// The l_intfitsf rule: ints within [-2^53, 2^53] compare exactly as
	// floats; larger ints use ceil/floor of the float side.
	i := int64(1)<<53 + 1        // 2^53+1: not exactly a float
	f := float64(int64(1) << 53) // 2^53 exactly
	if lt, _ := Less(Int(i), Float(f)); lt {
		t.Error("2^53+1 < 2^53.0 should be false")
	}
	if le, _ := LessEqual(Int(i), Float(f)); le {
		t.Error("2^53+1 <= 2^53.0 should be false")
	}
	// 2^53+2 is representable (ulp = 2 at 2^53); floor is 2^53+2 >
	// 2^53+1 -> less holds.
	f2 := float64(int64(1)<<53 + 2)
	if lt, _ := Less(Int(i), Float(f2)); !lt {
		t.Error("2^53+1 < 2^53+2.0 should be true")
	}
	// Representable floats on the other side of the boundary.
	if lt, _ := Less(Float(9007199254740996.0), Int(i)); lt { // 2^53+4
		t.Error("(2^53+4) < (2^53+1) should be false")
	}
	if lt, _ := Less(Float(9007199254740990.0), Int(i)); !lt { // 2^53-2
		t.Error("(2^53-2) < (2^53+1) should be true")
	}
}
