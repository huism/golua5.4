package table

// STD-003 commit C: unit tests for the quicksort engine (sort.go). Every
// expectation comes from the official golden battery FIRST — tb06 (sort
// basics, error paths, duck typing) and tb07 (stability pins, comparator-call
// fingerprint, large-array properties) in /tmp/std003, captured from
// ~/code/lua-ref's Lua 5.4.9 on 2026-12-16 and md5-verified. The long
// constants below are byte-exact extractions from tb07.out (verified against
// the golden file after embedding); nothing here is retyped by hand.
//
// The engine port is stack-exact, so the pins that matter most are the ones
// a merely-"correct" sort could not reproduce: the unstable permutations of
// all-equal keys (tb07 probes 1-3), the 22-comparison fingerprint for n=8
// (probe 5 — any divergence in comparison count or order breaks it), and the
// median-placement permutation of the always-true n=3 case (tb06). For
// n <= RANLIMIT the official is fully deterministic (rnd stays 0), so every
// permutation is reproducible run to run; the n > 100 probes assert
// sortedness and multiset sums — pivot-randomization invariant by design.
//
// Two tb06 shapes need a real Lua caller and are covered by the harness
// end-to-end runs (commit D), not here: the error("boom") comparator's
// "tb06.lua:108: " decoration (a compiled chunk with line info) and the
// yield-across-C-call-boundary death (coroutine machinery).
//
// The bare-state pattern is the library test's (NewState + PushMany + direct
// native call); the vm blank import wires the STD-003 C-API seams.

import (
	"strconv"
	"strings"
	"testing"

	_ "github.com/huism/golua54/internal/vm" // wires the STD-003 C-API seams (init side effect)

	"github.com/huism/golua54/internal/runtime"
	luaTable "github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// ---- tb07 golden constants (byte-exact from /tmp/std003/tb07.out lines
// 1-9 and 13; the file's md5 is recorded in GOLDENS.md5) ----

const (
	goldenAllEqualAsc  = "a h g i j k f d e b c l"
	goldenAllEqualDesc = "a h g i j k f d e b c l"
	goldenKMod3        = "0l 0i 0c 0f 1a 1d 1g 1j 2b 2h 2k 2e"
	goldenSortedAsc    = "1 2 3 4 5 6 7 8"
	goldenSortedDesc   = "1 2 3 4 5 6 7 8"
	goldenFPCount      = "22"
	goldenFingerprint  = "8,1;4,1;8,4;2,4;4,6;3,4;4,5;7,4;4,7;3,4;4,5;8,2;3,2;8,3;7,1;6,1;7,6;5,6;6,5;6,6;6,1;5,1"
	goldenEqualStrings = "a a b c c"
	goldenLCG100       = "0 15 16 22 27 37 43 105 107 126 132 140 142 153 153 186 191 210 219 219 228 264 266 276 284 294 313 333 334 362 369 373 378 380 384 392 398 413 434 436 437 447 450 457 459 459 491 513 516 520 532 542 544 553 555 559 559 560 613 621 625 651 651 652 670 685 688 703 703 718 722 734 735 738 743 744 746 751 752 753 758 759 769 800 806 837 839 857 865 885 888 893 894 906 908 914 939 940 981 995"
	goldenLCGSum200    = "9357"
)

// ---- harness helpers ----

// lcg reproduces the tb07 probe generator (s = (s*1103515245 + 12345) mod
// 2^31). int64 is exact here: the largest product, 2^31 * 1103515245 +
// 12345 < 2^63, so Lua's integer wraparound never engages and both
// implementations produce identical sequences.
func lcg(seed int64) func() int64 {
	s := seed
	return func() int64 {
		s = (s*1103515245 + 12345) % 2147483648
		return s
	}
}

// sortRuns runs SortNative on a bare state and fails the test on error or
// unexpected results (sort returns zero values — golden tb06 line 39).
func sortRuns(t *testing.T, args ...value.Value) {
	t.Helper()
	out, err := callRuns(t, SortNative, args...)
	if err != nil {
		t.Fatalf("SortNative: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("sort returned %d results, want 0", len(out))
	}
}

// renderV renders a value the way the probes' .. concatenation does
// (tostring: strings as-is, numbers through NumberToString).
func renderV(v value.Value) string {
	if v.IsString() {
		return v.Str()
	}
	return value.NumberToString(v)
}

// joinRenders joins the rendering of slots 1..n with " " (the tb07 join
// shape).
func joinRenders(t *testing.T, v value.Value, n int) string {
	t.Helper()
	tbl := asTable(t, v)
	parts := make([]string, n)
	for i := range parts {
		parts[i] = renderV(tbl.Get(value.Int(int64(i) + 1)))
	}
	return strings.Join(parts, " ")
}

// joinFields joins the given record fields per slot (fields concatenated
// within a record, records separated by " " — the tb07 k..v shape).
func joinFields(t *testing.T, v value.Value, n int, fields ...string) string {
	t.Helper()
	tbl := asTable(t, v)
	parts := make([]string, n)
	for i := range parts {
		r := asTable(t, tbl.Get(value.Int(int64(i)+1)))
		field := make([]string, len(fields))
		for j, f := range fields {
			field[j] = renderV(r.Get(value.Str(f)))
		}
		parts[i] = strings.Join(field, "")
	}
	return strings.Join(parts, " ")
}

// rec builds a {k=..., v=...} record (the tb07 probe shape).
func rec(t *testing.T, k, v value.Value) value.Value {
	t.Helper()
	return mkTable(t, value.Str("k"), k, value.Str("v"), v)
}

// cmpField builds the probe comparator shape: the function argument receives
// two records and compares their .k fields through less.
func cmpField(t *testing.T, less func(a, b value.Value) (bool, error)) value.Value {
	t.Helper()
	return fnOf(func(L *runtime.State) (int, error) {
		ta, ok1 := luaTable.AsTable(L.Get(L.Ci().Func + 1))
		tb, ok2 := luaTable.AsTable(L.Get(L.Ci().Func + 2))
		if !ok1 || !ok2 {
			t.Fatalf("comparator received a non-table operand")
		}
		res, err := less(ta.Get(value.Str("k")), tb.Get(value.Str("k")))
		if err != nil {
			return 0, err
		}
		return 1, L.Push(value.Bool(res))
	})
}

// The probe's two record comparators: 'a.k < b.k' and 'a.k > b.k'.
var (
	lessK    = func(a, b value.Value) (bool, error) { return value.Less(a, b) }
	greaterK = func(a, b value.Value) (bool, error) { return value.Less(b, a) }
)

// ---- tb06: sort basics ----

func TestSortBasics(t *testing.T) {
	t.Run("int ascending", func(t *testing.T) {
		// tb06 line 8: {3, 1, 2} -> 1 2 3.
		tv := seqI(t, 3, 1, 2)
		sortRuns(t, tv)
		wantSeq(t, tv, value.Int(1), value.Int(2), value.Int(3))
	})

	t.Run("string byte order", func(t *testing.T) {
		// tb06 line 12: {"b", "a", "c"} -> a b c (l_strcmp byte order).
		tv := seq(t, value.Str("b"), value.Str("a"), value.Str("c"))
		sortRuns(t, tv)
		wantSeq(t, tv, value.Str("a"), value.Str("b"), value.Str("c"))
	})

	t.Run("mixed int/float", func(t *testing.T) {
		// tb06 line 16: {2.5, 1, 1.5} -> 1 1.5 2.5 (LTnum cross-variant).
		tv := seq(t, value.Float(2.5), value.Int(1), value.Float(1.5))
		sortRuns(t, tv)
		wantSeq(t, tv, value.Int(1), value.Float(1.5), value.Float(2.5))
	})

	t.Run("equal-value variants keep their order class", func(t *testing.T) {
		// tb06 line 20: {1.0, 1, 2.0, 2} -> "1.0 1 2.0 2". The unstable
		// quicksort keeps each numeric variant in its own slot class; the
		// rendering pins the variants exactly (Float "1.0" vs Int "1").
		tv := seq(t, value.Float(1.0), value.Int(1), value.Float(2.0), value.Int(2))
		sortRuns(t, tv)
		if got := joinRenders(t, tv, 4); got != "1.0 1 2.0 2" {
			t.Errorf("render = %q, want %q", got, "1.0 1 2.0 2")
		}
	})

	t.Run("negatives", func(t *testing.T) {
		// tb06 line 24: {-5, 0, 3, -2} -> -5 -2 0 3.
		tv := seqI(t, -5, 0, 3, -2)
		sortRuns(t, tv)
		wantSeq(t, tv, ints(-5, -2, 0, 3)...)
	})

	t.Run("reverse comparator", func(t *testing.T) {
		// tb06 line 28: function(a, b) return a > b end -> 3 2 1.
		tv := seqI(t, 1, 2, 3)
		gt := fnOf(func(L *runtime.State) (int, error) {
			a, b := L.Get(L.Ci().Func+1), L.Get(L.Ci().Func+2)
			res, err := value.Less(b, a) // a > b
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Bool(res))
		})
		sortRuns(t, tv, gt)
		wantSeq(t, tv, value.Int(3), value.Int(2), value.Int(1))
	})

	t.Run("default compare type errors", func(t *testing.T) {
		// tb06 lines 30-32 (pcall-wrapped, bare): the first comparison of
		// the n=2 run decides the message operand order — comp(a[up], a[lo]).
		cases := []struct {
			name string
			arg  value.Value
			msg  string
		}{
			{"string with number", seq(t, value.Int(1), value.Str("a")),
				"attempt to compare string with number"},
			{"number with string", seq(t, value.Str("a"), value.Int(1)),
				"attempt to compare number with string"},
			{"number with nil hole", mkList(t, 2, value.Nil(), value.Int(1)),
				"attempt to compare number with nil"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := callRuns(t, SortNative, tc.arg)
				wantLuaErr(t, err, tc.msg)
			})
		}
	})

	t.Run("single element never compares", func(t *testing.T) {
		// tb06 lines 34-35: pcall(sort, {{}}) succeeds although the lone
		// element is an incomparable table — the n > 1 gate skips sorting
		// before any comparison, and sort returns zero values. A comparator
		// that would be called if any comparison happened pins the gate.
		sortRuns(t, seq(t, mkTable(t))) // the golden's exact shape
		calls := 0
		comp := fnOf(func(L *runtime.State) (int, error) {
			calls++
			return 1, L.Push(value.Bool(false))
		})
		sortRuns(t, seq(t, mkTable(t)), comp)
		if calls != 0 {
			t.Errorf("comparator called %d times, want 0 (n=1 gate)", calls)
		}
	})

	t.Run("comparator type errors", func(t *testing.T) {
		// tb06 lines 37-39: the 2nd argument must be a function (or nil/absent).
		cases := []struct {
			v    value.Value
			want string
		}{
			{value.Str("x"), "bad argument #2 to 'table.sort' (function expected, got string)"},
			{value.Int(42), "bad argument #2 to 'table.sort' (function expected, got number)"},
			{mkTable(t), "bad argument #2 to 'table.sort' (function expected, got table)"},
		}
		for _, tc := range cases {
			_, err := callRuns(t, SortNative, seqI(t, 1, 2, 3), tc.v)
			wantLuaErr(t, err, tc.want)
		}
	})

	t.Run("nil comparator uses default", func(t *testing.T) {
		// tb06 lines 41-43: an explicit nil 2nd argument -> default order.
		tv := seqI(t, 2, 1)
		sortRuns(t, tv, value.Nil())
		wantSeq(t, tv, value.Int(1), value.Int(2))
	})

	t.Run("missing comparator uses default", func(t *testing.T) {
		// lua_settop(L, 2) nil-fills the absent comparator slot, so the
		// sort_comp lua_isnil(L, 2) arm is deterministic either way.
		tv := seqI(t, 2, 1)
		sortRuns(t, tv)
		wantSeq(t, tv, value.Int(1), value.Int(2))
	})

	t.Run("empty table", func(t *testing.T) {
		// tb06 line 46: select("#", sort({})) = 0 and #t stays 0.
		tv := seq(t)
		sortRuns(t, tv)
		if n := asTable(t, tv).Len(); n != 0 {
			t.Errorf("#t = %d, want 0", n)
		}
	})

	t.Run("single element unchanged", func(t *testing.T) {
		// tb06 line 49: {5} -> 5.
		tv := seqI(t, 5)
		sortRuns(t, tv)
		wantSeq(t, tv, value.Int(5))
	})

	t.Run("checktab errors", func(t *testing.T) {
		// tb06 lines 51-53 (bare state: no STRING metatable, so the string
		// case fails on the absent metatable exactly as the official does
		// with its __len-less STRING metatable).
		cases := []struct {
			v    value.Value
			want string
		}{
			{value.Int(42), "bad argument #1 to 'table.sort' (table expected, got number)"},
			{value.Nil(), "bad argument #1 to 'table.sort' (table expected, got nil)"},
			{value.Str("str"), "bad argument #1 to 'table.sort' (table expected, got string)"},
		}
		for _, tc := range cases {
			_, err := callRuns(t, SortNative, tc.v)
			wantLuaErr(t, err, tc.want)
		}
	})

	t.Run("extra args beyond two are dropped", func(t *testing.T) {
		// tb06 line 56: lua_settop(L, 2) discards the rest.
		tv := seqI(t, 2, 1)
		lt := fnOf(func(L *runtime.State) (int, error) {
			a, b := L.Get(L.Ci().Func+1), L.Get(L.Ci().Func+2)
			res, err := value.Less(a, b)
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Bool(res))
		})
		sortRuns(t, tv, lt, value.Str("extra"), value.Int(123))
		wantSeq(t, tv, value.Int(1), value.Int(2))
	})
}

// ---- tb06: metamethod-aware sorting ----

func TestSortMetamethods(t *testing.T) {
	t.Run("__lt-ordered objects", func(t *testing.T) {
		// tb06 lines 62-64: the default compare dispatches the elements'
		// __lt through the Compare seam (lua_compare OPLT).
		mt := luaTable.New()
		lt := fnOf(func(L *runtime.State) (int, error) {
			ta, ok1 := luaTable.AsTable(L.Get(L.Ci().Func + 1))
			tb, ok2 := luaTable.AsTable(L.Get(L.Ci().Func + 2))
			if !ok1 || !ok2 {
				t.Fatalf("__lt received a non-table operand")
			}
			res, err := value.Less(ta.Get(value.Str("v")), tb.Get(value.Str("v")))
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Bool(res))
		})
		if err := mt.Set(value.Str("__lt"), lt); err != nil {
			t.Fatal(err)
		}
		mk := func(v int64) value.Value {
			tv := mkTable(t, value.Str("v"), value.Int(v))
			asTable(t, tv).SetMetatable(mt)
			return tv
		}
		tv := seq(t, mk(3), mk(1), mk(2))
		sortRuns(t, tv)
		tbl := asTable(t, tv)
		for i, want := range []int64{1, 2, 3} {
			got := asTable(t, tbl.Get(value.Int(int64(i)+1))).Get(value.Str("v"))
			if got != value.Int(want) {
				t.Errorf("t[%d].v = %v, want %d", i+1, got, want)
			}
		}
	})

	t.Run("__lt receives raw mixed operands", func(t *testing.T) {
		// tb06 lines 69-80: findBinTM consults p1's metatable first, then
		// p2's — the metamethod sees the RAW elements, so a plain number
		// passes through untouched and the probe's val() copes.
		val := func(x value.Value) value.Value {
			if tbl, ok := luaTable.AsTable(x); ok {
				return tbl.Get(value.Str("v"))
			}
			return x
		}
		mt := luaTable.New()
		mt.Set(value.Str("__lt"), fnOf(func(L *runtime.State) (int, error) {
			res, err := value.Less(val(L.Get(L.Ci().Func+1)), val(L.Get(L.Ci().Func+2)))
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Bool(res))
		}))
		mk2 := func(v int64) value.Value {
			tv := mkTable(t, value.Str("v"), value.Int(v))
			asTable(t, tv).SetMetatable(mt)
			return tv
		}
		t11 := seq(t, mk2(2), value.Int(1))
		sortRuns(t, t11)
		tbl := asTable(t, t11)
		if got := tbl.Get(value.Int(1)); got != value.Int(1) {
			t.Errorf("t11[1] = %v, want 1 (the raw number sorted to the front)", got)
		}
		if got := asTable(t, tbl.Get(value.Int(2))).Get(value.Str("v")); got != value.Int(2) {
			t.Errorf("t11[2].v = %v, want 2", got)
		}
		t11b := seq(t, value.Int(1), mk2(2))
		sortRuns(t, t11b)
		tbl = asTable(t, t11b)
		if got := tbl.Get(value.Int(1)); got != value.Int(1) {
			t.Errorf("t11b[1] = %v, want 1", got)
		}
		if got := asTable(t, tbl.Get(value.Int(2))).Get(value.Str("v")); got != value.Int(2) {
			t.Errorf("t11b[2].v = %v, want 2", got)
		}
	})

	t.Run("__len duck sort writes through __newindex", func(t *testing.T) {
		// tb06 lines 82-90: the duck's length comes from __len; reads and
		// writes flow through the metamethods (the raw table stays empty,
		// the side table receives every sorted write).
		src := luaTable.New()
		if err := src.SetList(3, value.Int(3), value.Int(1), value.Int(2)); err != nil {
			t.Fatal(err)
		}
		writes := 0
		mt := luaTable.New()
		mt.Set(value.Str("__index"), indexBy(func(k value.Value) value.Value {
			return src.Get(k)
		}))
		mt.Set(value.Str("__newindex"), fnOf(func(L *runtime.State) (int, error) {
			writes++
			if err := src.Set(L.Get(L.Ci().Func+2), L.Get(L.Ci().Func+3)); err != nil {
				return 0, err
			}
			return 0, nil
		}))
		mt.Set(value.Str("__len"), lenTo(value.Int(3)))
		d := luaTable.New()
		d.SetMetatable(mt)
		sortRuns(t, d.Wrap())
		for i, want := range []int64{1, 2, 3} {
			if got := src.Get(value.Int(int64(i) + 1)); got != value.Int(want) {
				t.Errorf("src[%d] = %v, want %d", i+1, got, want)
			}
		}
		if writes == 0 {
			t.Error("no writes observed through __newindex")
		}
		if !d.Get(value.Int(1)).IsNil() {
			t.Error("the duck's raw table received writes")
		}
	})
}

// ---- tb06: comparator contracts ----

func TestSortComparatorContracts(t *testing.T) {
	alwaysTrue := fnOf(func(L *runtime.State) (int, error) {
		return 1, L.Push(value.Bool(true))
	})

	t.Run("always-true, n=3 pins median placement", func(t *testing.T) {
		// tb06 lines 92-96: n <= 3 never reaches partition (auxsort returns
		// after the median placement at up-lo == 2), so the guard cannot
		// fire — the golden pins the placement permutation {2, 3, 1}.
		tv := seqI(t, 1, 2, 3)
		sortRuns(t, tv, alwaysTrue)
		wantSeq(t, tv, value.Int(2), value.Int(3), value.Int(1))
	})

	t.Run("always-true, n=2 single swap", func(t *testing.T) {
		// tb06 line 100: the first comparison swaps the pair, then the
		// up-lo == 1 gate returns — no partition, no guard.
		tv := seqI(t, 2, 1)
		sortRuns(t, tv, alwaysTrue)
		wantSeq(t, tv, value.Int(1), value.Int(2))
	})

	t.Run("always-true, n>=4 invalid order", func(t *testing.T) {
		// tb06 lines 97-98: the partition scan runs off the guarded end —
		// the bare libError shape (pcall-direct golden).
		for _, vs := range [][]int64{{1, 2, 3, 4}, {5, 4, 3, 2, 1}} {
			_, err := callRuns(t, SortNative, seqI(t, vs...), alwaysTrue)
			wantLuaErr(t, err, "invalid order function for sorting")
		}
	})

	t.Run("truthy non-boolean comparator, n=4 invalid order", func(t *testing.T) {
		// tb06 line 102: 0 is truthy in Lua (lua_toboolean) — the comparator
		// result feeds the same partition guard.
		zero := fnOf(func(L *runtime.State) (int, error) {
			return 1, L.Push(value.Int(0))
		})
		_, err := callRuns(t, SortNative, seqI(t, 1, 2, 3, 4), zero)
		wantLuaErr(t, err, "invalid order function for sorting")
	})

	t.Run("always-false comparator preserves order", func(t *testing.T) {
		// tb06 line 106: a nil return (falsy) — for n=3 no swap happens
		// anywhere (the up-lo == 2 gate returns before the pivot placement).
		tv := seqI(t, 3, 1, 2)
		alwaysNil := fnOf(func(L *runtime.State) (int, error) {
			return 1, L.Push(value.Nil())
		})
		sortRuns(t, tv, alwaysNil)
		wantSeq(t, tv, value.Int(3), value.Int(1), value.Int(2))
	})
}

// ---- tb06: holes and border length ----

func TestSortHoles(t *testing.T) {
	t.Run("holey table: border length skips sorting", func(t *testing.T) {
		// tb06 lines 120-122: {[1]=3, [3]=1} has #t = 1 (the official
		// luaH_getn border search) -> the n > 1 gate skips sorting; the
		// table is untouched (the golden's "3 nil 1 1").
		tv := mkTable(t, value.Int(1), value.Int(3), value.Int(3), value.Int(1))
		sortRuns(t, tv)
		tbl := asTable(t, tv)
		if got := tbl.Get(value.Int(1)); got != value.Int(3) {
			t.Errorf("t[1] = %v, want 3", got)
		}
		if !tbl.Get(value.Int(2)).IsNil() {
			t.Errorf("t[2] = %v, want nil", tbl.Get(value.Int(2)))
		}
		if got := tbl.Get(value.Int(3)); got != value.Int(1) {
			t.Errorf("t[3] = %v, want 1", got)
		}
		if n := tbl.Len(); n != 1 {
			t.Errorf("#t = %d, want 1", n)
		}
	})

	t.Run("negative and zero keys stay out of the sort range", func(t *testing.T) {
		// tb06 lines 125-127: #t = 2; sort touches 1..2 only — the hash
		// keys 0 and -1 are untouched (the golden's "1 2 8 9").
		tv := mkTable(t,
			value.Int(0), value.Int(9),
			value.Int(-1), value.Int(8),
			value.Int(1), value.Int(2),
			value.Int(2), value.Int(1))
		if n := asTable(t, tv).Len(); n != 2 {
			t.Fatalf("#t = %d, want 2", n)
		}
		sortRuns(t, tv)
		tbl := asTable(t, tv)
		if got := tbl.Get(value.Int(1)); got != value.Int(1) {
			t.Errorf("t[1] = %v, want 1", got)
		}
		if got := tbl.Get(value.Int(2)); got != value.Int(2) {
			t.Errorf("t[2] = %v, want 2", got)
		}
		if got := tbl.Get(value.Int(-1)); got != value.Int(8) {
			t.Errorf("t[-1] = %v, want 8 (untouched)", got)
		}
		if got := tbl.Get(value.Int(0)); got != value.Int(9) {
			t.Errorf("t[0] = %v, want 9 (untouched)", got)
		}
	})
}

// ---- tb07: stability pins ----

func TestSortStability(t *testing.T) {
	t.Run("all-equal keys, ascending comparator", func(t *testing.T) {
		// tb07 probe 1: n=12 records, every k=1 — 'a.k < b.k' is always
		// false. The official quicksort is UNSTABLE: the golden pins the
		// exact permutation the comparison count and pivot placement
		// produce (deterministic for n <= RANLIMIT: rnd stays 0).
		n := 12
		records := make([]value.Value, n)
		for i := range records {
			records[i] = rec(t, value.Int(1), value.Str(string(rune('a'+i))))
		}
		tv := seq(t, records...)
		sortRuns(t, tv, cmpField(t, lessK))
		if got := joinFields(t, tv, n, "v"); got != goldenAllEqualAsc {
			t.Errorf("order = %q, want %q", got, goldenAllEqualAsc)
		}
	})

	t.Run("all-equal keys, descending comparator", func(t *testing.T) {
		// tb07 probe 2: 'a.k > b.k' with equal keys is also always false —
		// the same permutation as probe 1 (golden line 2).
		n := 12
		records := make([]value.Value, n)
		for i := range records {
			records[i] = rec(t, value.Int(1), value.Str(string(rune('a'+i))))
		}
		tv := seq(t, records...)
		sortRuns(t, tv, cmpField(t, greaterK))
		if got := joinFields(t, tv, n, "v"); got != goldenAllEqualDesc {
			t.Errorf("order = %q, want %q", got, goldenAllEqualDesc)
		}
	})

	t.Run("partial keys k=i%3", func(t *testing.T) {
		// tb07 probe 3: the permutation within each key class is pinned
		// (the k=0 class comes out l i c f — unstable; the k=1 class a d g j
		// — stable by chance; the k=2 class b h k e — unstable).
		n := 12
		records := make([]value.Value, n)
		for i := 1; i <= n; i++ {
			records[i-1] = rec(t, value.Int(int64(i)%3), value.Str(string(rune('a'+i-1))))
		}
		tv := seq(t, records...)
		sortRuns(t, tv, cmpField(t, lessK))
		if got := joinFields(t, tv, n, "k", "v"); got != goldenKMod3 {
			t.Errorf("order = %q, want %q", got, goldenKMod3)
		}
	})

	t.Run("sorted and reverse inputs, default numeric compare", func(t *testing.T) {
		// tb07 probe 4: both orientations converge on 1..8.
		up := seqI(t, 1, 2, 3, 4, 5, 6, 7, 8)
		sortRuns(t, up)
		if got := joinRenders(t, up, 8); got != goldenSortedAsc {
			t.Errorf("ascending input = %q, want %q", got, goldenSortedAsc)
		}
		rev := seqI(t, 8, 7, 6, 5, 4, 3, 2, 1)
		sortRuns(t, rev)
		if got := joinRenders(t, rev, 8); got != goldenSortedDesc {
			t.Errorf("reverse input = %q, want %q", got, goldenSortedDesc)
		}
	})

	t.Run("comparator-call fingerprint, n=8 all-equal", func(t *testing.T) {
		// tb07 probe 5: the exact comparison sequence pins the engine's
		// comparison count and order — the strongest fidelity pin in the
		// battery (any divergence in the median placement or the partition
		// scans breaks it).
		var fpLog []string
		comp := fnOf(func(L *runtime.State) (int, error) {
			ta, ok1 := luaTable.AsTable(L.Get(L.Ci().Func + 1))
			tb, ok2 := luaTable.AsTable(L.Get(L.Ci().Func + 2))
			if !ok1 || !ok2 {
				t.Fatalf("comparator received a non-table operand")
			}
			fpLog = append(fpLog,
				value.NumberToString(ta.Get(value.Str("v")))+
					","+value.NumberToString(tb.Get(value.Str("v"))))
			res, err := value.Less(ta.Get(value.Str("k")), tb.Get(value.Str("k")))
			if err != nil {
				return 0, err
			}
			return 1, L.Push(value.Bool(res))
		})
		records := make([]value.Value, 8)
		for i := range records {
			records[i] = rec(t, value.Int(1), value.Int(int64(i)+1))
		}
		tv := seq(t, records...)
		sortRuns(t, tv, comp)
		if got := strings.Join(fpLog, ";"); got != goldenFingerprint {
			t.Errorf("fingerprint = %q, want %q", got, goldenFingerprint)
		}
		if got := strconv.Itoa(len(fpLog)); got != goldenFPCount {
			t.Errorf("comparison count = %s, want %s", got, goldenFPCount)
		}
	})

	t.Run("equal strings, default compare", func(t *testing.T) {
		// tb07 probe 6: {"c", "a", "b", "a", "c"} -> "a a b c c" (the
		// duplicates keep byte order; the permutation is pinned).
		tv := seq(t, value.Str("c"), value.Str("a"), value.Str("b"), value.Str("a"), value.Str("c"))
		sortRuns(t, tv)
		if got := joinRenders(t, tv, 5); got != goldenEqualStrings {
			t.Errorf("order = %q, want %q", got, goldenEqualStrings)
		}
	})

	t.Run("n=100 LCG order (deterministic at the RANLIMIT boundary)", func(t *testing.T) {
		// tb07 probe 7: n=100 keeps rnd == 0 throughout (up-lo <= 99 <
		// RANLIMIT, and (up-lo)/128 can never exceed n), so the whole
		// recursion is deterministic — the golden pins the exact order.
		rnd := lcg(42)
		vals := make([]value.Value, 100)
		for i := range vals {
			vals[i] = value.Int(rnd() % 1000)
		}
		tv := seq(t, vals...)
		sortRuns(t, tv)
		if got := joinRenders(t, tv, 100); got != goldenLCG100 {
			t.Errorf("order =\n%s\nwant\n%s", got, goldenLCG100)
		}
	})

	t.Run("n=200 LCG: sortedness and multiset sum", func(t *testing.T) {
		// tb07 probe 8: property assertions only — the official may
		// randomize pivots on imbalance (clock()+time() nondeterminism),
		// so the exact permutation is not reproducible; sortedness and the
		// multiset sum are run-invariant.
		rnd := lcg(7)
		vals := make([]value.Value, 200)
		sum := int64(0)
		for i := range vals {
			v := rnd() % 1000
			vals[i] = value.Int(v)
			sum += v
		}
		tv := seq(t, vals...)
		sortRuns(t, tv)
		tbl := asTable(t, tv)
		for i := int64(2); i <= 200; i++ {
			a, b := tbl.Get(value.Int(i-1)), tbl.Get(value.Int(i))
			res, err := value.Less(b, a) // a > b -> unsorted
			if err != nil {
				t.Fatal(err)
			}
			if res {
				t.Fatalf("t[%d] = %v > t[%d] = %v: unsorted", i-1, a, i, b)
			}
		}
		sum2 := int64(0)
		for i := int64(1); i <= 200; i++ {
			sum2 += tbl.Get(value.Int(i)).Int()
		}
		if sum != sum2 {
			t.Errorf("multiset sum changed: %d != %d", sum2, sum)
		}
	})

	t.Run("n=300 LCG: bucket comparator sortedness", func(t *testing.T) {
		// tb07 probe 9: records sorted by k % 7 buckets — sortedness by
		// bucket is the run-invariant property.
		rnd := lcg(99)
		records := make([]value.Value, 300)
		for i := range records {
			records[i] = rec(t, value.Int(rnd()%7), value.Int(int64(i)+1))
		}
		tv := seq(t, records...)
		sortRuns(t, tv, cmpField(t, lessK))
		tbl := asTable(t, tv)
		for i := int64(2); i <= 300; i++ {
			ka := asTable(t, tbl.Get(value.Int(i-1))).Get(value.Str("k"))
			kb := asTable(t, tbl.Get(value.Int(i))).Get(value.Str("k"))
			if res, err := value.Less(kb, ka); err != nil {
				t.Fatal(err)
			} else if res {
				t.Fatalf("bucket order broken at %d: %v > %v", i, ka, kb)
			}
		}
	})

	t.Run("n=150 LCG: key multiset sum and sortedness", func(t *testing.T) {
		// tb07 probe 10: equal keys may reorder (stability is NOT assumed);
		// only the key multiset (sum of k) and bucket sortedness are pinned.
		rnd := lcg(5)
		records := make([]value.Value, 150)
		ksum := int64(0)
		for i := range records {
			k := rnd() % 5
			records[i] = rec(t, value.Int(k), value.Int(int64(i)+1))
			ksum += k
		}
		tv := seq(t, records...)
		sortRuns(t, tv, cmpField(t, lessK))
		tbl := asTable(t, tv)
		ksum2 := int64(0)
		for i := int64(1); i <= 150; i++ {
			ksum2 += asTable(t, tbl.Get(value.Int(i))).Get(value.Str("k")).Int()
		}
		if ksum != ksum2 {
			t.Errorf("key multiset sum changed: %d != %d", ksum2, ksum)
		}
		for i := int64(2); i <= 150; i++ {
			ka := asTable(t, tbl.Get(value.Int(i-1))).Get(value.Str("k"))
			kb := asTable(t, tbl.Get(value.Int(i))).Get(value.Str("k"))
			if res, err := value.Less(kb, ka); err != nil {
				t.Fatal(err)
			} else if res {
				t.Fatalf("bucket order broken at %d", i)
			}
		}
	})

	t.Run("n=200 LCG: sum invariant", func(t *testing.T) {
		// tb07 probe 11: two runs of the same sort produce the same
		// multiset sum (the golden's "9357").
		rnd := lcg(13)
		vals := make([]value.Value, 200)
		for i := range vals {
			vals[i] = value.Int(rnd() % 97)
		}
		tv := seq(t, vals...)
		sortRuns(t, tv)
		tbl := asTable(t, tv)
		sum2 := int64(0)
		for i := int64(1); i <= 200; i++ {
			sum2 += tbl.Get(value.Int(i)).Int()
		}
		if got := strconv.FormatInt(sum2, 10); got != goldenLCGSum200 {
			t.Errorf("sum = %s, want %s (golden)", got, goldenLCGSum200)
		}
	})
}

// ---- pivot helpers ----

func TestSortPivotHelpers(t *testing.T) {
	t.Run("choosePivot lands in the middle quarters", func(t *testing.T) {
		// ltablib.c:296-301: p = rnd%(r4*2) + lo + r4, r4 = (up-lo)/4.
		cases := []struct{ lo, up, rnd, want idxT }{
			{0, 100, 0, 25},
			{0, 100, 50, 25},  // rnd == r4*2 wraps to the quarter start
			{0, 100, 99, 74},  // 99 % 50 = 49
			{8, 208, 123, 81}, // 123 % 100 = 23; 8 + 50 + 23
		}
		for _, tc := range cases {
			if got := choosePivot(tc.lo, tc.up, tc.rnd); got != tc.want {
				t.Errorf("choosePivot(%d, %d, %d) = %d, want %d", tc.lo, tc.up, tc.rnd, got, tc.want)
			}
		}
	})

	t.Run("randomizePivot feeds a bounded choosePivot", func(t *testing.T) {
		// The wall-clock substitution (sort.go doc): any uint32 is a legal
		// seed — the observable contract is the bound, not the value.
		// choosePivot(0, 1000, rnd): r4 = 250, rnd%500 + 250 in [250, 749].
		for i := 0; i < 64; i++ {
			p := choosePivot(0, 1000, randomizePivot())
			if p < 250 || p > 749 {
				t.Fatalf("choosePivot(0, 1000, rnd) = %d, want [250, 749]", p)
			}
		}
	})
}

// ---- sort error propagation (err1 battery, official capture 2026-12-16) ----

// TestSortErrorPropagation pins the err1 battery's sort probes in bare
// state: the engine's seam failures (the first getiPush read, the pivot and
// median-placement writes, a raising comparator) propagate through
// SortNative unswallowed. The ducks are tables carrying metatables (the
// official setmetatable({}, ...) shape — checktab's first arm passes them);
// the official Lua-frame decorations ("err1.lua:N: msg") are pinned by the
// err1 end-to-end battery.
func TestSortErrorPropagation(t *testing.T) {
	t.Run("__index read", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(), failWith("idxS"), value.Nil(), lenTo(value.Int(3)))
		_, err := callRuns(t, SortNative, d)
		wantLuaErr(t, err, "idxS")
	})

	t.Run("__newindex write", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(),
			valsIndex(map[int64]int64{1: 2, 2: 3, 3: 1}), failWith("nwS"), lenTo(value.Int(3)))
		_, err := callRuns(t, SortNative, d)
		wantLuaErr(t, err, "nwS")
	})

	t.Run("comparator raises", func(t *testing.T) {
		// The native comparator arm of sort_comp: the error surfaces through
		// CallNoYield unguarded (the official's Lua-closure shape is
		// decorated "err1.lua:N: cmpS" — the e2e battery pins that).
		_, err := callRuns(t, SortNative, seqI(t, 3, 1, 2), failWith("cmpS"))
		wantLuaErr(t, err, "cmpS")
	})

	t.Run("pivot placement read", func(t *testing.T) {
		// n=4 sorted input: the engine reaches the up-1 read (key 3) during
		// the median placement — the official probe's exact shape.
		d := withMt(t, luaTable.New().Wrap(),
			failOn(value.Int(3), "idxS3", func(k value.Value) value.Value {
				return value.Int(map[int64]int64{1: 1, 2: 2, 3: 3, 4: 4}[intKey(k)])
			}),
			noopFn(), lenTo(value.Int(4)))
		_, err := callRuns(t, SortNative, d)
		wantLuaErr(t, err, "idxS3")
	})

	t.Run("median placement write", func(t *testing.T) {
		d := withMt(t, luaTable.New().Wrap(),
			valsIndex(map[int64]int64{1: 1, 2: 4, 3: 3, 4: 2}), failWith("nwS2"), lenTo(value.Int(4)))
		_, err := callRuns(t, SortNative, d)
		wantLuaErr(t, err, "nwS2")
	})
}
