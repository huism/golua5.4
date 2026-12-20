package string

// STD-002 unit tests for the string library surface — the bare-state pattern
// of the base library tests (NewState + PushMany + direct native call; the
// frame geometry Ci().Func+arg matches the VM call site). Every expected
// value and message below was derived from the official Lua 5.4.9 FIRST
// (golden battery t01/t04/t05/t06/t07 in /tmp/std002, captured from
// ~/code/lua-ref on 2026-12-16), then encoded here; the implementation was
// matched to them, never the reverse.
//
// Bare-state name/error shapes: with no caller frame, funcName takes the
// package.loaded-scan fallback ("string.sub") and libError stays bare —
// exactly the pcall-direct golden shapes (t01/t02). The decorated
// "file:line: " shapes (t04/t07) need a real Lua caller frame and are
// covered by the harness end-to-end runs.

import (
	"errors"
	"testing"
	"time"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
	_ "github.com/huism/golua54/internal/vm" // wires the STD-003 C-API seams (init side effect)
)

// callStr runs the native on a fresh bare state and returns the first result
// as a string. It fails the test on a Go/Lua error — use callBaseErr for
// those.
func callStr(t *testing.T, fn runtime.NativeFunc, args ...value.Value) string {
	t.Helper()
	out := callBase(t, fn, args...)
	if len(out) != 1 {
		t.Fatalf("nresults = %d, want 1", len(out))
	}
	if out[0].Kind() != value.KindString {
		t.Fatalf("result = %v (%s), want string", out[0], out[0].TypeName())
	}
	return out[0].Str()
}

// callBase runs the native on a fresh bare state with the given arguments and
// returns the n results it pushed (the top n stack values).
func callBase(t *testing.T, fn runtime.NativeFunc, args ...value.Value) []value.Value {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	n, err := fn(L)
	if err != nil {
		t.Fatalf("native: %v", err)
	}
	if n < 0 || n > L.GetTop() {
		t.Fatalf("nresults = %d, top = %d", n, L.GetTop())
	}
	start := L.Top() - n
	out := make([]value.Value, n)
	for i := range out {
		out[i] = L.Get(start + i)
	}
	return out
}

// callBaseErr runs the native and returns the Lua error message. Bare-state
// errors arrive bare (ci=0: Where(1) resolves to nothing), matching the
// official's pcall-direct shapes.
func callBaseErr(t *testing.T, fn runtime.NativeFunc, args ...value.Value) string {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany(args); err != nil {
		t.Fatal(err)
	}
	_, err := fn(L)
	if err == nil {
		t.Fatal("want a Lua error")
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	return luaErr.Value.Str()
}

// mkTableStr builds a table value with the given key/value pairs.
func mkTableStr(t *testing.T, kvs ...value.Value) value.Value {
	t.Helper()
	tbl := table.New()
	for i := 0; i+1 < len(kvs); i += 2 {
		if err := tbl.Set(kvs[i], kvs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	return tbl.Wrap()
}

// replFn builds a one-argument replacement function returning a fixed value.
func replFn(t *testing.T, f func(arg value.Value) value.Value) value.Value {
	t.Helper()
	return runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			return 1, L.Push(f(L.Get(L.Ci().Func + 1)))
		},
	})
}

// callIter runs one step of a gmatch iterator on a bare state. It returns the
// results (empty when exhausted) and the Lua error message ("" when none).
// The iterator reads its state from upvalue 3 (the official gmatch_aux,
// lstrlib.c:836), so the call runs over a synthetic frame with the official
// geometry — the closure in the Ci().Func slot (the math rngUpvalCall
// pattern, KI-030): that is the frame the VM call site builds.
func callIter(t *testing.T, iter value.Value) ([]value.Value, string) {
	t.Helper()
	fn, ok := runtime.AsFunction(iter)
	if !ok {
		t.Fatalf("iterator = %v (%s), want function", iter, iter.TypeName())
	}
	L := runtime.NewState()
	if err := L.Push(iter); err != nil {
		t.Fatal(err)
	}
	funcIdx := L.Top() - 1
	L.PushFrame(&runtime.CallInfo{Func: funcIdx, Top: L.Top() + runtime.MinStack})
	n, err := fn.Native(L)
	if err != nil {
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("iterator: %v", err)
		}
		return nil, luaErr.Value.Str()
	}
	out := make([]value.Value, n)
	start := L.Top() - n
	for i := range out {
		out[i] = L.Get(start + i)
	}
	return out, ""
}

// valueString renders a result value for test comparisons (strings as
// themselves, numbers via itoa — v.Str() would panic on non-string kinds).
func valueString(v value.Value) string {
	switch v.Kind() {
	case value.KindString:
		return v.Str()
	case value.KindInt:
		return itoa(v.Int())
	case value.KindFloat:
		return itoa(int64(v.Float()))
	default:
		return v.TypeName()
	}
}

// ---- luaopen_string registration ----

// officialStrlibNames is the official strlib[] registration order
// (lstrlib.c:1829-1848): byte, char, dump, find, format, gmatch, gsub, len,
// lower, match, rep, reverse, sub, upper, pack, packsize, unpack. The table
// is NOT alphabetical; pinning the order catches drift in strlibRegs.
var officialStrlibNames = []string{
	"byte", "char", "dump", "find", "format", "gmatch", "gsub",
	"len", "lower", "match", "rep", "reverse", "sub", "upper",
	"pack", "packsize", "unpack",
}

func TestNewLib(t *testing.T) {
	L := runtime.NewState()
	lib, err := NewLib(L)
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := table.AsTable(lib)
	if !ok {
		t.Fatalf("NewLib = %v, want table", lib)
	}
	// The official strlib[] set (lstrlib.c:1829-1848), complete as of STD-002
	// commit D: every name resolves to a function, in official order.
	for i, r := range strlibRegs {
		v := tbl.Get(value.Str(r.name))
		if v.Kind() != value.KindFunction {
			t.Errorf("string.%s = %v (%s), want function", r.name, v, v.TypeName())
		}
		if want := officialStrlibNames[i]; r.name != want {
			t.Errorf("strlibRegs[%d] = %q, want %q (official order)", i, r.name, want)
		}
	}
	// createmetatable (lstrlib.c:1851-1863): the type-default slot carries
	// the metamethod table, whose __index chains to the library (golden
	// t08 line 1: type(mt)=table, mt==getmetatable(""), type(mt.__index)=
	// table; line 2: mt.__index == string).
	mt := L.StringMetatable()
	if mt == nil {
		t.Fatal("StringMetatable = nil, want the createmetatable table")
	}
	if idx := mt.Get(value.Str("__index")); idx.Kind() != value.KindTable {
		t.Errorf("mt.__index = %v (%s), want the string library table", idx, idx.TypeName())
	} else if tbl2, ok := table.AsTable(idx); !ok || tbl2 != tbl {
		t.Error("mt.__index is not the library table returned by NewLib")
	}
	for _, r := range stringmetamethodsRegs {
		v := mt.Get(value.Str(r.name))
		if v.Kind() != value.KindFunction {
			t.Errorf("mt.%s = %v (%s), want function", r.name, v, v.TypeName())
		}
	}
	// The official's {"__index", NULL} placeholder is overwritten by the
	// library assignment — no nil residue.
	if mt.Get(value.Str("__metatable")).Kind() != value.KindNil {
		t.Error("mt.__metatable set, want nil (unprotected metatable)")
	}
}

// ---- str_len / str_sub (golden t01 lines 3, 5, 6) ----

func TestLenNative(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"hello", 5},
		{"", 0},
		{"a\x00b", 3}, // NUL counts
	}
	for _, c := range cases {
		got := callBase(t, LenNative, value.Str(c.in))
		if got[0].Int() != c.want {
			t.Errorf("len(%q) = %d, want %d", c.in, got[0].Int(), c.want)
		}
	}
	// Number coercion (t01 line 20 shape: byte(42) -> 52).
	got := callBase(t, LenNative, value.Int(42))
	if got[0].Int() != 2 {
		t.Errorf("len(42) = %d, want 2", got[0].Int())
	}
	if got := callBaseErr(t, LenNative, value.Bool(true)); got !=
		"bad argument #1 to 'string.len' (string expected, got boolean)" {
		t.Errorf("len(true) error = %q", got)
	}
}

func TestSubNative(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"start-2", []value.Value{value.Str("abcde"), value.Int(2)}, "bcde"},
		{"start-2-end-4", []value.Value{value.Str("abcde"), value.Int(2), value.Int(4)}, "bcd"},
		{"negative", []value.Value{value.Str("abcde"), value.Int(-3)}, "cde"},
		{"zero", []value.Value{value.Str("abcde"), value.Int(0)}, "abcde"},
		{"start>end", []value.Value{value.Str("abcde"), value.Int(3), value.Int(2)}, ""},
		{"past-end", []value.Value{value.Str("abcde"), value.Int(100)}, ""},
		{"clip-neg", []value.Value{value.Str("abcde"), value.Int(-100), value.Int(-2)}, "abcd"},
		{"string-start", []value.Value{value.Str("abcde"), value.Str("2")}, "bcde"}, // coerced
	}
	for _, c := range cases {
		if got := callStr(t, SubNative, c.args...); got != c.want {
			t.Errorf("sub(%s) = %q, want %q", argNames(c.args), got, c.want)
		}
	}
	// Error vocabulary (golden t01 lines 19, 24).
	if got := callBaseErr(t, SubNative, value.Int(42)); got !=
		"bad argument #2 to 'string.sub' (number expected, got no value)" {
		t.Errorf("sub(42) error = %q", got)
	}
	if got := callBaseErr(t, SubNative, value.Str("abc"), value.Float(1.5)); got !=
		"bad argument #2 to 'string.sub' (number has no integer representation)" {
		t.Errorf("sub(abc, 1.5) error = %q", got)
	}
}

// ---- str_reverse / str_lower / str_upper (golden t01 lines 7-10) ----

func TestReverseNative(t *testing.T) {
	if got := callStr(t, ReverseNative, value.Str("abcde")); got != "edcba" {
		t.Errorf("reverse(abcde) = %q", got)
	}
	if got := callStr(t, ReverseNative, value.Str("")); got != "" {
		t.Errorf("reverse('') = %q", got)
	}
	if got := callBaseErr(t, ReverseNative, value.Bool(true)); got !=
		"bad argument #1 to 'string.reverse' (string expected, got boolean)" {
		t.Errorf("reverse(true) error = %q", got)
	}
}

func TestCaseNative(t *testing.T) {
	// C-locale ASCII mapping: bytes >= 0x80 pass through (t01 line 8).
	if got := callStr(t, LowerNative, value.Str("aBcDeF123_")); got != "abcdef123_" {
		t.Errorf("lower = %q", got)
	}
	if got := callStr(t, UpperNative, value.Str("aBcDeF123_")); got != "ABCDEF123_" {
		t.Errorf("upper = %q", got)
	}
	if got := callStr(t, LowerNative, value.Str("A\xE6b")); got != "a\xE6b" {
		t.Errorf(`lower("A\230b") = %q`, got)
	}
	if got := callStr(t, UpperNative, value.Str("a\xE6b")); got != "A\xE6B" {
		t.Errorf(`upper("a\230b") = %q, want "A\230B"`, got)
	}
	// Number coercion (t01 line 22: lower(42) -> "42").
	if got := callStr(t, LowerNative, value.Int(42)); got != "42" {
		t.Errorf("lower(42) = %q", got)
	}
}

// ---- str_rep (golden t01 lines 9-10, 21) ----

func TestRepNative(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"n3", []value.Value{value.Str("ab"), value.Int(3)}, "ababab"},
		{"n3-sep", []value.Value{value.Str("ab"), value.Int(3), value.Str("-")}, "ab-ab-ab"},
		{"n0", []value.Value{value.Str("ab"), value.Int(0)}, ""},
		{"n1-sep", []value.Value{value.Str("ab"), value.Int(1), value.Str(",")}, "ab"},
		{"empty-sep", []value.Value{value.Str("x"), value.Int(2), value.Str("")}, "xx"},
		{"string-n", []value.Value{value.Str("ab"), value.Str("3")}, "ababab"}, // coerced
		{"float-n", []value.Value{value.Str("ab"), value.Float(2)}, "abab"},    // exact float
		// STD-013 (CI-002 discovery): the empty-string fast path and its
		// non-trigger boundary — rep("", n) is "" for every n ≥ 1; a
		// separator keeps the loop path (n-1 copies of it).
		{"empty-big-n", []value.Value{value.Str(""), value.Int(1_000_000)}, ""},
		{"empty-n", []value.Value{value.Str(""), value.Int(7)}, ""},
		{"empty-sep-n", []value.Value{value.Str(""), value.Int(5), value.Str("-")}, "----"},
	}
	for _, c := range cases {
		if got := callStr(t, RepNative, c.args...); got != c.want {
			t.Errorf("rep(%s) = %q, want %q", argNames(c.args), got, c.want)
		}
	}
	if got := callBaseErr(t, RepNative, value.Str("a"), value.Str("x")); got !=
		"bad argument #2 to 'string.rep' (number expected, got string)" {
		t.Errorf(`rep("a", "x") error = %q`, got)
	}
}

// ---- STD-013: rep("", huge) resource bound (CI-002 discovery) ----

// TestRepEmptyHugeCountBounded: rep("", n) is "" for every n ≥ 1 — the
// pre-fix Builder loop ran 2×(n-1) WriteString calls (measured 2.27s for
// n = 10^9; the official's zero-length memcpy loop measured 1.22s — same
// O(n) class, C constant). The fast path (l==0 && lsep==0) makes it O(1).
// Bound 500ms: ~4.5× under the pre-fix measurement (exposes the burn) and
// far over the post-fix one (<10ms) — generous against CI jitter on both
// sides. The 10^9-scale semantics are pinned by the table case above.
func TestRepEmptyHugeCountBounded(t *testing.T) {
	start := time.Now()
	got := callStr(t, RepNative, value.Str(""), value.Int(1_000_000_000))
	elapsed := time.Since(start)
	if got != "" {
		t.Errorf(`rep("", 1e9) = %q, want ""`, got)
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf(`rep("", 1e9) took %v (bound 500ms) — empty-count fast path missing?`, elapsed)
	}
}

// ---- str_byte (golden t01 lines 11-13, 20) ----

func TestByteNative(t *testing.T) {
	ints := func(vs ...int) []value.Value {
		out := make([]value.Value, len(vs))
		for i, v := range vs {
			out[i] = value.Int(int64(v))
		}
		return out
	}
	cases := []struct {
		name string
		args []value.Value
		want []value.Value
	}{
		{"default", []value.Value{value.Str("abc")}, ints(97)},
		{"pos2", []value.Value{value.Str("abc"), value.Int(2)}, ints(98)},
		{"neg1", []value.Value{value.Str("abc"), value.Int(-1)}, ints(99)},
		{"range", []value.Value{value.Str("abcdef"), value.Int(2), value.Int(4)}, ints(98, 99, 100)},
		{"empty-window", []value.Value{value.Str("abc"), value.Int(3), value.Int(1)}, nil},
		{"hello-neg3", []value.Value{value.Str("hello"), value.Int(-3)}, ints(108)},
		{"abc-2-2", []value.Value{value.Str("abc"), value.Int(2), value.Int(2)}, ints(98)},
		{"number-coerced", []value.Value{value.Int(42)}, ints(52)}, // t01 line 20: byte(42) -> 52
	}
	for _, c := range cases {
		got := callBase(t, ByteNative, c.args...)
		if len(got) != len(c.want) {
			t.Errorf("byte(%s) = %d values, want %d", argNames(c.args), len(got), len(c.want))
			continue
		}
		for i := range got {
			if got[i].Int() != c.want[i].Int() {
				t.Errorf("byte(%s)[%d] = %d, want %d", argNames(c.args), i, got[i].Int(), c.want[i].Int())
			}
		}
	}
}

// ---- str_char (golden t01 lines 14-18) ----

func TestCharNative(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"He", []value.Value{value.Int(72), value.Int(101)}, "He"},
		{"nul", []value.Value{value.Int(0)}, "\x00"},
		{"AB-bel", []value.Value{value.Int(65), value.Int(66), value.Int(7)}, "AB\x07"},
		{"none", nil, ""},
		{"high-byte", []value.Value{value.Int(233)}, "\xE9"},
	}
	for _, c := range cases {
		if got := callStr(t, CharNative, c.args...); got != c.want {
			t.Errorf("char(%s) = %q, want %q", argNames(c.args), got, c.want)
		}
	}
	// Error vocabulary (t01 lines 17-18): out-of-range codes, negatives wrap.
	for _, code := range []int64{256, -1} {
		if got := callBaseErr(t, CharNative, value.Int(code)); got !=
			"bad argument #1 to 'string.char' (value out of range)" {
			t.Errorf("char(%d) error = %q", code, got)
		}
	}
}

// ---- str_dump (golden t09: argument checks + the native-function error
// arm — BC-005 closed the BC-001 ErrUnimplemented boundary; the
// byte-identity battery for Lua closures lives in dump_test.go) ----

func TestDumpNative(t *testing.T) {
	if got := callBaseErr(t, DumpNative, value.Int(42)); got !=
		"bad argument #1 to 'string.dump' (function expected, got number)" {
		t.Errorf("dump(42) error = %q", got)
	}
	if got := callBaseErr(t, DumpNative); got !=
		"bad argument #1 to 'string.dump' (function expected, got no value)" {
		t.Errorf("dump() error = %q", got)
	}
	// A native function (the official CClosure): lua_dump's isLfunction
	// is false -> status 1 -> str_dump's bare "unable to dump given
	// function" (lstrlib.c:239-240, lapi.c:1117-1120). The bare state
	// has no Lua caller frame, so libError's where(1) prefix is empty —
	// the pcall-direct shape the official probes pin.
	fn := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) { return 0, nil },
	})
	L := mustState(t, fn)
	_, err := DumpNative(L)
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("dump(native) err = %v (%T), want *runtime.Error", err, err)
	}
	if luaErr.Value.Str() != "unable to dump given function" {
		t.Errorf("dump(native) error = %q", luaErr.Value.Str())
	}
}

// mustState builds a bare state with the function pushed at slot 1.
func mustState(t *testing.T, fn value.Value) *runtime.State {
	t.Helper()
	L := runtime.NewState()
	if err := L.PushMany([]value.Value{fn}); err != nil {
		t.Fatal(err)
	}
	return L
}

// ---- str_find / str_match (golden t04, t05) ----

func TestFindNative(t *testing.T) {
	type findCase struct {
		name string
		args []value.Value
		want []value.Value // nil result = one nil value
	}
	nilRes := []value.Value{value.Nil()}
	cases := []findCase{
		{"world", []value.Value{value.Str("hello world"), value.Str("world")},
			[]value.Value{value.Int(7), value.Int(11)}},
		{"o", []value.Value{value.Str("hello world"), value.Str("o")},
			[]value.Value{value.Int(5), value.Int(5)}},
		{"o-init5", []value.Value{value.Str("hello world"), value.Str("o"), value.Int(5)},
			[]value.Value{value.Int(5), value.Int(5)}},
		{"lo-init-neg4", []value.Value{value.Str("hello world"), value.Str("lo"), value.Int(-4)}, nilRes},
		{"plain-true", []value.Value{value.Str("hello world"), value.Str("world"), value.Int(1), value.Bool(true)},
			[]value.Value{value.Int(7), value.Int(11)}},
		{"plain-parens", []value.Value{value.Str("hello world"), value.Str("(world)"), value.Int(1), value.Bool(true)}, nilRes},
		{"pattern-parens", []value.Value{value.Str("hello world"), value.Str("(world)"), value.Int(1), value.Bool(false)},
			[]value.Value{value.Int(7), value.Int(11), value.Str("world")}},
		{"h-pct-w-o", []value.Value{value.Str("hello world"), value.Str("h%w+o")},
			[]value.Value{value.Int(1), value.Int(5)}},
		{"anchor-h", []value.Value{value.Str("hello world"), value.Str("^h")},
			[]value.Value{value.Int(1), value.Int(1)}},
		{"anchor-ello", []value.Value{value.Str("hello world"), value.Str("^ello")}, nilRes},
		{"dollar", []value.Value{value.Str("hello world"), value.Str("world$")},
			[]value.Value{value.Int(7), value.Int(11)}},
		{"l+l", []value.Value{value.Str("hello world"), value.Str("l+l")},
			[]value.Value{value.Int(3), value.Int(4)}},
		{"vowels", []value.Value{value.Str("hello world"), value.Str("[aeiou]+")},
			[]value.Value{value.Int(2), value.Int(2)}},
		{"space-capture", []value.Value{value.Str("hello world"), value.Str("%s(%S+)")},
			[]value.Value{value.Int(6), value.Int(11), value.Str("world")}},
		{"two-captures", []value.Value{value.Str("from=1, to=20"), value.Str("(%w+)=(%d+)")},
			[]value.Value{value.Int(1), value.Int(6), value.Str("from"), value.Str("1")}},
		{"trim", []value.Value{value.Str("  trimmed  "), value.Str("^%s*(.-)%s*$")},
			[]value.Value{value.Int(1), value.Int(11), value.Str("trimmed")}},
		{"empty-pattern", []value.Value{value.Str("x"), value.Str("")},
			[]value.Value{value.Int(1), value.Int(0)}},
		{"c-dollar", []value.Value{value.Str("abc"), value.Str("c$")},
			[]value.Value{value.Int(3), value.Int(3)}},
		{"past-end", []value.Value{value.Str("abc"), value.Str("b"), value.Int(4)}, nilRes},
		{"cab", []value.Value{value.Str("abcabc"), value.Str("cab")},
			[]value.Value{value.Int(3), value.Int(5)}},
		{"dot-pattern", []value.Value{value.Str("a.c"), value.Str("a.c")},
			[]value.Value{value.Int(1), value.Int(3)}},
		{"dot-plain", []value.Value{value.Str("a.c"), value.Str("a.c"), value.Int(1), value.Bool(true)},
			[]value.Value{value.Int(1), value.Int(3)}},
		{"lo-neg9", []value.Value{value.Str("hello world"), value.Str("lo"), value.Int(-9)},
			[]value.Value{value.Int(4), value.Int(5)}},
		{"a-init4", []value.Value{value.Str("abc"), value.Str("a"), value.Int(4)}, nilRes},
		{"empty-init4", []value.Value{value.Str("abc"), value.Str(""), value.Int(4)},
			[]value.Value{value.Int(4), value.Int(3)}},
		{"plain-b-parens", []value.Value{value.Str("abc"), value.Str("(b)"), value.Int(1), value.Bool(true)}, nilRes},
		// ')' is NOT a pattern special (SPECIALS = "^$*+?.([%-"): plain path,
		// literal search -> not found (golden t04 line 29).
		{"rparen-plain", []value.Value{value.Str("abc"), value.Str(")")}, nilRes},
		// Number coercion (golden t04 lines 37-38): both arguments coerce.
		{"number-subject", []value.Value{value.Int(42), value.Str("x")}, nilRes},
		{"number-pattern", []value.Value{value.Str("abc"), value.Int(42)}, nilRes},
	}
	for _, c := range cases {
		got := callBase(t, FindNative, c.args...)
		if !sameResults(got, c.want) {
			t.Errorf("find(%s) = %v, want %v", argNames(c.args), render(got), render(c.want))
		}
	}
}

func TestFindPatternErrors(t *testing.T) {
	cases := []struct {
		pat  string
		want string
	}{
		{"[", "malformed pattern (missing ']')"},
		{"a)(", "invalid pattern capture"},
		{"%", "malformed pattern (ends with '%')"},
		{"%b", "malformed pattern (missing arguments to '%b')"},
		{"%f", "missing '[' after '%f' in pattern"},
		{"%f[", "malformed pattern (missing ']')"},
		{"%f[abc", "malformed pattern (missing ']')"},
		{"(a", "unfinished capture"},
	}
	for _, c := range cases {
		if got := callBaseErr(t, FindNative, value.Str("abc"), value.Str(c.pat)); got != c.want {
			t.Errorf(`find("abc", %q) error = %q, want %q`, c.pat, got, c.want)
		}
	}
	// "(.)x%2" fails to match (the backref is never reached) -> nil, no error
	// (golden t04 line 36).
	if got := callBase(t, FindNative, value.Str("abc"), value.Str("(.)x%2")); !sameResults(got, []value.Value{value.Nil()}) {
		t.Errorf(`find("abc", "(.)x%%2") = %v, want nil`, render(got))
	}
	// Argument type error (bare state -> prefixed name).
	if got := callBaseErr(t, FindNative, value.Bool(true), value.Str("x")); got !=
		"bad argument #1 to 'string.find' (string expected, got boolean)" {
		t.Errorf("find(true, 'x') error = %q", got)
	}
}

func TestMatchNative(t *testing.T) {
	type matchCase struct {
		name string
		args []value.Value
		want []value.Value
	}
	nilRes := []value.Value{value.Nil()}
	cases := []matchCase{
		{"two-captures", []value.Value{value.Str("hello #42 end"), value.Str("(%w+) #(%d+)")},
			[]value.Value{value.Str("hello"), value.Str("42")}},
		{"four-captures", []value.Value{value.Str("from=1, to=20"), value.Str("(%w+)=(%d+), (%w+)=(%d+)")},
			[]value.Value{value.Str("from"), value.Str("1"), value.Str("to"), value.Str("20")}},
		{"three-captures", []value.Value{value.Str("hello"), value.Str("(h)(el)(lo)")},
			[]value.Value{value.Str("h"), value.Str("el"), value.Str("lo")}},
		{"position-capture", []value.Value{value.Str("hello"), value.Str("()l")},
			[]value.Value{value.Int(3)}},
		{"capture-and-position", []value.Value{value.Str("hello"), value.Str("(.)()")},
			[]value.Value{value.Str("h"), value.Int(2)}},
		{"star-greedy", []value.Value{value.Str("aaaa"), value.Str("(a*)")},
			[]value.Value{value.Str("aaaa")}},
		{"lazy-newline", []value.Value{value.Str("The quick\nbrown"), value.Str("(.-)\n")},
			[]value.Value{value.Str("The quick")}},
		{"balanced-parens", []value.Value{value.Str("(nested (parens))"), value.Str("%b()")},
			[]value.Value{value.Str("(nested (parens))")}},
		{"balanced-braces", []value.Value{value.Str("{a}b{c}"), value.Str("%b{}")},
			[]value.Value{value.Str("{a}")}},
		{"balanced-mismatch", []value.Value{value.Str("{a}b{c}"), value.Str("%b<>")}, nilRes},
		{"alpha-digits", []value.Value{value.Str("check123"), value.Str("%a(%d+)")},
			[]value.Value{value.Str("123")}},
		{"interleaved", []value.Value{value.Str("a1b2c3"), value.Str("(%a)(%d)(%a)(%d)")},
			[]value.Value{value.Str("a"), value.Str("1"), value.Str("b"), value.Str("2")}},
		{"backref-match", []value.Value{value.Str("xxz"), value.Str("(.)%1")},
			[]value.Value{value.Str("x")}},
		{"backref-fail", []value.Value{value.Str("abcabc"), value.Str("(a+)b%1")}, nilRes},
		{"frontier", []value.Value{value.Str("THE error (THE 3rd one)"), value.Str("%f[%u]%a+")},
			[]value.Value{value.Str("THE")}},
		{"no-captures-whole", []value.Value{value.Str("hello world"), value.Str("world")},
			[]value.Value{value.Str("world")}},
		{"anchor", []value.Value{value.Str("hello world"), value.Str("^hello")},
			[]value.Value{value.Str("hello")}},
		{"no-match", []value.Value{value.Str("PRINT"), value.Str("%l+")}, nilRes},
		{"simple-capture", []value.Value{value.Str("abc"), value.Str("(a)")},
			[]value.Value{value.Str("a")}},
		{"nul-captures", []value.Value{value.Str("a\x00b"), value.Str("(.)\x00(.)")},
			[]value.Value{value.Str("a"), value.Str("b")}},
		// Number coercion (golden t05 line 64): match(42, "x") -> nil.
		{"number-subject", []value.Value{value.Int(42), value.Str("x")}, nilRes},
	}
	for _, c := range cases {
		got := callBase(t, MatchNative, c.args...)
		if !sameResults(got, c.want) {
			t.Errorf("match(%s) = %v, want %v", argNames(c.args), render(got), render(c.want))
		}
	}
	// match arg errors use the 'match' name (golden t04/t05 shapes).
	if got := callBaseErr(t, MatchNative, value.Str("abc"), value.Str("%")); got !=
		"malformed pattern (ends with '%')" {
		t.Errorf(`match("abc", "%%") error = %q`, got)
	}
	if got := callBaseErr(t, MatchNative, value.Str("abc"), value.Str("%9")); got !=
		"invalid capture index %9" {
		t.Errorf(`match("abc", "%%9") error = %q`, got)
	}
}

// ---- gmatch (golden t06) ----

func TestGmatchNative(t *testing.T) {
	drain := func(t *testing.T, iter value.Value) []string {
		t.Helper()
		var out []string
		for {
			res, errMsg := callIter(t, iter)
			if errMsg != "" {
				t.Fatalf("iterator: %s", errMsg)
			}
			if len(res) == 0 {
				return out
			}
			for _, v := range res {
				out = append(out, valueString(v))
			}
		}
	}
	cases := []struct {
		name    string
		args    []value.Value
		want    []string
		wantEnd string // error message of the step AFTER the last result
	}{
		{"words", []value.Value{value.Str("The quick brown fox"), value.Str("%w+")},
			[]string{"The", "quick", "brown", "fox"}, ""},
		{"pairs", []value.Value{value.Str("k1=v1 k2=v2"), value.Str("(%w+)=(%w+)")},
			[]string{"k1", "v1", "k2", "v2"}, ""},
		{"positions", []value.Value{value.Str("abc"), value.Str("()")},
			[]string{"1", "2", "3", "4"}, ""},
		{"empty-stars", []value.Value{value.Str("abc"), value.Str("%d*")},
			[]string{"", "", "", ""}, ""},
		{"empty-subject", []value.Value{value.Str(""), value.Str("x*")},
			[]string{""}, ""},
		{"fields", []value.Value{value.Str("a,b,,c"), value.Str("[^,]+")},
			[]string{"a", "b", "c"}, ""},
		{"pos-and-char", []value.Value{value.Str("aaa"), value.Str("()a")},
			[]string{"1", "2", "3"}, ""},
		{"dots", []value.Value{value.Str("hello"), value.Str(".")},
			[]string{"h", "e", "l", "l", "o"}, ""},
		{"frontier-init", []value.Value{value.Str("the THE"), value.Str("%f[%u]%a+"), value.Int(4)},
			[]string{"THE"}, ""},
		{"number-coerced", []value.Value{value.Int(42), value.Str("4")},
			[]string{"4"}, ""}, // "42" coerced; digit found at pos 1
	}
	for _, c := range cases {
		iter := callVal(t, GmatchNative, c.args...)
		got := drain(t, iter)
		if len(got) != len(c.want) {
			t.Errorf("gmatch(%s) = %d results %v, want %d %v",
				argNames(c.args), len(got), got, len(c.want), c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("gmatch(%s)[%d] = %q, want %q", argNames(c.args), i, got[i], c.want[i])
			}
		}
	}
	// The iterator is a function and gmatch does NOT validate the pattern at
	// call time (golden t06:31 "true function ..."; probe: the malformed
	// pattern only errors on the first iterator call).
	iter := callVal(t, GmatchNative, value.Str("x"), value.Str("["))
	if _, errMsg := callIter(t, iter); errMsg != "malformed pattern (missing ']')" {
		t.Errorf(`gmatch("x", "[") first call error = %q`, errMsg)
	}
	// Argument type errors (bare state -> prefixed name).
	if got := callBaseErr(t, GmatchNative, value.Bool(true), value.Str("x")); got !=
		"bad argument #1 to 'string.gmatch' (string expected, got boolean)" {
		t.Errorf("gmatch(true) error = %q", got)
	}
	if got := callBaseErr(t, GmatchNative, value.Str("x"), value.Bool(false)); got !=
		"bad argument #2 to 'string.gmatch' (string expected, got boolean)" {
		t.Errorf("gmatch(x, false) error = %q", got)
	}
}

// ---- gsub (golden t07) ----

func TestGsubNative(t *testing.T) {
	// Each case: arguments, expected result string, expected count.
	cases := []struct {
		name string
		args []value.Value
		want string
		n    int64
	}{
		{"l-to-L", []value.Value{value.Str("hello"), value.Str("l"), value.Str("L")}, "heLLo", 2},
		{"words-to-X", []value.Value{value.Str("hello world"), value.Str("%w+"), value.Str("X")}, "X X", 2},
		{"no-match", []value.Value{value.Str("hello"), value.Str("x"), value.Str("Y")}, "hello", 0},
		{"anchor", []value.Value{value.Str("hello"), value.Str("^h"), value.Str("H")}, "Hello", 1},
		{"anchor-once", []value.Value{value.Str("hello hello"), value.Str("^h"), value.Str("H")}, "Hello hello", 1},
		{"empty-pattern", []value.Value{value.Str("hello"), value.Str(""), value.Str("-")}, "-h-e-l-l-o-", 6},
		{"empty-repl", []value.Value{value.Str("abc"), value.Str(""), value.Str("")}, "abc", 4},
		{"double-percent", []value.Value{value.Str("hello"), value.Str("l"), value.Str("%%")}, "he%%o", 2},
		{"pct0", []value.Value{value.Str("hello"), value.Str("%w+"), value.Str("%0!")}, "hello!", 1},
		{"pct2-pct1", []value.Value{value.Str("hello"), value.Str("(%w)(%w)"), value.Str("%2 %1")}, "e hl lo", 2},
		{"maxn-1", []value.Value{value.Str("hello"), value.Str("l"), value.Str("L"), value.Int(1)}, "heLlo", 1},
		{"maxn-0", []value.Value{value.Str("a,b,c"), value.Str(","), value.Str(";"), value.Int(0)}, "a,b,c", 0},
		{"same-repl", []value.Value{value.Str("hello"), value.Str("l"), value.Str("l"), value.Int(0)}, "hello", 0},
		{"number-repl", []value.Value{value.Str("x"), value.Str("x"), value.Int(42)}, "42", 1},
		{"number-pattern", []value.Value{value.Str("x"), value.Int(42), value.Str("y")}, "x", 0},
		{"delete", []value.Value{value.Str("abc"), value.Str("b"), value.Str("")}, "ac", 1},
	}
	for _, c := range cases {
		got := callBase(t, GsubNative, c.args...)
		if len(got) != 2 {
			t.Errorf("gsub(%s) = %d results, want 2", argNames(c.args), len(got))
			continue
		}
		if got[0].Str() != c.want || got[1].Int() != c.n {
			t.Errorf("gsub(%s) = (%q, %d), want (%q, %d)",
				argNames(c.args), got[0].Str(), got[1].Int(), c.want, c.n)
		}
	}
}

func TestGsubReplacements(t *testing.T) {
	// Function replacements (golden t07 lines 5-6, 18-19, 24-26).
	bang := replFn(t, func(arg value.Value) value.Value {
		return value.Str(arg.Str() + "!")
	})
	got := callBase(t, GsubNative, value.Str("hello"), value.Str("l"), bang)
	if got[0].Str() != "hel!l!o" || got[1].Int() != 2 {
		t.Errorf(`gsub("hello", "l", c.."!") = (%q, %d)`, got[0].Str(), got[1].Int())
	}
	// Two captures -> two arguments, reversed (golden t07 line 18).
	swap := runtime.WrapFunction(&runtime.Function{
		Native: func(L *runtime.State) (int, error) {
			a := L.Get(L.Ci().Func + 1)
			b := L.Get(L.Ci().Func + 2)
			return 1, L.Push(value.Str(b.Str() + a.Str()))
		},
	})
	got = callBase(t, GsubNative, value.Str("hello"), value.Str("(%w)(%w)"), swap)
	if got[0].Str() != "ehllo" || got[1].Int() != 2 {
		t.Errorf("swap gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// Length-dependent replacement (golden t07 line 19).
	sp := replFn(t, func(arg value.Value) value.Value {
		if len(arg.Str()) > 1 {
			return value.Str("SP")
		}
		return value.Str("S")
	})
	got = callBase(t, GsubNative, value.Str("  a  b  "), value.Str("%s+"), sp)
	if got[0].Str() != "SPaSPbSP" || got[1].Int() != 3 {
		t.Errorf("spaces gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// Numeric result stringifies (golden t07 line 24).
	fortyTwo := replFn(t, func(value.Value) value.Value { return value.Int(42) })
	got = callBase(t, GsubNative, value.Str("x"), value.Str("x"), fortyTwo)
	if got[0].Str() != "42" || got[1].Int() != 1 {
		t.Errorf("numeric gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// NUL in the result is binary-safe (golden t07 lines 25-26).
	nul := replFn(t, func(value.Value) value.Value { return value.Str("a\x00b") })
	got = callBase(t, GsubNative, value.Str("x"), value.Str("x"), nul)
	if got[0].Str() != "a\x00b" || got[1].Int() != 1 {
		t.Errorf("NUL gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// Non-string results error (golden t07 lines 27-28).
	tblRes := replFn(t, func(value.Value) value.Value {
		return mkTableStr(t)
	})
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), tblRes); got !=
		"invalid replacement value (a table)" {
		t.Errorf("table result error = %q", got)
	}
	boolRes := replFn(t, func(value.Value) value.Value { return value.Bool(true) })
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), boolRes); got !=
		"invalid replacement value (a boolean)" {
		t.Errorf("boolean result error = %q", got)
	}
	// Table replacements (golden t07 lines 7-9).
	tbl := mkTableStr(t, value.Str("1"), value.Str("one"), value.Str("2"), value.Str("two"))
	got = callBase(t, GsubNative, value.Str("a1b2"), value.Str("%d"), tbl)
	if got[0].Str() != "aonebtwo" || got[1].Int() != 2 {
		t.Errorf("table gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// false/nil values keep the original text but still count (t07 line 8).
	tblFalse := mkTableStr(t, value.Str("1"), value.Bool(false), value.Str("2"), value.Str("two"))
	got = callBase(t, GsubNative, value.Str("a1b2"), value.Str("%d"), tblFalse)
	if got[0].Str() != "a1btwo" || got[1].Int() != 2 {
		t.Errorf("false table gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// A missing key reads as nil -> keep original (t07 line 9).
	tblNil := mkTableStr(t, value.Str("2"), value.Str("two"))
	got = callBase(t, GsubNative, value.Str("a1b2"), value.Str("%d"), tblNil)
	if got[0].Str() != "a1btwo" || got[1].Int() != 2 {
		t.Errorf("nil table gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
	// Empty table lookup -> nil -> keep original, count 1 (probe probe_ge).
	got = callBase(t, GsubNative, value.Str("x"), value.Str("x"), mkTableStr(t))
	if got[0].Str() != "x" || got[1].Int() != 1 {
		t.Errorf("empty table gsub = (%q, %d)", got[0].Str(), got[1].Int())
	}
}

// TestGsubTableMetamethod pins the metamethod-aware table replacement arm
// (KI-027 closure — the official add_value indexes the replacement table via
// lua_gettable (lstrlib.c:916-918), so an __index-carrying table is honored;
// golua54 read the raw table until this fix). The probe sources: the official
// 5.4.9 capture s09.lua (goldens captured FIRST) and the bare-state arms
// below. The index key is the FIRST CAPTURE (capture 0) — the raw key value
// luaV_finishget dispatches with, string here ("%a(%d)" captures digits).
// Bare-state caliber: the __index metamethods are natives (the GetIndexed
// hook's apiCtx makes the savestate a no-op, tmmeta.go), and a raise stays
// BARE (C caller frame) — the Lua-frame decorated shape is pinned by the s09
// end-to-end probe.
func TestGsubTableMetamethod(t *testing.T) {
	// mkRepl builds an empty replacement table whose METATABLE carries the
	// given __index (the official setmetatable(t, {__index = ...}) shape).
	mkRepl := func(t *testing.T, idx value.Value) value.Value {
		t.Helper()
		mt := table.New()
		if err := mt.Set(value.Str("__index"), idx); err != nil {
			t.Fatal(err)
		}
		tbl := table.New()
		tbl.SetMetatable(mt)
		return tbl.Wrap()
	}
	mmNative := func(f runtime.NativeFunc) value.Value {
		return runtime.WrapFunction(&runtime.Function{Native: f})
	}
	// __index FUNCTION arm: called with (table, key); the key is the first
	// capture (official capture: "F:1 F:2 F:3").
	mmFn := mkRepl(t, mmNative(func(L *runtime.State) (int, error) {
		k := L.Get(L.Ci().Func + 2) // self at +1, key at +2
		return 1, L.Push(value.Str("F:" + k.Str()))
	}))
	got := callBase(t, GsubNative, value.Str("a1 b2 c3"), value.Str("%a(%d)"), mmFn)
	if got[0].Str() != "F:1 F:2 F:3" || got[1].Int() != 3 {
		t.Errorf(`__index function = (%q, %d), want ("F:1 F:2 F:3", 3)`, got[0].Str(), got[1].Int())
	}
	// __index TABLE arm: a chain-table hit replaces, a miss keeps the
	// original (the official s09 capture: "a1 b2 z9" — every key misses).
	base := mkTableStr(t, value.Str("1"), value.Str("one"))
	tblChain := mkRepl(t, base)
	got = callBase(t, GsubNative, value.Str("a1 b2"), value.Str("%a(%d)"), tblChain)
	// The hit replaces the WHOLE match ("a1" -> "one"); the miss keeps it.
	if got[0].Str() != "one b2" || got[1].Int() != 2 {
		t.Errorf(`__index table = (%q, %d), want ("one b2", 2)`, got[0].Str(), got[1].Int())
	}
	// __index false: the original text is kept, the count still increments
	// (the official's toboolean arm — s09 capture "a1").
	tblFalse := mkRepl(t, mmNative(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Bool(false))
	}))
	got = callBase(t, GsubNative, value.Str("a1"), value.Str("%a(%d)"), tblFalse)
	if got[0].Str() != "a1" || got[1].Int() != 1 {
		t.Errorf(`__index false = (%q, %d), want ("a1", 1)`, got[0].Str(), got[1].Int())
	}
	// __index number: stringified through the official lua_isstring arm
	// (s09 capture "42").
	tblNum := mkRepl(t, mmNative(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Int(42))
	}))
	got = callBase(t, GsubNative, value.Str("a1"), value.Str("%a(%d)"), tblNum)
	if got[0].Str() != "42" || got[1].Int() != 1 {
		t.Errorf(`__index number = (%q, %d), want ("42", 1)`, got[0].Str(), got[1].Int())
	}
	// __index raising: the error propagates through gsub unprotected (the
	// official lua_callk carries no protection) — bare in this geometry.
	tblBoom := mkRepl(t, mmNative(func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str("mm boom"))
	}))
	if msg := callBaseErr(t, GsubNative, value.Str("a1"), value.Str("%a(%d)"), tblBoom); msg != "mm boom" {
		t.Errorf("raising __index = %q, want \"mm boom\"", msg)
	}
	// Raw hit wins over __index (luaV_gettable: fastget first, __index only
	// on a miss — s09 capture "RAW MM").
	raw := table.New()
	if err := raw.Set(value.Str("1"), value.Str("RAW")); err != nil {
		t.Fatal(err)
	}
	mt := table.New()
	if err := mt.Set(value.Str("__index"), runtime.WrapFunction(&runtime.Function{Native: func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Str("MM"))
	}})); err != nil {
		t.Fatal(err)
	}
	raw.SetMetatable(mt)
	got = callBase(t, GsubNative, value.Str("a1 b2"), value.Str("%a(%d)"), raw.Wrap())
	if got[0].Str() != "RAW MM" || got[1].Int() != 2 {
		t.Errorf(`raw-over-__index = (%q, %d), want ("RAW MM", 2)`, got[0].Str(), got[1].Int())
	}
}

func TestGsubErrors(t *testing.T) {
	// Replacement type errors (golden t07 lines 29-30, probe probe_ge).
	// Bare-state shapes: prefixed name, raw index (the official's method
	// arg-- is a registered deviation — KI-026 family).
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), value.Nil()); got !=
		"bad argument #3 to 'string.gsub' (string/function/table expected, got nil)" {
		t.Errorf("gsub nil repl error = %q", got)
	}
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), value.Bool(true)); got !=
		"bad argument #3 to 'string.gsub' (string/function/table expected, got boolean)" {
		t.Errorf("gsub bool repl error = %q", got)
	}
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x")); got !=
		"bad argument #3 to 'string.gsub' (string/function/table expected, got no value)" {
		t.Errorf("gsub missing repl error = %q", got)
	}
	// add_s escape errors (lstrlib.c:892: always prints '%').
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), value.Str("%q")); got !=
		"invalid use of '%' in replacement string" {
		t.Errorf("gsub %%q error = %q", got)
	}
	if got := callBaseErr(t, GsubNative, value.Str("x"), value.Str("x"), value.Str("abc%")); got !=
		"invalid use of '%' in replacement string" {
		t.Errorf("gsub trailing %% error = %q", got)
	}
	// Pattern errors raise bare in the bare state (decorated under a Lua
	// caller — golden t04 shapes).
	if got := callBaseErr(t, GsubNative, value.Str("abc"), value.Str("b"), value.Bool(true), value.Str("x")); got !=
		"bad argument #4 to 'string.gsub' (number expected, got string)" {
		t.Errorf("gsub arg-order (bool repl, string maxn) = %q", got)
	}
	if got := callBaseErr(t, GsubNative, value.Str("abc"), value.Str("b"), value.Bool(true), value.Float(1.5)); got !=
		"bad argument #4 to 'string.gsub' (number has no integer representation)" {
		t.Errorf("gsub arg-order (bool repl, float maxn) = %q", got)
	}
}

// ---- helpers ----

// callVal runs the native and returns the first result as a value (for
// iterators and other non-string results).
func callVal(t *testing.T, fn runtime.NativeFunc, args ...value.Value) value.Value {
	t.Helper()
	out := callBase(t, fn, args...)
	if len(out) != 1 {
		t.Fatalf("nresults = %d, want 1", len(out))
	}
	return out[0]
}

// argNames renders the arguments for test failure messages.
func argNames(args []value.Value) string {
	out := ""
	for i, a := range args {
		if i > 0 {
			out += ", "
		}
		out += render([]value.Value{a})
	}
	return out
}

// render renders result values for failure messages.
func render(vals []value.Value) string {
	out := ""
	for i, v := range vals {
		if i > 0 {
			out += " "
		}
		switch v.Kind() {
		case value.KindNil:
			out += "nil"
		case value.KindString:
			out += q(v.Str())
		case value.KindInt:
			out += itoa(v.Int())
		case value.KindFloat:
			out += itoa(int64(v.Float()))
		default:
			out += v.TypeName()
		}
	}
	return out
}

func q(s string) string {
	out := "\""
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			out += "\\\""
		case c == '\\':
			out += "\\\\"
		case c == '\n':
			out += "\\n"
		case c < 0x20 || c >= 0x7f:
			out += "\\x" + hexByte(c)
		default:
			out += string(c)
		}
	}
	return out + "\""
}

func hexByte(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[c>>4], digits[c&0xf]})
}

// itoa renders an int64 (avoids the strconv import for one call site).
func itoa(i int64) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}

// sameResults compares two result slices by kind and content.
func sameResults(got, want []value.Value) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].Kind() != want[i].Kind() {
			return false
		}
		switch want[i].Kind() {
		case value.KindNil:
			// match
		case value.KindString:
			if got[i].Str() != want[i].Str() {
				return false
			}
		case value.KindInt:
			if got[i].Int() != want[i].Int() {
				return false
			}
		default:
			return false
		}
	}
	return true
}
