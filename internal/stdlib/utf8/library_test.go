package utf8

// STD-005 unit tests for the UTF-8 library — the bare-state pattern of the
// base/string/table/math library tests (NewState + PushMany + direct native
// call; the frame geometry Ci().Func+arg matches the VM call site). Every
// expected value and message below was derived from the official Lua 5.4.9
// FIRST (probes u01-u09 in /tmp/std005p, captured from ~/code/lua-ref on
// 2026-12-16, every script exit 0), then encoded here; the implementation was
// matched to them, never the reverse. The official source (lutf8lib.c) was
// read verbatim for each mirror — the summary-level recollections proved
// garbled twice (the byteoffset loop quote and a u03 line mapping), so every
// fact here is re-checked against the actual probe capture.
//
// Bare-state name/error shapes: with no caller frame, Where(1) is empty, so
// funcName takes the package.loaded-scan fallback ("utf8.<name>") and libError
// stays bare — exactly the probe captures' pcall(X, ...) C-boundary shapes
// (u05/u08) and the "bad argument #1 to '?' (string expected, got boolean)"
// shape of the unnamed codes iterator (u09 line 8, decoded). The decorated
// "u06.lua:N: invalid UTF-8 code" Lua-frame shapes need a real caller frame
// and are covered by the harness end-to-end / differential runs.
//
// Known registered deviation exercised nowhere here: a Lua-frame caller of
// the iterator closure gets the call-site local name from the official
// (u09 line 9: 'it' via funcnamefromcode); golua54 reports "?" in both
// channels until Phase 10 (KI-026 family) — see the package doc.

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- harness helpers ----

// callRuns runs the native on a fresh bare state with the given arguments and
// returns the n results it pushed. Errors surface raw (Lua errors as
// *runtime.Error, Go-level failures as-is).
func callRuns(t *testing.T, fn runtime.NativeFunc, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := fn(L)
	if err != nil {
		return nil, err
	}
	if n < 0 || n > L.GetTop() {
		t.Fatalf("nresults = %d, top = %d", n, L.GetTop())
	}
	start := L.Top() - n
	out := make([]value.Value, n)
	for i := range out {
		out[i] = L.Get(start + i)
	}
	return out, nil
}

// luaErrMsg extracts the raised Lua error message (utf8 natives raise string
// values through L.Raise, so *runtime.Error.Value is always a string).
func luaErrMsg(err error) string {
	if le, ok := err.(*runtime.Error); ok && le.Value.Kind() == value.KindString {
		return le.Value.Str()
	}
	return err.Error()
}

// render renders one result for failure diagnostics (not a golden channel):
// strings %q-escaped, integers decimal, nil "nil", booleans true/false.
func render(v value.Value) string {
	switch v.Kind() {
	case value.KindNil:
		return "nil"
	case value.KindBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case value.KindInt:
		return strconv.FormatInt(v.Int(), 10)
	case value.KindFloat:
		return strconv.FormatFloat(v.Float(), 'g', -1, 64)
	case value.KindString:
		return strconv.Quote(v.Str())
	default:
		return v.TypeName()
	}
}

func renderAll(vs []value.Value) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = render(v)
	}
	return strings.Join(parts, ", ")
}

// callCase is one table-driven native call.
type callCase struct {
	name    string
	args    []value.Value
	want    []value.Value // success results
	wantErr string        // expected Lua error message; "" = expect success
}

func runCases(t *testing.T, fn runtime.NativeFunc, cases []callCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := callRuns(t, fn, c.args...)
			if c.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got %d results: %s",
						c.wantErr, len(got), renderAll(got))
				}
				if msg := luaErrMsg(err); msg != c.wantErr {
					t.Errorf("error = %q,\n want %q", msg, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %d results (%s), want %d (%s)",
					len(got), renderAll(got), len(c.want), renderAll(c.want))
			}
			for i := range got {
				if !value.Equal(got[i], c.want[i]) {
					t.Errorf("result #%d = %s, want %s", i+1, render(got[i]), render(c.want[i]))
				}
			}
		})
	}
}

// callValue calls a function VALUE (e.g. the codes iterator) on a fresh bare
// state through the real call machinery (State.Call = the luaD_call entry),
// with a fixed nresults padding — the official lua_call semantics.
func callValue(t *testing.T, fn value.Value, nresults int, args ...value.Value) ([]value.Value, error) {
	t.Helper()
	L := runtime.NewState()
	all := make([]value.Value, 0, len(args)+1)
	all = append(all, fn)
	all = append(all, args...)
	if err := L.PushMany(all); err != nil {
		t.Fatal(err)
	}
	if err := L.Call(1, nresults); err != nil {
		return nil, err
	}
	out := make([]value.Value, nresults)
	for i := range out {
		out[i] = L.Get(1 + i)
	}
	return out, nil
}

// ---- lutf8lib.c constants (probe-anchored) ----

// utf8PattGolden is the official UTF8PATT byte-for-byte as captured by probe
// u01 (#charpattern = 14; bytes 91 0 45 127 194 45 253 93 91 128 45 191 93 42)
// — the NUL at offset 1 and the high-byte class ranges included.
var utf8PattGolden = string([]byte{91, 0, 45, 127, 194, 45, 253, 93, 91, 128, 45, 191, 93, 42})

// ---- TestNewLibShape (luaopen_utf8 surface, lutf8lib.c:287-292) ----

func TestNewLibShape(t *testing.T) {
	L := runtime.NewState() // GC-010: the charge channel for the registration keys
	v, err := NewLib(L)
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := luaTable.AsTable(v)
	if !ok {
		t.Fatal("NewLib did not return a table")
	}
	// The five functions (u01 surface: all present, all callable values).
	for _, name := range []string{"offset", "codepoint", "char", "len", "codes"} {
		fn := tbl.Get(value.Str(name))
		if fn.Kind() != value.KindFunction {
			t.Errorf("%s = %s, want a function", name, fn.TypeName())
		}
	}
	// charpattern: the exact 14-byte pattern (u01 byte capture).
	cp := tbl.Get(value.Str("charpattern"))
	if cp.Kind() != value.KindString {
		t.Fatalf("charpattern = %s, want a string", cp.TypeName())
	}
	if cp.Str() != utf8PattGolden {
		t.Errorf("charpattern = %q, want %q", cp.Str(), utf8PattGolden)
	}
	if len(cp.Str()) != 14 {
		t.Errorf("#charpattern = %d, want 14", len(cp.Str()))
	}
}

// ---- lobject.c:323-338 encoder (u02 boundary anchors) ----

func TestUtf8Esc(t *testing.T) {
	cases := []struct {
		code uint32
		want string
	}{
		{0x00, "\x00"},                           // u02: char(0) == "\0"
		{0x7F, "\x7F"},                           // u02: #char(0x7F) == 1
		{0x80, "\xC2\x80"},                       // u02: char(0x80) == "\xC2\x80"
		{0x7FF, "\xDF\xBF"},                      // two-byte upper boundary
		{0x800, "\xE0\xA0\x80"},                  // u02: #char(0x800) == 3
		{0xFFFF, "\xEF\xBF\xBF"},                 // three-byte upper boundary
		{0x10000, "\xF0\x90\x80\x80"},            // u02: #char(0x10000) == 4
		{0x10FFFF, "\xF4\x8F\xBF\xBF"},           // u02: #char(0x10FFFF) == 4 (MAXUNICODE)
		{0x110000, "\xF4\x90\x80\x80"},           // u02: above MAXUNICODE still encodes
		{0xD800, "\xED\xA0\x80"},                 // u02: surrogate encodes (no validation)
		{0x7FFFFFFF, "\xFD\xBF\xBF\xBF\xBF\xBF"}, // u02: MAXUTF, 6 bytes
	}
	for _, c := range cases {
		got := utf8Esc(c.code)
		if string(got) != c.want {
			t.Errorf("utf8Esc(%#x) = %v, want %v", c.code, got, []byte(c.want))
		}
	}
}

// ---- lutf8lib.c:61-90 decoder ----

func TestUtf8Decode(t *testing.T) {
	cases := []struct {
		name     string
		b        []byte
		strict   bool
		wantCode uint32
		wantNext int
		wantOK   bool
	}{
		// ASCII (the c < 0x80 fast path).
		{"ascii-strict", []byte("A"), true, 'A', 1, true},
		{"ascii-lax", []byte("A"), false, 'A', 1, true},
		// The NUL-terminator mirror: decoding at the terminator reads byte 0
		// (the official reads s[0] == '\0' the same way) -> code 0, one byte.
		{"nul-terminator", []byte{}, true, 0, 1, true},
		// Two/three/four-byte sequences (u02/u04 anchors).
		{"two-byte", []byte("\xC2\xA2"), true, 0xA2, 2, true},
		{"three-byte", []byte("\xE4\xB8\xAD"), true, 0x4E2D, 3, true}, // 中, u04 o17
		{"four-byte", []byte("\xF0\x9F\x98\x80"), true, 0x1F600, 4, true},
		// Five-byte: the 0xF8 lead drives count=4; limits[4] boundary — res ==
		// 0x200000 passes lax, fails strict (above MAXUNICODE).
		{"five-byte-lax", []byte("\xF8\x88\x80\x80\x80"), false, 0x200000, 5, true},
		{"five-byte-strict", []byte("\xF8\x88\x80\x80\x80"), true, 0, 0, false},
		// MAXUTF itself (u02: char(0x7FFFFFFF) == FD BF BF BF BF BF) decodes
		// back in lax mode: the 0xFD lead drives count=5, res |= 0x20<<25.
		{"maxutf-lax", []byte("\xFD\xBF\xBF\xBF\xBF\xBF"), false, 0x7FFFFFFF, 6, true},
		{"maxutf-strict", []byte("\xFD\xBF\xBF\xBF\xBF\xBF"), true, 0, 0, false},
		// Six-byte forms: only c >= 0xFE is rejected outright; a 0xFC lead
		// (count=5) passes the limits table when the continuation bits carry
		// res >= limits[5] — lax decodes it, strict rejects it (above MAXUNICODE).
		{"six-byte-lax", []byte("\xFC\x88\x80\x80\x80\x80"), false, 0x8000000, 6, true},
		{"six-byte-strict", []byte("\xFC\x88\x80\x80\x80\x80"), true, 0, 0, false},
		// Surrogates: strict rejects, lax accepts (u04 o12/o13, u09 L21).
		{"surrogate-lax", []byte("\xED\xA0\x80"), false, 0xD800, 3, true},
		{"surrogate-strict", []byte("\xED\xA0\x80"), true, 0, 0, false},
		// Above MAXUNICODE: strict rejects, lax accepts (u04 o14/o15).
		{"above-lax", []byte("\xF4\x90\x80\x80"), false, 0x110000, 4, true},
		{"above-strict", []byte("\xF4\x90\x80\x80"), true, 0, 0, false},
		// Structural rejections — mode-INDEPENDENT (u03 o18-o20, u04 o16):
		// overlong forms via the limits table.
		{"overlong-2-lax", []byte("\xC0\x80"), false, 0, 0, false},
		{"overlong-2b-lax", []byte("\xC0\xAF"), false, 0, 0, false},
		{"overlong-3-lax", []byte("\xE0\x80\x80"), false, 0, 0, false},
		{"overlong-3-strict", []byte("\xE0\x80\x80"), true, 0, 0, false},
		// A bare continuation lead: count == 0, res < limits[0] (~0).
		{"bare-cont-lax", []byte("\x80"), false, 0, 0, false},
		{"bare-cont-strict", []byte("\x80"), true, 0, 0, false},
		// Truncated sequences: the continuation read hits the NUL mirror.
		{"truncated-2-lax", []byte("\xC2"), false, 0, 0, false},
		{"truncated-3-lax", []byte("\xE4\xB8"), false, 0, 0, false},
		// c >= 0xFE: "would need six or more continuation bytes".
		{"fe-lead", []byte("\xFE"), false, 0, 0, false},
		{"ff-lead", []byte("\xFF"), false, 0, 0, false},
		// 0xF5 is BELOW the 0xFE cutoff — a three-continuation (four-byte)
		// lead: res = 0x28<<15 = 0x140000, above MAXUNICODE (strict rejects,
		// lax accepts). The mode-independent cutoff is only 0xFE/0xFF.
		{"f5-lead-lax", []byte("\xF5\x80\x80\x80"), false, 0x140000, 4, true},
		{"f5-lead-strict", []byte("\xF5\x80\x80\x80"), true, 0, 0, false},
		// A non-cont byte where a continuation is required.
		{"bad-cont-lax", []byte("\xC2\x41"), false, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, next, ok := utf8Decode(c.b, 0, c.strict)
			if ok != c.wantOK || code != c.wantCode || next != c.wantNext {
				t.Errorf("utf8Decode(%v, strict=%v) = (%#x, %d, %v), want (%#x, %d, %v)",
					c.b, c.strict, code, next, ok, c.wantCode, c.wantNext, c.wantOK)
			}
		})
	}
}

// ---- lutf8lib.c:47-51 u_posrelat (differs from lstrlib's posrelat) ----

func TestPosRelat(t *testing.T) {
	cases := []struct {
		pos, length, want int64
	}{
		{0, 3, 0},             // probes u03 o9: len("abc",0) -> initial OOB (clip to 0)
		{-1, 3, 3},            // len("abc",-2) = 2 implies relat(-2,3) = 2 (u03 o6)
		{-2, 3, 2},            //
		{-3, 3, 1},            //
		{-4, 3, 0},            // u04 o9: codepoint("abc",-4) -> #2 out of bounds
		{5, 3, 5},             // pass-through
		{0, 0, 0},             // empty string
		{-1, 0, 0},            // 0u - (-1) = 1 > 0 -> clip 0
		{-1, 1, 1},            //
		{math.MinInt64, 3, 0}, // unsigned wrap: magnitude > length -> 0
		{math.MinInt64, 0, 0}, //
	}
	for _, c := range cases {
		if got := posRelat(c.pos, c.length); got != c.want {
			t.Errorf("posRelat(%d, %d) = %d, want %d", c.pos, c.length, got, c.want)
		}
	}
}

// ---- utfchar / pushutfchar (lutf8lib.c:157-182; u02 capture) ----

func TestCharNative(t *testing.T) {
	runCases(t, CharNative, []callCase{
		// Success boundary matrix (u02 o1-o17).
		{name: "65-A", args: []value.Value{value.Int(65)}, want: []value.Value{value.Str("A")}},
		{name: "0-nul", args: []value.Value{value.Int(0)}, want: []value.Value{value.Str("\x00")}},
		{name: "0x80", args: []value.Value{value.Int(0x80)}, want: []value.Value{value.Str("\xC2\x80")}},
		{name: "0x800", args: []value.Value{value.Int(0x800)}, want: []value.Value{value.Str("\xE0\xA0\x80")}},
		{name: "0x10000", args: []value.Value{value.Int(0x10000)}, want: []value.Value{value.Str("\xF0\x90\x80\x80")}},
		{name: "0x10FFFF", args: []value.Value{value.Int(0x10FFFF)}, want: []value.Value{value.Str("\xF4\x8F\xBF\xBF")}},
		{name: "0x110000-above", args: []value.Value{value.Int(0x110000)}, want: []value.Value{value.Str("\xF4\x90\x80\x80")}},
		{name: "0x7FFFFFFF-maxutf", args: []value.Value{value.Int(0x7FFFFFFF)}, want: []value.Value{value.Str("\xFD\xBF\xBF\xBF\xBF\xBF")}},
		{name: "intmax-legal", args: []value.Value{value.Int(2147483647)}, want: []value.Value{value.Str("\xFD\xBF\xBF\xBF\xBF\xBF")}}, // u02 o20
		{name: "0xD800-surrogate", args: []value.Value{value.Int(0xD800)}, want: []value.Value{value.Str("\xED\xA0\x80")}},
		{name: "zero-args-empty", args: nil, want: []value.Value{value.Str("")}}, // u02 o14
		{name: "multi-abc", args: []value.Value{value.Int(65), value.Int(66), value.Int(67)}, want: []value.Value{value.Str("ABC")}},
		{name: "string-coercion", args: []value.Value{value.Str("65")}, want: []value.Value{value.Str("A")}},  // u02 o16
		{name: "float-integral", args: []value.Value{value.Float(65.0)}, want: []value.Value{value.Str("A")}}, // u02 o17
		// Error vocabulary (u02 o18-o27; bare-state C-boundary names).
		{name: "65.5-no-int-rep", args: []value.Value{value.Float(65.5)},
			wantErr: "bad argument #1 to 'utf8.char' (number has no integer representation)"},
		{name: "0x80000000-out-of-range", args: []value.Value{value.Int(0x80000000)},
			wantErr: "bad argument #1 to 'utf8.char' (value out of range)"},
		{name: "minus-one-wraps-out-of-range", args: []value.Value{value.Int(-1)},
			wantErr: "bad argument #1 to 'utf8.char' (value out of range)"},
		{name: "mininteger-out-of-range", args: []value.Value{value.Int(math.MinInt64)},
			wantErr: "bad argument #1 to 'utf8.char' (value out of range)"},
		{name: "string-x", args: []value.Value{value.Str("x")},
			wantErr: "bad argument #1 to 'utf8.char' (number expected, got string)"},
		{name: "true", args: []value.Value{value.Bool(true)},
			wantErr: "bad argument #1 to 'utf8.char' (number expected, got boolean)"},
		{name: "nil", args: []value.Value{value.Nil()},
			wantErr: "bad argument #1 to 'utf8.char' (number expected, got nil)"},
		{name: "first-bad-1.5", args: []value.Value{value.Float(1.5), value.Int(66)},
			wantErr: "bad argument #1 to 'utf8.char' (number has no integer representation)"}, // u02 o26
		{name: "second-bad-nil", args: []value.Value{value.Int(65), value.Nil()},
			wantErr: "bad argument #2 to 'utf8.char' (number expected, got nil)"}, // u02 o27
		{name: "second-bad-string", args: []value.Value{value.Int(65), value.Str("x")},
			wantErr: "bad argument #2 to 'utf8.char' (number expected, got string)"},
		{name: "inf-no-int-rep", args: []value.Value{value.Float(math.Inf(1))},
			wantErr: "bad argument #1 to 'utf8.char' (number has no integer representation)"}, // u09 L17
		{name: "2^62-out-of-range", args: []value.Value{value.Float(4611686018427387904)},
			wantErr: "bad argument #1 to 'utf8.char' (value out of range)"}, // u09 L16 (exact float passes F2Ieq, fails MAXUTF)
	})
}

// ---- utflen (lutf8lib.c:98-121; u03 capture) ----

func TestLenNative(t *testing.T) {
	runCases(t, LenNative, []callCase{
		// Count matrix (u03 o1-o8).
		{name: "abc", args: []value.Value{value.Str("abc")}, want: []value.Value{value.Int(3)}},
		{name: "empty", args: []value.Value{value.Str("")}, want: []value.Value{value.Int(0)}},
		{name: "two-byte", args: []value.Value{value.Str("a\xC2\xA2")}, want: []value.Value{value.Int(2)}},
		{name: "cjk", args: []value.Value{value.Str("中文")}, want: []value.Value{value.Int(2)}},
		{name: "from-2", args: []value.Value{value.Str("abc"), value.Int(2)}, want: []value.Value{value.Int(2)}},
		{name: "neg2", args: []value.Value{value.Str("abc"), value.Int(-2)}, want: []value.Value{value.Int(2)}}, // relat(-2,3)=2
		{name: "inverted", args: []value.Value{value.Str("abc"), value.Int(2), value.Int(1)}, want: []value.Value{value.Int(0)}},
		{name: "j-zero", args: []value.Value{value.Str("abc"), value.Int(1), value.Int(0)}, want: []value.Value{value.Int(0)}},
		// Bounds errors (u03 o9-o11; u_posrelat clips to 0, NOT 1).
		{name: "i-zero", args: []value.Value{value.Str("abc"), value.Int(0)},
			wantErr: "bad argument #2 to 'utf8.len' (initial position out of bounds)"},
		{name: "i-past-end", args: []value.Value{value.Str("abc"), value.Int(5)},
			wantErr: "bad argument #2 to 'utf8.len' (initial position out of bounds)"},
		{name: "i-neg10-clips-0", args: []value.Value{value.Str("abc"), value.Int(-10)},
			wantErr: "bad argument #2 to 'utf8.len' (initial position out of bounds)"}, // u03 o28
		{name: "j-past-end", args: []value.Value{value.Str("abc"), value.Int(1), value.Int(99)},
			wantErr: "bad argument #3 to 'utf8.len' (final position out of bounds)"},
		// Fail + position: ill-formed sequences (u03 o12-o22).
		{name: "truncated-2", args: []value.Value{value.Str("\xC2")},
			want: []value.Value{value.Nil(), value.Int(1)}},
		{name: "truncated-2-lax", args: []value.Value{value.Str("\xC2"), value.Nil(), value.Nil(), value.Bool(true)},
			want: []value.Value{value.Nil(), value.Int(1)}}, // structural: lax does not help
		{name: "surrogate-strict", args: []value.Value{value.Str("\xED\xA0\x80")},
			want: []value.Value{value.Nil(), value.Int(1)}},
		{name: "surrogate-lax", args: []value.Value{value.Str("\xED\xA0\x80"), value.Nil(), value.Nil(), value.Bool(true)},
			want: []value.Value{value.Int(1)}}, // u03 o15
		{name: "above-strict", args: []value.Value{value.Str("\xF4\x90\x80\x80")},
			want: []value.Value{value.Nil(), value.Int(1)}},
		{name: "above-lax", args: []value.Value{value.Str("\xF4\x90\x80\x80"), value.Nil(), value.Nil(), value.Bool(true)},
			want: []value.Value{value.Int(1)}}, // u03 o17
		{name: "overlong-lax", args: []value.Value{value.Str("\xC0\x80"), value.Nil(), value.Nil(), value.Bool(true)},
			want: []value.Value{value.Nil(), value.Int(1)}}, // u03 o18: limits are structural
		{name: "overlong-af-lax", args: []value.Value{value.Str("\xC0\xAF"), value.Nil(), value.Nil(), value.Bool(true)},
			want: []value.Value{value.Nil(), value.Int(1)}}, // u03 o19
		{name: "truncated-3", args: []value.Value{value.Str("\xE4\xB8")},
			want: []value.Value{value.Nil(), value.Int(1)}}, // u03 o20 (summary said nil,3 — misaligned; capture says nil,1)
		{name: "start-semantics-1-2", args: []value.Value{value.Str("ab\xC2\x41"), value.Int(1), value.Int(2)},
			want: []value.Value{value.Int(2)}}, // u03 o21: [1,2] = "ab"
		{name: "start-semantics-1-3", args: []value.Value{value.Str("ab\xC2\x41"), value.Int(1), value.Int(3)},
			want: []value.Value{value.Nil(), value.Int(3)}}, // u03 o22: fail + position of the bad byte
		{name: "cjk-start-2-2", args: []value.Value{value.Str("中文"), value.Int(2), value.Int(2)},
			want: []value.Value{value.Nil(), value.Int(2)}}, // u03 o29: 文 starts at byte 4
		{name: "cjk-start-1-2", args: []value.Value{value.Str("中文"), value.Int(1), value.Int(2)},
			want: []value.Value{value.Int(1)}}, // u03 o30: only 中 starts in [1,2]
		// Coercion + error vocabulary (u03 o23-o27; u09 L12/L13).
		{name: "number-coercion", args: []value.Value{value.Int(42)}, want: []value.Value{value.Int(2)}},
		{name: "string-coercion", args: []value.Value{value.Str("1.5")}, want: []value.Value{value.Int(3)}},
		{name: "true", args: []value.Value{value.Bool(true)},
			wantErr: "bad argument #1 to 'utf8.len' (string expected, got boolean)"},
		{name: "i-1.5", args: []value.Value{value.Str("abc"), value.Float(1.5)},
			wantErr: "bad argument #2 to 'utf8.len' (number has no integer representation)"},
		{name: "i-inf", args: []value.Value{value.Str("abc"), value.Float(math.Inf(1))},
			wantErr: "bad argument #2 to 'utf8.len' (number has no integer representation)"}, // u09 L12
		{name: "i-nan", args: []value.Value{value.Str("abc"), value.Float(math.NaN())},
			wantErr: "bad argument #2 to 'utf8.len' (number has no integer representation)"}, // u09 L13
		{name: "j-string", args: []value.Value{value.Str("abc"), value.Nil(), value.Str("x")},
			wantErr: "bad argument #3 to 'utf8.len' (number expected, got string)"},
		// lax truthiness: 0 is truthy in Lua (u09 L19: surrogate + lax-0 -> 1).
		{name: "lax-zero-truthy", args: []value.Value{value.Str("\xED\xA0\x80"), value.Nil(), value.Nil(), value.Int(0)},
			want: []value.Value{value.Int(1)}},
		{name: "lax-false-strict", args: []value.Value{value.Str("\xED\xA0\x80"), value.Nil(), value.Nil(), value.Bool(false)},
			want: []value.Value{value.Nil(), value.Int(1)}}, // u09 L20
	})
}

// ---- codepoint (lutf8lib.c:128-154; u04 + u09 captures) ----

func TestCodepointNative(t *testing.T) {
	runCases(t, CodepointNative, []callCase{
		// Interval semantics (u04 o1-o6): j defaults to i; empty interval.
		{name: "single-a", args: []value.Value{value.Str("a")}, want: []value.Value{value.Int(97)}},
		{name: "j-defaults-to-i", args: []value.Value{value.Str("abc")}, want: []value.Value{value.Int(97)}},
		{name: "full-interval", args: []value.Value{value.Str("abc"), value.Int(1), value.Int(3)},
			want: []value.Value{value.Int(97), value.Int(98), value.Int(99)}},
		{name: "from-2", args: []value.Value{value.Str("abc"), value.Int(2)}, want: []value.Value{value.Int(98)}},
		{name: "neg1", args: []value.Value{value.Str("abc"), value.Int(-1)}, want: []value.Value{value.Int(99)}},
		{name: "empty-interval", args: []value.Value{value.Str("abc"), value.Int(3), value.Int(1)}, want: nil},
		// Bounds errors (u04 o7-o9).
		{name: "i-zero", args: []value.Value{value.Str("abc"), value.Int(0)},
			wantErr: "bad argument #2 to 'utf8.codepoint' (out of bounds)"},
		{name: "j-past-end", args: []value.Value{value.Str("abc"), value.Int(4)},
			wantErr: "bad argument #3 to 'utf8.codepoint' (out of bounds)"},
		{name: "i-neg4-clips-0", args: []value.Value{value.Str("abc"), value.Int(-4)},
			wantErr: "bad argument #2 to 'utf8.codepoint' (out of bounds)"},
		// Structural invalidity: bare libError, no argument decoration (u04 o10-o11).
		{name: "truncated", args: []value.Value{value.Str("\xC2")},
			wantErr: "invalid UTF-8 code"},
		{name: "truncated-lax", args: []value.Value{value.Str("\xC2"), value.Int(1), value.Int(1), value.Bool(true)},
			wantErr: "invalid UTF-8 code"},
		// lax relaxes only the range checks (u04 o12-o16).
		{name: "surrogate-lax", args: []value.Value{value.Str("\xED\xA0\x80"), value.Int(1), value.Int(1), value.Bool(true)},
			want: []value.Value{value.Int(55296)}},
		{name: "surrogate-strict", args: []value.Value{value.Str("\xED\xA0\x80")},
			wantErr: "invalid UTF-8 code"},
		{name: "above-lax", args: []value.Value{value.Str("\xF4\x90\x80\x80"), value.Int(1), value.Int(1), value.Bool(true)},
			want: []value.Value{value.Int(1114112)}},
		{name: "above-strict", args: []value.Value{value.Str("\xF4\x90\x80\x80")},
			wantErr: "invalid UTF-8 code"},
		{name: "overlong-lax", args: []value.Value{value.Str("\xC0\x80"), value.Int(1), value.Int(1), value.Bool(true)},
			wantErr: "invalid UTF-8 code"}, // limits are structural in both modes
		// START semantics (u04 o17): only 中 starts in [1,2].
		{name: "cjk-start", args: []value.Value{value.Str("中文"), value.Int(1), value.Int(2)},
			want: []value.Value{value.Int(20013)}},
		// Coercion + error vocabulary (u04 o18-o23; u09 L14).
		{name: "i-string", args: []value.Value{value.Str("abc"), value.Str("2")}, want: []value.Value{value.Int(98)}},
		{name: "j-string", args: []value.Value{value.Str("abc"), value.Int(1), value.Str("3")},
			want: []value.Value{value.Int(97), value.Int(98), value.Int(99)}},
		{name: "i-string-x", args: []value.Value{value.Str("abc"), value.Str("x")},
			wantErr: "bad argument #2 to 'utf8.codepoint' (number expected, got string)"},
		{name: "number-coercion", args: []value.Value{value.Int(42)}, want: []value.Value{value.Int(52)}},
		{name: "true", args: []value.Value{value.Bool(true)},
			wantErr: "bad argument #1 to 'utf8.codepoint' (string expected, got boolean)"},
		{name: "j-1.5", args: []value.Value{value.Str("abc"), value.Int(1), value.Float(1.5)},
			wantErr: "bad argument #3 to 'utf8.codepoint' (number has no integer representation)"},
		{name: "j-inf", args: []value.Value{value.Str("abc"), value.Int(1), value.Float(math.Inf(1))},
			wantErr: "bad argument #3 to 'utf8.codepoint' (number has no integer representation)"}, // u09 L14
	})
}

// TestCodepointNativeStackOverflow pins the luaL_checkstack arm (u09 L10/L11):
// a slice whose upper bound of returns exceeds the stack budget raises the
// official "stack overflow (string slice too long)" — golua54's MaxStack is
// LUAI_MAXSTACK (state.go:88), the same 1,000,000 the official lua_checkstack
// enforces, so the clearly-over (1.1M) and clearly-under (1K) cases agree.
func TestCodepointNativeStackOverflow(t *testing.T) {
	big := strings.Repeat("a", 1100000)
	_, err := callRuns(t, CodepointNative, value.Str(big), value.Int(1), value.Int(1100000))
	if err == nil {
		t.Fatal("expected a stack overflow error, got success")
	}
	if msg := luaErrMsg(err); msg != "stack overflow (string slice too long)" {
		t.Errorf("error = %q, want %q", msg, "stack overflow (string slice too long)")
	}
	// The 1000-char slice succeeds with 1000 results (u09 L11).
	got, err := callRuns(t, CodepointNative, value.Str(strings.Repeat("a", 1000)), value.Int(1), value.Int(1000))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1000 {
		t.Fatalf("got %d results, want 1000", len(got))
	}
	for _, v := range got {
		if !value.Equal(v, value.Int(97)) {
			t.Fatalf("result = %s, want 97", render(v))
		}
	}
}

// ---- byteoffset (lutf8lib.c:189-227; u05 + u09 captures) ----

func TestOffsetNative(t *testing.T) {
	runCases(t, OffsetNative, []callCase{
		// Forward walk (u05 o1-o4).
		{name: "abc-1", args: []value.Value{value.Str("abc"), value.Int(1)}, want: []value.Value{value.Int(1)}},
		{name: "abc-3", args: []value.Value{value.Str("abc"), value.Int(3)}, want: []value.Value{value.Int(3)}},
		{name: "abc-0", args: []value.Value{value.Str("abc"), value.Int(0)}, want: []value.Value{value.Int(1)}},
		{name: "abc-0-i2", args: []value.Value{value.Str("abc"), value.Int(0), value.Int(2)}, want: []value.Value{value.Int(2)}},
		// Backward walk (u05 o5-o8).
		{name: "abc-neg1", args: []value.Value{value.Str("abc"), value.Int(-1)}, want: []value.Value{value.Int(3)}},
		{name: "abc-neg2", args: []value.Value{value.Str("abc"), value.Int(-2)}, want: []value.Value{value.Int(2)}},
		{name: "abc-neg3", args: []value.Value{value.Str("abc"), value.Int(-3)}, want: []value.Value{value.Int(1)}},
		{name: "abc-neg4-fail", args: []value.Value{value.Str("abc"), value.Int(-4)}, want: []value.Value{value.Nil()}},
		// One-past-end results are yielded as-is by the official walk (u05 o9-o10).
		{name: "abc-4-one-past-end", args: []value.Value{value.Str("abc"), value.Int(4)}, want: []value.Value{value.Int(4)}},
		{name: "abc-5-fail", args: []value.Value{value.Str("abc"), value.Int(5)}, want: []value.Value{value.Nil()}},
		// Multi-byte walks (u05 o11-o13).
		{name: "cent-2", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(2)}, want: []value.Value{value.Int(2)}},
		{name: "cent-3", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(3)}, want: []value.Value{value.Int(4)}},
		{name: "cent-4-fail", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(4)}, want: []value.Value{value.Nil()}},
		{name: "cent-n0-lead", args: []value.Value{value.Str("\xC2\xA2a"), value.Int(0)}, want: []value.Value{value.Int(1)}},
		// CJK (u05 o15-o17): 文 starts at byte 4, 中 at byte 1.
		{name: "cjk-2", args: []value.Value{value.Str("中文"), value.Int(2)}, want: []value.Value{value.Int(4)}},
		{name: "cjk-neg1", args: []value.Value{value.Str("中文"), value.Int(-1)}, want: []value.Value{value.Int(4)}},
		{name: "cjk-neg2", args: []value.Value{value.Str("中文"), value.Int(-2)}, want: []value.Value{value.Int(1)}},
		// Bounds errors (u05 o18, o33).
		{name: "i-zero", args: []value.Value{value.Str("abc"), value.Int(0), value.Int(0)},
			wantErr: "bad argument #3 to 'utf8.offset' (position out of bounds)"},
		{name: "i-zero-i5", args: []value.Value{value.Str("abc"), value.Int(0), value.Int(5)},
			wantErr: "bad argument #3 to 'utf8.offset' (position out of bounds)"},
		// i = len+1 is legal (the bounds check is --posi <= len; the NUL slot
		// passes) — u05 o19-o21.
		{name: "i-4-n1", args: []value.Value{value.Str("abc"), value.Int(1), value.Int(4)}, want: []value.Value{value.Int(4)}},
		{name: "i-4-n0", args: []value.Value{value.Str("abc"), value.Int(0), value.Int(4)}, want: []value.Value{value.Int(4)}},
		{name: "i-4-n2-fail", args: []value.Value{value.Str("abc"), value.Int(2), value.Int(4)}, want: []value.Value{value.Nil()}},
		// Multi-byte with explicit i (u05 o23-o26).
		{name: "cent-i2-n1", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(1), value.Int(2)}, want: []value.Value{value.Int(2)}},
		{name: "cent-cont-start", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(1), value.Int(3)},
			wantErr: "initial position is a continuation byte"}, // bare libError, no arg name
		{name: "cent-i2-n2", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(2), value.Int(2)}, want: []value.Value{value.Int(4)}},
		{name: "cent-i3-n2-fail", args: []value.Value{value.Str("a\xC2\xA2"), value.Int(3), value.Int(2)}, want: []value.Value{value.Nil()}},
		// Coercion + error vocabulary (u05 o27-o30, o36; u09 L15).
		{name: "n-string", args: []value.Value{value.Str("abc"), value.Str("2")}, want: []value.Value{value.Int(2)}},
		{name: "s-number", args: []value.Value{value.Int(42), value.Int(1)}, want: []value.Value{value.Int(1)}},
		{name: "n-string-x", args: []value.Value{value.Str("abc"), value.Str("x")},
			wantErr: "bad argument #2 to 'utf8.offset' (number expected, got string)"},
		{name: "n-1.5", args: []value.Value{value.Str("abc"), value.Float(1.5)},
			wantErr: "bad argument #2 to 'utf8.offset' (number has no integer representation)"},
		{name: "n-inf", args: []value.Value{value.Str("abc"), value.Float(math.Inf(1))},
			wantErr: "bad argument #2 to 'utf8.offset' (number has no integer representation)"}, // u09 L15
		{name: "n-missing", args: []value.Value{value.Str("abc")},
			wantErr: "bad argument #2 to 'utf8.offset' (number expected, got no value)"}, // u05 o36
		// Negative-i interplay (u05 o31-o32, o34).
		{name: "n0-i-neg1", args: []value.Value{value.Str("abc"), value.Int(0), value.Int(-1)}, want: []value.Value{value.Int(3)}},
		{name: "neg1-i1-fail", args: []value.Value{value.Str("abc"), value.Int(-1), value.Int(1)}, want: []value.Value{value.Nil()}},
		// Empty string (u05 o34-o35): the NUL slot is a legal i = 1.
		{name: "empty-1", args: []value.Value{value.Str(""), value.Int(1)}, want: []value.Value{value.Int(1)}},
		{name: "empty-0", args: []value.Value{value.Str(""), value.Int(0)}, want: []value.Value{value.Int(1)}},
	})
}

// ---- iter_codes / iter_aux (lutf8lib.c:230-268; u06 + u09 captures) ----

func TestCodesNative(t *testing.T) {
	// The call-time shape (u06 o25-o26): iterator function + string + 0.
	got, err := callRuns(t, CodesNative, value.Str("abc"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("codes returned %d results, want 3", len(got))
	}
	if got[0].Kind() != value.KindFunction {
		t.Errorf("codes()[1] = %s, want a function", got[0].TypeName())
	}
	if !value.Equal(got[1], value.Str("abc")) {
		t.Errorf("codes()[2] = %s, want \"abc\"", render(got[1]))
	}
	if !value.Equal(got[2], value.Int(0)) {
		t.Errorf("codes()[3] = %s, want 0", render(got[2]))
	}
	// Number coercion replaces the slot (u06 o6-o7: codes(42) iterates "42").
	got, err = callRuns(t, CodesNative, value.Int(42))
	if err != nil {
		t.Fatal(err)
	}
	if !value.Equal(got[1], value.Str("42")) {
		t.Errorf("codes(42)[2] = %s, want \"42\"", render(got[1]))
	}
	// The empty string passes the first-byte argcheck (u06 o5: 0 iterations).
	if _, err := callRuns(t, CodesNative, value.Str("")); err != nil {
		t.Errorf("codes(\"\") raised %v, want success", err)
	}
	// Call-time errors (u06 o8-o9).
	runCases(t, CodesNative, []callCase{
		{name: "cont-first-byte", args: []value.Value{value.Str("\x80abc")},
			wantErr: "bad argument #1 to 'utf8.codes' (invalid UTF-8 code)"},
		{name: "true", args: []value.Value{value.Bool(true)},
			wantErr: "bad argument #1 to 'utf8.codes' (string expected, got boolean)"},
	})
	// The lax arg selection is behavioral: codes(s, 0) — 0 is truthy (u09
	// L21) — picks the lax iterator, so the surrogate decodes; codes(s, false)
	// picks the strict iterator and the first call raises. Drive the returned
	// closure through the real call machinery (State.Call).
	iterLax := codesIterator(t, "\xED\xA0\x80", value.Int(0))
	res, err := callValue(t, iterLax, 2, value.Str("\xED\xA0\x80"), value.Int(0))
	if err != nil {
		t.Fatalf("lax iteration raised %v, want (1, 55296)", err)
	}
	if len(res) != 2 || !value.Equal(res[0], value.Int(1)) || !value.Equal(res[1], value.Int(55296)) {
		t.Errorf("lax step = (%s, %s), want (1, 55296)", render(res[0]), render(res[1]))
	}
	iterStrict := codesIterator(t, "\xED\xA0\x80", value.Bool(false))
	if _, err := callValue(t, iterStrict, 2, value.Str("\xED\xA0\x80"), value.Int(0)); err == nil {
		t.Error("strict iteration of a surrogate succeeded, want an error")
	} else if msg := luaErrMsg(err); msg != "invalid UTF-8 code" {
		t.Errorf("strict error = %q, want %q", msg, "invalid UTF-8 code")
	}
}

// codesIterator returns the iterator value codes() produces for (s, laxArg).
func codesIterator(t *testing.T, s string, laxArg value.Value) value.Value {
	t.Helper()
	got, err := callRuns(t, CodesNative, value.Str(s), laxArg)
	if err != nil {
		t.Fatal(err)
	}
	return got[0]
}

// iterate drives an iterator native to exhaustion (the manual protocol of
// u06 o17-o21 / u09): first control 0, then each returned position.
func iterate(t *testing.T, fn runtime.NativeFunc, s string) ([][2]int64, []error) {
	t.Helper()
	var pairs [][2]int64
	var errs []error
	pos := value.Int(0)
	for {
		res, err := callRuns(t, fn, value.Str(s), pos)
		if err != nil {
			errs = append(errs, err)
			return pairs, errs
		}
		if len(res) == 0 {
			return pairs, errs
		}
		if len(res) != 2 {
			t.Fatalf("iterator returned %d results, want 2 or 0", len(res))
		}
		pairs = append(pairs, [2]int64{res[0].Int(), res[1].Int()})
		pos = res[0]
	}
}

func TestCodesIteration(t *testing.T) {
	// u06 o1-o4: "až€中" -> (1,97) (2,382) (4,8364) (7,20013).
	pairs, errs := iterate(t, IterAuxStrictNative, "a\xC5\xBE\xe2\x82\xac\xe4\xb8\xad")
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := [][2]int64{{1, 97}, {2, 382}, {4, 8364}, {7, 20013}}
	if len(pairs) != len(want) {
		t.Fatalf("got %d pairs, want %d", len(pairs), len(want))
	}
	for i := range pairs {
		if pairs[i] != want[i] {
			t.Errorf("pair #%d = %v, want %v", i+1, pairs[i], want[i])
		}
	}
	// u06 o5: the empty string iterates zero times (codes() itself succeeds).
	pairs, errs = iterate(t, IterAuxStrictNative, "")
	if len(errs) != 0 || len(pairs) != 0 {
		t.Errorf("empty iteration = %d pairs, errs %v; want 0 pairs, no errors", len(pairs), errs)
	}
	// u06 o6-o7: codes(42) iterates "42".
	pairs, _ = iterate(t, IterAuxStrictNative, "42")
	if len(pairs) != 2 || pairs[0] != [2]int64{1, 52} || pairs[1] != [2]int64{2, 50} {
		t.Errorf("42 iteration = %v, want [(1 52) (2 50)]", pairs)
	}
	// Mid-iteration structural error (u06 o10-o11, o13-o16): the first pairs
	// come back, then "invalid UTF-8 code" (bare in the bare state; the probe
	// captures the decorated "u06.lua:N: " Lua-frame form).
	pairs, errs = iterate(t, IterAuxStrictNative, "ab\xC2\x41")
	if len(pairs) != 2 || pairs[0] != [2]int64{1, 97} || pairs[1] != [2]int64{2, 98} {
		t.Fatalf("pairs before error = %v, want [(1 97) (2 98)]", pairs)
	}
	if len(errs) != 1 || luaErrMsg(errs[0]) != "invalid UTF-8 code" {
		t.Errorf("mid-iteration error = %v, want \"invalid UTF-8 code\"", errs)
	}
	// codes("\xC2") succeeds at CALL time (u06 o13); the error surfaces on the
	// first iterator call.
	if _, err := callRuns(t, CodesNative, value.Str("\xC2")); err != nil {
		t.Errorf("codes(\"\\xC2\") raised %v, want success (argcheck sees a lead byte)", err)
	}
	pairs, errs = iterate(t, IterAuxStrictNative, "\xC2")
	if len(pairs) != 0 || len(errs) != 1 || luaErrMsg(errs[0]) != "invalid UTF-8 code" {
		t.Errorf("truncated iteration = %d pairs, errs %v; want 0 pairs + invalid UTF-8 code", len(pairs), errs)
	}
	// A leading continuation byte is skipped, not an error (u06 o22-o23:
	// f("\x80", 0) -> 0 values, pcall true only).
	res, err := callRuns(t, IterAuxStrictNative, value.Str("\x80"), value.Int(0))
	if err != nil {
		t.Fatalf("cont-skip raised %v, want 0 values", err)
	}
	if len(res) != 0 {
		t.Errorf("cont-skip returned %d results, want 0", len(res))
	}
	// lax iterators (u06 o11-o12, o24): surrogates and >U+10FFFF decode.
	pairs, errs = iterate(t, IterAuxLaxNative, "\xED\xA0\x80")
	if len(errs) != 0 || len(pairs) != 1 || pairs[0] != [2]int64{1, 55296} {
		t.Errorf("lax surrogate = %v, errs %v; want [(1 55296)]", pairs, errs)
	}
	pairs, errs = iterate(t, IterAuxLaxNative, "\xF4\x90\x80\x80")
	if len(errs) != 0 || len(pairs) != 1 || pairs[0] != [2]int64{1, 1114112} {
		t.Errorf("lax above = %v, errs %v; want [(1 1114112)]", pairs, errs)
	}
	// strict on the same inputs raises (u09 L22).
	if _, errs := iterate(t, IterAuxStrictNative, "\xED\xA0\x80"); len(errs) != 1 ||
		luaErrMsg(errs[0]) != "invalid UTF-8 code" {
		t.Errorf("strict surrogate = %v; want one invalid UTF-8 code error", errs)
	}
}

// TestCodesControlCoercion pins the lua_tointeger control-variable path
// (iter_aux, lutf8lib.c:235 — NOT checkinteger): a failed conversion reads 0
// (restart), a negative wraps to huge unsigned (iteration ends), strings
// coerce through the exact-integral path (LUA_FLOORN2I defaults to F2Ieq,
// lvm.h:35-36 — u09 L1-L7).
func TestCodesControlCoercion(t *testing.T) {
	abc := value.Str("abc")
	// u09 L1: string "2" coerces -> position 3, code 'c'.
	res, err := callRuns(t, IterAuxStrictNative, abc, value.Str("2"))
	if err != nil || len(res) != 2 || res[0].Int() != 3 || res[1].Int() != 99 {
		t.Fatalf("it(s,\"2\") = %s, want (3, 99); err = %v", renderAll(res), err)
	}
	// u09 L2-L7: "3.5"/3.5/-2.5/true/nil/missing all read 0 -> restart.
	restartCases := []struct {
		name string
		arg  value.Value
		omit bool
	}{
		{name: "string-3.5", arg: value.Str("3.5")},
		{name: "float-3.5", arg: value.Float(3.5)},
		{name: "float-neg-2.5", arg: value.Float(-2.5)},
		{name: "true", arg: value.Bool(true)},
		{name: "nil", arg: value.Nil()},
		{name: "missing", omit: true},
	}
	for _, c := range restartCases {
		t.Run(c.name, func(t *testing.T) {
			var args []value.Value
			if c.omit {
				args = []value.Value{abc}
			} else {
				args = []value.Value{abc, c.arg}
			}
			res, err := callRuns(t, IterAuxStrictNative, args...)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(res) != 2 || res[0].Int() != 1 || res[1].Int() != 97 {
				t.Errorf("restart step = (%s), want (1, 97)", renderAll(res))
			}
		})
	}
	// u06 o18-o21: manual protocol — f(s,1) -> (2,98); f(s,3) and f(s,-5) end.
	res, err = callRuns(t, IterAuxStrictNative, abc, value.Int(1))
	if err != nil || len(res) != 2 || res[0].Int() != 2 || res[1].Int() != 98 {
		t.Fatalf("it(s,1) = %v; err = %v, want (2, 98)", renderAll(res), err)
	}
	for _, name := range []string{"end-3", "wrap-neg5"} {
		var arg value.Value
		if name == "end-3" {
			arg = value.Int(3) // n == len -> no more
		} else {
			arg = value.Int(-5) // unsigned wrap -> huge -> ends
		}
		res, err = callRuns(t, IterAuxStrictNative, abc, arg)
		if err != nil || len(res) != 0 {
			t.Errorf("%s: (%s, %v); want 0 results, no error", name, renderAll(res), err)
		}
	}
	// u09 L8: the unnamed closure reports "?" — the package.loaded scan fails
	// (lauxlib.c:186-188), in BOTH channels until Phase 10.
	_, err = callRuns(t, IterAuxStrictNative, value.Bool(true), value.Int(0))
	if err == nil {
		t.Fatal("expected a type error, got success")
	}
	if msg := luaErrMsg(err); msg != "bad argument #1 to '?' (string expected, got boolean)" {
		t.Errorf("error = %q, want the '?' shape", msg)
	}
}

// ---- byte predicates (lutf8lib.c:41-43) ----

func TestIsContAndReadByte(t *testing.T) {
	if isCont(0x80) != true || isCont(0xBF) != true || isCont(0x00) != false ||
		isCont(0x41) != false || isCont(0xC2) != false || isCont(0xFF) != false {
		t.Error("isCont disagrees with (c & 0xC0) == 0x80")
	}
	b := []byte{0xC2, 0xA2}
	if readByte(b, 0) != 0xC2 || readByte(b, 1) != 0xA2 {
		t.Error("readByte in-range")
	}
	// Out-of-range reads see the NUL terminator mirror (byte 0).
	if readByte(b, 2) != 0 || readByte(b, -1) != 0 || readByte(b, 1<<30) != 0 {
		t.Error("readByte out-of-range should read 0 (the official '\\0' terminator)")
	}
}
