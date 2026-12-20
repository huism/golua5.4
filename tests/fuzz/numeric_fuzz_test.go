package fuzz

// FuzzNumeric asserts the string→number conversion surface (value.
// Str2Num — the tonumber()/io.read machinery, official luaO_str2num
// grammar) never panics and never lies:
//
//   - success ⇒ Int or Float kind; failure ⇒ the nil value (the
//     official tonumber rejection semantics);
//   - determinism: the same input twice yields the identical outcome;
//   - canonical-form stability: NumberToString (the official
//     tostringbuff: decimal integers, "%.14g" floats with the ".0"
//     suffix rule) of a successful result renders a string Str2Num
//     accepts again — for integers the re-parse is EXACT (decimal,
//     MinInt64 included, probed both sides 2026-12-19); for finite
//     floats the re-parse is accepted syntax only (the %.14g rendering
//     may lose precision, which is official behavior — equality is
//     NOT asserted there); the inf/nan renderings are not number
//     literals (probed official 5.4.9 and golua54 2026-12-19:
//     tonumber("inf"/"nan"/"-inf"/"Inf"/" NaN") = nil on both).
//
// Source-level numeric LITERALS are the lexer's surface, covered by
// FuzzLexer (numeral-heavy seeds + arbitrary-source mutation); this
// target covers the conversion function itself (the SECURITY.md
// "numeric parser" family maps to this target + FuzzLexer).

import (
	"math"
	"testing"

	"github.com/huism/golua54/internal/value"
)

func FuzzNumeric(f *testing.F) {
	for _, s := range numericSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v1, ok1 := value.Str2Num(s)
		v2, ok2 := value.Str2Num(s)
		if ok1 != ok2 || (ok1 && !sameNumber(v1, v2)) {
			t.Fatalf("nondeterministic Str2Num(%q): %v vs %v", s, ok1, ok2)
		}
		if !ok1 {
			if !v1.IsNil() {
				t.Fatalf("Str2Num(%q) failed but returned kind %v, want nil", s, v1.Kind())
			}
			return
		}
		switch k := v1.Kind(); k {
		case value.KindInt:
			i1 := v1.Int()
			s2 := value.NumberToString(v1)
			v3, ok3 := value.Str2Num(s2)
			if !ok3 || v3.Kind() != value.KindInt || v3.Int() != i1 {
				t.Fatalf("integer round-trip broken: %q -> %d -> %q (ok=%v)", s, i1, s2, ok3)
			}
		case value.KindFloat:
			fl := v1.Float()
			if math.IsInf(fl, 0) || math.IsNaN(fl) {
				return // the renderings are not number literals (probed)
			}
			s2 := value.NumberToString(v1)
			if _, ok := value.Str2Num(s2); !ok {
				t.Fatalf("finite float canonical form %q (from %q) does not re-parse", s2, s)
			}
		default:
			t.Fatalf("Str2Num(%q) succeeded with kind %v, want int or float", s, k)
		}
	})
}

// sameNumber compares two numeric results for determinism: exact for
// integers, bit-identical for floats (Float64bits — NaN-safe, unlike
// value.Equal whose ~= semantics would false-positive on identical
// NaN payloads).
func sameNumber(a, b value.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	switch a.Kind() {
	case value.KindFloat:
		return math.Float64bits(a.Float()) == math.Float64bits(b.Float())
	default:
		return true // kinds match and only Int reaches here on success
	}
}

// numericSeeds covers the grammar corners of the official luaO_str2num:
// spaces/signs, decimal with int64 overflow fall-through, hex integers
// with mod-2^64 wraparound, C99 hex-floats, decimal floats, exponent
// edges, the inf/nan rejection family, NUL-bearing strings (probed:
// both sides reject "42\0junk"), and leading-zero forms.
func numericSeeds() []string {
	return []string{
		"", " ", "  42  ", "\t42\n", "+42", "-42", "+0", "-0", "0", "007",
		"42", "9223372036854775807", "-9223372036854775808",
		"9223372036854775808", "-9223372036854775809",
		"18446744073709551616", "12345678901234567890123456789",
		"0x10", "0X10", "0x", "0xG", "0x0", "0x00",
		"0x10000000000000000", "0x7fffffffffffffff", "-0x8000000000000000",
		"0x1234567890abcdef",
		"1.5", ".5", "5.", "0.1", "3.0", "-3.0", "1e10", "1E10", "1e+10", "1e-10",
		"1e", "e10", ".", "..", "e5", ".e5", "1.2.3", "1e5x", "42abc", "abc42",
		"0x1p3", "0x.8", "0X1P-2", "0x1p", "0x1.2.3p1",
		"0x1p3147483648", "0x1p-2147483648", "0x1p2147483647",
		"1..2", "1e999", "-1e999", "1e-999", "-1e-999",
		"5e-324", "1.7976931348623157e308", "2.2250738585072011e-308",
		"inf", "nan", "-inf", "Inf", " NaN", "iNF",
		"42\x00junk", "1.5\x00x", "\x0042", "  -  1", "--1", "1 2",
		"0x1.8p1", "-0x1.8p1", "0.Ap0",
	}
}
