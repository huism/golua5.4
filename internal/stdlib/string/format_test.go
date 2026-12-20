package string

// STD-002 commit C unit tests for string.format — the bare-state pattern of
// the library tests (NewState + PushMany + direct native call). Every
// expected value below was derived from the official Lua 5.4.9 FIRST (the
// t02h.out golden, md5 8c215a23671808aef16c360b30eb7529, plus the probe
// batteries pfmt10.lua/pfmt11.lua — md5 07769262502b09f4911dbb1a11ff590b for
// pfmt10.out, 297 lines — and the earlier probe_fmt2/3/4, pfmt5, pfmt9b,
// cprobe1-5 runs in /tmp/std002), then encoded here; the implementation was
// matched to them, never the reverse.
//
// Bare-state name/error shapes: with no caller frame, funcName takes the
// package.loaded-scan fallback ("string.format") and libError stays bare —
// exactly the pcall-direct golden shapes (t02 g18-g36).

import (
	"math"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// negNaN builds the signbit NaN the way the t02 script does (0/0): on amd64
// the division leaves the sign bit set, which %q renders "(0/0)" and %+f
// renders "-nan" (probed).
func negNaN() float64 {
	zz := 0.0
	return zz / zz
}

// ---- t02h.out golden, line by line (the conversions) ----

func TestFormatT02Conversions(t *testing.T) {
	x150 := strings.Repeat("x", 150)
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"g1-d-width", []value.Value{
			value.Str("%d|%5d|%-5d|%05d|"),
			value.Int(42), value.Int(42), value.Int(42), value.Int(42),
		}, "42|   42|42   |00042|"},
		{"g2-s-width-prec", []value.Value{
			value.Str("%s|%10.3s|%-10.3s|%.2s|"),
			value.Str("abc"), value.Str("abcdefgh"), value.Str("abcdefgh"), value.Str("abcdefgh"),
		}, "abc|       abc|abc       |ab|"},
		{"g3-s-nil-bool", []value.Value{
			value.Str("%s|%s|%s"), value.Int(42), value.Nil(), value.Bool(true),
		}, "42|nil|true"},
		{"g4-s-prec-num", []value.Value{value.Str("%.3s"), value.Int(12345)}, "123"},
		{"g5-hex-oct", []value.Value{
			value.Str("%x|%X|%o|%#x|%#o"),
			value.Int(255), value.Int(255), value.Int(8), value.Int(255), value.Int(8),
		}, "ff|FF|10|0xff|010"},
		{"g6-float-conv", []value.Value{
			value.Str("%f|%e|%g|%.2f|%10.3f|%E"),
			value.Float(3.14), value.Float(3.14), value.Float(3.14),
			value.Float(3.14159), value.Float(3.14159), value.Float(0.0001),
		}, "3.140000|3.140000e+00|3.14|3.14|     3.142|1.000000E-04"},
		{"g7-hex-a", []value.Value{
			value.Str("%a|%A"), value.Float(3.14), value.Float(1.0),
		}, "0x1.91eb851eb851fp+1|0X1P+0"},
		{"g8-percent", []value.Value{value.Str("%%|%d%%"), value.Int(50)}, "%|50%"},
		{"g9-g10-q-string", []value.Value{
			value.Str("%q"), value.Str("he\"llo\nwArld\x00end"),
		}, "\"he\\\"llo\\\nwArld\\0end\""},
		{"g11-q-float", []value.Value{value.Str("%q"), value.Float(3.0)}, "0x1.8p+1"},
		{"g12-q-neg2pi", []value.Value{
			value.Str("%q"), value.Float(math.Ldexp(-1, 63)),
		}, "-0x1p+63"},
		{"g13-q-inf", []value.Value{value.Str("%q"), value.Float(math.Inf(1))}, "1e9999"},
		{"g14-q-nan", []value.Value{value.Str("%q"), value.Float(negNaN())}, "(0/0)"},
		{"g15-q-negzero", []value.Value{
			value.Str("%q"), value.Float(math.Copysign(0, -1)),
		}, "-0x0p+0"},
		{"g16-c", []value.Value{
			value.Str("%c|%c|%5c|"), value.Int(65), value.Int(97), value.Int(66),
		}, "A|a|    B|"},
		{"g17-p-nil", []value.Value{value.Str("%p"), value.Nil()}, "(null)"},
		{"g28-q-int", []value.Value{value.Str("%q"), value.Int(42)}, "42"},
		{"g28-q-neg-int", []value.Value{value.Str("%q"), value.Int(-5)}, "-5"},
		{"g29-q-minint", []value.Value{
			value.Str("%q"), value.Int(math.MinInt64),
		}, "0x8000000000000000"},
		{"g30-int-flags", []value.Value{
			value.Str("%+d|% d|%#x|%08x|%+10d|"),
			value.Int(42), value.Int(42), value.Int(255), value.Int(255), value.Int(42),
		}, "+42| 42|0xff|000000ff|       +42|"},
		{"g31-g-f", []value.Value{
			value.Str("%.3g|%g|%.2f"),
			value.Float(3.14159), value.Float(1234.5678), value.Float(math.Copysign(0, -1)),
		}, "3.14|1234.57|-0.00"},
		{"g32-p-int", []value.Value{value.Str("%p"), value.Int(42)}, "(null)"},
		{"g33-s-long", []value.Value{value.Str("%s"), value.Str(x150)}, x150},
		{"g34-a-prec", []value.Value{value.Str("%5.2a"), value.Float(1.5)}, "0x1.80p+0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callStr(t, FormatNative, c.args...)
			if got != c.want {
				t.Errorf("format = %q, want %q", got, c.want)
			}
		})
	}
}

// ---- t02h.out golden, line by line (the error vocabulary) ----

func TestFormatT02Errors(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"g18-d-noval", []value.Value{value.Str("%d")},
			"bad argument #2 to 'string.format' (no value)"},
		{"g19-bare-percent", []value.Value{value.Str("%")},
			"bad argument #2 to 'string.format' (no value)"},
		{"g20-qd-noval3", []value.Value{value.Str("%q%d"), value.Int(1)},
			"bad argument #3 to 'string.format' (no value)"},
		{"g21-z", []value.Value{value.Str("%z"), value.Int(1)},
			"invalid conversion '%z' to 'format'"},
		{"g22-l", []value.Value{value.Str("%ld"), value.Int(5)},
			"invalid conversion '%l' to 'format'"},
		{"g23-q-table", []value.Value{value.Str("%q"), mkTableStr(t)},
			"bad argument #2 to 'string.format' (value has no literal form)"},
		{"g24-d-string", []value.Value{value.Str("%d"), value.Str("x")},
			"bad argument #2 to 'string.format' (number expected, got string)"},
		{"g25-d-float", []value.Value{value.Str("%d"), value.Float(1.5)},
			"bad argument #2 to 'string.format' (number has no integer representation)"},
		{"g26-s-noval", []value.Value{value.Str("%s")},
			"bad argument #2 to 'string.format' (no value)"},
		{"g27-d-string-width", []value.Value{value.Str("%5.5d"), value.Str("ab")},
			"bad argument #2 to 'string.format' (number expected, got string)"},
		{"g35-s-zeros", []value.Value{value.Str("%.3s"), value.Str("a\x00b")},
			"bad argument #2 to 'string.format' (string contains zeros)"},
		{"g36-plus-s", []value.Value{value.Str("%+s"), value.Str("x")},
			"invalid conversion specification: '%+s'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callBaseErr(t, FormatNative, c.args...)
			if got != c.want {
				t.Errorf("format err = %q, want %q", got, c.want)
			}
		})
	}
}

// ---- probe-battery helpers ----

// mkTableMT builds a table whose METATABLE carries the given key/value
// fields (the official luaL_getmetafield reads __name/__tostring from the
// metatable, not from the object — probed: a bare {__name="foo"} field still
// prints "table: 0x...", while setmetatable({}, {__name="foo"}) prints
// "foo: 0x...", pfmt11).
func mkTableMT(t *testing.T, kvs ...value.Value) value.Value {
	t.Helper()
	tbl := table.New()
	mt := table.New()
	for i := 0; i+1 < len(kvs); i += 2 {
		if err := mt.Set(kvs[i], kvs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	tbl.SetMetatable(mt)
	return tbl.Wrap()
}

// fnReturning builds a native function value returning the fixed values;
// with no values it returns zero results (the __tostring-returns-nothing
// case — the official lua_call pads the missing result with nil, ldo.c
// moveresults, so luaL_tolstring's lua_isstring(-1) sees nil and errors).
func fnReturning(vals ...value.Value) value.Value {
	return runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			for _, v := range vals {
				if err := L.Push(v); err != nil {
					return 0, err
				}
			}
			return len(vals), nil
		},
	})
}

// pinValues runs a table of {format, args} -> result cases.
func pinValues(t *testing.T, cases []struct {
	name string
	args []value.Value
	want string
}) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callStr(t, FormatNative, c.args...)
			if got != c.want {
				t.Errorf("format = %q, want %q", got, c.want)
			}
		})
	}
}

// pinErrors runs a table of {format, args} -> bare error-message cases.
func pinErrors(t *testing.T, cases []struct {
	name string
	args []value.Value
	want string
}) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := callBaseErr(t, FormatNative, c.args...)
			if got != c.want {
				t.Errorf("format err = %q, want %q", got, c.want)
			}
		})
	}
}

// ---- pfmt10 section A: integer conversions (d i u o x X) ----

func TestFormatProbeIntegers(t *testing.T) {
	mi, ma := int64(math.MinInt64), int64(math.MaxInt64)
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"u-neg1", []value.Value{value.Str("%u"), value.Int(-1)}, "18446744073709551615"},
		{"u-zero", []value.Value{value.Str("%u"), value.Int(0)}, "0"},
		{"u-minint", []value.Value{value.Str("%u"), value.Int(mi)}, "9223372036854775808"},
		{"u-maxint", []value.Value{value.Str("%u"), value.Int(ma)}, "9223372036854775807"},
		{"d-neg1", []value.Value{value.Str("%d"), value.Int(-1)}, "-1"},
		{"d-minint", []value.Value{value.Str("%d"), value.Int(mi)}, "-9223372036854775808"},
		{"d-maxint", []value.Value{value.Str("%d"), value.Int(ma)}, "9223372036854775807"},
		{"x-neg1", []value.Value{value.Str("%x"), value.Int(-1)}, "ffffffffffffffff"},
		{"X-neg255", []value.Value{value.Str("%X"), value.Int(-255)}, "FFFFFFFFFFFFFF01"},
		{"x-minint", []value.Value{value.Str("%x"), value.Int(mi)}, "8000000000000000"},
		{"X-minint", []value.Value{value.Str("%X"), value.Int(mi)}, "8000000000000000"},
		{"o-minint", []value.Value{value.Str("%o"), value.Int(mi)}, "1000000000000000000000"},
		{"hash-x-zero", []value.Value{value.Str("%#x"), value.Int(0)}, "0"},
		{"hash-o-zero", []value.Value{value.Str("%#o"), value.Int(0)}, "0"},
		{"hash-X-255", []value.Value{value.Str("%#X"), value.Int(255)}, "0XFF"},
		{"hash-x-255", []value.Value{value.Str("%#x"), value.Int(255)}, "0xff"},
		{"hash-prec-x-zero", []value.Value{value.Str("%#.3x"), value.Int(0)}, "000"},
		{"d-42", []value.Value{value.Str("%d"), value.Int(42)}, "42"},
		{"i-42", []value.Value{value.Str("%i"), value.Int(42)}, "42"},
		{"plus-d", []value.Value{value.Str("%+d"), value.Int(42)}, "+42"},
		{"space-d", []value.Value{value.Str("% d"), value.Int(42)}, " 42"},
		{"plus-d-neg", []value.Value{value.Str("%+d"), value.Int(-42)}, "-42"},
		{"space-d-neg", []value.Value{value.Str("% d"), value.Int(-42)}, "-42"},
		{"prec3-d", []value.Value{value.Str("%.3d"), value.Int(42)}, "042"},
		{"prec3-d-neg", []value.Value{value.Str("%.3d"), value.Int(-42)}, "-042"},
		{"w5p2-d", []value.Value{value.Str("%5.2d"), value.Int(42)}, "   42"},
		{"w5p2z-d", []value.Value{value.Str("%05.2d"), value.Int(42)}, "   42"},
		{"prec0-d", []value.Value{value.Str("%.0d"), value.Int(42)}, "42"},
		{"w8p4z-d", []value.Value{value.Str("%08.4d"), value.Int(42)}, "    0042"},
		{"plus05-d", []value.Value{value.Str("%+05d"), value.Int(42)}, "+0042"},
		{"minus-plus5-d", []value.Value{value.Str("%-+5d"), value.Int(42)}, "+42  "},
		{"minus-zero5-d", []value.Value{value.Str("%-05d"), value.Int(42)}, "42   "},
		{"w10-d", []value.Value{value.Str("%10d"), value.Int(42)}, "        42"},
		{"minus-w10-d", []value.Value{value.Str("%-10d"), value.Int(42)}, "42        "},
		{"zero10-d", []value.Value{value.Str("%010d"), value.Int(42)}, "0000000042"},
		{"plus-w10-d", []value.Value{value.Str("%+.10d"), value.Int(42)}, "+0000000042"},
		{"w2p2-d", []value.Value{value.Str("%2.2d"), value.Int(42)}, "42"},
		{"prec2-d", []value.Value{value.Str("%.2d"), value.Int(42)}, "42"},
		{"hash-w8p4-x", []value.Value{value.Str("%#8.4x"), value.Int(255)}, "  0x00ff"},
		{"hash-zero8-x", []value.Value{value.Str("%#08x"), value.Int(255)}, "0x0000ff"},
		{"hash-zero10-x", []value.Value{value.Str("%#010x"), value.Int(255)}, "0x000000ff"},
		{"zero10p4-x", []value.Value{value.Str("%010.4x"), value.Int(255)}, "      00ff"},
		{"w10p3-f-in-d", []value.Value{value.Str("%10.3f"), value.Float(3.14159)}, "     3.142"},
		{"d-hexstr", []value.Value{value.Str("%d"), value.Str("0x10")}, "16"},
		{"d-spaced-str", []value.Value{value.Str("%d"), value.Str(" 42 ")}, "42"},
		{"d-floatstr", []value.Value{value.Str("%d"), value.Str("3.0")}, "3"},
		{"d-exact-float", []value.Value{value.Str("%d"), value.Float(42.0)}, "42"},
		{"x-exact-float", []value.Value{value.Str("%x"), value.Float(255.0)}, "ff"},
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"d-badstr", []value.Value{value.Str("%d"), value.Str("42abc")},
			"bad argument #2 to 'string.format' (number expected, got string)"},
		{"d-float-frac", []value.Value{value.Str("%d"), value.Float(42.5)},
			"bad argument #2 to 'string.format' (number has no integer representation)"},
		{"u-uint64-str", []value.Value{value.Str("%u"), value.Str("18446744073709551615")},
			"bad argument #2 to 'string.format' (number has no integer representation)"},
		{"d-bool", []value.Value{value.Str("%d"), value.Bool(true)},
			"bad argument #2 to 'string.format' (number expected, got boolean)"},
		{"d-nil", []value.Value{value.Str("%d"), value.Nil()},
			"bad argument #2 to 'string.format' (number expected, got nil)"},
	})
}

// TestFormatPrecisionZeroInteger pins the C99 7.19.6.1 rule for the integer
// conversions (d i o u x X) with an explicit precision: a zero value
// contributes NO digits when the precision is zero ("%.0d" of 0 -> ""),
// while the sign (+/space) and the field width still apply. Non-zero values
// and positive precisions are unaffected. Golden: official Lua 5.4.9
// string.format (glibc snprintf), probed 2026-12-19 — %.0d/%.0i/%.0u/%.0o/
// %.0x/%.0X of 0 -> "", %.u 0 -> "", %+.0d 0 -> "+", % .0d 0 -> " ",
// %5.0d 0 / %-5.0d 0 / %05.0u 0 -> five spaces, %.0d 5 -> "5", %.5d 0 ->
// "00000". strings.lua:350 asserts the bare case (string.format("%.u", 0)
// == ""); CONF-001 triage.
func TestFormatPrecisionZeroInteger(t *testing.T) {
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"d-zero", []value.Value{value.Str("%.0d"), value.Int(0)}, ""},
		{"i-zero", []value.Value{value.Str("%.0i"), value.Int(0)}, ""},
		{"u-zero", []value.Value{value.Str("%.0u"), value.Int(0)}, ""},
		{"o-zero", []value.Value{value.Str("%.0o"), value.Int(0)}, ""},
		{"x-zero", []value.Value{value.Str("%.0x"), value.Int(0)}, ""},
		{"X-zero", []value.Value{value.Str("%.0X"), value.Int(0)}, ""},
		// '.' with no digits is precision 0 (C99/glibc; parseSpec).
		{"dot-u-zero", []value.Value{value.Str("%.u"), value.Int(0)}, ""},
		// sign still applies to the empty digit run
		{"plus-d-zero", []value.Value{value.Str("%+.0d"), value.Int(0)}, "+"},
		{"space-d-zero", []value.Value{value.Str("% .0d"), value.Int(0)}, " "},
		// width pads the empty body ('0' flag ignored under a precision)
		{"w5-d-zero", []value.Value{value.Str("%5.0d"), value.Int(0)}, "     "},
		{"w5-left-d-zero", []value.Value{value.Str("%-5.0d"), value.Int(0)}, "     "},
		{"zeroflag-u-zero", []value.Value{value.Str("%05.0u"), value.Int(0)}, "     "},
		// unaffected: non-zero value, positive precision, no precision
		{"d-nonzero", []value.Value{value.Str("%.0d"), value.Int(5)}, "5"},
		{"u-nonzero", []value.Value{value.Str("%.0u"), value.Int(5)}, "5"},
		{"d-neg-nonzero", []value.Value{value.Str("%.0d"), value.Int(-5)}, "-5"},
		{"prec5-d-zero", []value.Value{value.Str("%.5d"), value.Int(0)}, "00000"},
		{"prec3-hash-x-zero", []value.Value{value.Str("%#.3x"), value.Int(0)}, "000"},
		{"d-no-prec", []value.Value{value.Str("%d"), value.Int(0)}, "0"},
		{"u-no-prec", []value.Value{value.Str("%u"), value.Int(0)}, "0"},
	})
}

// TestFormatAltFlagFloat pins the '#' (alternative-form) flag for the float
// conversions f/e/E: it forces the decimal point even when no fractional
// digit follows (C99 7.19.6.1; glibc). A positive precision already carries
// the point, so '#' only changes the precision-0 rendering; g/G keep their
// own '#' meaning (retain trailing zeros) via renderG. Golden: official Lua
// 5.4.9 string.format, probed 2026-12-19 — %#.0f 100 -> "100.", %#.0e 100 ->
// "1.e+02", %#.0E 100 -> "1.E+02", %#14.0f 100 -> 10 spaces + "100.",
// %#014.0f 100 -> "0000000000100.", %+#014.0f 100 -> "+000000000100.".
// strings.lua:351 asserts the last; CONF-001 triage.
func TestFormatAltFlagFloat(t *testing.T) {
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"f-zero-prec", []value.Value{value.Str("%#.0f"), value.Int(100)}, "100."},
		{"e-zero-prec", []value.Value{value.Str("%#.0e"), value.Int(100)}, "1.e+02"},
		{"E-zero-prec", []value.Value{value.Str("%#.0E"), value.Int(100)}, "1.E+02"},
		{"f-zero-val", []value.Value{value.Str("%#.0f"), value.Int(0)}, "0."},
		{"e-zero-val", []value.Value{value.Str("%#.0e"), value.Int(0)}, "0.e+00"},
		{"f-neg", []value.Value{value.Str("%#.0f"), value.Int(-100)}, "-100."},
		{"f-left", []value.Value{value.Str("%#-.0f"), value.Int(100)}, "100."},
		// width + zero-pad operate on the point-forced body
		{"f-w14", []value.Value{value.Str("%#14.0f"), value.Int(100)}, "          100."},
		{"f-w14-zero", []value.Value{value.Str("%#014.0f"), value.Int(100)}, "0000000000100."},
		{"f-w14-plus", []value.Value{value.Str("%+#014.0f"), value.Int(100)}, "+000000000100."},
		// positive precision already carries the point -> '#' is a no-op
		{"f-prec2", []value.Value{value.Str("%#.2f"), value.Float(1.5)}, "1.50"},
		{"f-default", []value.Value{value.Str("%#f"), value.Int(100)}, "100.000000"},
		{"e-prec2", []value.Value{value.Str("%#.2e"), value.Int(100)}, "1.00e+02"},
		// control: no '#' -> no forced point
		{"f-no-alt", []value.Value{value.Str("%.0f"), value.Int(100)}, "100"},
		{"e-no-alt", []value.Value{value.Str("%.0e"), value.Int(100)}, "1e+02"},
	})
}

// ---- pfmt10 section B: the c conversion ----

func TestFormatProbeChars(t *testing.T) {
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"c-65", []value.Value{value.Str("%c"), value.Int(65)}, "A"},
		{"c-65-float", []value.Value{value.Str("%c"), value.Float(65.0)}, "A"},
		{"c-256-nul", []value.Value{value.Str("%c"), value.Int(256)}, "\x00"},
		{"c-neg1-ff", []value.Value{value.Str("%c"), value.Int(-1)}, "\xff"},
		{"c-trunc", []value.Value{value.Str("%c"), value.Int(0x4141414141)}, "A"},
		{"c-w5", []value.Value{value.Str("%5c"), value.Int(65)}, "    A"},
		{"c-minus5", []value.Value{value.Str("%-5c"), value.Int(66)}, "B    "},
		{"c-0-nul", []value.Value{value.Str("%c"), value.Int(0)}, "\x00"},
		{"c-127-del", []value.Value{value.Str("%c"), value.Int(127)}, "\x7f"},
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"c-frac-float", []value.Value{value.Str("%c"), value.Float(65.5)},
			"bad argument #2 to 'string.format' (number has no integer representation)"},
		{"c-str", []value.Value{value.Str("%c"), value.Str("A")},
			"bad argument #2 to 'string.format' (number expected, got string)"},
		{"c-1e19", []value.Value{value.Str("%c"), value.Float(1e19)},
			"bad argument #2 to 'string.format' (number has no integer representation)"},
		{"c-zero5", []value.Value{value.Str("%05c"), value.Int(65)},
			"invalid conversion specification: '%05c'"},
		{"c-w5p2", []value.Value{value.Str("%5.2c"), value.Int(65)},
			"invalid conversion specification: '%5.2c'"},
	})
}

// ---- pfmt10 section C + pa2: the a/A conversions (glibc %a via the
// luaconf.h lua_number2strx macro — verified in luaconf.h:628 and probed:
// the official binary's %5.2a/%+.0a outputs match glibc's printf exactly) ----

func TestFormatProbeHexFloat(t *testing.T) {
	mi, dblmax := int64(math.MinInt64), math.MaxFloat64
	inf, ninf := math.Inf(1), math.Inf(-1)
	nanSB := math.Copysign(math.NaN(), -1) // deterministic signbit NaN (0/0 on
	// amd64; the official probes used 0/0, which carries the sign bit here)
	negzero := math.Copysign(0, -1)
	sub := math.Ldexp(0.75, -1022) // subnormal: frac nibbles C000000000000
	// Host printf NaN convention (platform.NaNPrintfHasSign): macOS strips
	// the NaN sign handling entirely (C probe 2026-12-20: "%+f"(±nan) ->
	// "nan"), so the tokens collapse and the width-10 padding shifts by one.
	negNaN, negNAN := "-nan", "-NAN"
	w10NAN := "      -NAN"
	if !platform.NaNPrintfHasSign {
		negNaN, negNAN, w10NAN = "nan", "NAN", "       NAN"
	}
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"a-1.5", []value.Value{value.Str("%a"), value.Float(1.5)}, "0x1.8p+0"},
		{"a-3.14", []value.Value{value.Str("%a"), value.Float(3.14)}, "0x1.91eb851eb851fp+1"},
		{"a-2.5", []value.Value{value.Str("%a"), value.Float(2.5)}, "0x1.4p+1"},
		{"a-0.5", []value.Value{value.Str("%a"), value.Float(0.5)}, "0x1p-1"},
		{"a-0", []value.Value{value.Str("%a"), value.Float(0.0)}, "0x0p+0"},
		{"a-negzero", []value.Value{value.Str("%a"), value.Float(negzero)}, "-0x0p+0"},
		{"a-inf", []value.Value{value.Str("%a"), value.Float(inf)}, "inf"},
		{"a-ninf", []value.Value{value.Str("%a"), value.Float(ninf)}, "-inf"},
		{"a-nan", []value.Value{value.Str("%a"), value.Float(nanSB)}, negNaN},
		{"A-1", []value.Value{value.Str("%A"), value.Float(1.0)}, "0X1P+0"},
		{"A-neg2.5", []value.Value{value.Str("%A"), value.Float(-2.5)}, "-0X1.4P+1"},
		{"A-inf", []value.Value{value.Str("%A"), value.Float(inf)}, "INF"},
		{"A-nan", []value.Value{value.Str("%A"), value.Float(nanSB)}, negNAN},
		{"a-0.1", []value.Value{value.Str("%a"), value.Float(0.1)}, "0x1.999999999999ap-4"},
		{"a-1.0625", []value.Value{value.Str("%a"), value.Float(1.0625)}, "0x1.1p+0"},
		{"a-2.99", []value.Value{value.Str("%a"), value.Float(2.99)}, "0x1.7eb851eb851ecp+1"},
		{"a-1e300", []value.Value{value.Str("%a"), value.Float(1e300)}, "0x1.7e43c8800759cp+996"},
		{"a-maxint", []value.Value{value.Str("%a"), value.Int(math.MaxInt64)}, "0x1p+63"},
		{"a-minint", []value.Value{value.Str("%a"), value.Int(mi)}, "-0x1p+63"},
		{"p0a-1.5", []value.Value{value.Str("%.0a"), value.Float(1.5)}, "0x2p+0"},
		{"p0a-2.5", []value.Value{value.Str("%.0a"), value.Float(2.5)}, "0x1p+1"},
		{"p0a-3.5", []value.Value{value.Str("%.0a"), value.Float(3.5)}, "0x2p+1"},
		{"p0a-0.5", []value.Value{value.Str("%.0a"), value.Float(0.5)}, "0x1p-1"},
		{"p0a-7.5", []value.Value{value.Str("%.0a"), value.Float(7.5)}, "0x2p+2"},
		{"p0a-8.5", []value.Value{value.Str("%.0a"), value.Float(8.5)}, "0x1p+3"},
		{"p0a-1.99", []value.Value{value.Str("%.0a"), value.Float(1.99)}, "0x2p+0"},
		{"p0a-2.99", []value.Value{value.Str("%.0a"), value.Float(2.99)}, "0x1p+1"},
		{"p0a-dblmax", []value.Value{value.Str("%.0a"), value.Float(dblmax)}, "0x2p+1023"},
		{"p0a-smallest", []value.Value{value.Str("%.0a"), value.Float(math.SmallestNonzeroFloat64)}, "0x0p-1022"},
		{"p0a-sub-carry", []value.Value{value.Str("%.0a"), value.Float(sub)}, "0x1p-1022"},
		{"p0a-neg1.5", []value.Value{value.Str("%.0a"), value.Float(-1.5)}, "-0x2p+0"},
		{"p1a-2.99", []value.Value{value.Str("%.1a"), value.Float(2.99)}, "0x1.8p+1"},
		{"p1a-1.99", []value.Value{value.Str("%.1a"), value.Float(1.99)}, "0x2.0p+0"},
		{"p1a-neg1.9375", []value.Value{value.Str("%.1a"), value.Float(-1.9375)}, "-0x1.fp+0"},
		{"p2a-1.5", []value.Value{value.Str("%.2a"), value.Float(1.5)}, "0x1.80p+0"},
		{"p3a-1.5", []value.Value{value.Str("%.3a"), value.Float(1.5)}, "0x1.800p+0"},
		{"p14a-1.5", []value.Value{value.Str("%.14a"), value.Float(1.5)}, "0x1.80000000000000p+0"},
		{"p20a-1.5", []value.Value{value.Str("%.20a"), value.Float(1.5)}, "0x1.80000000000000000000p+0"},
		{"w5p2a", []value.Value{value.Str("%5.2a"), value.Float(1.5)}, "0x1.80p+0"},
		{"w10p3a", []value.Value{value.Str("%10.3a"), value.Float(1.5)}, "0x1.800p+0"},
		{"zero20a", []value.Value{value.Str("%020a"), value.Float(1.5)}, "0x0000000000001.8p+0"},
		{"zero20p4a", []value.Value{value.Str("%020.4a"), value.Float(1.5)}, "0x0000000001.8000p+0"},
		{"plus-p0a", []value.Value{value.Str("%+.0a"), value.Float(1.5)}, "+0x2p+0"},
		{"plus-dot-a", []value.Value{value.Str("%+.a"), value.Float(1.5)}, "+0x2p+0"},
		{"space-a", []value.Value{value.Str("% a"), value.Float(1.5)}, " 0x1.8p+0"},
		{"plus-a-inf", []value.Value{value.Str("%+a"), value.Float(inf)}, "+inf"},
		{"plus-A-inf", []value.Value{value.Str("%+A"), value.Float(inf)}, "+INF"},
		{"space-a-inf", []value.Value{value.Str("% a"), value.Float(inf)}, " inf"},
		{"plus-a-nan", []value.Value{value.Str("%+a"), value.Float(nanSB)}, negNaN},
		{"w10a-inf", []value.Value{value.Str("%10a"), value.Float(inf)}, "       inf"},
		{"zero10a-inf", []value.Value{value.Str("%010a"), value.Float(inf)}, "       inf"},
		{"minus10a-inf", []value.Value{value.Str("%-10a"), value.Float(inf)}, "inf       "},
		{"w10p2a-inf", []value.Value{value.Str("%10.2a"), value.Float(inf)}, "       inf"},
		{"zero10A-nan", []value.Value{value.Str("%010A"), value.Float(nanSB)}, w10NAN},
		{"hash-a", []value.Value{value.Str("%#a"), value.Float(1.5)}, "0x1.8p+0"},
		{"hash-p5a", []value.Value{value.Str("%#.5a"), value.Float(1.5)}, "0x1.80000p+0"},
		{"a-str2", []value.Value{value.Str("%a"), value.Str("2")}, "0x1p+1"},
		{"p1a-str2.5", []value.Value{value.Str("%.1a"), value.Str("2.5")}, "0x1.4p+1"},
		{"w5p2a-negzero", []value.Value{value.Str("%5.2a"), value.Float(negzero)}, "-0x0.00p+0"},
		{"zero5p2a", []value.Value{value.Str("%05.2a"), value.Float(1.5)}, "0x1.80p+0"},
		{"plus-a-zero", []value.Value{value.Str("%+a"), value.Float(0.0)}, "+0x0p+0"},
		{"space-a-negzero", []value.Value{value.Str("% a"), value.Float(negzero)}, "-0x0p+0"},
		{"minus10p3a", []value.Value{value.Str("%-10.3a"), value.Float(1.5)}, "0x1.800p+0"},
		{"A-0.1", []value.Value{value.Str("%A"), value.Float(0.1)}, "0X1.999999999999AP-4"},
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"a-badstr", []value.Value{value.Str("%a"), value.Str("abc")},
			"bad argument #2 to 'string.format' (number expected, got string)"},
	})
}

// ---- pfmt10 section D: f/e/E/g/G ----

func TestFormatProbeFloats(t *testing.T) {
	inf, ninf := math.Inf(1), math.Inf(-1)
	nanSB := math.Copysign(math.NaN(), -1)
	negzero := math.Copysign(0, -1)
	// Host printf NaN convention (platform.NaNPrintfHasSign): macOS strips
	// the NaN sign handling entirely (C probe 2026-12-20: "%+f"(±nan) ->
	// "nan"), so the tokens collapse and the width-10 padding shifts by one.
	negNaN, negNAN := "-nan", "-NAN"
	w10NaN := "      -nan"
	if !platform.NaNPrintfHasSign {
		negNaN, negNAN, w10NaN = "nan", "NAN", "       nan"
	}
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"f-3.14159", []value.Value{value.Str("%f"), value.Float(3.14159)}, "3.141590"},
		{"w10p3f", []value.Value{value.Str("%10.3f"), value.Float(3.14159)}, "     3.142"},
		{"minus10p3f", []value.Value{value.Str("%-10.3f"), value.Float(3.14159)}, "3.142     "},
		{"zero10p2f", []value.Value{value.Str("%010.2f"), value.Float(3.14159)}, "0000003.14"},
		{"p2f-0.125", []value.Value{value.Str("%.2f"), value.Float(0.125)}, "0.12"},
		{"p2f-0.135", []value.Value{value.Str("%.2f"), value.Float(0.135)}, "0.14"},
		{"p0f-neg0.5", []value.Value{value.Str("%.0f"), value.Float(-0.5)}, "-0"},
		{"p0f-2.5", []value.Value{value.Str("%.0f"), value.Float(2.5)}, "2"},
		{"p0f-3.5", []value.Value{value.Str("%.0f"), value.Float(3.5)}, "4"},
		{"p0f-0.5", []value.Value{value.Str("%.0f"), value.Float(0.5)}, "0"},
		{"p0f-1.5", []value.Value{value.Str("%.0f"), value.Float(1.5)}, "2"},
		{"plus-p4g", []value.Value{value.Str("%+.4g"), value.Float(3.14159)}, "+3.142"},
		{"space-p4g", []value.Value{value.Str("% .4g"), value.Float(3.14159)}, " 3.142"},
		{"e-3.14", []value.Value{value.Str("%e"), value.Float(3.14)}, "3.140000e+00"},
		{"E-0.0001", []value.Value{value.Str("%E"), value.Float(0.0001)}, "1.000000E-04"},
		{"p0e-1", []value.Value{value.Str("%.0e"), value.Float(1.0)}, "1e+00"},
		{"e-1e20", []value.Value{value.Str("%e"), value.Float(1e20)}, "1.000000e+20"},
		{"e-smallest", []value.Value{value.Str("%e"), value.Float(math.SmallestNonzeroFloat64)}, "4.940656e-324"},
		{"e-999999.5", []value.Value{value.Str("%e"), value.Float(999999.5)}, "9.999995e+05"},
		{"g-999999.5", []value.Value{value.Str("%g"), value.Float(999999.5)}, "1e+06"},
		{"g-0.0001", []value.Value{value.Str("%g"), value.Float(0.0001)}, "0.0001"},
		{"g-1e-5", []value.Value{value.Str("%g"), value.Float(1e-5)}, "1e-05"},
		{"g-1e20", []value.Value{value.Str("%g"), value.Float(1e20)}, "1e+20"},
		{"g-0.1", []value.Value{value.Str("%g"), value.Float(0.1)}, "0.1"},
		{"p3g-1234.5678", []value.Value{value.Str("%.3g"), value.Float(1234.5678)}, "1.23e+03"},
		{"hash-g-2", []value.Value{value.Str("%#g"), value.Float(2.0)}, "2.00000"},
		{"hash-g-999999.5", []value.Value{value.Str("%#g"), value.Float(999999.5)}, "1.e+06"},
		{"hash-p0g", []value.Value{value.Str("%#.0g"), value.Float(1234.5678)}, "1.e+03"},
		{"hash-p4g", []value.Value{value.Str("%#.4g"), value.Float(1234.5678)}, "1235."},
		{"p15g-1e-10", []value.Value{value.Str("%.15g"), value.Float(1e-10)}, "1e-10"},
		{"g-1e-10", []value.Value{value.Str("%g"), value.Float(1e-10)}, "1e-10"},
		{"p17g-0.1", []value.Value{value.Str("%.17g"), value.Float(0.1)}, "0.10000000000000001"},
		{"p15g-third", []value.Value{value.Str("%.15g"), value.Float(1.0 / 3.0)}, "0.333333333333333"},
		{"G-3.14", []value.Value{value.Str("%G"), value.Float(3.14)}, "3.14"},
		{"G-inf", []value.Value{value.Str("%G"), value.Float(inf)}, "INF"},
		{"G-nan", []value.Value{value.Str("%G"), value.Float(nanSB)}, negNAN},
		{"g-1.5", []value.Value{value.Str("%g"), value.Float(1.5)}, "1.5"},
		{"p1g-1.5", []value.Value{value.Str("%.1g"), value.Float(1.5)}, "2"},
		{"p1g-2.5", []value.Value{value.Str("%.1g"), value.Float(2.5)}, "2"},
		{"p2g-0.00015", []value.Value{value.Str("%.2g"), value.Float(0.00015)}, "0.00015"},
		{"g-negzero", []value.Value{value.Str("%g"), value.Float(negzero)}, "-0"},
		{"p0g-0.5", []value.Value{value.Str("%.0g"), value.Float(0.5)}, "0.5"},
		{"g-1234567890", []value.Value{value.Str("%g"), value.Float(1234567890.0)}, "1.23457e+09"},
		{"p10g-1234567890", []value.Value{value.Str("%.10g"), value.Float(1234567890.0)}, "1234567890"},
		{"g-0.001", []value.Value{value.Str("%g"), value.Float(0.001)}, "0.001"},
		{"p4g-0.0001", []value.Value{value.Str("%.4g"), value.Float(0.0001)}, "0.0001"},
		{"f-inf", []value.Value{value.Str("%f"), value.Float(inf)}, "inf"},
		{"f-ninf", []value.Value{value.Str("%f"), value.Float(ninf)}, "-inf"},
		{"f-nan", []value.Value{value.Str("%f"), value.Float(nanSB)}, negNaN},
		{"E-inf", []value.Value{value.Str("%E"), value.Float(inf)}, "INF"},
		{"E-nan", []value.Value{value.Str("%E"), value.Float(nanSB)}, negNAN},
		{"plus-f-inf", []value.Value{value.Str("%+f"), value.Float(inf)}, "+inf"},
		{"plus-f-nan", []value.Value{value.Str("%+f"), value.Float(nanSB)}, negNaN},
		{"space-f-inf", []value.Value{value.Str("% f"), value.Float(inf)}, " inf"},
		{"zero10f-inf", []value.Value{value.Str("%010f"), value.Float(inf)}, "       inf"},
		{"w10p2f-inf", []value.Value{value.Str("%10.2f"), value.Float(inf)}, "       inf"},
		{"zero10g-nan", []value.Value{value.Str("%010g"), value.Float(nanSB)}, w10NaN},
		{"plus-E-inf", []value.Value{value.Str("%+E"), value.Float(inf)}, "+INF"},
		{"plus-G-nan", []value.Value{value.Str("%+G"), value.Float(nanSB)}, negNAN},
		{"space-f-ninf", []value.Value{value.Str("% f"), value.Float(ninf)}, "-inf"},
		{"w10p2g-inf", []value.Value{value.Str("%10.2g"), value.Float(inf)}, "       inf"},
		{"f-str1e2", []value.Value{value.Str("%f"), value.Str("1e2")}, "100.000000"},
		{"e-str3.5", []value.Value{value.Str("%e"), value.Str("3.5")}, "3.500000e+00"},
		{"g-dblmax", []value.Value{value.Str("%g"), value.Float(math.MaxFloat64)}, "1.79769e+308"},
		{"p0f-negzero", []value.Value{value.Str("%.0f"), value.Float(negzero)}, "-0"},
		{"f-negzero", []value.Value{value.Str("%f"), value.Float(negzero)}, "-0.000000"},
	})
}

// ---- pfmt10 section E + pfmt11: the q conversion ----

func TestFormatProbeQuoted(t *testing.T) {
	inf, ninf := math.Inf(1), math.Inf(-1)
	nanSB := math.Copysign(math.NaN(), -1)
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"q-t02-string", []value.Value{
			value.Str("%q"), value.Str("he\"llo\nwArld\x00end"),
		}, "\"he\\\"llo\\\nwArld\\0end\""},
		{"q-3.0", []value.Value{value.Str("%q"), value.Float(3.0)}, "0x1.8p+1"},
		{"q-negzero", []value.Value{value.Str("%q"), value.Float(math.Copysign(0, -1))}, "-0x0p+0"},
		{"q-inf", []value.Value{value.Str("%q"), value.Float(inf)}, "1e9999"},
		{"q-ninf", []value.Value{value.Str("%q"), value.Float(ninf)}, "-1e9999"},
		{"q-nan", []value.Value{value.Str("%q"), value.Float(nanSB)}, "(0/0)"},
		{"q-neg2pi-float", []value.Value{
			value.Str("%q"), value.Float(math.Ldexp(-1, 63)),
		}, "-0x1p+63"},
		{"q-42", []value.Value{value.Str("%q"), value.Int(42)}, "42"},
		{"q-neg5", []value.Value{value.Str("%q"), value.Int(-5)}, "-5"},
		{"q-minint", []value.Value{value.Str("%q"), value.Int(math.MinInt64)}, "0x8000000000000000"},
		{"q-maxint", []value.Value{value.Str("%q"), value.Int(math.MaxInt64)}, "9223372036854775807"},
		{"q-nil", []value.Value{value.Str("%q"), value.Nil()}, "nil"},
		{"q-true", []value.Value{value.Str("%q"), value.Bool(true)}, "true"},
		{"q-false", []value.Value{value.Str("%q"), value.Bool(false)}, "false"},
		{"q-1.5", []value.Value{value.Str("%q"), value.Float(1.5)}, "0x1.8p+0"},
		{"q-2.5", []value.Value{value.Str("%q"), value.Float(2.5)}, "0x1.4p+1"},
		{"q-100", []value.Value{value.Str("%q"), value.Float(100.0)}, "0x1.9p+6"},
		{"q-1e50", []value.Value{value.Str("%q"), value.Float(1e50)}, "0x1.11b0ec57e649ap+166"},
		{"q-neg1.5", []value.Value{value.Str("%q"), value.Float(-1.5)}, "-0x1.8p+0"},
		{"q-0.1", []value.Value{value.Str("%q"), value.Float(0.1)}, "0x1.999999999999ap-4"},
		{"q-empty", []value.Value{value.Str("%q"), value.Str("")}, `""`},
		{"q-abc", []value.Value{value.Str("%q"), value.Str("abc")}, `"abc"`},
		{"q-lf", []value.Value{value.Str("%q"), value.Str("\n")}, "\"\\\n\""},
		{"q-bell", []value.Value{value.Str("%q"), value.Str("\a")}, `"\7"`},
		{"q-del", []value.Value{value.Str("%q"), value.Str("\x7f")}, `"\127"`},
		{"q-0x80", []value.Value{value.Str("%q"), value.Str("\x80")}, "\"\x80\""},
		{"q-ctrl-ctrl", []value.Value{value.Str("%q"), value.Str("\x01\x05")}, `"\1\5"`},
		{"q-ctrl-alpha", []value.Value{value.Str("%q"), value.Str("\x01a")}, `"\1a"`},
		{"q-tab", []value.Value{value.Str("%q"), value.Str("a\tb")}, `"a\9b"`},
		{"q-backslash", []value.Value{value.Str("%q"), value.Str("a\\b")}, `"a\\b"`},
		{"q-quote", []value.Value{value.Str("%q"), value.Str("a\"b")}, `"a\"b"`},
		{"q-nul-mid", []value.Value{value.Str("%q"), value.Str("a\x00b")}, `"a\0b"`},
		{"q-1f-20", []value.Value{value.Str("%q"), value.Str("\x1f\x20")}, `"\31 "`},
		{"q-ctrl-digit", []value.Value{value.Str("%q"), value.Str("\x015")}, `"\0015"`},
		{"q-1f-digit", []value.Value{value.Str("%q"), value.Str("\x1f0")}, `"\0310"`},
		{"q-del-digit", []value.Value{value.Str("%q"), value.Str("\x7f5")}, `"\1275"`},
		{"q-bell-digit", []value.Value{value.Str("%q"), value.Str("\a9")}, `"\0079"`},
		{"q-cr", []value.Value{value.Str("%q"), value.Str("\r")}, `"\13"`},
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"q-table", []value.Value{value.Str("%q"), mkTableStr(t)},
			"bad argument #2 to 'string.format' (value has no literal form)"},
		{"q-function", []value.Value{value.Str("%q"), fnReturning()},
			"bad argument #2 to 'string.format' (value has no literal form)"},
		{"q-tostring-table", []value.Value{
			value.Str("%q"),
			mkTableMT(t, value.Str("__tostring"), fnReturning(value.Str("X"))),
		}, "bad argument #2 to 'string.format' (value has no literal form)"},
		{"q-w5", []value.Value{value.Str("%5q"), value.Int(1)},
			"specifier '%q' cannot have modifiers"},
		{"q-minus", []value.Value{value.Str("%-q"), value.Int(1)},
			"specifier '%q' cannot have modifiers"},
		{"q-p2", []value.Value{value.Str("%.2q"), value.Int(1)},
			"specifier '%q' cannot have modifiers"},
	})
}

// ---- pfmt10 section F + pfmt11: the s conversion and luaL_tolstring ----

func TestFormatProbeStrings(t *testing.T) {
	x150 := strings.Repeat("x", 150)
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"s-abc", []value.Value{value.Str("%s"), value.Str("abc")}, "abc"},
		{"s-42", []value.Value{value.Str("%s"), value.Int(42)}, "42"},
		{"s-3.14", []value.Value{value.Str("%s"), value.Float(3.14)}, "3.14"},
		{"s-nil", []value.Value{value.Str("%s"), value.Nil()}, "nil"},
		{"s-true", []value.Value{value.Str("%s"), value.Bool(true)}, "true"},
		{"s-w10p3", []value.Value{
			value.Str("%10.3s"), value.Str("abcdefgh"),
		}, "       abc"},
		{"s-minus10p3", []value.Value{
			value.Str("%-10.3s"), value.Str("abcdefgh"),
		}, "abc       "},
		{"s-p2", []value.Value{value.Str("%.2s"), value.Str("abcdefgh")}, "ab"},
		{"s-p3-num", []value.Value{value.Str("%.3s"), value.Int(12345)}, "123"},
		{"s-w5-num", []value.Value{value.Str("%5s"), value.Int(42)}, "   42"},
		{"s-minus5-num", []value.Value{value.Str("%-5s"), value.Int(42)}, "42   "},
		{"s-p5-short", []value.Value{value.Str("%.5s"), value.Str("ab")}, "ab"},
		{"s-x150-bare", []value.Value{value.Str("%s"), value.Str(x150)}, x150},
		{"s-x150-w99-guard", []value.Value{value.Str("%99s"), value.Str(x150)}, x150},
		{"s-x150-w99p2", []value.Value{
			value.Str("%99.2s"), value.Str(x150),
		}, strings.Repeat(" ", 97) + "xx"},
		{"s-nul-bare", []value.Value{
			value.Str("%s"), value.Str("a\x00b"),
		}, "a\x00b"},
		{"s-lf", []value.Value{value.Str("%s"), value.Str("\n")}, "\n"},
		{"s-tostring-string", []value.Value{
			value.Str("%s"),
			mkTableMT(t, value.Str("__tostring"), fnReturning(value.Str("X"))),
		}, "X"},
		{"s-tostring-number", []value.Value{
			value.Str("%s"),
			mkTableMT(t, value.Str("__tostring"), fnReturning(value.Int(5))),
		}, "5"},
	})
	// The pointer shapes (table: 0x... / __name override) are address-
	// dependent; pin the shape, not the value (probed pfmt11: "foo: " for
	// the metatable __name, "table: " for a non-string __name).
	t.Run("s-table-shape", func(t *testing.T) {
		got := callStr(t, FormatNative, value.Str("%s"), mkTableStr(t))
		if !strings.HasPrefix(got, "table: 0x") {
			t.Errorf("%%s of table = %q, want prefix %q", got, "table: 0x")
		}
	})
	t.Run("s-nametable-shape", func(t *testing.T) {
		got := callStr(t, FormatNative, value.Str("%s"),
			mkTableMT(t, value.Str("__name"), value.Str("foo")))
		if !strings.HasPrefix(got, "foo: 0x") {
			t.Errorf("%%s of __name table = %q, want prefix %q", got, "foo: 0x")
		}
	})
	t.Run("s-numname-shape", func(t *testing.T) {
		got := callStr(t, FormatNative, value.Str("%s"),
			mkTableMT(t, value.Str("__name"), value.Int(5)))
		if !strings.HasPrefix(got, "table: 0x") {
			t.Errorf("%%s of numeric-__name table = %q, want prefix %q", got, "table: 0x")
		}
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"s-w200", []value.Value{value.Str("%200s"), value.Str("x")},
			"invalid conversion specification: '%200s'"},
		{"s-p3-zeros", []value.Value{value.Str("%.3s"), value.Str("a\x00b")},
			"bad argument #2 to 'string.format' (string contains zeros)"},
		{"s-w5p5-zeros", []value.Value{value.Str("%5.5s"), value.Str("a\x00b")},
			"bad argument #2 to 'string.format' (string contains zeros)"},
		{"s-zero5", []value.Value{value.Str("%05s"), value.Str("x")},
			"invalid conversion specification: '%05s'"},
		{"s-plus", []value.Value{value.Str("%+s"), value.Str("x")},
			"invalid conversion specification: '%+s'"},
		{"s-minus-plus", []value.Value{value.Str("%-+s"), value.Str("x")},
			"invalid conversion specification: '%-+s'"},
		{"s-tostring-bool", []value.Value{
			value.Str("%s"),
			mkTableMT(t, value.Str("__tostring"), fnReturning(value.Bool(true))),
		}, "'__tostring' must return a string"},
		{"s-tostring-nothing", []value.Value{
			value.Str("%s"),
			mkTableMT(t, value.Str("__tostring"), fnReturning()),
		}, "'__tostring' must return a string"},
		{"s-tostring-table", []value.Value{
			value.Str("%s"),
			mkTableMT(t, value.Str("__tostring"), fnReturning(mkTableStr(t))),
		}, "'__tostring' must return a string"},
	})
}

// ---- pfmt10 section G: the p conversion (lua_topointer, lapi.c:475-488) ----

func TestFormatProbePointer(t *testing.T) {
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"p-nil", []value.Value{value.Str("%p"), value.Nil()}, "(null)"},
		{"p-42", []value.Value{value.Str("%p"), value.Int(42)}, "(null)"},
		{"p-true", []value.Value{value.Str("%p"), value.Bool(true)}, "(null)"},
		{"p-w10-nil", []value.Value{value.Str("%10p"), value.Nil()}, "    (null)"},
	})
	// Collectables all take the pointer arm (probed: %p "s" -> "0x...",
	// %p {} / %p print / %p io likewise); the address is not diffable.
	for _, c := range []struct {
		name string
		v    value.Value
	}{
		{"p-string", value.Str("s")},
		{"p-table", mkTableStr(t)},
		{"p-function", fnReturning()},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := callStr(t, FormatNative, value.Str("%p"), c.v)
			if !strings.HasPrefix(got, "0x") || len(got) < 8 {
				t.Errorf("%%p = %q, want a 0x-prefixed pointer", got)
			}
		})
	}
}

// ---- pfmt10 section H: format-string parsing and the error vocabulary ----

func TestFormatProbeParseErrors(t *testing.T) {
	pinValues(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"p-nil-result", []value.Value{value.Str("%p"), value.Nil()}, "(null)"},
	})
	pinErrors(t, []struct {
		name string
		args []value.Value
		want string
	}{
		{"bare-percent-noval", []value.Value{value.Str("%")},
			"bad argument #2 to 'string.format' (no value)"},
		{"z", []value.Value{value.Str("%z"), value.Int(1)},
			"invalid conversion '%z' to 'format'"},
		{"ld", []value.Value{value.Str("%ld"), value.Int(5)},
			"invalid conversion '%l' to 'format'"},
		{"l-alone", []value.Value{value.Str("%l"), value.Int(5)},
			"invalid conversion '%l' to 'format'"},
		{"trailing-space", []value.Value{value.Str("% "), value.Int(1)},
			"invalid conversion '% ' to 'format'"},
		{"qd-noval3", []value.Value{value.Str("%q%d"), value.Int(1)},
			"bad argument #3 to 'string.format' (no value)"},
		{"too-long-25", []value.Value{
			value.Str("%" + strings.Repeat("1", 25) + "d"), value.Int(1),
		}, "invalid format (too long)"},
		{"too-long-zero21", []value.Value{
			value.Str("%" + strings.Repeat("0", 21) + "d"), value.Int(1),
		}, "invalid format (too long)"},
		{"spec-20-digits", []value.Value{
			value.Str("%" + strings.Repeat("1", 20) + "d"), value.Int(1),
		}, "invalid conversion specification: '%11111111111111111111d'"},
		{"q-modifier", []value.Value{value.Str("%5q"), value.Int(1)},
			"specifier '%q' cannot have modifiers"},
		{"n", []value.Value{value.Str("%n"), value.Int(1)},
			"invalid conversion '%n' to 'format'"},
		{"h", []value.Value{value.Str("%h"), value.Int(1)},
			"invalid conversion '%h' to 'format'"},
		{"L", []value.Value{value.Str("%L"), value.Int(1)},
			"invalid conversion '%L' to 'format'"},
		{"F", []value.Value{value.Str("%F"), value.Float(1.0)},
			"invalid conversion '%F' to 'format'"},
		{"trailing-percent-with-arg", []value.Value{value.Str("%"), value.Str("x")},
			"invalid conversion '%' to 'format'"},
	})
}
