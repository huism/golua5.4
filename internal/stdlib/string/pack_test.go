package string

// STD-002 commit D unit tests — string.pack / string.packsize / string.unpack
// (lstrlib.c:1382-1826).
//
// Provenance: every expectation below was captured FIRST from the official
// Lua 5.4.9 reference build — golden battery /tmp/std002/t03.lua (231 lines)
// -> t03h.out (md5 132de330689e5ccae2b5e4ad00655710, 212 lines, pure ASCII,
// 2026-12-16) — then encoded here; the implementation was matched to them,
// never the reverse. "golden N" references are t03h.out lines.
//
// Bare-state shapes: with no caller frame, funcName's package.loaded-scan
// fallback yields "string.pack"/"string.packsize"/"string.unpack" and
// libError stays bare — the golden's pcall-direct shapes (lines 46-47, 91,
// 123, 140-150). The decorated "t03.lua:N: " shapes (closure callers) need a
// real Lua frame and are pinned by the s03 end-to-end run (verbatim capture).
//
// Portability: the golden was captured on linux/amd64. Formats without an
// endianness marker follow the host's native order, so their expectations go
// through nativeHex (platform.NativeLittleEndian — the same probe as the
// official initheader); platform-width options ('l', 'L', 'T') derive their
// expectations from the platform constants; the x86-64 NaN payloads (golden
// 130-131) are amd64-guarded with NaN-ness roundtrips asserted on every host.
// Explicit '<'/'>' markers pin the LE/BE readings the golden's bare forms
// produced on the capture host.

import (
	"math"
	stdruntime "runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/platform"
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// hexStr hex-encodes every byte of s — the golden battery's hex() helper.
func hexStr(s string) string {
	out := make([]byte, 0, len(s)*2)
	for i := 0; i < len(s); i++ {
		out = append(out, hexByte(s[i])...)
	}
	return string(out)
}

// nativeHex picks the expected hex of a format with NO endianness marker: the
// golden was captured little-endian; a big-endian host emits the reversed
// layout (the official's initheader uses the same nativeendian probe,
// lstrlib.c:1408-1411).
func nativeHex(leHex, beHex string) string {
	if platform.NativeLittleEndian {
		return leHex
	}
	return beHex
}

// intStr renders an int64 (itoa overflows on math.MinInt64, which the supp L
// roundtrips — golden 198).
func intStr(i int64) string { return strconv.FormatInt(i, 10) }

// sameVals compares results: strings by content, ints by value, floats by
// IEEE-754 bit pattern (sameResults rejects KindFloat outright; the golden's
// float expectations are bit-exact).
func sameVals(got, want []value.Value) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].Kind() != want[i].Kind() {
			return false
		}
		switch want[i].Kind() {
		case value.KindString:
			if got[i].Str() != want[i].Str() {
				return false
			}
		case value.KindInt:
			if got[i].Int() != want[i].Int() {
				return false
			}
		case value.KindFloat:
			if math.Float64bits(got[i].Float()) != math.Float64bits(want[i].Float()) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// packArgs builds a pack-family argument list (format first).
func packArgs(format string, args ...value.Value) []value.Value {
	out := make([]value.Value, 0, len(args)+1)
	out = append(out, value.Str(format))
	return append(out, args...)
}

// ---- string.pack: hex roundtrips (golden 1-25) ----

func TestPackHexGolden(t *testing.T) {
	cases := []struct {
		format string
		args   []value.Value
		want   string // hex of the packed bytes
	}{
		{"i1", []value.Value{value.Int(-1)}, "ff"},                                 // golden 1
		{"I1", []value.Value{value.Int(255)}, "ff"},                                // golden 2
		{"i2", []value.Value{value.Int(-2)}, "feff"},                               // golden 3
		{"i4", []value.Value{value.Int(-1000)}, nativeHex("18fcffff", "fffffc18")}, // golden 4
		{"<i4", []value.Value{value.Int(-1000)}, "18fcffff"},                       // golden 5
		{">i4", []value.Value{value.Int(-1000)}, "fffffc18"},                       // golden 6
		{"=i4", []value.Value{value.Int(1)}, nativeHex("01000000", "00000001")},    // golden 7
		{"i8", []value.Value{value.Int(-1)}, strings.Repeat("ff", 8)},              // golden 8
		{"i16", []value.Value{value.Int(-1)}, strings.Repeat("ff", 16)},            // golden 9
		{"i12", []value.Value{value.Int(-1)}, strings.Repeat("ff", 12)},            // golden 10
		{"i8i1", []value.Value{value.Int(1), value.Int(2)}, // golden 11
			nativeHex("010000000000000002", "000000000000000102")},
		{"f", []value.Value{value.Float(1.5)}, nativeHex("0000c03f", "c03f0000")},                 // golden 12
		{"d", []value.Value{value.Float(1.5)}, nativeHex("000000000000f83f", "3ff8000000000000")}, // golden 13
		{"n", []value.Value{value.Float(1.5)}, nativeHex("000000000000f83f", "3ff8000000000000")}, // golden 14
		{"c4", []value.Value{value.Str("ab")}, "61620000"},                                        // golden 15
		{"s2", []value.Value{value.Str("hi")}, nativeHex("02006869", "00026869")},                 // golden 16
		{"s", []value.Value{value.Str("hi")}, // golden 17
			nativeHex("02000000000000006869", "00000000000000026869")},
		{"z", []value.Value{value.Str("hi")}, "686900"}, // golden 18
		{"x", nil, "00"}, // golden 19
		{"!2i1", []value.Value{value.Int(1), value.Int(2)}, "01"}, // golden 20
		{"!4i1i4", []value.Value{value.Int(1), value.Int(2)}, // golden 21
			nativeHex("0100000002000000", "0100000000000002")},
		{"!8i1Xi4", []value.Value{value.Int(1), value.Int(2)}, "01000000"}, // golden 22
		{" j", []value.Value{value.Int(5)}, // golden 23
			nativeHex("0500000000000000", "0000000000000005")},
		{"s2", []value.Value{value.Int(42)}, nativeHex("02003432", "00023432")}, // golden 24
	}
	for _, c := range cases {
		got := callStr(t, PackNative, packArgs(c.format, c.args...)...)
		if hexStr(got) != c.want {
			t.Errorf("pack(%q, ...) = %s, want %s", c.format, hexStr(got), c.want)
		}
	}
	// Golden 25: pack("<d",1) .. pack(">d",1) concatenated.
	le := callStr(t, PackNative, value.Str("<d"), value.Int(1))
	be := callStr(t, PackNative, value.Str(">d"), value.Int(1))
	if want := "000000000000f03f3ff0000000000000"; hexStr(le)+hexStr(be) != want {
		t.Errorf("pack(<d,1)..pack(>d,1) = %s, want %s", hexStr(le)+hexStr(be), want)
	}
}

// ---- string.pack: extra arguments are ignored (probe pn2 P5) ----

func TestPackExtraArgsIgnored(t *testing.T) {
	// The official's loop simply stops at the format end; surplus arguments
	// are never read (probe: string.pack("i1", 1, 2) -> "\1").
	got := callStr(t, PackNative, value.Str("i1"), value.Int(1), value.Int(2), value.Int(3))
	if got != "\x01" {
		t.Errorf("pack(\"i1\", 1, 2, 3) = %q, want \"\\1\"", got)
	}
}

// ---- string.packsize (golden 26-27, 53-56, 107, 126, 141-142) ----

func TestPackSizeGolden(t *testing.T) {
	cases := []struct {
		format string
		want   int64
	}{
		{"i4i4", 8},               // golden 26
		{"<d", 8},                 // golden 26
		{"!4i1i4", 8},             // golden 26
		{"i8", 8},                 // golden 27
		{"c4", 4},                 // golden 27
		{"!8i1", 1},               // golden 27
		{"b", 1},                  // golden 53
		{"B", 1},                  // golden 53
		{"h", 2},                  // golden 53
		{"H", 2},                  // golden 53
		{"l", platform.SizeLong},  // golden 54 (sizeof(long))
		{"L", platform.SizeLong},  // golden 54
		{"j", 8},                  // golden 54 (sizeof(lua_Integer), long long everywhere)
		{"J", 8},                  // golden 54
		{"T", platform.SizeSizeT}, // golden 54 (sizeof(size_t))
		{"i", 4},                  // golden 55 (sizeof(int) default)
		{"i4", 4},                 // golden 55
		{"I", 4},                  // golden 55
		{"f", 4},                  // golden 55
		{"n", 8},                  // golden 55
		{"d", 8},                  // golden 55
		{"c4", 4},                 // golden 56
		{"x", 1},                  // golden 56
		{"bBx", 3},                // golden 56
		{"!bXi4", 4},              // golden 107: X CONSUMES "i4" — 1 (b) + 3 (align) only
		{"b!4i8", 12},             // golden 126: 1 + (3 align + 8)
		{"c99999999", 99999999},   // golden 141: bare getnum, no range check on 'c'
		{"c999999999", 999999999}, // golden 142
	}
	for _, c := range cases {
		res := callBase(t, PacksizeNative, value.Str(c.format))
		if len(res) != 1 || res[0].Kind() != value.KindInt {
			t.Fatalf("packsize(%q) = %s, want one integer", c.format, render(res))
		}
		if res[0].Int() != c.want {
			t.Errorf("packsize(%q) = %s, want %d", c.format, intStr(res[0].Int()), c.want)
		}
	}
}

func TestPackSizeErrors(t *testing.T) {
	cases := []struct {
		format  string
		wantErr string
	}{
		{"s", "bad argument #1 to 'string.packsize' (variable-length format)"},                               // golden 46, 140
		{"z", "bad argument #1 to 'string.packsize' (variable-length format)"},                               // golden 47
		{"s2", "bad argument #1 to 'string.packsize' (variable-length format)"},                              // golden 56
		{"c3s2", "bad argument #1 to 'string.packsize' (variable-length format)"},                            // golden 46
		{"c999999999c999999999c999999999", "bad argument #1 to 'string.packsize' (format result too large)"}, // golden 143
		{"i17", "integral size (17) out of limits [1,16]"},                                                   // golden 144
		{"i0", "integral size (0) out of limits [1,16]"},                                                     // golden 145
		{"s0", "integral size (0) out of limits [1,16]"},                                                     // golden 146
		{"c", "missing size for format option 'c'"},                                                          // golden 147
		{"c99999999999", "invalid format option '9'"},                                                        // golden 148: guard stops at 9 digits
		{"i2147483638", "integral size (2147483638) out of limits [1,16]"},                                   // golden 149: guard allows the 10th digit
		{"i9999999999", "integral size (999999999) out of limits [1,16]"},                                    // golden 150: truncated accumulation
		{"i4X", "bad argument #1 to 'string.packsize' (invalid next option for option 'X')"},                 // golden 123
		{"!3i4", "bad argument #1 to 'string.packsize' (format asks for alignment not power of 2)"},
		{"i1..", "invalid format option '.'"},
		{"i1Xc", "missing size for format option 'c'"}, // nested getoption error fires first (golden 43 shape)
	}
	for _, c := range cases {
		got := callBaseErr(t, PacksizeNative, value.Str(c.format))
		if got != c.wantErr {
			t.Errorf("packsize(%q) err = %q, want %q", c.format, got, c.wantErr)
		}
	}
}

// ---- string.pack errors (golden 34-45, 73-84, 88-90, 94-95, 98, 100, 102,
// 111-114, 118-122, 127) ----

func TestPackErrors(t *testing.T) {
	cases := []struct {
		args    []value.Value
		wantErr string
	}{
		{[]value.Value{value.Str("i0"), value.Int(1)}, "integral size (0) out of limits [1,16]"},                                                               // golden 34
		{[]value.Value{value.Str("i17"), value.Int(1)}, "integral size (17) out of limits [1,16]"},                                                             // golden 35
		{[]value.Value{value.Str("b"), value.Int(300)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                                 // golden 36
		{[]value.Value{value.Str("B"), value.Int(-1)}, "bad argument #2 to 'string.pack' (unsigned overflow)"},                                                 // golden 37
		{[]value.Value{value.Str("c2"), value.Str("abc")}, "bad argument #2 to 'string.pack' (string longer than given size)"},                                 // golden 38
		{[]value.Value{value.Str("z"), value.Str("a\x00b")}, "bad argument #2 to 'string.pack' (string contains zeros)"},                                       // golden 39
		{[]value.Value{value.Str("c"), value.Str("x")}, "missing size for format option 'c'"},                                                                  // golden 40
		{[]value.Value{value.Str("x3"), value.Int(1)}, "invalid format option '3'"},                                                                            // golden 41: 'x' reads no numeral
		{[]value.Value{value.Str("i1X"), value.Int(1)}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},                               // golden 42
		{[]value.Value{value.Str("i1Xc"), value.Int(1), value.Str("y")}, "missing size for format option 'c'"},                                                 // golden 43
		{[]value.Value{value.Str("!3i4"), value.Int(1)}, "bad argument #1 to 'string.pack' (format asks for alignment not power of 2)"},                        // golden 44
		{[]value.Value{value.Str("i1.."), value.Int(1)}, "invalid format option '.'"},                                                                          // golden 45
		{[]value.Value{value.Str("i1"), value.Int(128)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                                // golden 73
		{[]value.Value{value.Str("i1"), value.Int(-129)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                               // golden 74
		{[]value.Value{value.Str("i4"), value.Int(2147483648)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                         // golden 75
		{[]value.Value{value.Str("i4"), value.Int(-2147483649)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                        // golden 76
		{[]value.Value{value.Str("B"), value.Int(256)}, "bad argument #2 to 'string.pack' (unsigned overflow)"},                                                // golden 77
		{[]value.Value{value.Str("h"), value.Int(32768)}, "bad argument #2 to 'string.pack' (integer overflow)"},                                               // golden 78
		{[]value.Value{value.Str("i2i2"), value.Int(1), value.Int(40000)}, "bad argument #3 to 'string.pack' (integer overflow)"},                              // golden 79
		{[]value.Value{value.Str("i1"), value.Float(1.5)}, "bad argument #2 to 'string.pack' (number has no integer representation)"},                          // golden 80
		{[]value.Value{value.Str("i1"), value.Str("abc")}, "bad argument #2 to 'string.pack' (number expected, got string)"},                                   // golden 82
		{[]value.Value{value.Str("n"), value.Str("abc")}, "bad argument #2 to 'string.pack' (number expected, got string)"},                                    // golden 84
		{[]value.Value{value.Int(123)}, "invalid format option '1'"},                                                                                           // golden 88: number coerced to format
		{[]value.Value{value.Nil()}, "bad argument #1 to 'string.pack' (string expected, got nil)"},                                                            // golden 89
		{nil, "bad argument #1 to 'string.pack' (string expected, got no value)"},                                                                              // golden 90
		{[]value.Value{value.Str("c0"), value.Str("x")}, "bad argument #2 to 'string.pack' (string longer than given size)"},                                   // golden 94
		{[]value.Value{value.Str("c3"), value.Str("abcdef")}, "bad argument #2 to 'string.pack' (string longer than given size)"},                              // golden 95
		{[]value.Value{value.Str("s1"), value.Str(strings.Repeat("x", 256))}, "bad argument #2 to 'string.pack' (string length does not fit in given size)"},   // golden 98
		{[]value.Value{value.Str("s2"), value.Str(strings.Repeat("x", 65536))}, "bad argument #2 to 'string.pack' (string length does not fit in given size)"}, // golden 100
		{[]value.Value{value.Str("z"), value.Str("a\x00b")}, "bad argument #2 to 'string.pack' (string contains zeros)"},                                       // golden 102
		{[]value.Value{value.Str("!0i2"), value.Int(1)}, "integral size (0) out of limits [1,16]"},                                                             // golden 113
		{[]value.Value{value.Str("!17i2"), value.Int(1)}, "integral size (17) out of limits [1,16]"},                                                           // golden 114
		{[]value.Value{value.Str("i4X")}, "bad argument #2 to 'string.pack' (number expected, got nil)"},                                                       // golden 118: the nil MARK
		{[]value.Value{value.Str("X i4"), value.Int(1), value.Int(1)}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},                // golden 119
		{[]value.Value{value.Str("X<i4"), value.Int(1)}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},                              // golden 120
		{[]value.Value{value.Str("Xc4"), value.Str("ab")}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},                            // golden 121
		{[]value.Value{value.Str("Xz"), value.Str("ab")}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},                             // golden 122
		{[]value.Value{value.Str("!bX!4i4"), value.Int(1), value.Int(2)}, "bad argument #1 to 'string.pack' (invalid next option for option 'X')"},             // golden 127
	}
	for _, c := range cases {
		got := callBaseErr(t, PackNative, c.args...)
		if got != c.wantErr {
			t.Errorf("pack(%s) err = %q, want %q", render(c.args), got, c.wantErr)
		}
	}
}

// ---- the nil mark (lstrlib.c:1607): "got nil" vs "got no value" ----

// TestPackNilMarkerRendering pins the asymmetry the golden exposes:
// str_pack pushes lua_pushnil BEFORE the option loop (the luaL_Buffer
// separator), so a MISSING pack argument resolves to a real nil slot below
// top and renders "got nil" (isvalid, lapi.c:46), while packsize/unpack —
// which push no mark — render "no value" for the same missing index. An
// explicit nil argument renders "got nil" everywhere. Probes pn1/pn2
// (2026-12-16) + golden 83, 89-91, 118, 124.
func TestPackNilMarkerRendering(t *testing.T) {
	cases := []struct {
		fn      runtime.NativeFunc
		name    string
		args    []value.Value
		wantErr string
	}{
		{PackNative, "pack", []value.Value{value.Str("i1")}, "bad argument #2 to 'string.pack' (number expected, got nil)"},            // golden 83
		{PackNative, "pack", []value.Value{value.Str("c1")}, "bad argument #2 to 'string.pack' (string expected, got nil)"},            // probe pn1
		{PackNative, "pack", []value.Value{value.Str("s1")}, "bad argument #2 to 'string.pack' (string expected, got nil)"},            // probe pn1
		{PackNative, "pack", []value.Value{value.Str("z")}, "bad argument #2 to 'string.pack' (string expected, got nil)"},             // probe pn1
		{PackNative, "pack", []value.Value{value.Str("i4X")}, "bad argument #2 to 'string.pack' (number expected, got nil)"},           // golden 118
		{PackNative, "pack", nil, "bad argument #1 to 'string.pack' (string expected, got no value)"},                                  // golden 90: mark pushed after checkString(1)
		{PackNative, "pack", []value.Value{value.Nil()}, "bad argument #1 to 'string.pack' (string expected, got nil)"},                // golden 89: explicit nil
		{PacksizeNative, "packsize", nil, "bad argument #1 to 'string.packsize' (string expected, got no value)"},                      // no mark
		{PacksizeNative, "packsize", []value.Value{value.Nil()}, "bad argument #1 to 'string.packsize' (string expected, got nil)"},    // golden 91
		{UnpackNative, "unpack", nil, "bad argument #1 to 'string.unpack' (string expected, got no value)"},                            // no mark
		{UnpackNative, "unpack", []value.Value{value.Str("i1")}, "bad argument #2 to 'string.unpack' (string expected, got no value)"}, // golden 124
		{UnpackNative, "unpack", []value.Value{value.Str("i1"), value.Nil()}, "bad argument #2 to 'string.unpack' (string expected, got nil)"},
	}
	for _, c := range cases {
		got := callBaseErr(t, c.fn, c.args...)
		if got != c.wantErr {
			t.Errorf("%s(%s) err = %q, want %q", c.name, render(c.args), got, c.wantErr)
		}
	}
}

// ---- string.pack integer edges (golden 63-71, 81, 85-87) ----

func TestPackIntegerEdges(t *testing.T) {
	// "<l"/"<T" pack sizeof(long)/sizeof(size_t) bytes: derive the hex
	// from the platform widths ('l'/'L' width is registered in
	// docs/compatibility/platform.md as a faithful mirror — 8 on LP64,
	// 4 on Windows LLP64). The former two-way defaults ("feff"/"ffff")
	// were 2-byte widths no matrix platform uses — the windows CI run
	// 50626493169 exposed it: golua faithfully packed 4 bytes for "<l",
	// the helper lagged behind its own platform matrix.
	longHex := "fe" + strings.Repeat("ff", platform.SizeLong-1)
	sizeTHex := strings.Repeat("ff", platform.SizeSizeT)
	cases := []struct {
		format string
		args   []value.Value
		want   string
	}{
		{"i1", []value.Value{value.Int(127)}, "7f"},                                               // golden 63
		{"i1", []value.Value{value.Int(-128)}, "80"},                                              // golden 63
		{"<i8", []value.Value{value.Int(math.MinInt64)}, "0000000000000080"},                      // golden 64
		{">i8", []value.Value{value.Int(math.MaxInt64)}, "7fffffffffffffff"},                      // golden 64
		{"<i16", []value.Value{value.Int(-1)}, strings.Repeat("ff", 16)},                          // golden 65
		{">i16", []value.Value{value.Int(-1)}, strings.Repeat("ff", 16)},                          // BE + negative: sign-correction branch
		{"<i9", []value.Value{value.Int(-1)}, strings.Repeat("ff", 9)},                            // golden 65
		{"<J", []value.Value{value.Int(-1)}, strings.Repeat("ff", 8)},                             // golden 66
		{"<I16", []value.Value{value.Int(-1)}, strings.Repeat("ff", 8) + strings.Repeat("00", 8)}, // golden 66: unsigned — no sign correction
		{"<h", []value.Value{value.Int(-2)}, "feff"},                                              // golden 67
		{"<l", []value.Value{value.Int(-2)}, longHex},                                             // golden 67 (sizeof(long))
		{"<j", []value.Value{value.Int(-2)}, "feffffffffffffff"},                                  // golden 67 (lua_Integer = long long)
		{"<T", []value.Value{value.Int(-1)}, sizeTHex},                                            // golden 67 (sizeof(size_t))
		{"B", []value.Value{value.Int(255)}, "ff"},                                                // golden 68
		{"i1", []value.Value{value.Float(1.0)}, "01"},                                             // golden 81: exact float coerces
		{"i1", []value.Value{value.Str("2")}, "02"},                                               // golden 81: numeric string coerces
		{"i1", []value.Value{value.Str("2.0")}, "02"},                                             // golden 81
		{"c2", []value.Value{value.Int(65)}, "3635"},                                              // golden 85: the raw result "65" (number coerced to string), hex-encoded
		{"n", []value.Value{value.Int(3)}, nativeHex("0000000000000840", "4008000000000000")},     // golden 86
		{"f", []value.Value{value.Str("2.5")}, nativeHex("00002040", "20400000")},                 // golden 87
	}
	for _, c := range cases {
		got := callStr(t, PackNative, packArgs(c.format, c.args...)...)
		if hexStr(got) != c.want {
			t.Errorf("pack(%q, ...) = %s, want %s", c.format, hexStr(got), c.want)
		}
	}
	// Golden 69-71: wide-integer roundtrips.
	wide := []struct {
		format string
		arg    value.Value
		want   int64
		wantN  int64 // next position
	}{
		{"i16", value.Int(-300), -300, 17}, // golden 69 (bare in the golden; "<i16" pins the LE reading)
		{"i9", value.Int(-1), -1, 10},      // golden 70
		{"J", value.Int(-1), -1, 9},        // golden 71
	}
	for _, w := range wide {
		packed := callStr(t, PackNative, packArgs("<"+w.format, w.arg)...)
		res := callBase(t, UnpackNative, value.Str("<"+w.format), value.Str(packed))
		if len(res) != 2 || res[0].Kind() != value.KindInt || res[0].Int() != w.want ||
			res[1].Kind() != value.KindInt || res[1].Int() != w.wantN {
			t.Errorf("unpack(<%s, pack(<%s, %s)) = %s, want %s, %d", w.format, w.format,
				render([]value.Value{w.arg}), render(res), intStr(w.want), w.wantN)
		}
	}
}

// ---- string.pack floats (golden 129-138) ----

func TestPackFloats(t *testing.T) {
	negZero := math.Copysign(0, -1)
	cases := []struct {
		format string
		arg    value.Value
		want   string
	}{
		{"f", value.Float(1.0), nativeHex("0000803f", "3f800000")},                          // golden 129
		{"f", value.Float(0.1), nativeHex("cdcccc3d", "3dcdcccc")},                          // golden 129
		{"f", value.Float(negZero), nativeHex("00000080", "80000000")},                      // golden 129: sign preserved
		{"f", value.Float(math.Inf(1)), nativeHex("0000807f", "7f800000")},                  // golden 130
		{"f", value.Float(math.Inf(-1)), nativeHex("000080ff", "ff800000")},                 // golden 130
		{"n", value.Float(math.Inf(1)), nativeHex("000000000000f07f", "7ff0000000000000")},  // golden 131
		{"n", value.Float(math.Inf(-1)), nativeHex("000000000000f0ff", "fff0000000000000")}, // golden 131
		{"n", value.Float(negZero), nativeHex("0000000000000080", "8000000000000000")},      // golden 131
		{"n", value.Float(0.1), nativeHex("9a9999999999b93f", "3fb999999999999a")},          // golden 132
		{"d", value.Float(2.5), nativeHex("0000000000000440", "4004000000000000")},          // golden 132
		// golden 136: 2^53+1 rounds to 2^53 (IEEE round-to-nearest-even).
		{"n", value.Float(9007199254740993), nativeHex("0000000000004043", "4340000000000000")},
	}
	for _, c := range cases {
		got := callStr(t, PackNative, value.Str(c.format), c.arg)
		if hexStr(got) != c.want {
			t.Errorf("pack(%q, %s) = %s, want %s", c.format, render([]value.Value{c.arg}), hexStr(got), c.want)
		}
	}
	// Golden 130-131 NaN payloads: x86-64 hardware 0.0/0.0 yields the
	// sign-set default NaN (float32 0xFFC00000 -> "0000c0ff"; float64
	// 0xFFF8000000000000 -> "000000000000f8ff"). Other architectures produce
	// different default NaNs, so the exact bits are amd64-guarded.
	z := 0.0
	nan := z / z // variable division — never constant-folded
	if stdruntime.GOARCH == "amd64" {
		if got := hexStr(callStr(t, PackNative, value.Str("f"), value.Float(nan))); got != "0000c0ff" {
			t.Errorf("pack(\"f\", 0/0) = %s, want 0000c0ff (golden 130)", got)
		}
		if got := hexStr(callStr(t, PackNative, value.Str("n"), value.Float(nan))); got != "000000000000f8ff" {
			t.Errorf("pack(\"n\", 0/0) = %s, want 000000000000f8ff (golden 131)", got)
		}
	}
	// Golden 134-135: NaN-ness survives the roundtrip on every host, with the
	// payload preserved bit-exactly (the golden's ~= checks).
	packed := callStr(t, PackNative, value.Str("n"), value.Float(nan))
	res := callBase(t, UnpackNative, value.Str("n"), value.Str(packed))
	if len(res) != 2 || res[0].Kind() != value.KindFloat || res[0].Float() == res[0].Float() {
		t.Fatalf("NaN roundtrip = %s, want NaN", render(res))
	}
	if math.Float64bits(res[0].Float()) != math.Float64bits(nan) {
		t.Errorf("NaN roundtrip bits = %016x, want %016x", math.Float64bits(res[0].Float()), math.Float64bits(nan))
	}
	// Golden 133: float32 0.1 widens to the double 0.10000000149011612.
	p01 := callStr(t, PackNative, value.Str("f"), value.Float(0.1))
	res = callBase(t, UnpackNative, value.Str("f"), value.Str(p01))
	if want := math.Float64bits(float64(float32(0.1))); len(res) != 2 || math.Float64bits(res[0].Float()) != want {
		t.Errorf("unpack(f, pack(f, 0.1)) bits = %016x, want %016x", math.Float64bits(res[0].Float()), want)
	}
	// Golden 137: 9007199254740993 unpacks as 9007199254740992.
	p2p53 := callStr(t, PackNative, value.Str("n"), value.Float(9007199254740993))
	res = callBase(t, UnpackNative, value.Str("n"), value.Str(p2p53))
	if want := math.Float64bits(9007199254740992.0); len(res) != 2 || math.Float64bits(res[0].Float()) != want {
		t.Errorf("unpack(n, pack(n, 2^53+1)) = %s, want 9007199254740992", render(res))
	}
	// Golden 138: BE-packed 2.5f read by a native-LE 'f' unpack is the
	// subnormal 1.156912012146569e-41 (float32 0x00002040). The explicit '<'
	// pins the golden's bare (native-LE) reading on any host.
	pBE := callStr(t, PackNative, value.Str(">f"), value.Float(2.5))
	if hexStr(pBE) != "40200000" {
		t.Fatalf("pack(>f, 2.5) = %s, want 40200000", hexStr(pBE))
	}
	res = callBase(t, UnpackNative, value.Str("<f"), value.Str(pBE))
	if want := math.Float64bits(float64(math.Float32frombits(0x00002040))); len(res) != 2 || math.Float64bits(res[0].Float()) != want {
		t.Errorf("unpack(<f, pack(>f, 2.5)) bits = %016x, want %016x (1.156912012146569e-41)", math.Float64bits(res[0].Float()), want)
	}
	// The BE read path (the golden's bare unpacks take the native order on
	// the capture host; explicit '>' pins the BE reading on any host).
	res = callBase(t, UnpackNative, value.Str(">f"), value.Str(pBE))
	if len(res) != 2 || res[0].Kind() != value.KindFloat || res[0].Float() != 2.5 || res[1].Int() != 5 {
		t.Errorf("unpack(>f, pack(>f, 2.5)) = %s, want 2.5 5", render(res))
	}
	pDBE := callStr(t, PackNative, value.Str(">d"), value.Float(2.5))
	if hexStr(pDBE) != "4004000000000000" {
		t.Fatalf("pack(>d, 2.5) = %s, want 4004000000000000", hexStr(pDBE))
	}
	res = callBase(t, UnpackNative, value.Str(">d"), value.Str(pDBE))
	if len(res) != 2 || res[0].Kind() != value.KindFloat || res[0].Float() != 2.5 || res[1].Int() != 9 {
		t.Errorf("unpack(>d, pack(>d, 2.5)) = %s, want 2.5 9", render(res))
	}
}

// ---- string.pack strings (golden 93, 96-97, 99, 101, 103) ----

func TestPackStrings(t *testing.T) {
	cases := []struct {
		format string
		arg    value.Value
		want   string
	}{
		{"c4", value.Str("ab"), "61620000"},                                                // golden 93
		{"c0", value.Str(""), ""},                                                          // golden 93: c0 is legal
		{"c3", value.Str("a\x00b"), "610062"},                                              // golden 93: embedded NUL
		{"s2", value.Str("abc"), nativeHex("0300616263", "0003616263")},                    // golden 96
		{"s8", value.Str("hi"), nativeHex("02000000000000006869", "00000000000000026869")}, // golden 96
		{"z", value.Str(""), "00"},                                                         // golden 101
		{"z", value.Str("ab"), "616200"},                                                   // golden 101
		{"s2", value.Int(65), nativeHex("02003635", "00023635")},                           // golden 103: number coerced
	}
	for _, c := range cases {
		got := callStr(t, PackNative, value.Str(c.format), c.arg)
		if hexStr(got) != c.want {
			t.Errorf("pack(%q, %s) = %s, want %s", c.format, render([]value.Value{c.arg}), hexStr(got), c.want)
		}
	}
	// Golden 97/99: the s-boundary lengths (the 256/65536 failures are in
	// TestPackErrors).
	if got := len(callStr(t, PackNative, value.Str("s1"), value.Str(strings.Repeat("x", 255)))); got != 256 {
		t.Errorf("#pack(s1, 255 x) = %d, want 256", got)
	}
	if got := len(callStr(t, PackNative, value.Str("s2"), value.Str(strings.Repeat("x", 65535)))); got != 65537 {
		t.Errorf("#pack(s2, 65535 x) = %d, want 65537", got)
	}
}

// ---- string.pack alignment (golden 105-110, 115-117, 125) ----

func TestPackAlignment(t *testing.T) {
	// Golden 105: no alignment padding without '!' (initheader maxalign=1).
	if got := len(callStr(t, PackNative, value.Str("i1i4"), value.Int(1), value.Int(2))); got != 5 {
		t.Errorf("#pack(i1i4, 1, 2) = %d, want 5", got)
	}
	// Golden 106: X consumes the NEXT option ("i2"); its alignment clamps to
	// maxalign=1 -> no padding, and the consumed option never packs.
	if got := hexStr(callStr(t, PackNative, value.Str("i1Xi2"), value.Int(1), value.Int(2))); got != "01" {
		t.Errorf("pack(i1Xi2, 1, 2) = %s, want 01", got)
	}
	i8LE := nativeHex("0200000000000000", "0000000000000002")
	i8Six := nativeHex("0600000000000000", "0000000000000006")
	pad7 := strings.Repeat("00", 7) // '!8' aligns the i8 to 8: totalsize 1 -> 7 pad bytes
	cases := []struct {
		format string
		args   []value.Value
		want   string
	}{
		{"!b!8i8", []value.Value{value.Int(1), value.Int(2)}, "01" + pad7 + i8LE},                                       // golden 108
		{"!4b!4i8", []value.Value{value.Int(1), value.Int(2)}, "01000000" + i8LE},                                       // golden 109
		{"i1Xi4i2", []value.Value{value.Int(1), value.Int(2), value.Int(3)}, nativeHex("010200", "010002")},             // golden 115
		{"!bXi4i2", []value.Value{value.Int(1), value.Int(2), value.Int(3)}, nativeHex("010000000200", "010000000002")}, // golden 116
		{"Xx", nil, ""}, // golden 117: X consumes 'x'
		{"Xi", nil, ""}, // golden 117: X consumes 'i'
		{"bxc2", []value.Value{value.Int(1), value.Str("y")}, "01007900"}, // golden 125
		{"x", nil, "00"}, // golden 125
	}
	for _, c := range cases {
		got := callStr(t, PackNative, packArgs(c.format, c.args...)...)
		if hexStr(got) != c.want {
			t.Errorf("pack(%q, ...) = %s, want %s", c.format, hexStr(got), c.want)
		}
	}
	// Golden 110: '!N' clamps the alignment of the following option.
	for _, c := range []struct {
		format string
		want   int
	}{
		{"!1i4", 4}, // maxalign=1: no padding
		{"!5i2", 2}, // maxalign=5: i2 aligns to 2, totalsize 0 -> no padding
		{"!16i8", 8},
	} {
		if got := len(callStr(t, PackNative, value.Str(c.format), value.Int(1))); got != c.want {
			t.Errorf("#pack(%q, 1) = %d, want %d", c.format, got, c.want)
		}
	}
	// Golden 189 (supp K): '!b!8i8' with 5, 6.
	got := hexStr(callStr(t, PackNative, value.Str("!b!8i8"), value.Int(5), value.Int(6)))
	if want := "05" + pad7 + i8Six; got != want {
		t.Errorf("pack(!b!8i8, 5, 6) = %s, want %s", got, want)
	}
}

// ---- string.unpack basics (golden 28-33) ----

func TestUnpackGolden(t *testing.T) {
	c2i1 := callStr(t, PackNative, value.Str("c2i1"), value.Str("ab"), value.Int(7))
	res := callBase(t, UnpackNative, value.Str("c2i1"), value.Str(c2i1))
	if want := []value.Value{value.Str("ab"), value.Int(7), value.Int(4)}; !sameVals(res, want) {
		t.Errorf("unpack(c2i1, ...) = %s, want ab 7 4", render(res)) // golden 28
	}
	i1i1 := callStr(t, PackNative, value.Str("i1i1"), value.Int(1), value.Int(2))
	res = callBase(t, UnpackNative, value.Str("i1i1"), value.Str(i1i1), value.Int(1))
	if want := []value.Value{value.Int(1), value.Int(2), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(i1i1, ..., 1) = %s, want 1 2 3", render(res)) // golden 29
	}
	// Golden 30: BE-packed -5 ("fffb" = 0xFFFB) read back at pos 1 — the
	// golden's bare unpack renders -1025 on the native-LE capture host (LE
	// reading of fffb = 0xFBFF); the explicit '<' pins that reading on any
	// host.
	s := callStr(t, PackNative, value.Str(">i2"), value.Int(-5))
	if hexStr(s) != "fffb" {
		t.Fatalf("pack(>i2, -5) = %s, want fffb", hexStr(s))
	}
	res = callBase(t, UnpackNative, value.Str("<i2"), value.Str(s), value.Int(1))
	if want := []value.Value{value.Int(-1025), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(<i2, fffb, 1) = %s, want -1025 3", render(res))
	}
	// Golden 31-32: wide signed roundtrips (explicit '<' pins the golden's
	// bare native-LE readings).
	for _, c := range []struct {
		format string
		arg    int64
		want   int64
		wantN  int64
	}{
		{"i16", -12345, -12345, 17}, // golden 31
		{"i12", -7, -7, 13},         // golden 32
	} {
		packed := callStr(t, PackNative, packArgs("<"+c.format, value.Int(c.arg))...)
		res = callBase(t, UnpackNative, value.Str("<"+c.format), value.Str(packed))
		if want := []value.Value{value.Int(c.want), value.Int(c.wantN)}; !sameVals(res, want) {
			t.Errorf("unpack(<%s, ...) = %s, want %s %d", c.format, render(res), intStr(c.want), c.wantN)
		}
	}
	// Golden 33: partial read — i2 at pos 2 of the LE i4 -1000 ("18fcffff").
	p4 := callStr(t, PackNative, value.Str("<i4"), value.Int(-1000))
	res = callBase(t, UnpackNative, value.Str("<i2"), value.Str(p4), value.Int(2))
	if want := []value.Value{value.Int(-4), value.Int(4)}; !sameVals(res, want) {
		t.Errorf("unpack(<i2, pack(<i4,-1000), 2) = %s, want -4 4", render(res))
	}
}

// ---- string.unpack positions (golden 152-162 + probes) ----

func TestUnpackPositions(t *testing.T) {
	res := callBase(t, UnpackNative, value.Str("i1i1"), value.Str("\x01\x02"))
	if want := []value.Value{value.Int(1), value.Int(2), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(i1i1) = %s, want 1 2 3", render(res)) // golden 152
	}
	if len(res) != 3 {
		t.Errorf("result count = %d, want 3 (select(#))", len(res)) // golden 153
	}
	// Golden 154: negative position (explicit '<' pins the golden's bare
	// native-LE reading: bytes 00 02 at pos 2).
	res = callBase(t, UnpackNative, value.Str("<i2"), value.Str("\x01\x00\x02\x00"), value.Int(-3))
	if want := []value.Value{value.Int(512), value.Int(4)}; !sameVals(res, want) {
		t.Errorf("unpack(<i2, ..., -3) = %s, want 512 4", render(res))
	}
	// Golden 155: pos 0 means 1.
	res = callBase(t, UnpackNative, value.Str("<i2"), value.Str("\x01\x00"), value.Int(0))
	if want := []value.Value{value.Int(1), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(<i2, ..., 0) = %s, want 1 3", render(res))
	}
	// Golden 156: pos 2 of "ab".
	res = callBase(t, UnpackNative, value.Str("i1"), value.Str("ab"), value.Int(2))
	if want := []value.Value{value.Int(98), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(i1, ab, 2) = %s, want 98 3", render(res))
	}
	// Golden 158: pos -4 clips to 1.
	res = callBase(t, UnpackNative, value.Str("i1"), value.Str("ab"), value.Int(-4))
	if want := []value.Value{value.Int(97), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1, ab, -4) = %s, want 97 2", render(res))
	}
	// Golden 159: an exact-integral float position works.
	res = callBase(t, UnpackNative, value.Str("i1"), value.Str("\x09"), value.Float(1.0))
	if want := []value.Value{value.Int(9), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1, \\9, 1.0) = %s, want 9 2", render(res))
	}
	// Golden 161: empty format — only the next position comes back.
	res = callBase(t, UnpackNative, value.Str(""), value.Str("ab"), value.Int(3))
	if want := []value.Value{value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(\"\", ab, 3) = %s, want 3", render(res))
	}
	// Golden 162: a numeric-string position coerces.
	res = callBase(t, UnpackNative, value.Str("i1"), value.Str("ab"), value.Str("1"))
	if want := []value.Value{value.Int(97), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1, ab, \"1\") = %s, want 97 2", render(res))
	}
	// Probe 2026-12-16: an explicit nil position takes the default
	// (lua_optinteger, lauxlib.c:455-458: noneornil -> def).
	res = callBase(t, UnpackNative, value.Str("i1"), value.Str("ab"), value.Nil())
	if want := []value.Value{value.Int(97), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1, ab, nil) = %s, want 97 2", render(res))
	}
	// Position errors (golden 157, 48).
	for _, c := range []struct {
		pos     value.Value
		wantErr string
	}{
		{value.Int(4), "bad argument #3 to 'string.unpack' (initial position out of string)"},           // golden 157
		{value.Int(99), "bad argument #3 to 'string.unpack' (initial position out of string)"},          // golden 48
		{value.Float(1.5), "bad argument #3 to 'string.unpack' (number has no integer representation)"}, // golden 160
	} {
		got := callBaseErr(t, UnpackNative, value.Str("i1"), value.Str("ab"), c.pos)
		if got != c.wantErr {
			t.Errorf("unpack(i1, ab, %s) err = %q, want %q", render([]value.Value{c.pos}), got, c.wantErr)
		}
	}
}

// ---- string.unpack data (golden 164-184) ----

func TestUnpackData(t *testing.T) {
	// Success cases.
	zres := callBase(t, UnpackNative, value.Str("z"), value.Str("ab\x00cd\x00"))
	if want := []value.Value{value.Str("ab"), value.Int(4)}; !sameVals(zres, want) {
		t.Errorf("unpack(z, ab\\0cd\\0) = %s, want ab 4", render(zres)) // golden 167
	}
	zres = callBase(t, UnpackNative, value.Str("z"), value.Str("ab\x00"))
	if want := []value.Value{value.Str("ab"), value.Int(4)}; !sameVals(zres, want) {
		t.Errorf("unpack(z, ab\\0) = %s, want ab 4", render(zres)) // golden 168
	}
	zres = callBase(t, UnpackNative, value.Str("z"), value.Str("\x00xy"))
	if want := []value.Value{value.Str(""), value.Int(2)}; !sameVals(zres, want) {
		t.Errorf("unpack(z, \\0xy) = %s, want (empty) 2", render(zres)) // golden 170
	}
	cres := callBase(t, UnpackNative, value.Str("c3"), value.Str("abcdef"))
	if want := []value.Value{value.Str("abc"), value.Int(4)}; !sameVals(cres, want) {
		t.Errorf("unpack(c3, abcdef) = %s, want abc 4", render(cres)) // golden 171
	}
	cres = callBase(t, UnpackNative, value.Str("c3"), value.Str("a\x00bXX"))
	if want := []value.Value{value.Str("a\x00b"), value.Int(4)}; !sameVals(cres, want) {
		t.Errorf("unpack(c3, a\\0bXX) = %s, want a\\0b 4", render(cres)) // golden 172
	}
	for _, c := range []struct {
		format string
		data   string
	}{
		{">s2", "\x00\x03abc"},   // golden 173
		{"<s2", "\x03\x00abc"},   // golden 174
		{"s2", "\x03\x00abcXYZ"}, // golden 175: surplus data ignored
	} {
		res := callBase(t, UnpackNative, value.Str(c.format), value.Str(c.data))
		if want := []value.Value{value.Str("abc"), value.Int(6)}; !sameVals(res, want) {
			t.Errorf("unpack(%s, ...) = %s, want abc 6", c.format, render(res))
		}
	}
	// Golden 181-184: X-consumption, spaces, and the NUL terminator.
	res := callBase(t, UnpackNative, value.Str("i1Xi1"), value.Str("\x01\x00\x02"))
	if want := []value.Value{value.Int(1), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1Xi1) = %s, want 1 2 (X consumed the second i1)", render(res))
	}
	res = callBase(t, UnpackNative, value.Str("i1Xi1i1"), value.Str("\x01\x00\x02\x03"))
	if want := []value.Value{value.Int(1), value.Int(0), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(i1Xi1i1) = %s, want 1 0 3", render(res))
	}
	res = callBase(t, UnpackNative, value.Str("i1 i1"), value.Str("\x01\x02"))
	if want := []value.Value{value.Int(1), value.Int(2), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(i1 i1) = %s, want 1 2 3", render(res))
	}
	// Golden 184: a NUL in the format TERMINATES it (C reads until '\0').
	res = callBase(t, UnpackNative, value.Str("i1\x00i1"), value.Str("\x01\x02"))
	if want := []value.Value{value.Int(1), value.Int(2)}; !sameVals(res, want) {
		t.Errorf("unpack(i1\\0i1) = %s, want 1 2 (NUL terminates the format)", render(res))
	}
	// Error cases.
	errCases := []struct {
		format string
		args   []value.Value
		want   string
	}{
		{"i4", []value.Value{value.Str("\x01\x02")}, "bad argument #2 to 'string.unpack' (data string too short)"},                                                        // golden 164
		{"!b!4i8", []value.Value{value.Str("\x01")}, "bad argument #2 to 'string.unpack' (data string too short)"},                                                        // golden 165
		{"s2", []value.Value{value.Str("\x05\x00ab")}, "bad argument #2 to 'string.unpack' (data string too short)"},                                                      // golden 166
		{"z", []value.Value{value.Str("ab")}, "bad argument #2 to 'string.unpack' (unfinished string for format 'z')"},                                                    // golden 169
		{"zz", []value.Value{value.Str(callStr(t, PackNative, value.Str("z"), value.Str("a")))}, "bad argument #2 to 'string.unpack' (unfinished string for format 'z')"}, // golden 50
		// Golden 176: i16 over an 8-byte 1 + trailing 01 — byte 15 != mask 0.
		{"i16", []value.Value{value.Str(callStr(t, PackNative, value.Str("<i8"), value.Int(1)) + "\x00\x00\x00\x00\x00\x00\x00\x01")}, "16-byte integer does not fit into Lua Integer"},
		// Golden 178-179: 9-byte integers whose 9th byte breaks the mask.
		{"i9", []value.Value{value.Str("\x01\x00\x00\x00\x00\x00\x00\x00\xff")}, "9-byte integer does not fit into Lua Integer"},
		{"I9", []value.Value{value.Str("\x01\x00\x00\x00\x00\x00\x00\x00\xff")}, "9-byte integer does not fit into Lua Integer"},
		// Golden 180: i16 over FF*8 + trailing 01 — byte 8 != mask FF.
		{"i16", []value.Value{value.Str(strings.Repeat("\xff", 8) + "\x01\x00\x00\x00\x00\x00\x00\x00")}, "16-byte integer does not fit into Lua Integer"},
		// Golden 51: i12 over FF*8 + 00 + FF*3.
		{"i12", []value.Value{value.Str(strings.Repeat("\xff", 8) + "\x00" + strings.Repeat("\xff", 3))}, "12-byte integer does not fit into Lua Integer"},
		// Golden 188 (supp K): roundtrip unpacked at pos 2 still fits.
	}
	for _, c := range errCases {
		got := callBaseErr(t, UnpackNative, append([]value.Value{value.Str(c.format)}, c.args...)...)
		if got != c.want {
			t.Errorf("unpack(%q, ...) err = %q, want %q", c.format, got, c.want)
		}
	}
	// Golden 177: -1 roundtrips through a signed 16-byte integer.
	p16 := callStr(t, PackNative, value.Str("<i16"), value.Int(-1))
	res = callBase(t, UnpackNative, value.Str("i16"), value.Str(p16))
	if want := []value.Value{value.Int(-1), value.Int(17)}; !sameVals(res, want) {
		t.Errorf("unpack(i16, pack(<i16,-1)) = %s, want -1 17", render(res))
	}
}

// ---- string.unpack alignment roundtrips + misc (golden 186-209) ----

func TestUnpackRoundtrips(t *testing.T) {
	// Golden 186-188: '!b!4i8' — pack, unpack, and unpack at pos 2.
	p := callStr(t, PackNative, value.Str("!b!4i8"), value.Int(1), value.Int(2))
	i8 := nativeHex("0200000000000000", "0000000000000002")
	if hexStr(p) != "01000000"+i8 {
		t.Errorf("pack(!b!4i8, 1, 2) = %s, want 01000000%s", hexStr(p), i8)
	}
	res := callBase(t, UnpackNative, value.Str("!b!4i8"), value.Str(p))
	if want := []value.Value{value.Int(1), value.Int(2), value.Int(13)}; !sameVals(res, want) {
		t.Errorf("unpack(!b!4i8, ...) = %s, want 1 2 13", render(res)) // golden 187
	}
	res = callBase(t, UnpackNative, value.Str("!b!4i8"), value.Str(p), value.Int(2))
	if want := []value.Value{value.Int(0), value.Int(2), value.Int(13)}; !sameVals(res, want) {
		t.Errorf("unpack(!b!4i8, ..., 2) = %s, want 0 2 13", render(res)) // golden 188
	}
	// Golden 189-190: '!b!8i8' with 5, 6.
	p = callStr(t, PackNative, value.Str("!b!8i8"), value.Int(5), value.Int(6))
	i8b := nativeHex("0600000000000000", "0000000000000006")
	if want := "05" + strings.Repeat("00", 7) + i8b; hexStr(p) != want {
		t.Errorf("pack(!b!8i8, 5, 6) = %s, want %s", hexStr(p), want)
	}
	res = callBase(t, UnpackNative, value.Str("!b!8i8"), value.Str(p))
	if want := []value.Value{value.Int(5), value.Int(6), value.Int(17)}; !sameVals(res, want) {
		t.Errorf("unpack(!b!8i8, ...) = %s, want 5 6 17", render(res))
	}
	// Golden 192-200: integer roundtrips (bare forms roundtrip on any host —
	// pack and unpack share the native order; platform widths derive from the
	// platform constants).
	intCases := []struct {
		format string
		arg    int64
		want   int64
		wantN  int64
	}{
		{"b", -100, -100, 2},                                // golden 192
		{"B", 200, 200, 2},                                  // golden 193
		{"<h", -30000, -30000, 3},                           // golden 194
		{">H", 60000, 60000, 3},                             // golden 195
		{"i", -123456, -123456, 5},                          // golden 196
		{">i4", math.MinInt32, math.MinInt32, 5},            // golden 197
		{"<i8", math.MinInt64, math.MinInt64, 9},            // golden 198
		{"<T", 12345, 12345, int64(platform.SizeSizeT) + 1}, // golden 199
		{"<l", -99, -99, int64(platform.SizeLong) + 1},      // golden 200
	}
	for _, c := range intCases {
		packed := callStr(t, PackNative, value.Str(c.format), value.Int(c.arg))
		res = callBase(t, UnpackNative, value.Str(c.format), value.Str(packed))
		if want := []value.Value{value.Int(c.want), value.Int(c.wantN)}; !sameVals(res, want) {
			t.Errorf("unpack(%q, pack(%q, %s)) = %s, want %s %d", c.format, c.format,
				intStr(c.arg), render(res), intStr(c.want), c.wantN)
		}
	}
	// Golden 201-203: float roundtrips by exact bits (the golden prints
	// %.9g/%.17g renderings; the bit comparison is the unit-level equivalent).
	floatCases := []struct {
		format string
		arg    float64
	}{
		{"f", 0.5},       // golden 201
		{"n", 0.1},       // golden 202
		{"d", 1.0 / 3.0}, // golden 203
	}
	for _, c := range floatCases {
		packed := callStr(t, PackNative, value.Str(c.format), value.Float(c.arg))
		res = callBase(t, UnpackNative, value.Str(c.format), value.Str(packed))
		var wantBits uint64
		if c.format == "f" {
			wantBits = math.Float64bits(float64(float32(c.arg)))
		} else {
			wantBits = math.Float64bits(c.arg)
		}
		if len(res) != 2 || res[0].Kind() != value.KindFloat || math.Float64bits(res[0].Float()) != wantBits {
			t.Errorf("unpack(%s, ...) = %s, want bits %016x", c.format, render(res), wantBits)
		}
	}
	// Golden 204-206: string roundtrips.
	strCases := []struct {
		format string
		arg    string
		want   string
		wantN  int64
	}{
		{"c3", "lua", "lua", 4},     // golden 204
		{"s2", "hello", "hello", 8}, // golden 205 (bare roundtrip: host-symmetric)
		{"z", "term", "term", 6},    // golden 206
	}
	for _, c := range strCases {
		packed := callStr(t, PackNative, value.Str(c.format), value.Str(c.arg))
		res = callBase(t, UnpackNative, value.Str(c.format), value.Str(packed))
		if want := []value.Value{value.Str(c.want), value.Int(c.wantN)}; !sameVals(res, want) {
			t.Errorf("unpack(%q, ...) = %s, want %s %d", c.format, render(res), c.want, c.wantN)
		}
	}
	// Golden 207: multi-value do-block — "<i1i2i4".
	p = callStr(t, PackNative, value.Str("<i1i2i4"), value.Int(1), value.Int(2), value.Int(3))
	res = callBase(t, UnpackNative, value.Str("<i1i2i4"), value.Str(p))
	if want := []value.Value{value.Int(1), value.Int(2), value.Int(3), value.Int(8)}; !sameVals(res, want) {
		t.Errorf("unpack(<i1i2i4) = %s, want 1 2 3 8", render(res))
	}
	// Golden 208: ">s2z" — s2 packs the NUMBER 3 coerced to the string "3"
	// (length prefix 1), then the zstring "abc".
	p = callStr(t, PackNative, value.Str(">s2z"), value.Int(3), value.Str("abc"))
	res = callBase(t, UnpackNative, value.Str(">s2z"), value.Str(p))
	if want := []value.Value{value.Str("3"), value.Str("abc"), value.Int(8)}; !sameVals(res, want) {
		t.Errorf("unpack(>s2z) = %s, want 3 abc 8", render(res))
	}
	// Golden 209: z reads up to the FIRST NUL; trailing data ignored.
	p = callStr(t, PackNative, value.Str("z"), value.Str("a"))
	res = callBase(t, UnpackNative, value.Str("z"), value.Str(p+"tail\x00"))
	if want := []value.Value{value.Str("a"), value.Int(3)}; !sameVals(res, want) {
		t.Errorf("unpack(z, a\\0tail\\0) = %s, want a 3", render(res))
	}
}

// ---- string.unpack errors (golden 48-51, 124) ----

func TestUnpackErrors(t *testing.T) {
	cases := []struct {
		args    []value.Value
		wantErr string
	}{
		{[]value.Value{value.Str("i1"), value.Str("ab"), value.Int(99)}, "bad argument #3 to 'string.unpack' (initial position out of string)"}, // golden 48
		{[]value.Value{value.Str("i4"), value.Str("ab")}, "bad argument #2 to 'string.unpack' (data string too short)"},                         // golden 49
		{[]value.Value{value.Str("zz"), value.Str("a\x00")}, "bad argument #2 to 'string.unpack' (unfinished string for format 'z')"},           // golden 50
		{[]value.Value{value.Str("i4X")}, "bad argument #2 to 'string.unpack' (string expected, got no value)"},                                 // golden 124: no mark in unpack
		{nil, "bad argument #1 to 'string.unpack' (string expected, got no value)"},
		{[]value.Value{value.Nil()}, "bad argument #1 to 'string.unpack' (string expected, got nil)"},
		// Golden 88 shape for unpack: the number coerces to the format string
		// ("123"), whose first option '1' is invalid. (unpack(123) ALONE fails
		// earlier — checklstring(2) runs before the format loop, lstrlib.c:1757.)
		{[]value.Value{value.Int(123), value.Str("ab")}, "invalid format option '1'"},
	}
	for _, c := range cases {
		got := callBaseErr(t, UnpackNative, c.args...)
		if got != c.wantErr {
			t.Errorf("unpack(%s) err = %q, want %q", render(c.args), got, c.wantErr)
		}
	}
}

// ---- STD-013: 'c<N>' field padding resource bound (CI-002 discovery) ----

// TestPackCharFieldAllocBounded exposes the pre-fix amplification found by
// the CI-002 fuzz replay: the per-byte append pad chain (Kchar) reallocates
// geometrically and keeps generations GC-alive — measured 2.06s / 4.19GB
// peak for a ~1GB field vs the official 0.77s / 978MB (its buffer grows to
// the total via luaL_Buffer; lstrlib.c str_pack Kchar). The bound sits on
// the TotalAlloc delta: calibrated 2026-12-20 (go1.25.6, linux/amd64) from
// the pre/post-fix measurements — re-calibrate if Go's growslice policy
// changes. Semantics are pinned by golden 15 (c4 → "ab" + 00 pad) and the
// length check below; the official pads with LUAL_PACKPADBYTE (0x00) too.
func TestPackCharFieldAllocBounded(t *testing.T) {
	const field = 50_000_000 // 50MB: CI-friendly, far above the small-object noise floor
	const bound = 3 * field  // calibrated below from measured pre/post ratios

	var m0, m1 stdruntime.MemStats
	stdruntime.ReadMemStats(&m0)
	got := callStr(t, PackNative, value.Str("c50000000"), value.Str("x"))
	stdruntime.ReadMemStats(&m1)

	if len(got) != field {
		t.Fatalf("pack 'c%d' result length = %d, want %d", field, len(got), field)
	}
	delta := int64(m1.TotalAlloc) - int64(m0.TotalAlloc)
	t.Logf("STD-013 probe: TotalAlloc delta = %d bytes (%.2fx field)", delta,
		float64(delta)/float64(field))
	if delta > bound {
		t.Errorf("pack 'c<N>' padding allocated %d bytes (%.2fx field, bound %d) — "+
			"per-byte append chain? (single exact grow + fill expected)",
			delta, float64(delta)/float64(field), bound)
	}
}
