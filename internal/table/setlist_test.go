package table

import (
	"errors"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// VM-003 SetList tests (official OP_SETLIST table side, lvm.c:1866-1874 +
// luaH_resizearray, ltable.c:590-593). Golden discipline: each case maps a
// Lua table constructor to the exact SETLIST operands the official compiler
// emits (verified with luac -l on 2026-12-14: `{f(),2}` -> SETLIST B=2 C=0
// with the call truncated to one result; `{1,g3()}`/`{g3()}` -> SETLIST
// B=0 C=0 counting from top; `{[3]="x",1,2}` -> SETFIELD/Set for the hash
// part then SETLIST B=2 C=0), and the expected observables come from the
// official 5.4.9 interpreter (probe scripts /tmp/probe_setlist{1..5}.lua,
// 2026-12-14).

// setlistRun fills a fresh table via SetList and returns it.
func setlistRun(t *testing.T, last int64, vals ...value.Value) *Table {
	t.Helper()
	tb := New()
	if err := tb.SetList(last, vals...); err != nil {
		t.Fatalf("SetList(%d, %d vals): %v", last, len(vals), err)
	}
	return tb
}

// wantTraversal checks the pairs() order (array part in index order, then
// hash part in insertion order — official luaH_next/findindex).
func wantTraversal(t *testing.T, tb *Table, want string) {
	t.Helper()
	keys, vals := traverse(t, tb)
	got := ""
	for i, k := range keys {
		if i > 0 {
			got += " "
		}
		got += value.ToString(k) + "=" + value.ToString(vals[i])
	}
	if got != want {
		t.Errorf("traversal = %q, want %q", got, want)
	}
}

func TestSetListPlainConstructor(t *testing.T) {
	// {1, 2, 3}: SETLIST B=3 C=0 -> last=3, keys 1..3.
	tb := setlistRun(t, 3, value.Int(1), value.Int(2), value.Int(3))
	if got := tb.Len(); got != 3 {
		t.Errorf("#t = %d, want 3", got)
	}
	for i, want := range []int64{1, 2, 3} {
		if got := tb.Get(value.Int(int64(i + 1))).Int(); got != want {
			t.Errorf("t[%d] = %d, want %d", i+1, got, want)
		}
	}
	wantTraversal(t, tb, "1=1 2=2 3=3")
}

func TestSetListMultRetTail(t *testing.T) {
	// {1, g3()} with g3() -> 7,8,9: the official compiles the trailing
	// MULTRET call and SETLIST B=0 C=0 counts from top: n = 4, keys 1..4.
	// Official probe: #v=4, v = {1,7,8,9}.
	tb := setlistRun(t, 4, value.Int(1), value.Int(7), value.Int(8), value.Int(9))
	if got := tb.Len(); got != 4 {
		t.Errorf("#t = %d, want 4", got)
	}
	wantTraversal(t, tb, "1=1 2=7 3=8 4=9")
}

func TestSetListEmptyMultRet(t *testing.T) {
	// {g3()} with g3() -> nothing: SETLIST B=0 C=0, n = top-ra-1 = 0,
	// last = 0: no resize, no fill (official probe: empty table).
	tb := setlistRun(t, 0)
	if got := tb.Len(); got != 0 {
		t.Errorf("#t = %d, want 0", got)
	}
	if len(traverseKeys(t, tb)) != 0 {
		t.Error("expected empty traversal")
	}
}

func TestSetListNilHoleFromTruncatedCall(t *testing.T) {
	// {f(), 2} with f() -> nothing: the official truncates the call to one
	// result (CALL C=2), moveresults nil-pads the missing result, and
	// SETLIST B=2 C=0 writes it: array [nil, 2]. Official probe:
	// #u=2, u[1]=nil, u[2]=2, pairs only (2,2).
	tb := setlistRun(t, 2, value.Nil(), value.Int(2))
	if got := tb.Len(); got != 2 {
		t.Errorf("#t = %d, want 2 (border with a nil tail hole)", got)
	}
	if !tb.Get(value.Int(1)).IsNil() {
		t.Errorf("t[1] = %v, want nil (hole)", tb.Get(value.Int(1)))
	}
	if got := tb.Get(value.Int(2)).Int(); got != 2 {
		t.Errorf("t[2] = %d, want 2", got)
	}
	wantTraversal(t, tb, "2=2")
}

func TestSetListNilTailHole(t *testing.T) {
	// {1, 2, f()} with f() -> nothing: SETLIST B=0 C=0, n = 2 (the call
	// left top at its own slot): keys 1..2, key 3 absent. Official probe:
	// #u=2, u[3]=nil, pairs 1,2.
	tb := setlistRun(t, 2, value.Int(1), value.Int(2))
	if got := tb.Len(); got != 2 {
		t.Errorf("#t = %d, want 2", got)
	}
	if !tb.Get(value.Int(3)).IsNil() {
		t.Errorf("t[3] = %v, want nil (absent)", tb.Get(value.Int(3)))
	}
	wantTraversal(t, tb, "1=1 2=2")
}

func TestSetListOverwritesMovedHashKey(t *testing.T) {
	// Official probe (probe_setlist5): {[2]="x", [5]="y", 1, 2, 3} ->
	// #a=3, a[1..3]=1,2,3, a[5]="y", traversal 1=1 2=2 3=3 5=y. The hash
	// key 2 <= last moves into the array during growth and the fill
	// overwrites it; key 5 > last stays in the hash.
	tb := New()
	setAll(t, tb, 2, "x", 5, "y")
	if err := tb.SetList(3, value.Int(1), value.Int(2), value.Int(3)); err != nil {
		t.Fatalf("SetList: %v", err)
	}
	if got := tb.Len(); got != 3 {
		t.Errorf("#t = %d, want 3", got)
	}
	if got := tb.Get(value.Int(2)).Int(); got != 2 {
		t.Errorf("t[2] = %d, want 2 (fill overwrote the moved hash key)", got)
	}
	if got := tb.Get(value.Int(5)).Str(); got != "y" {
		t.Errorf("t[5] = %q, want %q (key > last stays in hash)", got, "y")
	}
	wantTraversal(t, tb, "1=1 2=2 3=3 5=y")
}

func TestSetListHashKeyBeyondLastStays(t *testing.T) {
	// Official probe: {[10]="x", 1, 2, 3} -> #t=3, t[10]="x", traversal
	// 1=1 2=2 3=3 10=x.
	tb := New()
	setAll(t, tb, 10, "x")
	if err := tb.SetList(3, value.Int(1), value.Int(2), value.Int(3)); err != nil {
		t.Fatalf("SetList: %v", err)
	}
	if got := tb.Len(); got != 3 {
		t.Errorf("#t = %d, want 3", got)
	}
	if got := tb.Get(value.Int(10)).Str(); got != "x" {
		t.Errorf("t[10] = %q, want %q", got, "x")
	}
	wantTraversal(t, tb, "1=1 2=2 3=3 10=x")
}

func TestSetListAfterHashFieldStore(t *testing.T) {
	// Official probes: {[3]="x", 1, 2} -> #t=3, t[3]="x", traversal
	// 1=1 2=2 3=x; and {[2]="x", 1, 2} -> #b=2, b[1]=1, b[2]=2 ("x"
	// overwritten by the fill). golua54's Set parks both keys in the hash
	// part (computesizesOpt); the growth move + fill produce the same
	// observables (documented layout divergence, KI-013 family).
	tb := New()
	setAll(t, tb, 3, "x")
	if err := tb.SetList(2, value.Int(1), value.Int(2)); err != nil {
		t.Fatalf("SetList: %v", err)
	}
	if got := tb.Len(); got != 3 {
		t.Errorf("#t = %d, want 3", got)
	}
	if got := tb.Get(value.Int(3)).Str(); got != "x" {
		t.Errorf("t[3] = %q, want %q", got, "x")
	}
	wantTraversal(t, tb, "1=1 2=2 3=x")

	tb2 := New()
	setAll(t, tb2, 2, "x")
	if err := tb2.SetList(2, value.Int(1), value.Int(2)); err != nil {
		t.Fatalf("SetList: %v", err)
	}
	if got := tb2.Len(); got != 2 {
		t.Errorf("#t = %d, want 2", got)
	}
	if got := tb2.Get(value.Int(2)).Int(); got != 2 {
		t.Errorf("t[2] = %d, want 2 (fill overwrote)", got)
	}
	wantTraversal(t, tb2, "1=1 2=2")
}

func TestSetListPreallocatesWithoutValues(t *testing.T) {
	// The official resize fires on `last > realasize` regardless of n:
	// SETLIST C=50 B=0 with zero values preallocates 50 array slots
	// (all nil -> border 0). CMP-004 golden shape: SETLIST 0 50 44 +
	// EXTRAARG 1 for 350 fields -> last = 44+50+256 = 350.
	tb := New()
	if err := tb.SetList(50); err != nil {
		t.Fatalf("SetList(50): %v", err)
	}
	if got := tb.Len(); got != 0 {
		t.Errorf("#t = %d, want 0 (all slots nil)", got)
	}
	if got := len(tb.array); got != 50 {
		t.Errorf("array len = %d, want 50 (preallocated)", got)
	}
	// The 350-field constructor corner: last = 44 + 50 + 1*256.
	tb2 := New()
	if err := tb2.SetList(44 + 50 + 256); err != nil {
		t.Fatalf("SetList(350): %v", err)
	}
	if got := len(tb2.array); got != 350 {
		t.Errorf("array len = %d, want 350", got)
	}
	if got := tb2.Len(); got != 0 {
		t.Errorf("#t = %d, want 0", got)
	}
}

func TestSetListNumsStayConsistent(t *testing.T) {
	// After a fill with holes, later Set growth must see correct live-key
	// counts: {1,2,nil,4} filled via SetList, then Set(5,"x") grows the
	// array (nums[ceilLog2] buckets reflect 1,2,4 live; 3 dead).
	tb := setlistRun(t, 4, value.Int(1), value.Int(2), value.Nil(), value.Int(4))
	if got := tb.Len(); got != 4 {
		t.Errorf("#t = %d, want 4 (t[4] live makes the tail the border)", got)
	}
	if err := tb.Set(value.Int(5), value.Str("x")); err != nil {
		t.Fatalf("Set(5): %v", err)
	}
	if got := tb.Get(value.Int(5)).Str(); got != "x" {
		t.Errorf("t[5] = %q, want %q", got, "x")
	}
	if !tb.Get(value.Int(3)).IsNil() {
		t.Errorf("t[3] = %v, want nil (hole preserved)", tb.Get(value.Int(3)))
	}
	if got := tb.Len(); got != 5 {
		t.Errorf("#t = %d, want 5", got)
	}
}

func TestSetListMemoryGuard(t *testing.T) {
	// last beyond MAXASIZE fails the way the official allocation does
	// (luaM_error: "not enough memory"); compiled code cannot reach it
	// (the parser bounds constructors), so this pins the hand-built
	// boundary only.
	tb := New()
	err := tb.SetList(maxArrayCap + 1)
	var terr *Error
	if !errors.As(err, &terr) {
		t.Fatalf("err = %v (%T), want *table.Error", err, err)
	}
	if terr.Msg != "not enough memory" {
		t.Errorf("message = %q, want %q", terr.Msg, "not enough memory")
	}
}

// traverseKeys collects just the keys (helper for empty-table checks).
func traverseKeys(t *testing.T, tb *Table) []value.Value {
	t.Helper()
	keys, _ := traverse(t, tb)
	return keys
}
