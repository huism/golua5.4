package table

import (
	"errors"
	"math"
	"sort"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// helpers ----------------------------------------------------------------

// traverse collects all live key/value pairs in traversal order by
// chaining Next from the previous key (the pairs() idiom).
func traverse(t *testing.T, tb *Table) ([]value.Value, []value.Value) {
	t.Helper()
	var keys, vals []value.Value
	var k value.Value
	for {
		nk, nv, more, err := tb.Next(k)
		if err != nil {
			t.Fatalf("Next(%s): unexpected error: %v", value.ToString(k), err)
		}
		if !more {
			return keys, vals
		}
		keys = append(keys, nk)
		vals = append(vals, nv)
		k = nk
	}
}

// keyStrings formats traversal keys for order-insensitive comparison.
func keyStrings(keys []value.Value) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = value.ToString(k)
	}
	sort.Strings(out)
	return out
}

func setAll(t *testing.T, tb *Table, pairs ...any) {
	t.Helper()
	for i := 0; i+1 < len(pairs); i += 2 {
		if err := tb.Set(toValue(pairs[i]), toValue(pairs[i+1])); err != nil {
			t.Fatalf("Set(%v, %v): %v", pairs[i], pairs[i+1], err)
		}
	}
}

func toValue(x any) value.Value {
	switch v := x.(type) {
	case int:
		return value.Int(int64(v))
	case int64:
		return value.Int(v)
	case float64:
		return value.Float(v)
	case string:
		return value.Str(v)
	case bool:
		return value.Bool(v)
	case *Table:
		return v.Wrap()
	case value.Value:
		return v
	case nil:
		return value.Nil()
	default:
		panic("toValue: unsupported type")
	}
}

func errMessage(t *testing.T, err error) string {
	t.Helper()
	var terr *Error
	if !errors.As(err, &terr) {
		t.Fatalf("error %v is not *table.Error", err)
	}
	return terr.Msg
}

// tests ------------------------------------------------------------------

func TestGetSetBasic(t *testing.T) {
	tb := New()
	if got := tb.Get(value.Int(1)); !got.IsNil() {
		t.Errorf("empty table Get(1) = %v, want nil", got)
	}
	// nil key reads as nil (official luaH_get: NIL -> absentkey).
	if got := tb.Get(value.Nil()); !got.IsNil() {
		t.Errorf("Get(nil) = %v, want nil", got)
	}
	setAll(t, tb, 1, "a", "s", 2, true, true, false, false)
	if got := tb.Get(value.Int(1)); got.Str() != "a" {
		t.Errorf("Get(1) = %v, want a", got)
	}
	if got := tb.Get(value.Str("s")); got.Int() != 2 {
		t.Errorf(`Get("s") = %v, want 2`, got)
	}
	if got := tb.Get(value.Bool(true)); !got.IsTrue() || got.Kind() != value.KindBool {
		t.Errorf("Get(true) = %v, want true", got)
	}
	if got := tb.Get(value.Bool(false)); !got.IsFalse() || got.Kind() != value.KindBool {
		t.Errorf("Get(false) = %v, want false", got)
	}
	if got := tb.Get(value.Int(2)); !got.IsNil() {
		t.Errorf("Get(2) = %v, want nil", got)
	}
	// Overwrite.
	setAll(t, tb, 1, "b")
	if got := tb.Get(value.Int(1)); got.Str() != "b" {
		t.Errorf("Get(1) after overwrite = %v, want b", got)
	}
}

func TestKeyNormalization(t *testing.T) {
	// Probe p26: t[1.0] and t[1] share a slot; -0.0 normalizes to 0;
	// integral floats never exist as distinct float keys.
	tb := New()
	setAll(t, tb, value.Float(1.0), "int")
	if got := tb.Get(value.Int(1)); got.Str() != "int" {
		t.Errorf("t[1] after t[1.0]='int' = %v, want int", got)
	}
	if got := tb.Get(value.Float(1.0)); got.Str() != "int" {
		t.Errorf("t[1.0] after t[1]='int' = %v, want int", got)
	}
	if tb.Len() != 1 {
		t.Errorf("#t = %d, want 1", tb.Len())
	}
	keys, _ := traverse(t, tb)
	if len(keys) != 1 || keys[0].Kind() != value.KindInt || keys[0].Int() != 1 {
		t.Errorf("traversal keys = %v, want [int 1]", keys)
	}

	// -0.0 key is integer key 0 (probe p26: z[-0.0] == z[0]).
	z := New()
	setAll(t, z, value.Float(math.Copysign(0, -1)), "negzero")
	if got := z.Get(value.Int(0)); got.Str() != "negzero" {
		t.Errorf("z[0] after z[-0.0] = %v, want negzero", got)
	}
	if got := z.Get(value.Float(math.Copysign(0, -1))); got.Str() != "negzero" {
		t.Errorf("z[-0.0] = %v, want negzero", got)
	}

	// Float keys outside int64 range stay float keys (probe p26).
	big := math.Float64frombits(0x43e0000000000000) // 2^63 exactly
	b := New()
	setAll(t, b, value.Float(big), "big1")
	if got := b.Get(value.Float(big)); got.Str() != "big1" {
		t.Errorf("b[2^63] = %v, want big1", got)
	}
	// 2^63 and MaxInt64 are distinct keys (different tags).
	setAll(t, b, value.Int(math.MaxInt64), "maxint")
	if got := b.Get(value.Int(math.MaxInt64)); got.Str() != "maxint" {
		t.Errorf("b[MaxInt64] = %v, want maxint", got)
	}
	bkeys, _ := traverse(t, b)
	if len(bkeys) != 2 {
		t.Fatalf("b traversal = %d keys, want 2", len(bkeys))
	}
	var sawFloat, sawMaxInt bool
	for _, k := range bkeys {
		if k.Kind() == value.KindFloat && k.Float() == big {
			sawFloat = true
		}
		if k.Kind() == value.KindInt && k.Int() == math.MaxInt64 {
			sawMaxInt = true
		}
	}
	if !sawFloat || !sawMaxInt {
		t.Errorf("b keys missing float 2^63 or int MaxInt64: %v", bkeys)
	}

	// Non-integral float key.
	f := New()
	setAll(t, f, 1.5, "half")
	if got := f.Get(value.Float(1.5)); got.Str() != "half" {
		t.Errorf("f[1.5] = %v, want half", got)
	}
	if got := f.Get(value.Int(1)); !got.IsNil() {
		t.Errorf("f[1] = %v, want nil (1.5 != 1 as keys)", got)
	}

	// 2.0 normalizes: one key, integer form.
	two := New()
	setAll(t, two, value.Float(2.0), "x", value.Float(2.0), "y")
	tkeys, _ := traverse(t, two)
	if len(tkeys) != 1 || tkeys[0].Int() != 2 || tkeys[0].Kind() != value.KindInt {
		t.Errorf("two traversal = %v, want [int 2]", tkeys)
	}
	if got := two.Get(value.Int(2)); got.Str() != "y" {
		t.Errorf("two[2] = %v, want y", got)
	}
}

func TestSetKeyErrors(t *testing.T) {
	tb := New()
	// Official luaH_newkey: nil key errors even with a nil value.
	err := tb.Set(value.Nil(), value.Int(1))
	if msg := errMessage(t, err); msg != "table index is nil" {
		t.Errorf("nil key error = %q, want %q", msg, "table index is nil")
	}
	// NaN key errors even with a nil value (newkey checks the key first).
	nan := value.Float(math.NaN())
	err = tb.Set(nan, value.Nil())
	if msg := errMessage(t, err); msg != "table index is NaN" {
		t.Errorf("NaN key error = %q, want %q", msg, "table index is NaN")
	}
	// Reading with a NaN key is fine (never matches).
	if got := tb.Get(nan); !got.IsNil() {
		t.Errorf("Get(NaN) = %v, want nil", got)
	}
	// Nothing was inserted by the failed sets.
	keys, _ := traverse(t, tb)
	if len(keys) != 0 {
		t.Errorf("table after failed sets has %d keys, want 0", len(keys))
	}
}

func TestNilValueSemantics(t *testing.T) {
	// Assigning nil to an absent key is a no-op (official newkey returns
	// without inserting nil values).
	tb := New()
	if err := tb.Set(value.Str("ghost"), value.Nil()); err != nil {
		t.Fatalf("Set(ghost, nil): %v", err)
	}
	if got := tb.Get(value.Str("ghost")); !got.IsNil() {
		t.Errorf("Get(ghost) = %v, want nil", got)
	}
	keys, _ := traverse(t, tb)
	if len(keys) != 0 {
		t.Errorf("traversal after nil-insert = %d keys, want 0", len(keys))
	}
	// next(t, "ghost") errors: the key was never inserted.
	_, _, _, err := tb.Next(value.Str("ghost"))
	if msg := errMessage(t, err); msg != "invalid key to 'next'" {
		t.Errorf("Next(ghost) error = %q, want %q", msg, "invalid key to 'next'")
	}

	// Probe p27: deleting an existing key retains the node —
	// next(t, deletedKey) resumes from it.
	d := New()
	setAll(t, d, "a", 1, "b", 2, "c", 3)
	if err := d.Set(value.Str("b"), value.Nil()); err != nil {
		t.Fatalf("delete b: %v", err)
	}
	if got := d.Get(value.Str("b")); !got.IsNil() {
		t.Errorf("Get(b) after delete = %v, want nil", got)
	}
	nk, nv, more, err := d.Next(value.Str("b"))
	if err != nil || !more {
		t.Fatalf("Next(b) after delete: more=%v err=%v, want c,3", more, err)
	}
	if nk.Str() != "c" || nv.Int() != 3 {
		t.Errorf("Next(b) after delete = (%v,%v), want (c,3)", nk, nv)
	}
	keys, _ = traverse(t, d)
	if len(keys) != 2 {
		t.Errorf("traversal after delete = %d keys, want 2 (a,c)", len(keys))
	}

	// Probe p31: revive in place — a deleted key re-set keeps working and
	// the table holds exactly the live keys.
	v := New()
	setAll(t, v, 10, "ten", 20, "twenty")
	if err := v.Set(value.Int(10), value.Nil()); err != nil {
		t.Fatalf("delete 10: %v", err)
	}
	setAll(t, v, 10, "TEN")
	if got := v.Get(value.Int(10)); got.Str() != "TEN" {
		t.Errorf("v[10] after revive = %v, want TEN", got)
	}
	keys, _ = traverse(t, v)
	if len(keys) != 2 {
		t.Errorf("v traversal = %d keys, want 2", len(keys))
	}
}

func TestNextSemantics(t *testing.T) {
	// Probe p27: array positional resume — next(arr, 3) with arr[3] empty
	// scans forward without error.
	arr := New()
	for i := 1; i <= 5; i++ {
		setAll(t, arr, i, i*10)
	}
	if err := arr.Set(value.Int(3), value.Nil()); err != nil {
		t.Fatalf("clear arr[3]: %v", err)
	}
	nk, nv, more, err := arr.Next(value.Int(3))
	if err != nil || !more || nk.Int() != 4 || nv.Int() != 40 {
		t.Errorf("Next(arr,3) = (%v,%v,%v,%v), want (4,40,true,nil)", nk, nv, more, err)
	}

	// Strictly-after semantics: next(t, 1) on {1,2,3} yields key 2.
	s := New()
	setAll(t, s, 1, "one", 2, "two", 3, "three")
	nk, nv, more, err = s.Next(value.Int(1))
	if err != nil || !more || nk.Int() != 2 || nv.Str() != "two" {
		t.Errorf("Next(s,1) = (%v,%v,%v,%v), want (2,two,true,nil)", nk, nv, more, err)
	}
	// End of traversal: more=false, no error.
	_, _, more, err = s.Next(value.Int(3))
	if err != nil || more {
		t.Errorf("Next(s,3) at end: more=%v err=%v, want false,nil", more, err)
	}

	// Probe p30: error cases — key absent from the table.
	m := New()
	setAll(t, m, "s1", 1, "s2", 2, 1, "a1", 2, "a2", 3, "a3")
	absent := []value.Value{
		value.Int(99),
		value.Str("nope"),
		New().Wrap(),     // object not in table
		value.Float(2.0), // tag-exact: int key 2 exists, float 2.0 does not match
	}
	for _, k := range absent {
		_, _, _, err := m.Next(k)
		if msg := errMessage(t, err); msg != "invalid key to 'next'" {
			t.Errorf("Next(%v) error = %q, want %q", value.ToString(k), msg, "invalid key to 'next'")
		}
	}
	// Probe p30: float key matching a stored float key works.
	f := New()
	big := math.Float64frombits(0x43e0000000000000) // 2^63
	setAll(t, f, value.Float(big), "big")
	_, _, more, err = f.Next(value.Float(big))
	if err != nil || more {
		t.Errorf("Next(f, 2^63) at end: more=%v err=%v, want false,nil", more, err)
	}

	// Probe p30: traversal order is array first, then hash.
	m2 := New()
	setAll(t, m2, "s1", 1, "s2", 2, 1, "a1", 2, "a2", 3, "a3")
	keys, _ := traverse(t, m2)
	if len(keys) != 5 {
		t.Fatalf("m2 traversal = %d keys, want 5", len(keys))
	}
	for i, want := range []int64{1, 2, 3} {
		if keys[i].Kind() != value.KindInt || keys[i].Int() != want {
			t.Errorf("m2 key[%d] = %v, want int %d", i, keys[i], want)
		}
	}
	for i, want := range []string{"s1", "s2"} {
		if keys[3+i].Kind() != value.KindString || keys[3+i].Str() != want {
			t.Errorf("m2 hash key[%d] = %v, want %q", i, keys[3+i], want)
		}
	}

	// Probe p30: bool keys traverse; next(t, true) resumes after it.
	b := New()
	setAll(t, b, true, "T", false, "F")
	kb, vb, more, err := b.Next(value.Bool(true))
	if err != nil || !more {
		t.Fatalf("Next(b,true): more=%v err=%v", more, err)
	}
	// Insertion order is the documented deterministic hash policy:
	// true was inserted first, so the next live key after it is false.
	if !kb.IsBool() || kb.Bool() || vb.Str() != "F" {
		t.Errorf("Next(b,true) = (%v,%v), want (false,F)", kb, vb)
	}
}

func TestLenBorders(t *testing.T) {
	// Every golden below was probed against official 5.4.9 (p28/p29/p31).
	cases := []struct {
		name  string
		build func() *Table
		want  int64
	}{
		{"empty", func() *Table { return New() }, 0},
		{"sequence 1..5", func() *Table {
			tb := New()
			for i := 1; i <= 5; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			return tb
		}, 5},
		{"hole at 4 of 1..5 (p28 t2)", func() *Table {
			tb := New()
			for i := 1; i <= 5; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(4), value.Nil())
			return tb
		}, 3},
		{"tail nil after hole (p28 t2)", func() *Table {
			tb := New()
			for i := 1; i <= 5; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(4), value.Nil())
			_ = tb.Set(value.Int(5), value.Nil())
			return tb
		}, 3},
		{"hole at 2 (p28 t2)", func() *Table {
			tb := New()
			for i := 1; i <= 5; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(4), value.Nil())
			_ = tb.Set(value.Int(5), value.Nil())
			_ = tb.Set(value.Int(2), value.Nil())
			return tb
		}, 1},
		{"tail cleared (p28 t3)", func() *Table {
			tb := New()
			setAll(t, tb, 1, 1, 2, 2, 3, 3)
			_ = tb.Set(value.Int(3), value.Nil())
			return tb
		}, 2},
		{"grow-delete-grow (p28 A)", func() *Table {
			tb := New()
			setAll(t, tb, 1, 1, 2, 2, 3, 3)
			_ = tb.Set(value.Int(3), value.Nil())
			_ = tb.Set(value.Int(4), value.Int(4))
			return tb
		}, 4},
		{"{1,2} + hash{3,4,5} (p28 F)", func() *Table {
			tb := New()
			setAll(t, tb, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5)
			return tb
		}, 5},
		{"{1,2} + hash{100} (p28 G)", func() *Table {
			tb := New()
			setAll(t, tb, 1, 1, 2, 2, 100, "h")
			return tb
		}, 2},
		{"key 2 only (p28 H)", func() *Table {
			tb := New()
			setAll(t, tb, 2, "two")
			return tb
		}, 0},
		{"{[1],[2],[4]} (p28 t6)", func() *Table {
			tb := New()
			setAll(t, tb, 1, "a", 2, "b", 4, "d")
			return tb
		}, 4},
		{"{[2],[3]} (p28 t7)", func() *Table {
			tb := New()
			setAll(t, tb, 2, "b", 3, "c")
			return tb
		}, 0},
		{"MaxInt64 key alone (p28 t4)", func() *Table {
			tb := New()
			setAll(t, tb, value.Int(math.MaxInt64), "max")
			return tb
		}, 0},
		{"1..100 (p28 t9)", func() *Table {
			tb := New()
			for i := 1; i <= 100; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			return tb
		}, 100},
		{"1..100 hole at 50 (p28 t9)", func() *Table {
			tb := New()
			for i := 1; i <= 100; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(50), value.Nil())
			return tb
		}, 100},
		{"1..4 minus 4,3 (p29 C)", func() *Table {
			tb := New()
			for i := 1; i <= 4; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(4), value.Nil())
			_ = tb.Set(value.Int(3), value.Nil())
			return tb
		}, 2},
		{"1..5 minus 5,3,2 (p29 D)", func() *Table {
			tb := New()
			for i := 1; i <= 5; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(5), value.Nil())
			_ = tb.Set(value.Int(3), value.Nil())
			_ = tb.Set(value.Int(2), value.Nil())
			return tb
		}, 4},
		{"1..8 minus 8..5 (p29 E)", func() *Table {
			tb := New()
			for i := 1; i <= 8; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			for i := 8; i >= 5; i-- {
				_ = tb.Set(value.Int(int64(i)), value.Nil())
			}
			return tb
		}, 4},
		{"evens 2..50 + 100 (p31 w)", func() *Table {
			tb := New()
			for i := 2; i <= 50; i += 2 {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(100), value.Int(100))
			return tb
		}, 0},
		{"mixed int + string (p28 t5)", func() *Table {
			tb := New()
			setAll(t, tb, 1, 1, 2, 2, 3, 3, "foo", "bar")
			return tb
		}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.build().Len(); got != tc.want {
				t.Errorf("#t = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestLenBorderValidity(t *testing.T) {
	// Adversarial tables: # must always return a valid border —
	// n == 0 or (t[n] live and t[n+1] absent).
	checks := []func() *Table{
		func() *Table {
			tb := New()
			setAll(t, tb, 1, "a", 3, "c")
			return tb
		},
		func() *Table {
			tb := New()
			for i := 1; i <= 16; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			for i := 1; i <= 16; i += 3 {
				_ = tb.Set(value.Int(int64(i)), value.Nil())
			}
			return tb
		},
		func() *Table {
			tb := New()
			setAll(t, tb, 2, "b", 4, "d", 8, "h", 100, "x")
			return tb
		},
		func() *Table {
			tb := New()
			for i := 1; i <= 9; i++ {
				_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
			}
			_ = tb.Set(value.Int(1), value.Nil())
			_ = tb.Set(value.Int(9), value.Nil())
			return tb
		},
	}
	for i, build := range checks {
		tb := build()
		n := tb.Len()
		valid := n == 0 ||
			(!tb.Get(value.Int(n)).IsNil() && tb.Get(value.Int(n+1)).IsNil())
		if !valid {
			t.Errorf("case %d: #t = %d is not a valid border", i, n)
		}
	}
}

func TestObjectAndRefKeys(t *testing.T) {
	// Probe p26: object identity keys; self-keying.
	t1, t2 := New(), New()
	id := New()
	setAll(t, id, t1, "one", t2, "two")
	setAll(t, id, t1, "ONE") // overwrite by identity
	if got := id.Get(t1.Wrap()); got.Str() != "ONE" {
		t.Errorf("id[t1] = %v, want ONE", got)
	}
	if got := id.Get(t2.Wrap()); got.Str() != "two" {
		t.Errorf("id[t2] = %v, want two", got)
	}
	keys, _ := traverse(t, id)
	if len(keys) != 2 {
		t.Errorf("id keys = %d, want 2", len(keys))
	}
	// A fresh table is a distinct key.
	setAll(t, id, New(), "three")
	keys, _ = traverse(t, id)
	if len(keys) != 3 {
		t.Errorf("id keys after fresh table = %d, want 3", len(keys))
	}

	// Self-key: t[t] works and traverses.
	self := New()
	if err := self.Set(self.Wrap(), value.Int(42)); err != nil {
		t.Fatalf("self set: %v", err)
	}
	if got := self.Get(self.Wrap()); got.Int() != 42 {
		t.Errorf("self[self] = %v, want 42", got)
	}
	keys, _ = traverse(t, self)
	if len(keys) != 1 || keys[0].Kind() != value.KindTable {
		t.Errorf("self traversal = %v, want [table]", keys)
	}

	// Wrap identity: the same object every time (ADR-0002 invariant).
	w := New()
	o1, o2 := w.Wrap().Object(), w.Wrap().Object()
	if o1 != o2 {
		t.Error("Wrap allocated distinct objects")
	}
}

func TestStringKeys(t *testing.T) {
	// Probe p26: NUL-containing keys are distinct from truncated ones.
	s := New()
	setAll(t, s, "a\x00b", 1)
	if got := s.Get(value.Str("a\x00b")); got.Int() != 1 {
		t.Errorf(`s["a\0b"] = %v, want 1`, got)
	}
	if got := s.Get(value.Str("ab")); !got.IsNil() {
		t.Errorf(`s["ab"] = %v, want nil`, got)
	}
	// Content equality across distinct Objects.
	if got := s.Get(value.Str("a\x00b")); got.Int() != 1 {
		t.Errorf("content lookup failed")
	}
	// Empty string key.
	setAll(t, s, "", "empty")
	if got := s.Get(value.Str("")); got.Str() != "empty" {
		t.Errorf(`s[""] = %v, want empty`, got)
	}
	// Long string key (> short-string threshold, still content-based).
	long := ""
	for range 100 {
		long += "x"
	}
	setAll(t, s, long, "long")
	if got := s.Get(value.Str(long)); got.Str() != "long" {
		t.Errorf("long key lookup failed")
	}
	keys, _ := traverse(t, s)
	if len(keys) != 3 {
		t.Errorf("s keys = %d, want 3", len(keys))
	}
}

func TestDeadPurgeOnGrowth(t *testing.T) {
	// Documented policy (KI-012): dead hash entries are purged when the
	// array grows; until then next(t, deletedKey) resumes from them.
	tb := New()
	setAll(t, tb, 1, "a", 2, "b") // array len 2
	setAll(t, tb, "x", 1, 5, "e") // hash: x, 5 (insertion order)
	if err := tb.Set(value.Str("x"), value.Nil()); err != nil {
		t.Fatalf("delete x: %v", err)
	}
	// Dead key still resumable before any growth: next(t, "x") resumes
	// from the dead entry and yields the following live key (probe p27
	// pattern).
	pk, pv, more, err := tb.Next(value.Str("x"))
	if err != nil || !more || pk.Int() != 5 || pv.Str() != "e" {
		t.Errorf("Next(x) before purge = (%v,%v,%v,%v), want (5,e,true,nil)", pk, pv, more, err)
	}
	// Trigger array growth: key 4 fits 4 <= 2*2.
	setAll(t, tb, 4, "d")
	// Dead key purged by the growth (rehash equivalent).
	_, _, _, err = tb.Next(value.Str("x"))
	if msg := errMessage(t, err); msg != "invalid key to 'next'" {
		t.Errorf("Next(x) after purge = %q, want %q", msg, "invalid key to 'next'")
	}
	// Live state intact: keys 1,2,4 array + 5 hash.
	keys, _ := traverse(t, tb)
	got := keyStrings(keys)
	want := []string{"1", "2", "4", "5"}
	if len(got) != len(want) {
		t.Fatalf("traversal = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("traversal[%d] = %s, want %s", i, got[i], want[i])
		}
	}
}

func TestHugeSparseKeys(t *testing.T) {
	// Sparse huge integer keys go to the hash part without allocating a
	// giant array (maxArrayCap guard).
	tb := New()
	huge := []int64{1 << 40, 1 << 50, math.MaxInt64, math.MinInt64, -1, 0}
	for _, k := range huge {
		if err := tb.Set(value.Int(k), value.Str(value.NumberToString(value.Int(k)))); err != nil {
			t.Fatalf("Set(%d): %v", k, err)
		}
	}
	for _, k := range huge {
		want := value.NumberToString(value.Int(k))
		if got := tb.Get(value.Int(k)); got.Str() != want {
			t.Errorf("Get(%d) = %v, want %s", k, got, want)
		}
	}
	if tb.Len() != 0 {
		t.Errorf("#t = %d, want 0 (no sequence part)", tb.Len())
	}
	keys, _ := traverse(t, tb)
	if len(keys) != len(huge) {
		t.Errorf("traversal = %d keys, want %d", len(keys), len(huge))
	}
}

func TestMetatableAndFlags(t *testing.T) {
	tb := New()
	if tb.Metatable() != nil {
		t.Error("fresh table has a metatable")
	}
	mt := New()
	setAll(t, mt, "__index", "sentinel")
	tb.SetMetatable(mt)
	if tb.Metatable() != mt {
		t.Error("metatable not stored")
	}
	tb.SetMetatable(nil)
	if tb.Metatable() != nil {
		t.Error("metatable not removed")
	}
	// flags is reserved for Phase 7 (weak modes); must start zero.
	if tb.flags != 0 {
		t.Errorf("flags = %d, want 0 (reserved)", tb.flags)
	}
}

func TestArrayNeverShrinks(t *testing.T) {
	// Documented simplification: the array part never shrinks. Deleting
	// every key leaves Len() 0 and re-insertion still works.
	tb := New()
	for i := 1; i <= 8; i++ {
		_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
	}
	for i := 1; i <= 8; i++ {
		_ = tb.Set(value.Int(int64(i)), value.Nil())
	}
	if tb.Len() != 0 {
		t.Errorf("#t = %d, want 0", tb.Len())
	}
	keys, _ := traverse(t, tb)
	if len(keys) != 0 {
		t.Errorf("traversal = %d keys, want 0", len(keys))
	}
	setAll(t, tb, 1, "back")
	if got := tb.Get(value.Int(1)); got.Str() != "back" {
		t.Errorf("Get(1) = %v, want back", got)
	}
	if tb.Len() != 1 {
		t.Errorf("#t = %d, want 1", tb.Len())
	}
}

func TestBoolKeysDistinct(t *testing.T) {
	// Probe p26: true and false are distinct keys.
	bo := New()
	setAll(t, bo, true, "T", false, "F")
	if got := bo.Get(value.Bool(true)); got.Str() != "T" {
		t.Errorf("bo[true] = %v, want T", got)
	}
	if got := bo.Get(value.Bool(false)); got.Str() != "F" {
		t.Errorf("bo[false] = %v, want F", got)
	}
	keys, _ := traverse(t, bo)
	if len(keys) != 2 {
		t.Errorf("bo keys = %d, want 2", len(keys))
	}
}

func TestHashInvariantIntKeysBeyondArray(t *testing.T) {
	// Structural invariant: every integer key in the hash part is > len(array).
	// Verified indirectly through behavior: after mixed operations, Get of
	// each live key returns its value and traversal is complete.
	tb := New()
	ops := []struct {
		k, v any
	}{
		{1, "a"}, {3, "c"}, {2, "b"}, {10, "j"}, {5, "e"},
		{"s", 1}, {2, "B"}, {1, nil}, {20, "t"}, {2, nil},
	}
	for _, op := range ops {
		if err := tb.Set(toValue(op.k), toValue(op.v)); err != nil {
			t.Fatalf("Set(%v,%v): %v", op.k, op.v, err)
		}
	}
	// Live keys per the op script: 3=c, 5=e, 10=j, 20=t, s=1 (1 and 2 deleted).
	want := map[string]string{"3": "c", "5": "e", "10": "j", "20": "t", "s": "1"}
	keys, vals := traverse(t, tb)
	if len(keys) != len(want) {
		t.Fatalf("traversal = %d keys, want %d: %v", len(keys), len(want), keyStrings(keys))
	}
	for i, k := range keys {
		ks := value.ToString(k)
		w, ok := want[ks]
		if !ok {
			t.Errorf("unexpected key %s", ks)
			continue
		}
		if value.ToString(vals[i]) != w {
			t.Errorf("t[%s] = %v, want %s", ks, vals[i], w)
		}
	}
}

func TestLenHashSearchBorder(t *testing.T) {
	// Probe p33: {[1],[2],[4]} + hash{5} — the array tail (key 4) is
	// live and key 5 lives in the hash: luaH_getn case (3) reaches
	// hash_search, which binary-searches between the present 4 and the
	// absent 8, yielding border 5.
	tb := New()
	setAll(t, tb, 1, "a", 2, "b", 4, "d", 5, "e")
	if got := tb.Len(); got != 5 {
		t.Errorf("#t = %d, want 5", got)
	}
	// Border validity: t[5] live, t[6] absent.
	if tb.Get(value.Int(5)).IsNil() || !tb.Get(value.Int(6)).IsNil() {
		t.Error("border 5 not valid")
	}
}

func TestArraySizingPowersOfTwo(t *testing.T) {
	// Probes p33/p34 C: the 25 powers of two 1..2^24. The official
	// computesizes keeps the array at 4 (keys 8..2^24 add no density:
	// 4 live keys in (0,8] is not more than half of 8), and "#" is 4.
	// A runaway growth rule would allocate 2^24 slots (512 MB) here.
	tb := New()
	for k := 0; k <= 24; k++ {
		key := int64(1) << k
		if err := tb.Set(value.Int(key), value.Int(int64(k))); err != nil {
			t.Fatalf("Set(2^%d): %v", k, err)
		}
	}
	if len(tb.array) != 4 {
		t.Errorf("array len = %d, want 4 (official computesizes sizing)", len(tb.array))
	}
	if got := tb.Len(); got != 4 {
		t.Errorf("#t = %d, want 4", got)
	}
	for k := 0; k <= 24; k++ {
		key := int64(1) << k
		if got := tb.Get(value.Int(key)); got.Int() != int64(k) {
			t.Errorf("t[2^%d] = %v, want %d", k, got, k)
		}
	}
	keys, _ := traverse(t, tb)
	if len(keys) != 25 {
		t.Errorf("traversal = %d keys, want 25", len(keys))
	}
}

func TestDeleteThenInsertBorder(t *testing.T) {
	// Probe p34 A: 1..8, delete 5..8, insert 9 — official "#" is 4
	// (the optimal array size with key 9 stays 8, so the array does not
	// shrink; binsearch over the holes finds border 4). The never-shrink
	// policy produces the same border.
	tb := New()
	for i := 1; i <= 8; i++ {
		_ = tb.Set(value.Int(int64(i)), value.Int(int64(i)))
	}
	for i := 5; i <= 8; i++ {
		_ = tb.Set(value.Int(int64(i)), value.Nil())
	}
	_ = tb.Set(value.Int(9), value.Int(9))
	if got := tb.Len(); got != 4 {
		t.Errorf("#t = %d, want 4", got)
	}
	if got := tb.Get(value.Int(9)); got.Int() != 9 {
		t.Errorf("t[9] = %v, want 9", got)
	}
	if got := tb.Get(value.Int(5)); !got.IsNil() {
		t.Errorf("t[5] = %v, want nil", got)
	}
}

func TestHashSearchMaxIntBorderWhiteBox(t *testing.T) {
	// White-box construction of the luaH_getn case (3) hash_search state
	// whose doubling chain runs all the way to MaxInt64 — the official
	// "weird case" where a present MaxInt64 is its own border. Reaching
	// the full chain through the public Set path is impractical (any
	// dense prefix grows the array), so the state is assembled directly;
	// the algorithm under test mirrors official hash_search, including
	// the unsigned (i+j)/2 arithmetic.
	build := func(withMax bool) *Table {
		tb := New()
		tb.array = make([]value.Value, 4)
		for i := range tb.array {
			k := int64(i) + 1
			tb.array[i] = value.Int(k)
			tb.nums[ceilLog2(k)]++
		}
		tb.hpos = make(map[key]int)
		tb.setHash(key{t: keyInt, i: 5}, value.Int(5), nil) // limit+1 present
		for m := 1; m <= 60; m++ {
			k := int64(4) << m // 8, 16, ..., 2^62: the doubling chain
			tb.setHash(key{t: keyInt, i: k}, value.Int(k), nil)
		}
		if withMax {
			tb.setHash(key{t: keyInt, i: math.MaxInt64}, value.Str("max"), nil)
		}
		return tb
	}
	if got := build(true).Len(); got != math.MaxInt64 {
		t.Errorf("#t = %d, want MaxInt64", got)
	}
	if got := build(false).Len(); got != int64(1)<<62 {
		t.Errorf("#t = %d, want 2^62", got)
	}
}

func TestErrorMessage(t *testing.T) {
	e := &Error{Msg: "table index is nil"}
	if e.Error() != "table index is nil" {
		t.Errorf("Error() = %q, want %q", e.Error(), "table index is nil")
	}
}

// TestLenHintStateMachine drives the replicated official getn hint state
// machine (luaH_getn case (1)/(2): alimit caching, realAsize rounding,
// ispow2 quirks) through sequences whose expected borders are traced from
// the official algorithm. The same sequences run against the official
// interpreter in the differential corpus (testdata/scripts/table_diff/
// ops.txt sections t25-t28), so these values are official-verified, not
// self-referential.
func TestLenHintStateMachine(t *testing.T) {
	// t25: deep case (2) transitions — binsearch caches a hint below the
	// real size, later #s extend from it via realAsize().
	tb := New()
	setAll(t, tb, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5)
	if got := tb.Len(); got != 5 { // binsearch(0,8) -> 5 > 8/2: cached as hint
		t.Errorf("len after 1..5: got %d, want 5", got)
	}
	setAll(t, tb, 6, 6)
	if got := tb.Len(); got != 6 { // case (2): hint 5 live, array[6] live ->
		// limit=realAsize()=8, tail empty -> binsearch(5,8) -> 6
		t.Errorf("len after +6: got %d, want 6", got)
	}
	setAll(t, tb, 7, 7)
	if got := tb.Len(); got != 7 { // binsearch(6,8) -> 7
		t.Errorf("len after +7: got %d, want 7", got)
	}
	setAll(t, tb, 8, 8)
	if got := tb.Len(); got != 8 { // case (3) fallthrough: tail live, getInt(9) absent
		t.Errorf("len after +8: got %d, want 8", got)
	}
	if err := tb.Set(value.Int(8), value.Nil()); err != nil {
		t.Fatalf("delete 8: %v", err)
	}
	if got := tb.Len(); got != 7 { // case (2): hint 7, array[8] empty -> 7
		t.Errorf("len after -8: got %d, want 7", got)
	}
	if err := tb.Set(value.Int(7), value.Nil()); err != nil {
		t.Fatalf("delete 7: %v", err)
	}
	if got := tb.Len(); got != 6 { // case (1) fast: hint 7, key7 empty, key6 live;
		// ispow2realAsize false (hint 7 not pow2, not real) -> no cache update
		t.Errorf("len after -7: got %d, want 6", got)
	}
	if got := tb.Len(); got != 6 { // stable: same state, same border
		t.Errorf("len repeat: got %d, want 6", got)
	}
	if err := tb.Set(value.Int(4), value.Nil()); err != nil {
		t.Fatalf("delete 4: %v", err)
	}
	if got := tb.Len(); got != 6 { // case (2) again from hint 7
		t.Errorf("len after -4: got %d, want 6", got)
	}

	// t26: binsearch boundary exactly half the real size: no hint update.
	tb2 := New()
	setAll(t, tb2, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5)
	if err := tb2.Set(value.Int(5), value.Nil()); err != nil {
		t.Fatalf("delete 5: %v", err)
	}
	if got := tb2.Len(); got != 4 { // binsearch(0,8) -> 4; 4 > 8/2 false: no cache
		t.Errorf("len live 1..4: got %d, want 4", got)
	}
	if got := tb2.Len(); got != 4 { // hint unchanged (still real 8): same path
		t.Errorf("len repeat: got %d, want 4", got)
	}
	if err := tb2.Set(value.Int(3), value.Nil()); err != nil {
		t.Fatalf("delete 3: %v", err)
	}
	if got := tb2.Len(); got != 4 { // binsearch over [1,2,nil,4,nil,nil,nil,nil] -> 4
		t.Errorf("len live 1,2,4: got %d, want 4", got)
	}

	// t27: len-2 array; the official ispow2(1) is true, so the case (1)
	// fast path refuses to cache limit-1 == 1 as a hint.
	tb3 := New()
	setAll(t, tb3, 1, "a", 2, "b")
	if got := tb3.Len(); got != 2 {
		t.Errorf("len 1..2: got %d, want 2", got)
	}
	if err := tb3.Set(value.Int(2), value.Nil()); err != nil {
		t.Fatalf("delete 2: %v", err)
	}
	if got := tb3.Len(); got != 1 { // fast path: ispow2(1) true -> no cache
		t.Errorf("len after -2: got %d, want 1", got)
	}
	if got := tb3.Len(); got != 1 {
		t.Errorf("len repeat: got %d, want 1", got)
	}
	if err := tb3.Set(value.Int(1), value.Nil()); err != nil {
		t.Fatalf("delete 1: %v", err)
	}
	if got := tb3.Len(); got != 0 { // binsearch(0,2) -> 0
		t.Errorf("len empty: got %d, want 0", got)
	}

	// t28: len-4 array: case (1) fast path caches limit-1 = 3 (!pow2),
	// then case (2) returns the cached hint directly.
	tb4 := New()
	setAll(t, tb4, 1, "a", 2, "b", 3, "c", 4, "d")
	if err := tb4.Set(value.Int(4), value.Nil()); err != nil {
		t.Fatalf("delete 4: %v", err)
	}
	if got := tb4.Len(); got != 3 { // fast path: caches alimit=3, !real
		t.Errorf("len after -4: got %d, want 3", got)
	}
	if got := tb4.Len(); got != 3 { // case (2): hint 3, array[4] empty -> 3
		t.Errorf("len repeat: got %d, want 3", got)
	}
}

// TestResetExistingHashKeyNoGrowth is the regression test for the
// double-counted sizing bug: re-setting an existing hash integer key must
// not run array sizing (the official newkey is only reached for absent
// keys; a present key goes through luaH_finishset, which updates the node
// without any rehash). Before the fix, computesizesOpt counted the key
// twice (already live in nums, plus the tentative extra) and grew the
// array needlessly. Official behavior verified by probe p37 (#f = 0 for
// f[2]="i2" re-sets) and differential corpus section t13.
func TestResetExistingHashKeyNoGrowth(t *testing.T) {
	tb := New()
	if err := tb.Set(value.Int(2), value.Int(2)); err != nil {
		t.Fatalf("set 2: %v", err)
	}
	if len(tb.array) != 0 {
		t.Fatalf("inserting key 2 grew the array to %d (opt for {2} is 0)", len(tb.array))
	}
	// Re-set the same key through the float form (normalizes to int key 2):
	// the key is present, so no sizing may run.
	if err := tb.Set(value.Float(2.0), value.Int(3)); err != nil {
		t.Fatalf("re-set 2.0: %v", err)
	}
	if len(tb.array) != 0 {
		t.Fatalf("re-set of existing hash key grew the array to %d (double-counted sizing)", len(tb.array))
	}
	if got := tb.Get(value.Int(2)); got.Kind() != value.KindInt || got.Int() != 3 {
		t.Errorf("t[2] = %v, want 3", got)
	}
	if got := tb.Len(); got != 0 {
		t.Errorf("#t = %d, want 0 (official probe p37: #f = 0)", got)
	}
	// Revival of a dead entry also skips sizing (official finishset path).
	if err := tb.Set(value.Int(2), value.Nil()); err != nil {
		t.Fatalf("delete 2: %v", err)
	}
	if err := tb.Set(value.Int(2), value.Int(4)); err != nil {
		t.Fatalf("revive 2: %v", err)
	}
	if len(tb.array) != 0 {
		t.Fatalf("revival of dead hash key grew the array to %d", len(tb.array))
	}
	if got := tb.Get(value.Int(2)); got.Kind() != value.KindInt || got.Int() != 4 {
		t.Errorf("t[2] = %v, want 4 after revival", got)
	}
	// A genuinely new key still triggers sizing normally.
	setAll(t, tb, 3, "x", 4, "y") // opts 4 with keys {2,3,4} live
	if len(tb.array) < 4 {
		t.Errorf("new dense keys did not grow the array: len %d, want >= 4", len(tb.array))
	}
	if got := tb.Get(value.Int(2)); got.Kind() != value.KindInt || got.Int() != 4 {
		t.Errorf("t[2] = %v, want 4 after growth (moved into the array part)", got)
	}
}

// TestAsTable pins the Wrap/AsTable round-trip (VM-002): the VM extracts
// the concrete table from table-kind values through AsTable (official
// hvalue()); identity is preserved and non-table or malformed payloads
// report ok=false.
func TestAsTable(t *testing.T) {
	tbl := New()
	wrapped := tbl.Wrap()
	got, ok := AsTable(wrapped)
	if !ok || got != tbl {
		t.Fatalf("AsTable(Wrap()) = (%v, %v), want (%v, true)", got, ok, tbl)
	}
	// Wrap reuses the single object: reference identity is stable.
	if tbl.Wrap().Object() != wrapped.Object() {
		t.Error("Wrap() did not reuse the object identity")
	}
	for _, v := range []value.Value{
		value.Nil(), value.Bool(true), value.Int(1), value.Float(1.5), value.Str("x"),
	} {
		if _, ok := AsTable(v); ok {
			t.Errorf("AsTable(%v) = ok, want false", v.Kind())
		}
	}
	badPayload := value.Ref(value.NewRefObject(value.KindTable, "not a table"))
	if _, ok := AsTable(badPayload); ok {
		t.Error("AsTable(bad payload) = ok, want false")
	}
	nilObj := value.Value{}
	if _, ok := AsTable(nilObj); ok {
		t.Error("AsTable(zero value) = ok, want false")
	}
}
