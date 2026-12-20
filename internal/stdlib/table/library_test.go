package table

// STD-003 unit tests for the table library surface — the bare-state pattern
// of the base/string library tests (NewState + PushMany + direct native
// call; the frame geometry Ci().Func+arg matches the VM call site). Every
// expected value and message below was derived from the official Lua 5.4.9
// FIRST (golden battery tb01-tb05 in /tmp/std003, captured from
// ~/code/lua-ref on 2026-12-16; md5-verified), then encoded here; the
// implementation was matched to them, never the reverse.
//
// Bare-state name/error shapes: with no caller frame, funcName takes the
// package.loaded-scan fallback ("table.insert") and libError stays bare —
// exactly the pcall-direct golden shapes (tb01-tb05). The decorated
// "file:line: " shapes need a real Lua caller frame and are covered by the
// harness end-to-end runs (commit D).
//
// The STD-003 C-API seams (GetIndexed/SetIndexed/ObjLen/Compare) are wired
// by the vm package's init — the blank import below registers them, exactly
// as the real call path does.

import (
	"errors"
	"testing"

	_ "github.com/huism/golua54/internal/vm" // wires the STD-003 C-API seams (init side effect)

	"github.com/huism/golua54/internal/runtime"
	strlib "github.com/huism/golua54/internal/stdlib/string"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- harness helpers ----

// callRuns runs the native on a fresh bare state with the given arguments
// and returns the n results it pushed. Errors surface raw (Lua errors as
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

// wantLuaErr asserts err is the *runtime.Error carrying msg exactly (bare
// in the bare-state harness — ci=0: Where(1) resolves to nothing).
func wantLuaErr(t *testing.T, err error, msg string) {
	t.Helper()
	var e *runtime.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *runtime.Error", err, err)
	}
	if got := e.Error(); got != msg {
		t.Errorf("message = %q, want %q", got, msg)
	}
}

// mkTable builds a table value with the given key/value pairs.
func mkTable(t *testing.T, kvs ...value.Value) value.Value {
	t.Helper()
	tbl := luaTable.New()
	for i := 0; i+1 < len(kvs); i += 2 {
		if err := tbl.Set(kvs[i], kvs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	return tbl.Wrap()
}

// seq builds the sequence table {v1, v2, ...} (array part 1..n).
func seq(t *testing.T, vs ...value.Value) value.Value {
	t.Helper()
	kvs := make([]value.Value, 0, 2*len(vs))
	for i, v := range vs {
		kvs = append(kvs, value.Int(int64(i)+1), v)
	}
	return mkTable(t, kvs...)
}

// mkList builds a sequence table the way the VM's SETLIST does: every slot
// 1..last is written, nil slots staying dead-but-present (the official
// constructor's representation for {nil, 2} — table.Set cannot express it,
// skipping nil values entirely).
func mkList(t *testing.T, last int64, vals ...value.Value) value.Value {
	t.Helper()
	tbl := luaTable.New()
	if err := tbl.SetList(last, vals...); err != nil {
		t.Fatal(err)
	}
	return tbl.Wrap()
}

// ints builds Int values.
func ints(vs ...int64) []value.Value {
	out := make([]value.Value, len(vs))
	for i, v := range vs {
		out[i] = value.Int(v)
	}
	return out
}

// seqI builds the sequence table of the given integers.
func seqI(t *testing.T, vs ...int64) value.Value {
	t.Helper()
	return seq(t, ints(vs...)...)
}

// asTable unwraps a table value or fails the test.
func asTable(t *testing.T, v value.Value) *luaTable.Table {
	t.Helper()
	tbl, ok := luaTable.AsTable(v)
	if !ok {
		t.Fatalf("value = %v (%s), want table", v, v.TypeName())
	}
	return tbl
}

// wantSeq asserts the table's array part holds exactly want at 1..len(want)
// (and the border length matches — the official #t).
func wantSeq(t *testing.T, v value.Value, want ...value.Value) {
	t.Helper()
	tbl := asTable(t, v)
	for i, w := range want {
		if got := tbl.Get(value.Int(int64(i) + 1)); !value.Equal(got, w) {
			t.Errorf("t[%d] = %v, want %v", i+1, got, w)
		}
	}
	if n := tbl.Len(); int64(n) != int64(len(want)) {
		t.Errorf("#t = %d, want %d", n, len(want))
	}
}

// ---- metamethod builders (the duck-typing probes) ----

// fnOf builds a function value from a native.
func fnOf(native func(L *runtime.State) (int, error)) value.Value {
	return runtime.WrapFunction(&runtime.Function{Native: native})
}

// indexBy builds an __index function mapping keys through f (receives
// (t, key); unhandled keys yield nil — the probe's fall-through).
func indexBy(f func(k value.Value) value.Value) value.Value {
	return fnOf(func(L *runtime.State) (int, error) {
		return 1, L.Push(f(L.Get(L.Ci().Func + 2)))
	})
}

// lenTo builds a __len function returning a fixed value.
func lenTo(v value.Value) value.Value {
	return fnOf(func(L *runtime.State) (int, error) {
		return 1, L.Push(v)
	})
}

// captureInto builds an __newindex function recording (key, val) into side.
// With tostring, nil renders as the STRING "nil" (the tb03 duck's
// `side[k] = tostring(v)`); otherwise the raw value is stored (the tb02
// duck).
func captureInto(side *luaTable.Table, tostring bool) value.Value {
	return fnOf(func(L *runtime.State) (int, error) {
		k := L.Get(L.Ci().Func + 2)
		v := L.Get(L.Ci().Func + 3)
		if tostring && v.IsNil() {
			v = value.Str("nil")
		}
		if err := side.Set(k, v); err != nil {
			return 0, err
		}
		return 0, nil
	})
}

// withMt installs a metatable with the given metamethod slots; a nil slot
// value stays absent (the partial-metatable probes). value.Value is a
// struct, so "absent" is expressed as value.Nil().
func withMt(t *testing.T, v value.Value, index, newindex, length value.Value) value.Value {
	t.Helper()
	mt := luaTable.New()
	slots := []struct {
		name string
		v    value.Value
	}{{"__index", index}, {"__newindex", newindex}, {"__len", length}}
	for _, s := range slots {
		if !s.v.IsNil() {
			if err := mt.Set(value.Str(s.name), s.v); err != nil {
				t.Fatal(err)
			}
		}
	}
	asTable(t, v).SetMetatable(mt)
	return v
}

// ---- concat (tb01) ----

func TestConcatBasics(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"default sep", []value.Value{seqI(t, 1, 2, 3)}, "123"},
		{"string sep", []value.Value{seq(t, value.Str("a"), value.Str("b"), value.Str("c")), value.Str(", ")}, "a, b, c"},
		{"empty table", []value.Value{seq(t), value.Str(",")}, ""},
		{"i only", []value.Value{seqI(t, 10, 20, 30), value.Str("-"), value.Int(2)}, "20-30"},
		{"i == last", []value.Value{seqI(t, 10, 20, 30), value.Str("-"), value.Int(2), value.Int(2)}, "20"},
		{"empty reverse interval", []value.Value{seqI(t, 10, 20, 30), value.Str("-"), value.Int(3), value.Int(1)}, ""},
		{"empty to zero", []value.Value{seqI(t, 10, 20, 30), value.Str("-"), value.Int(1), value.Int(0)}, ""},
		{"nil sep", []value.Value{seqI(t, 10, 20, 30), value.Nil(), value.Int(1), value.Int(3)}, "102030"},
		{"number sep coerces", []value.Value{seqI(t, 10, 20, 30), value.Int(1), value.Int(1), value.Int(3)}, "10120130"},
		{"float elements", []value.Value{seq(t, value.Float(1.5), value.Float(2.0), value.Int(3)), value.Str(",")}, "1.5,2.0,3"},
		{"negative zero", []value.Value{seq(t, value.Float(negZero()))}, "-0.0"},
		{"1e100", []value.Value{seq(t, value.Float(1e100))}, "1e+100"},
		{"extra args ignored", []value.Value{seqI(t, 1, 2, 3), value.Str(","), value.Int(1), value.Int(3), value.Str("x"), value.Int(99)}, "1,2,3"},
		{"NUL sep", []value.Value{seq(t, value.Str("a"), value.Str("b")), value.Str("\x00")}, "a\x00b"},
		{"zero-based interval", []value.Value{mkTable(t, value.Int(0), value.Str("z")), value.Str(","), value.Int(0), value.Int(0)}, "z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := callRuns(t, ConcatNative, tc.args...)
			if err != nil {
				t.Fatalf("ConcatNative: %v", err)
			}
			if len(out) != 1 || out[0].Kind() != value.KindString {
				t.Fatalf("results = %v, want 1 string", out)
			}
			if out[0].Str() != tc.want {
				t.Errorf("concat = %q, want %q", out[0].Str(), tc.want)
			}
		})
	}
}

// negZero produces a signed negative zero at runtime — the Go constant
// -0.0 folds to positive zero (constants carry no sign), and the official
// formats the signed value "-0.0" (probe tb01).
func negZero() float64 {
	z := 0.0
	return -z
}

func TestConcatInvalidValues(t *testing.T) {
	fnVal := fnOf(func(L *runtime.State) (int, error) { return 0, nil })
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"boolean element", []value.Value{seq(t, value.Int(1), value.Bool(true), value.Str("x")), value.Str(",")},
			"invalid value (boolean) at index 2 in table for 'concat'"},
		{"table element", []value.Value{seq(t, value.Str("a"), seq(t), value.Str("c")), value.Str(",")},
			"invalid value (table) at index 2 in table for 'concat'"},
		{"function element at 1", []value.Value{seq(t, fnVal), value.Str(",")},
			"invalid value (function) at index 1 in table for 'concat'"},
		{"function element at 3", []value.Value{seq(t, value.Int(1), value.Int(2), fnVal), value.Str(",")},
			"invalid value (function) at index 3 in table for 'concat'"},
		{"nil element", []value.Value{mkList(t, 2, value.Nil(), value.Int(2)), value.Str(",")},
			"invalid value (nil) at index 1 in table for 'concat'"},
		{"i past #t hits nil at 4", []value.Value{seqI(t, 1, 2, 3), value.Str(","), value.Int(1), value.Int(5)},
			"invalid value (nil) at index 4 in table for 'concat'"},
		{"i = 0 hits t[0]", []value.Value{seqI(t, 1, 2, 3), value.Str(","), value.Int(0), value.Int(3)},
			"invalid value (nil) at index 0 in table for 'concat'"},
		{"explicit last past #t stops at nil", []value.Value{seqI(t, 1, 2), value.Str(","), value.Int(1), value.Int(4)},
			"invalid value (nil) at index 3 in table for 'concat'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := callRuns(t, ConcatNative, tc.args...)
			wantLuaErr(t, err, tc.want)
		})
	}
}

func TestConcatChecktab(t *testing.T) {
	// Duck: __index function + __len 3 (the official probes d/d2).
	d := withMt(t, seq(t),
		indexBy(func(k value.Value) value.Value {
			return value.Str("v" + value.NumberToString(k))
		}),
		value.Nil(), lenTo(value.Int(3)))
	out, err := callRuns(t, ConcatNative, d, value.Str(","))
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Str() != "v1,v2,v3" {
		t.Errorf("duck concat = %q, want %q", out[0].Str(), "v1,v2,v3")
	}
	// Duck: __index returning numbers (coercion through NumberToString).
	d2 := withMt(t, seq(t),
		indexBy(func(k value.Value) value.Value { return k }), value.Nil(), lenTo(value.Int(3)))
	out, err = callRuns(t, ConcatNative, d2, value.Str("-"))
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Str() != "1-2-3" {
		t.Errorf("number duck concat = %q, want %q", out[0].Str(), "1-2-3")
	}
	// Duck: __index chain TABLE miss -> nil element -> invalid value (nil).
	d3 := withMt(t, seq(t), seq(t), value.Nil(), lenTo(value.Int(1)))
	_, err = callRuns(t, ConcatNative, d3, value.Str(","))
	wantLuaErr(t, err, "invalid value (nil) at index 1 in table for 'concat'")
}

func TestConcatTypeErrors(t *testing.T) {
	cases := []struct {
		name string
		args []value.Value
		want string
	}{
		{"string without __len", []value.Value{value.Str("hello"), value.Str("-")},
			"bad argument #1 to 'table.concat' (table expected, got string)"},
		{"number", []value.Value{value.Int(42)},
			"bad argument #1 to 'table.concat' (table expected, got number)"},
		{"nil", []value.Value{value.Nil()},
			"bad argument #1 to 'table.concat' (table expected, got nil)"},
		{"boolean", []value.Value{value.Bool(true)},
			"bad argument #1 to 'table.concat' (table expected, got boolean)"},
		{"boolean sep", []value.Value{seq(t, value.Str("a")), value.Bool(true)},
			"bad argument #2 to 'table.concat' (string expected, got boolean)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := callRuns(t, ConcatNative, tc.args...)
			wantLuaErr(t, err, tc.want)
		})
	}
}

// TestChecktabStringMetatable pins the aux_getn TAB_L requirement (the
// official macro, ltablib.c:33, ORs TAB_L into every checktab): with the
// string library loaded a string carries the official STRING metatable
// (eight arithmetic fields + __index; __len and __newindex ABSENT — the
// field list verified against lua 5.4.9 by probe, and mirrored by the
// string library's createMetatable), so all four length-reading functions
// reject it. The bare-state goldens can't see this shape (no STRING
// metatable without the library); probe auxprobe2.lua pinned the official
// behavior: every call below fails with "table expected, got string".
func TestChecktabStringMetatable(t *testing.T) {
	cases := []struct {
		name string
		fn   runtime.NativeFunc
		args []value.Value
		msg  string
	}{
		{"concat", ConcatNative, []value.Value{value.Str("hello"), value.Str("-")},
			"bad argument #1 to 'table.concat' (table expected, got string)"},
		{"insert", InsertNative, []value.Value{value.Str("hello"), value.Int(99)},
			"bad argument #1 to 'table.insert' (table expected, got string)"},
		{"remove", RemoveNative, []value.Value{value.Str("hello")},
			"bad argument #1 to 'table.remove' (table expected, got string)"},
		{"sort", SortNative, []value.Value{value.Str("hello")},
			"bad argument #1 to 'table.sort' (table expected, got string)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			L := runtime.NewState()
			if _, err := strlib.NewLib(L); err != nil {
				t.Fatal(err)
			}
			if err := L.PushMany(tc.args); err != nil {
				t.Fatal(err)
			}
			if _, err := tc.fn(L); err == nil {
				t.Fatal("call succeeded, want checktab failure")
			} else {
				wantLuaErr(t, err, tc.msg)
			}
		})
	}
}

// ---- insert (tb02) ----

func TestInsertAppend(t *testing.T) {
	// 2-arg form: append at e = #t + 1; zero results.
	v := seqI(t, 1, 2)
	out, err := callRuns(t, InsertNative, v, value.Int(3))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("nresults = %d, want 0", len(out))
	}
	wantSeq(t, v, value.Int(1), value.Int(2), value.Int(3))
	// Append to the empty table.
	v2 := seq(t)
	if _, err := callRuns(t, InsertNative, v2, value.Str("x")); err != nil {
		t.Fatal(err)
	}
	wantSeq(t, v2, value.Str("x"))
}

func TestInsertPosition(t *testing.T) {
	t.Run("3-arg shifts up", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		if _, err := callRuns(t, InsertNative, v, value.Int(2), value.Str("x")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(1), value.Str("x"), value.Int(2), value.Int(3))

		v2 := seqI(t, 1, 2, 3)
		if _, err := callRuns(t, InsertNative, v2, value.Int(1), value.Str("y")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v2, value.Str("y"), value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("pos bound is [#t+1]", func(t *testing.T) {
		// pos == #t allowed.
		v := seqI(t, 1, 2)
		if _, err := callRuns(t, InsertNative, v, value.Int(2), value.Str("z")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(1), value.Str("z"), value.Int(2))
		// pos == #t+1 appends (3-arg form).
		v2 := seqI(t, 1, 2, 3)
		if _, err := callRuns(t, InsertNative, v2, value.Int(4), value.Str("x")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v2, value.Int(1), value.Int(2), value.Int(3), value.Str("x"))
		// pos == 0 / -1 wrap past the bound; pos == #t+2 is out.
		for _, pos := range []int64{0, -1, 4} {
			_, err := callRuns(t, InsertNative, seqI(t, 1, 2), value.Int(pos), value.Str("x"))
			wantLuaErr(t, err, "bad argument #2 to 'table.insert' (position out of bounds)")
		}
		// Empty table: e = 1, pos = 1 IS in bounds.
		v3 := seq(t)
		if _, err := callRuns(t, InsertNative, v3, value.Int(1), value.Str("x")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v3, value.Str("x"))
	})

	t.Run("pos coercion", func(t *testing.T) {
		v := seqI(t, 1, 2)
		if _, err := callRuns(t, InsertNative, v, value.Str("2"), value.Str("x")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(1), value.Str("x"), value.Int(2))

		_, err := callRuns(t, InsertNative, seqI(t, 1), value.Float(2.5), value.Str("x"))
		wantLuaErr(t, err, "bad argument #2 to 'table.insert' (number has no integer representation)")

		v2 := seqI(t, 1, 2)
		if _, err := callRuns(t, InsertNative, v2, value.Float(2.0), value.Str("x")); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v2, value.Int(1), value.Str("x"), value.Int(2))
	})
}

func TestInsertArityAndTypes(t *testing.T) {
	t.Run("arity errors", func(t *testing.T) {
		_, err := callRuns(t, InsertNative, seqI(t, 1))
		wantLuaErr(t, err, "wrong number of arguments to 'insert'")
		_, err = callRuns(t, InsertNative)
		wantLuaErr(t, err, "bad argument #1 to 'table.insert' (table expected, got no value)")
		_, err = callRuns(t, InsertNative, seqI(t, 1), value.Int(1), value.Str("a"), value.Str("b"))
		wantLuaErr(t, err, "wrong number of arguments to 'insert'")
	})

	t.Run("non-table first argument", func(t *testing.T) {
		_, err := callRuns(t, InsertNative, value.Int(42), value.Int(1))
		wantLuaErr(t, err, "bad argument #1 to 'table.insert' (table expected, got number)")
		_, err = callRuns(t, InsertNative, value.Nil(), value.Int(1))
		wantLuaErr(t, err, "bad argument #1 to 'table.insert' (table expected, got nil)")
		// A function cannot carry a metatable from Lua (setmetatable is
		// table-only) -> the duck branch never fires for it.
		_, err = callRuns(t, InsertNative, fnOf(func(L *runtime.State) (int, error) { return 0, nil }), value.Int(1))
		wantLuaErr(t, err, "bad argument #1 to 'table.insert' (table expected, got function)")
	})
}

func TestInsertDuck(t *testing.T) {
	// The tb02 duck: __index a/b, __newindex captures, __len 3.
	// e = 3+1 = 4; pos = 2; shift i=4..3: seti(4, geti(3)=nil),
	// seti(3, geti(2)="b"); final seti(2, "X").
	side := luaTable.New()
	d := withMt(t, seq(t),
		indexBy(func(k value.Value) value.Value {
			if k == value.Int(1) {
				return value.Str("a")
			}
			if k == value.Int(2) {
				return value.Str("b")
			}
			return value.Nil()
		}),
		captureInto(side, false),
		lenTo(value.Int(3)))
	if _, err := callRuns(t, InsertNative, d, value.Int(2), value.Str("X")); err != nil {
		t.Fatal(err)
	}
	if got := side.Get(value.Int(2)); !value.Equal(got, value.Str("X")) {
		t.Errorf("side[2] = %v, want \"X\"", got)
	}
	if got := side.Get(value.Int(3)); !value.Equal(got, value.Str("b")) {
		t.Errorf("side[3] = %v, want \"b\" (the shifted element)", got)
	}
	if !side.Get(value.Int(1)).IsNil() {
		t.Error("side[1] must stay untouched")
	}
	if !side.Get(value.Int(4)).IsNil() {
		t.Errorf("side[4] = %v, want absent (the nil shift write)", side.Get(value.Int(4)))
	}
	if n := asTable(t, d).Len(); n != 0 {
		t.Errorf("#t = %d, want 0 (the raw table stays empty)", n)
	}
}

func TestInsertTableWithPartialMetatable(t *testing.T) {
	// The official's table arm returns before inspecting the metatable:
	// insert proceeds via __len=1, raw seti stores.
	d2 := withMt(t, seq(t),
		fnOf(func(L *runtime.State) (int, error) { return 0, nil }), value.Nil(), lenTo(value.Int(1)))
	out, err := callRuns(t, InsertNative, d2, value.Int(1), value.Str("x"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("nresults = %d, want 0", len(out))
	}
	tbl := asTable(t, d2)
	if got := tbl.Get(value.Int(1)); !value.Equal(got, value.Str("x")) {
		t.Errorf("d2[1] = %v, want \"x\"", got)
	}
	if n := tbl.Len(); n != 1 {
		t.Errorf("#t = %d, want 1 (the __len metamethod)", n)
	}
}

func TestInsertMixedKeys(t *testing.T) {
	v := mkTable(t, value.Int(1), value.Int(1), value.Int(2), value.Int(2), value.Str("k"), value.Int(9))
	if _, err := callRuns(t, InsertNative, v, value.Int(3), value.Str("x")); err != nil {
		t.Fatal(err)
	}
	wantSeq(t, v, value.Int(1), value.Int(2), value.Str("x"))
	if got := asTable(t, v).Get(value.Str("k")); got != value.Int(9) {
		t.Errorf("t.k = %v, want 9 (untouched)", got)
	}
	// Float elements shift intact.
	v2 := seq(t, value.Float(1.5))
	if _, err := callRuns(t, InsertNative, v2, value.Int(1), value.Int(2)); err != nil {
		t.Fatal(err)
	}
	wantSeq(t, v2, value.Int(2), value.Float(1.5))
}

// ---- remove (tb03) ----

func TestRemoveBasics(t *testing.T) {
	t.Run("default pos appends", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, RemoveNative, v)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || out[0] != value.Int(3) {
			t.Fatalf("results = %v, want [3]", out)
		}
		wantSeq(t, v, value.Int(1), value.Int(2))
	})

	t.Run("middle pos shifts down", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, RemoveNative, v, value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(2) {
			t.Errorf("result = %v, want 2", out[0])
		}
		wantSeq(t, v, value.Int(1), value.Int(3))
	})

	t.Run("pos == size is a no-shift", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, RemoveNative, v, value.Int(3))
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(3) {
			t.Errorf("result = %v, want 3", out[0])
		}
		wantSeq(t, v, value.Int(1), value.Int(2))
	})

	t.Run("pos == size+1 allowed, returns nil", func(t *testing.T) {
		v := seqI(t, 1, 2)
		out, err := callRuns(t, RemoveNative, v, value.Int(3))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !out[0].IsNil() {
			t.Fatalf("results = %v, want exactly [nil]", out)
		}
		wantSeq(t, v, value.Int(1), value.Int(2))
	})

	t.Run("empty table returns exactly one nil", func(t *testing.T) {
		v := seq(t)
		out, err := callRuns(t, RemoveNative, v)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !out[0].IsNil() {
			t.Fatalf("results = %v, want exactly [nil]", out)
		}
		if !asTable(t, v).Get(value.Int(0)).IsNil() {
			t.Error("t[0] must stay absent")
		}
	})

	t.Run("single element", func(t *testing.T) {
		v := seqI(t, 7)
		out, err := callRuns(t, RemoveNative, v)
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(7) {
			t.Errorf("result = %v, want 7", out[0])
		}
		if n := asTable(t, v).Len(); n != 0 {
			t.Errorf("#t = %d, want 0", n)
		}
	})
}

func TestRemoveErrors(t *testing.T) {
	t.Run("out of bounds", func(t *testing.T) {
		for _, pos := range []int64{4, 0, -1} {
			_, err := callRuns(t, RemoveNative, seqI(t, 1, 2), value.Int(pos))
			wantLuaErr(t, err, "bad argument #2 to 'table.remove' (position out of bounds)")
		}
	})

	t.Run("pos coercion", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, RemoveNative, v, value.Str("2"))
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(2) {
			t.Errorf("string pos result = %v, want 2", out[0])
		}
		_, err = callRuns(t, RemoveNative, seqI(t, 1), value.Float(1.5))
		wantLuaErr(t, err, "bad argument #2 to 'table.remove' (number has no integer representation)")
		v2 := seqI(t, 1, 2)
		out, err = callRuns(t, RemoveNative, v2, value.Float(2.0))
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(2) {
			t.Errorf("float pos result = %v, want 2", out[0])
		}
	})

	t.Run("non-table and missing", func(t *testing.T) {
		_, err := callRuns(t, RemoveNative, value.Int(42))
		wantLuaErr(t, err, "bad argument #1 to 'table.remove' (table expected, got number)")
		_, err = callRuns(t, RemoveNative)
		wantLuaErr(t, err, "bad argument #1 to 'table.remove' (table expected, got no value)")
	})

	t.Run("extra args ignored", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, RemoveNative, v, value.Int(1), value.Str("extra"))
		if err != nil {
			t.Fatal(err)
		}
		if out[0] != value.Int(1) {
			t.Errorf("result = %v, want 1", out[0])
		}
		wantSeq(t, v, value.Int(2), value.Int(3))
	})
}

func TestRemoveDuck(t *testing.T) {
	// The tb03 duck: __len=2, __index a/b, __newindex captures
	// tostring(v). remove(d) -> "b"; side[2] is the STRING "nil".
	side := luaTable.New()
	d := withMt(t, seq(t),
		indexBy(func(k value.Value) value.Value {
			if k == value.Int(1) {
				return value.Str("a")
			}
			if k == value.Int(2) {
				return value.Str("b")
			}
			return value.Nil()
		}),
		captureInto(side, true),
		lenTo(value.Int(2)))
	out, err := callRuns(t, RemoveNative, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || !value.Equal(out[0], value.Str("b")) {
		t.Fatalf("results = %v, want [\"b\"]", out)
	}
	if !side.Get(value.Int(1)).IsNil() {
		t.Error("side[1] must stay untouched")
	}
	if got := side.Get(value.Int(2)); !value.Equal(got, value.Str("nil")) {
		t.Errorf("side[2] = %v (%s), want the STRING \"nil\" (type() pin)", got, got.TypeName())
	}
}

func TestRemovePartialMetatableTable(t *testing.T) {
	// d2: __index function (yields nil) + __len=1, no __newindex.
	// remove proceeds via __len=1; the nil write is a raw no-op.
	d2 := withMt(t, seq(t),
		fnOf(func(L *runtime.State) (int, error) { return 0, nil }), value.Nil(), lenTo(value.Int(1)))
	out, err := callRuns(t, RemoveNative, d2)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || !out[0].IsNil() {
		t.Fatalf("results = %v, want exactly [nil]", out)
	}
}

func TestRemoveRawStoreAfterShift(t *testing.T) {
	// t9 = {1,2,3}; remove(t9, 2) -> t[2] == 3 (the shifted element),
	// the key-3 slot took the nil write.
	v := seqI(t, 1, 2, 3)
	if _, err := callRuns(t, RemoveNative, v, value.Int(2)); err != nil {
		t.Fatal(err)
	}
	tbl := asTable(t, v)
	if got := tbl.Get(value.Int(2)); got != value.Int(3) {
		t.Errorf("t[2] = %v, want 3", got)
	}
	if !tbl.Get(value.Int(3)).IsNil() {
		t.Errorf("t[3] = %v, want nil (removed)", tbl.Get(value.Int(3)))
	}
}

// ---- move (tb04) ----

func TestMoveBasics(t *testing.T) {
	t.Run("copy to distinct table", func(t *testing.T) {
		src := seqI(t, 1, 2, 3, 4, 5)
		dst := seq(t)
		out, err := callRuns(t, MoveNative, src, value.Int(2), value.Int(4), value.Int(1), dst)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !value.Equal(out[0], dst) {
			t.Fatalf("results = %v, want [dst] (identity)", out)
		}
		wantSeq(t, dst, value.Int(2), value.Int(3), value.Int(4))
	})

	t.Run("default destination is the same table", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, MoveNative, v, value.Int(1), value.Int(2), value.Int(1))
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], v) {
			t.Errorf("result = %v, want the source table itself", out[0])
		}
		wantSeq(t, v, value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("distinct tables copy forward even when overlapping", func(t *testing.T) {
		a := seqI(t, 1, 2, 3)
		b := seq(t)
		out, err := callRuns(t, MoveNative, a, value.Int(1), value.Int(3), value.Int(1), b)
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], b) {
			t.Errorf("result = %v, want b", out[0])
		}
		wantSeq(t, b, value.Int(1), value.Int(2), value.Int(3))
		wantSeq(t, a, value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("empty interval", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, MoveNative, v, value.Int(3), value.Int(1), value.Int(1))
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], v) {
			t.Errorf("result = %v, want v", out[0])
		}
		wantSeq(t, v, value.Int(1), value.Int(2), value.Int(3))
	})
}

func TestMoveOverlapDirections(t *testing.T) {
	t.Run("reverse overlap (t <= e, same table)", func(t *testing.T) {
		// t[1..3] -> position 3: reverse copy.
		v := seqI(t, 1, 2, 3, 4, 5)
		if _, err := callRuns(t, MoveNative, v, value.Int(1), value.Int(3), value.Int(3)); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(1), value.Int(2), value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("forward overlap t > e", func(t *testing.T) {
		v := seqI(t, 1, 2, 3, 4, 5)
		if _, err := callRuns(t, MoveNative, v, value.Int(1), value.Int(3), value.Int(6)); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(1), value.Int(2), value.Int(3), value.Int(4), value.Int(5),
			value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("forward t <= f", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		if _, err := callRuns(t, MoveNative, v, value.Int(2), value.Int(3), value.Int(1)); err != nil {
			t.Fatal(err)
		}
		wantSeq(t, v, value.Int(2), value.Int(3), value.Int(3))
	})

	t.Run("__eq duck forces reverse", func(t *testing.T) {
		// A distinct destination whose __eq says equal counts as
		// overlapping -> reverse copy: d[2]=c[1], d[3]=c[2], d[4]=c[3].
		c := seqI(t, 1, 2, 3)
		d := seq(t)
		mt := luaTable.New()
		mt.Set(value.Str("__eq"), fnOf(func(L *runtime.State) (int, error) {
			return 1, L.Push(value.Bool(true))
		}))
		asTable(t, d).SetMetatable(mt)
		if _, err := callRuns(t, MoveNative, c, value.Int(1), value.Int(3), value.Int(2), d); err != nil {
			t.Fatal(err)
		}
		tbl := asTable(t, d)
		if !tbl.Get(value.Int(1)).IsNil() {
			t.Errorf("d[1] = %v, want nil", tbl.Get(value.Int(1)))
		}
		for i, want := range []int64{1, 2, 3} {
			if got := tbl.Get(value.Int(int64(i) + 2)); got != value.Int(want) {
				t.Errorf("d[%d] = %v, want %d", i+2, got, want)
			}
		}
	})
}

func TestMoveGuards(t *testing.T) {
	const maxI = int64(9223372036854775807)

	t.Run("too many elements to move", func(t *testing.T) {
		// f <= 0 and e >= MAX+f (the C comparison wraps).
		_, err := callRuns(t, MoveNative, seqI(t, 1), value.Int(0), value.Int(maxI), value.Int(1))
		wantLuaErr(t, err, "bad argument #3 to 'table.move' (too many elements to move)")
		_, err = callRuns(t, MoveNative, seqI(t, 1), value.Int(-1), value.Int(maxI-1), value.Int(1))
		wantLuaErr(t, err, "bad argument #3 to 'table.move' (too many elements to move)")
		// f = MIN, e = MAX: MAX < MAX+MIN (= -1 wrapping) is false.
		_, err = callRuns(t, MoveNative, seqI(t, 1), value.Int(-maxI-1), value.Int(maxI), value.Int(1))
		wantLuaErr(t, err, "bad argument #3 to 'table.move' (too many elements to move)")
	})

	t.Run("destination wrap around", func(t *testing.T) {
		// n=3, t=MAX > MAX-2.
		_, err := callRuns(t, MoveNative, seqI(t, 1, 2, 3), value.Int(1), value.Int(3), value.Int(maxI))
		wantLuaErr(t, err, "bad argument #4 to 'table.move' (destination wrap around)")
	})

	t.Run("boundary t == MAX-n+1 is allowed", func(t *testing.T) {
		const big = int64(9223372036854775805) // MAX-2
		src := seqI(t, 1, 2, 3)
		dst := seq(t)
		if _, err := callRuns(t, MoveNative, src, value.Int(1), value.Int(3), value.Int(big), dst); err != nil {
			t.Fatal(err)
		}
		tbl := asTable(t, dst)
		for i, want := range []int64{1, 2, 3} {
			if got := tbl.Get(value.Int(big + int64(i))); got != value.Int(want) {
				t.Errorf("t[MAX-%d] = %v, want %d", 2-i, got, want)
			}
		}
	})

	t.Run("negative source indices read nil", func(t *testing.T) {
		dst := seq(t)
		out, err := callRuns(t, MoveNative, seqI(t, 1, 2), value.Int(-5), value.Int(-3), value.Int(10), dst)
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], dst) {
			t.Errorf("result = %v, want dst", out[0])
		}
		tbl := asTable(t, dst)
		for _, k := range []int64{10, 11, 12} {
			if !tbl.Get(value.Int(k)).IsNil() {
				t.Errorf("dst[%d] = %v, want nil", k, tbl.Get(value.Int(k)))
			}
		}
	})

	t.Run("non-table src and dst", func(t *testing.T) {
		_, err := callRuns(t, MoveNative, value.Int(42), value.Int(1), value.Int(2), value.Int(1))
		wantLuaErr(t, err, "bad argument #1 to 'table.move' (table expected, got number)")
		_, err = callRuns(t, MoveNative, seqI(t, 1), value.Int(1), value.Int(2), value.Int(1), value.Int(42))
		wantLuaErr(t, err, "bad argument #5 to 'table.move' (table expected, got number)")
	})
}

func TestMoveMisc(t *testing.T) {
	t.Run("explicit nil destination is the same table", func(t *testing.T) {
		v := seqI(t, 1)
		out, err := callRuns(t, MoveNative, v, value.Int(1), value.Int(2), value.Int(1), value.Nil())
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], v) {
			t.Errorf("result = %v, want v (tt=1 on nil)", out[0])
		}
		wantSeq(t, v, value.Int(1))
		// e=2 read the absent slot; the nil write left t[2] absent.
		if !asTable(t, v).Get(value.Int(2)).IsNil() {
			t.Error("t[2] must stay nil")
		}
	})

	t.Run("string coercion of f/e/t", func(t *testing.T) {
		v := seqI(t, 1, 2, 3)
		out, err := callRuns(t, MoveNative, v, value.Str("1"), value.Str("2"), value.Str("10"))
		if err != nil {
			t.Fatal(err)
		}
		if !value.Equal(out[0], v) {
			t.Errorf("result = %v, want v", out[0])
		}
		tbl := asTable(t, v)
		if got := tbl.Get(value.Int(10)); got != value.Int(1) {
			t.Errorf("t[10] = %v, want 1", got)
		}
		if got := tbl.Get(value.Int(11)); got != value.Int(2) {
			t.Errorf("t[11] = %v, want 2", got)
		}
	})

	t.Run("dst __newindex duck captures the writes", func(t *testing.T) {
		side := luaTable.New()
		dst2 := withMt(t, seq(t), value.Nil(), captureInto(side, false), value.Nil())
		if _, err := callRuns(t, MoveNative, seqI(t, 7, 8), value.Int(1), value.Int(2), value.Int(5), dst2); err != nil {
			t.Fatal(err)
		}
		if got := side.Get(value.Int(5)); got != value.Int(7) {
			t.Errorf("side[5] = %v, want 7", got)
		}
		if got := side.Get(value.Int(6)); got != value.Int(8) {
			t.Errorf("side[6] = %v, want 8", got)
		}
	})
}

// ---- pack (tb05) ----

func TestPack(t *testing.T) {
	t.Run("elements and n", func(t *testing.T) {
		out, err := callRuns(t, PackNative, value.Int(1), value.Int(2), value.Int(3))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 {
			t.Fatalf("nresults = %d, want 1", len(out))
		}
		tbl := asTable(t, out[0])
		if got := tbl.Get(value.Str("n")); got != value.Int(3) {
			t.Errorf("t.n = %v, want 3", got)
		}
		for i := int64(1); i <= 3; i++ {
			if got := tbl.Get(value.Int(i)); got != value.Int(i) {
				t.Errorf("t[%d] = %v, want %d", i, got, i)
			}
		}
	})

	t.Run("nil args counted but keys vanish", func(t *testing.T) {
		out, err := callRuns(t, PackNative, value.Int(1), value.Nil(), value.Int(3))
		if err != nil {
			t.Fatal(err)
		}
		tbl := asTable(t, out[0])
		if got := tbl.Get(value.Str("n")); got != value.Int(3) {
			t.Errorf("t.n = %v, want 3", got)
		}
		if got := tbl.Get(value.Int(1)); got != value.Int(1) {
			t.Errorf("t[1] = %v, want 1", got)
		}
		if !tbl.Get(value.Int(2)).IsNil() {
			t.Errorf("t[2] = %v, want nil (the key vanishes)", tbl.Get(value.Int(2)))
		}
		if got := tbl.Get(value.Int(3)); got != value.Int(3) {
			t.Errorf("t[3] = %v, want 3", got)
		}
		// The exact pairs-visible key set ("1,3,n") is pinned by the tb05
		// e2e run; here the observable-nil write is enough (the table's
		// array/hash split is representation detail).
	})

	t.Run("empty pack", func(t *testing.T) {
		out, err := callRuns(t, PackNative)
		if err != nil {
			t.Fatal(err)
		}
		tbl := asTable(t, out[0])
		if got := tbl.Get(value.Str("n")); got != value.Int(0) {
			t.Errorf("t.n = %v, want 0", got)
		}
		if n := tbl.Len(); n != 0 {
			t.Errorf("#t = %d, want 0", n)
		}
	})

	t.Run("mixed kinds and floats", func(t *testing.T) {
		out, err := callRuns(t, PackNative, value.Str("x"), value.Bool(true))
		if err != nil {
			t.Fatal(err)
		}
		tbl := asTable(t, out[0])
		if got := tbl.Get(value.Str("n")); got != value.Int(2) {
			t.Errorf("t.n = %v, want 2", got)
		}
		if got := tbl.Get(value.Int(1)); !value.Equal(got, value.Str("x")) {
			t.Errorf("t[1] = %v, want \"x\"", got)
		}
		if got := tbl.Get(value.Int(2)); got != value.Bool(true) {
			t.Errorf("t[2] = %v, want true", got)
		}
		out, err = callRuns(t, PackNative, value.Float(1.5), value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		tbl = asTable(t, out[0])
		if got := tbl.Get(value.Int(1)); got != value.Float(1.5) {
			t.Errorf("t[1] = %v, want 1.5", got)
		}
		if got := tbl.Get(value.Int(2)); got != value.Int(2) {
			t.Errorf("t[2] = %v, want 2", got)
		}
	})
}

// ---- unpack (tb05) ----

func TestUnpackRanges(t *testing.T) {
	u := seqI(t, 10, 20, 30)

	t.Run("defaults", func(t *testing.T) {
		out, err := callRuns(t, UnpackNative, u)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 3 || out[0] != value.Int(10) || out[2] != value.Int(30) {
			t.Errorf("results = %v, want [10 20 30]", out)
		}
	})

	t.Run("explicit ranges", func(t *testing.T) {
		out, err := callRuns(t, UnpackNative, u, value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 2 || out[0] != value.Int(20) || out[1] != value.Int(30) {
			t.Errorf("results = %v, want [20 30]", out)
		}
		out, err = callRuns(t, UnpackNative, u, value.Int(1), value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 2 || out[1] != value.Int(20) {
			t.Errorf("results = %v, want [10 20]", out)
		}
		// i > e: empty range, zero results.
		out, err = callRuns(t, UnpackNative, u, value.Int(3), value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 0 {
			t.Errorf("results = %v, want none", out)
		}
		// e past #t: trailing nils.
		out, err = callRuns(t, UnpackNative, u, value.Int(1), value.Int(5))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 5 || !out[3].IsNil() || !out[4].IsNil() {
			t.Errorf("results = %v, want [10 20 30 nil nil]", out)
		}
		// i == e: single value.
		out, err = callRuns(t, UnpackNative, u, value.Int(2), value.Int(2))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || out[0] != value.Int(20) {
			t.Errorf("results = %v, want [20]", out)
		}
	})

	t.Run("negative i wraps extra leading nils", func(t *testing.T) {
		// i=0: n = 3-0 = 3, ++n = 4 -> t[0], t[1], t[2], t[3].
		out, err := callRuns(t, UnpackNative, u, value.Int(0))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 4 || !out[0].IsNil() || out[1] != value.Int(10) || out[3] != value.Int(30) {
			t.Errorf("results = %v, want [nil 10 20 30]", out)
		}
		// i=-1: n = 4, ++n = 5.
		out, err = callRuns(t, UnpackNative, u, value.Int(-1))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 5 {
			t.Errorf("results = %d values, want 5", len(out))
		}
		// i=-2: n = 5, ++n = 6 (the select("#") pin).
		out, err = callRuns(t, UnpackNative, u, value.Int(-2))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 6 {
			t.Errorf("results = %d values, want 6", len(out))
		}
	})

	t.Run("empty table", func(t *testing.T) {
		out, err := callRuns(t, UnpackNative, seq(t), value.Int(1), value.Int(1))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !out[0].IsNil() {
			t.Errorf("results = %v, want exactly [nil]", out)
		}
		out, err = callRuns(t, UnpackNative, seq(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 0 {
			t.Errorf("results = %v, want none (i=1 > e=0)", out)
		}
	})
}

func TestUnpackErrors(t *testing.T) {
	u := seqI(t, 10, 20, 30)

	t.Run("too many results", func(t *testing.T) {
		// n = 2147483645 < INT_MAX: the checkstack arm raises.
		_, err := callRuns(t, UnpackNative, seq(t), value.Int(1), value.Int(2147483646))
		wantLuaErr(t, err, "too many results to unpack")
		// n wraps past INT_MAX: the first arm raises.
		_, err = callRuns(t, UnpackNative, seqI(t, 1), value.Int(1), value.Int(9223372036854775807))
		wantLuaErr(t, err, "too many results to unpack")
	})

	t.Run("e checks", func(t *testing.T) {
		_, err := callRuns(t, UnpackNative, u, value.Int(1), value.Float(2.5))
		wantLuaErr(t, err, "bad argument #3 to 'table.unpack' (number has no integer representation)")
		_, err = callRuns(t, UnpackNative, u, value.Int(1), value.Str("x"))
		wantLuaErr(t, err, "bad argument #3 to 'table.unpack' (number expected, got string)")
		// String coercion of i/e.
		out, err := callRuns(t, UnpackNative, u, value.Str("2"), value.Str("3"))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 2 || out[0] != value.Int(20) || out[1] != value.Int(30) {
			t.Errorf("results = %v, want [20 30]", out)
		}
		// Float-integral e passes.
		out, err = callRuns(t, UnpackNative, u, value.Int(1), value.Float(3.0))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 3 {
			t.Errorf("results = %d values, want 3", len(out))
		}
	})

	t.Run("no checktab: strings and numbers", func(t *testing.T) {
		// unpack("hello") with the string library loaded: #s = 5, the
		// __index chain misses -> five nils (probe tb05).
		L := runtime.NewState()
		if _, err := strlib.NewLib(L); err != nil {
			t.Fatal(err)
		}
		if err := L.PushMany([]value.Value{value.Str("hello")}); err != nil {
			t.Fatal(err)
		}
		n, err := UnpackNative(L)
		if err != nil {
			t.Fatal(err)
		}
		if n != 5 {
			t.Fatalf("nresults = %d, want 5", n)
		}
		for i := 0; i < n; i++ {
			if v := L.Get(L.Top() - n + i); !v.IsNil() {
				t.Errorf("result[%d] = %v, want nil", i, v)
			}
		}
		// A number raises the objlen typeerror (bare).
		_, err = callRuns(t, UnpackNative, value.Int(42))
		wantLuaErr(t, err, "attempt to get length of a number value")
	})

	t.Run("duck __len conversions", func(t *testing.T) {
		// __index k*100 + __len 3.
		d := withMt(t, seq(t),
			indexBy(func(k value.Value) value.Value {
				if k.Kind() == value.KindInt {
					return value.Int(k.Int() * 100)
				}
				return value.Nil()
			}), value.Nil(), lenTo(value.Int(3)))
		out, err := callRuns(t, UnpackNative, d)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 3 || out[0] != value.Int(100) || out[2] != value.Int(300) {
			t.Errorf("results = %v, want [100 200 300]", out)
		}

		mkDuck := func(lenVal value.Value) value.Value {
			return withMt(t, seq(t),
				indexBy(func(k value.Value) value.Value { return k }), value.Nil(), lenTo(lenVal))
		}
		// __len 2.7: F2Ieq rejects.
		_, err = callRuns(t, UnpackNative, mkDuck(value.Float(2.7)))
		wantLuaErr(t, err, "object length is not an integer")
		// __len 2.0: passes.
		out, err = callRuns(t, UnpackNative, mkDuck(value.Float(2.0)))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 2 || out[1] != value.Int(2) {
			t.Errorf("results = %v, want [1 2]", out)
		}
		// __len "3": numeric-string coercion.
		out, err = callRuns(t, UnpackNative, mkDuck(value.Str("3")))
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 3 || out[2] != value.Int(3) {
			t.Errorf("results = %v, want [1 2 3]", out)
		}
		// Partial / non-numeric / out-of-range values fail.
		for _, bad := range []value.Value{value.Str("3x"), value.Str("x"), value.Float(1e300)} {
			_, err = callRuns(t, UnpackNative, mkDuck(bad))
			wantLuaErr(t, err, "object length is not an integer")
		}
	})

	t.Run("__index chain table hit", func(t *testing.T) {
		d := withMt(t, seq(t),
			mkTable(t, value.Int(1), value.Str("a")), value.Nil(), lenTo(value.Int(1)))
		out, err := callRuns(t, UnpackNative, d)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !value.Equal(out[0], value.Str("a")) {
			t.Errorf("results = %v, want [\"a\"]", out)
		}
	})
}

// ---- registration (ltablib.c:404-415) ----

func TestNewLib(t *testing.T) {
	L := runtime.NewState() // GC-010: the charge channel for the registration keys
	lib, err := NewLib(L)
	if err != nil {
		t.Fatal(err)
	}
	tbl := asTable(t, lib)
	for _, name := range []string{"concat", "insert", "pack", "unpack", "remove", "move", "sort"} {
		v := tbl.Get(value.Str(name))
		if _, ok := runtime.AsFunction(v); !ok {
			t.Errorf("table.%s = %v (%s), want function", name, v, v.TypeName())
		}
	}
	// sort is registered like the rest (the engine lives in sort.go).
	sorted := seqI(t, 3, 1, 2)
	out, err := callRuns(t, SortNative, sorted)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("sort nresults = %d, want 0", len(out))
	}
	wantSeq(t, sorted, value.Int(1), value.Int(2), value.Int(3))
}

// ---- error-propagation battery (err1, official capture 2026-12-16) ----

// failWith builds a native that raises msg — the bare-state shape of the
// official probe's `boom(s)` closure. The official metamethods are Lua
// frames, so their errors carry "err1.lua:N: " decoration (pinned by the
// err1 end-to-end battery); bare-state natives raise bare. What this
// section pins is the propagation contract: every C-API seam failure
// surfaces through the library native unswallowed, message unchanged.
func failWith(msg string) value.Value {
	return fnOf(func(L *runtime.State) (int, error) {
		return 0, L.Raise(value.Str(msg))
	})
}

// noopFn builds a native that succeeds doing nothing (the presence-only
// metamethod slot the official probes carry).
func noopFn() value.Value {
	return fnOf(func(L *runtime.State) (int, error) { return 0, nil })
}

// sideIndex builds an __index reading the official probe's side array
// {[1]=7,[2]=8,[3]=9} — the duck's own raw part stays empty, so every
// access goes through the metamethod (the raw-hit short-circuit would
// otherwise bypass it).
func sideIndex(t *testing.T) value.Value {
	t.Helper()
	side := luaTable.New()
	for i := int64(1); i <= 3; i++ {
		if err := side.Set(value.Int(i), value.Int(i+6)); err != nil {
			t.Fatal(err)
		}
	}
	return indexBy(func(k value.Value) value.Value { return side.Get(k) })
}

// failOn builds an __index that raises msg for key and falls back through f
// otherwise (the official probes' conditional-error __index shape:
// err1's idxR2/idxS3/idxU).
func failOn(key value.Value, msg string, fallback func(k value.Value) value.Value) value.Value {
	return fnOf(func(L *runtime.State) (int, error) {
		k := L.Get(L.Ci().Func + 2)
		if value.Equal(k, key) {
			return 0, L.Raise(value.Str(msg))
		}
		return 1, L.Push(fallback(k))
	})
}

// intKey extracts an integer key or 0.
func intKey(k value.Value) int64 {
	if k.Kind() == value.KindInt {
		return k.Int()
	}
	return 0
}

// valsIndex builds an __index mapping integer keys through vals (the
// probes' `{[1]=..., ...}[k]` shape).
func valsIndex(vals map[int64]int64) value.Value {
	return indexBy(func(k value.Value) value.Value { return value.Int(vals[intKey(k)]) })
}

// TestArgCheckErrorArms pins the official argument-check messages the err1
// battery captured: checkInteger's no-value arm (move's mandatory f/e/t —
// insert's pos is checked only in the 3-arg form), checkIntegerVal's
// default arm (table/boolean), the Str2Num-fail arm (string), and the
// non-integral float arm.
func TestArgCheckErrorArms(t *testing.T) {
	cases := []struct {
		name string
		fn   runtime.NativeFunc
		args []value.Value
		msg  string
	}{
		{"insert pos string", InsertNative, []value.Value{seqI(t, 1), value.Str("x"), value.Int(1)},
			"bad argument #2 to 'table.insert' (number expected, got string)"},
		{"insert pos table", InsertNative, []value.Value{seqI(t, 1), seq(t), value.Int(1)},
			"bad argument #2 to 'table.insert' (number expected, got table)"},
		{"insert pos float", InsertNative, []value.Value{seqI(t, 1), value.Float(2.5), value.Int(1)},
			"bad argument #2 to 'table.insert' (number has no integer representation)"},
		{"move f missing", MoveNative, nil,
			"bad argument #2 to 'table.move' (number expected, got no value)"},
		{"move table only", MoveNative, []value.Value{seqI(t, 1, 2, 3)},
			"bad argument #2 to 'table.move' (number expected, got no value)"},
		{"move e missing", MoveNative, []value.Value{seqI(t, 1, 2, 3), value.Int(1)},
			"bad argument #3 to 'table.move' (number expected, got no value)"},
		{"move f string", MoveNative, []value.Value{seqI(t, 1, 2, 3), value.Str("x"), value.Int(1), value.Int(1)},
			"bad argument #2 to 'table.move' (number expected, got string)"},
		{"move e boolean", MoveNative, []value.Value{seqI(t, 1, 2, 3), value.Int(1), value.Bool(true), value.Int(1)},
			"bad argument #3 to 'table.move' (number expected, got boolean)"},
		{"move t table", MoveNative, []value.Value{seqI(t, 1, 2, 3), value.Int(1), value.Int(1), seq(t)},
			"bad argument #4 to 'table.move' (number expected, got table)"},
		{"concat i string", ConcatNative, []value.Value{seqI(t, 1, 2), value.Str("-"), value.Str("x"), value.Int(2)},
			"bad argument #3 to 'table.concat' (number expected, got string)"},
		{"concat last boolean", ConcatNative, []value.Value{seqI(t, 1, 2), value.Str("-"), value.Int(1), value.Bool(true)},
			"bad argument #4 to 'table.concat' (number expected, got boolean)"},
		{"unpack i string", UnpackNative, []value.Value{seqI(t, 1), value.Str("x")},
			"bad argument #2 to 'table.unpack' (number expected, got string)"},
		{"unpack e table", UnpackNative, []value.Value{seqI(t, 1), value.Int(1), seq(t)},
			"bad argument #3 to 'table.unpack' (number expected, got table)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := callRuns(t, tc.fn, tc.args...)
			wantLuaErr(t, err, tc.msg)
		})
	}
}

// TestSeamFailurePropagation pins the err1 battery's metamethod-failure
// probes in bare state: every C-API seam (GetIndexed/SetIndexed/ObjLen/
// Compare) failure propagates through the library natives unswallowed. All
// ducks are tables carrying metatables (the official setmetatable({}, ...)
// shape) — checktab's first arm passes them without inspecting any
// metamethod, and the seams consult them at access time.
func TestSeamFailurePropagation(t *testing.T) {
	t.Run("concat __index", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), failWith("idxC"), value.Nil(), lenTo(value.Int(2)))
		_, err := callRuns(t, ConcatNative, d, value.Str(","))
		wantLuaErr(t, err, "idxC")
	})

	t.Run("insert shift read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), failWith("idxI"), noopFn(), lenTo(value.Int(2)))
		_, err := callRuns(t, InsertNative, d, value.Int(1), value.Int(9))
		wantLuaErr(t, err, "idxI")
	})

	t.Run("insert shift write", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), sideIndex(t), failWith("nwI"), lenTo(value.Int(2)))
		_, err := callRuns(t, InsertNative, d, value.Int(1), value.Int(9))
		wantLuaErr(t, err, "nwI")
	})

	t.Run("insert append write", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), noopFn(), failWith("nwI2"), lenTo(value.Int(0)))
		_, err := callRuns(t, InsertNative, d, value.Int(9))
		wantLuaErr(t, err, "nwI2")
	})

	t.Run("remove result read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), failWith("idxR"), noopFn(), lenTo(value.Int(1)))
		_, err := callRuns(t, RemoveNative, d)
		wantLuaErr(t, err, "idxR")
	})

	t.Run("remove shift read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(),
			failOn(value.Int(2), "idxR2", func(k value.Value) value.Value {
				if intKey(k) == 1 {
					return value.Int(1)
				}
				return value.Nil()
			}),
			noopFn(), lenTo(value.Int(2)))
		_, err := callRuns(t, RemoveNative, d, value.Int(1))
		wantLuaErr(t, err, "idxR2")
	})

	t.Run("remove shift write", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), sideIndex(t), failWith("nwR"), lenTo(value.Int(2)))
		_, err := callRuns(t, RemoveNative, d, value.Int(1))
		wantLuaErr(t, err, "nwR")
	})

	t.Run("remove final clear", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), sideIndex(t), failWith("nwR2"), lenTo(value.Int(1)))
		_, err := callRuns(t, RemoveNative, d)
		wantLuaErr(t, err, "nwR2")
	})

	t.Run("move __eq", func(t *testing.T) {
		// The official equalobj consults p1's __eq then p2's: the source is
		// a plain table, so the destination's failing __eq fires — the
		// overlap decision needs Compare before the copy loops (t in
		// (f, e], tt != 1).
		dst := luaTable.New().Wrap()
		mt := luaTable.New()
		if err := mt.Set(value.Str("__eq"), failWith("eqM")); err != nil {
			t.Fatal(err)
		}
		if err := mt.Set(value.Str("__newindex"), noopFn()); err != nil {
			t.Fatal(err)
		}
		asTable(t, dst).SetMetatable(mt)
		_, err := callRuns(t, MoveNative, seqI(t, 1, 2, 3),
			value.Int(1), value.Int(3), value.Int(2), dst)
		wantLuaErr(t, err, "eqM")
	})

	t.Run("move source read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), failWith("idxM"), value.Nil(), lenTo(value.Int(3)))
		_, err := callRuns(t, MoveNative, d, value.Int(1), value.Int(2), value.Int(1), seqI(t, 4, 5, 6))
		wantLuaErr(t, err, "idxM")
	})

	t.Run("move destination write forward", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), value.Nil(), failWith("nwM"), value.Nil())
		_, err := callRuns(t, MoveNative, seqI(t, 1, 2, 3), value.Int(1), value.Int(2), value.Int(1), d)
		wantLuaErr(t, err, "nwM")
	})

	t.Run("move destination write reverse", func(t *testing.T) {
		// Same-table overlapping move (tt == 1, t in (f, e]): the reverse
		// copy loop — the destination's failing __newindex fires there.
		d := withMt(t, luaTable.New().Wrap(), sideIndex(t), failWith("nwM2"), lenTo(value.Int(3)))
		_, err := callRuns(t, MoveNative, d, value.Int(1), value.Int(3), value.Int(2))
		wantLuaErr(t, err, "nwM2")
	})

	t.Run("unpack __len", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), value.Nil(), value.Nil(), failWith("lenU"))
		_, err := callRuns(t, UnpackNative, d)
		wantLuaErr(t, err, "lenU")
	})

	t.Run("unpack loop read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(),
			failOn(value.Int(2), "idxU", func(k value.Value) value.Value {
				if intKey(k) == 1 {
					return value.Int(5)
				}
				return value.Nil()
			}),
			value.Nil(), lenTo(value.Int(2)))
		_, err := callRuns(t, UnpackNative, d)
		wantLuaErr(t, err, "idxU")
	})

	t.Run("unpack loop-site read", func(t *testing.T) {
		// e=3: the loop reads key 2 before the final-element read (the
		// err1 battery's idxU2 shape — the loop-site seam failure; the
		// idxU shape above fires the final-element site).
		d := withMt(t, luaTable.New().Wrap(),
			failOn(value.Int(2), "idxU2", func(k value.Value) value.Value {
				switch intKey(k) {
				case 1:
					return value.Int(5)
				case 3:
					return value.Int(7)
				}
				return value.Nil()
			}),
			value.Nil(), lenTo(value.Int(3)))
		_, err := callRuns(t, UnpackNative, d)
		wantLuaErr(t, err, "idxU2")
	})
}

// TestMoveStringShapes pins the official move-on-string shapes (err1
// battery section D): move's checktab flags differ from the length
// readers' — TAB_R only for the source (a string passes: the official
// STRING metatable carries __index), TAB_W for the destination (a string
// fails: the STRING metatable carries no __newindex). A string source with
// a table destination SUCCEEDS: the source read goes through the string's
// __index (the string library table) yielding nil for integer keys, and
// storing nil into an absent destination key is a no-op — the official
// returns the destination table unchanged ("true	table" in the battery).
func TestMoveStringShapes(t *testing.T) {
	newStrLib := func(t *testing.T) *runtime.State {
		t.Helper()
		L := runtime.NewState()
		if _, err := strlib.NewLib(L); err != nil {
			t.Fatal(err)
		}
		return L
	}

	t.Run("string source, three-arg form", func(t *testing.T) {
		L := newStrLib(t)
		if err := L.PushMany([]value.Value{value.Str("hello"), value.Int(1), value.Int(1), value.Int(1)}); err != nil {
			t.Fatal(err)
		}
		// tt defaults to 1: checktab(1, TAB_W) — the STRING metatable has
		// no __newindex.
		if _, err := MoveNative(L); err == nil {
			t.Fatal("call succeeded, want checktab failure")
		} else {
			wantLuaErr(t, err, "bad argument #1 to 'table.move' (table expected, got string)")
		}
	})

	t.Run("string source, table destination", func(t *testing.T) {
		L := newStrLib(t)
		dst := luaTable.New().Wrap()
		if err := L.PushMany([]value.Value{value.Str("hello"), value.Int(1), value.Int(1), value.Int(1), dst}); err != nil {
			t.Fatal(err)
		}
		n, err := MoveNative(L)
		if err != nil {
			t.Fatalf("move on a string source: %v", err)
		}
		if n != 1 {
			t.Fatalf("nresults = %d, want 1 (the destination table)", n)
		}
		got := L.Get(L.Top() - 1)
		if _, ok := luaTable.AsTable(got); !ok {
			t.Fatalf("result = %v (%s), want table", got, got.TypeName())
		}
		// The destination is unchanged: the string read yielded nil and the
		// nil store into an absent key is a no-op.
		wantSeq(t, got)
	})

	t.Run("string destination", func(t *testing.T) {
		L := newStrLib(t)
		if err := L.PushMany([]value.Value{seqI(t, 1, 2, 3), value.Int(1), value.Int(1), value.Int(1), value.Str("hello")}); err != nil {
			t.Fatal(err)
		}
		// checktab(5, TAB_W) — argument #5.
		if _, err := MoveNative(L); err == nil {
			t.Fatal("call succeeded, want checktab failure")
		} else {
			wantLuaErr(t, err, "bad argument #5 to 'table.move' (table expected, got string)")
		}
	})
}
