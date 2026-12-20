package table

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// SEC-002 table-capacity battery (growFor/setHash enforcement): the
// single-table node ceiling (Limits.MaxTableNodes — the logical total
// len(array) + len(hkeys)) and the cumulative memory budget's growth
// deltas (Limits.MemoryBudget). Both budgets live on the group and are
// checked BEFORE the allocation — a rejection leaves the table exactly
// as it was (the error is catchable). Host-owned tables (no Join) carry
// no caps and grow unbounded (ADR-0010's native boundary).
//
// The sizing model the fixtures rely on (traced against computesizesOpt
// and the official rehash rule): dense integer keys grow the array in
// power-of-two steps (key 1 -> array 1, key 2 -> array 2, key 3 ->
// array 4), keys beyond the optimum fall through to the hash part
// (string keys never array), and growFor's projection counts the
// survivors — live hash entries that neither move into the array nor
// purge as dead slots.

// grouped returns a table joined to a fresh group — the caps live on
// the group, and Join (without Wrap) links nothing, so the group's
// counters start at zero.
func grouped(t *testing.T) (*Table, *gc.Group) {
	t.Helper()
	tbl := New()
	g := gc.NewGroup()
	tbl.Join(g)
	return tbl, g
}

// TestNodeCapHashAppend pins the deterministic hash path: string keys
// never array, so the projection is len(array) + len(hkeys) + 1 per
// append — a ceiling of N admits exactly N hash entries and rejects the
// (N+1)-th with the registered message, leaving the table unchanged.
func TestNodeCapHashAppend(t *testing.T) {
	const cap = 4
	tbl, g := grouped(t)
	g.TableNodeLimit = cap
	for i := range cap {
		k := value.Str(string(rune('a' + i)))
		if err := tbl.Set(k, value.Int(int64(i))); err != nil {
			t.Fatalf("append %d within the cap: %v", i, err)
		}
	}
	if got := tbl.HashLen(); got != cap {
		t.Fatalf("HashLen = %d, want %d", got, cap)
	}
	err := tbl.Set(value.Str("e"), value.Int(9))
	if err == nil {
		t.Fatal("the (cap+1)-th hash append was not rejected")
	}
	terr, ok := err.(*Error)
	if !ok || terr.Msg != "table capacity budget exhausted" {
		t.Fatalf("err = %v, want the registered table-capacity message", err)
	}
	// The rejection left the table exactly as it was.
	if got := tbl.HashLen(); got != cap {
		t.Errorf("HashLen after rejection = %d, want %d", got, cap)
	}
	if v := tbl.Get(value.Str("d")); v.IsNil() || v.Int() != 3 {
		t.Errorf("Get(d) = %v after rejection, want the pre-rejection value 3", v)
	}
}

// TestNodeCapArrayGrowth pins the growFor path with dense integer keys:
// a ceiling of 4 admits keys 1..4 (the array grows 1 -> 2 -> 4, each
// projection within the cap), and key 5 — whose optimal growth is 8 —
// is rejected before the allocation (projection 8 > 4).
func TestNodeCapArrayGrowth(t *testing.T) {
	const cap = 4
	tbl, g := grouped(t)
	g.TableNodeLimit = cap
	for i := int64(1); i <= cap; i++ {
		if err := tbl.Set(value.Int(i), value.Int(i)); err != nil {
			t.Fatalf("int key %d within the cap: %v", i, err)
		}
	}
	if got := tbl.ArrayLen(); got != cap {
		t.Fatalf("ArrayLen = %d, want %d", got, cap)
	}
	err := tbl.Set(value.Int(cap+1), value.Int(cap+1))
	if err == nil {
		t.Fatal("the growth beyond the cap was not rejected")
	}
	terr, ok := err.(*Error)
	if !ok || terr.Msg != "table capacity budget exhausted" {
		t.Fatalf("err = %v, want the registered table-capacity message", err)
	}
	if got := tbl.ArrayLen(); got != cap {
		t.Errorf("ArrayLen after rejection = %d, want %d", got, cap)
	}
	if v := tbl.Get(value.Int(4)); v.IsNil() || v.Int() != 4 {
		t.Errorf("Get(4) after rejection = %v, want 4", v)
	}
}

// TestNodeCapMixedSurvivors pins the projection's survivor count: hash
// entries that stay (string keys — never array-eligible) count toward
// the post-growth total. Cap 6: two int keys (array 2) + three string
// keys (hash 3) = 5 nodes; the next array growth (opt 4) projects
// 4 + 3 survivors = 7 > 6 and is rejected.
func TestNodeCapMixedSurvivors(t *testing.T) {
	const cap = 6
	tbl, g := grouped(t)
	g.TableNodeLimit = cap
	for i := int64(1); i <= 2; i++ {
		if err := tbl.Set(value.Int(i), value.Int(i)); err != nil {
			t.Fatalf("int key %d: %v", i, err)
		}
	}
	for _, s := range []string{"s1", "s2", "s3"} {
		if err := tbl.Set(value.Str(s), value.Int(1)); err != nil {
			t.Fatalf("string key %s: %v", s, err)
		}
	}
	if got := tbl.ArrayLen() + tbl.HashLen(); got != 5 {
		t.Fatalf("node total = %d, want 5", got)
	}
	err := tbl.Set(value.Int(3), value.Int(3))
	if err == nil {
		t.Fatal("the growth projecting past the cap was not rejected")
	}
	terr, ok := err.(*Error)
	if !ok || terr.Msg != "table capacity budget exhausted" {
		t.Fatalf("err = %v, want the registered table-capacity message", err)
	}
	// Unchanged: array 2 + hash 3, the string keys intact.
	if v := tbl.Get(value.Str("s3")); v.IsNil() || v.Int() != 1 {
		t.Errorf("Get(s3) after rejection = %v, want 1", v)
	}
	if got := tbl.ArrayLen() + tbl.HashLen(); got != 5 {
		t.Errorf("node total after rejection = %d, want 5", got)
	}
}

// TestNodeCapSetListGrowth pins the OP_SETLIST growth path: SetList's
// exact-size growth runs through the same growFor projection.
func TestNodeCapSetListGrowth(t *testing.T) {
	const cap = 4
	tbl, g := grouped(t)
	g.TableNodeLimit = cap
	vals := []value.Value{value.Int(1), value.Int(2), value.Int(3), value.Int(4)}
	if err := tbl.SetList(cap, vals...); err != nil {
		t.Fatalf("SetList(%d) within the cap: %v", cap, err)
	}
	if err := tbl.SetList(cap+1, append(vals, value.Int(5))...); err == nil {
		t.Fatal("SetList past the cap was not rejected")
	} else if terr, ok := err.(*Error); !ok || terr.Msg != "table capacity budget exhausted" {
		t.Fatalf("err = %v, want the registered table-capacity message", err)
	}
	if got := tbl.ArrayLen(); got != cap {
		t.Errorf("ArrayLen after rejection = %d, want %d", got, cap)
	}
}

// TestSetListInternalCeilingOrder pins the registered ordering: the
// unconditional internal array ceiling (maxArrayCap — the official
// MAXASIZE caliber) fires BEFORE the configured node budget, so a last
// past 2^24 reports "not enough memory" even with a cap installed.
func TestSetListInternalCeilingOrder(t *testing.T) {
	tbl, g := grouped(t)
	g.TableNodeLimit = 4
	err := tbl.SetList(maxArrayCap + 1)
	if err == nil {
		t.Fatal("SetList past maxArrayCap was not rejected")
	}
	terr, ok := err.(*Error)
	if !ok || terr.Msg != "not enough memory" {
		t.Fatalf("err = %v, want the internal-ceiling message (fires first)", err)
	}
}

// TestMemoryDeltaCharging pins the memory dimension at the growth
// chokepoints: growFor charges the logical array delta (newLen -
// len(array)) × valueSize, setHash charges hashEntrySize per append,
// and a projection past MemLimit rejects with the registered memory
// message before any mutation.
func TestMemoryDeltaCharging(t *testing.T) {
	t.Run("growFor charges the array delta", func(t *testing.T) {
		tbl, g := grouped(t)
		if err := tbl.Set(value.Int(1), value.Int(1)); err != nil { // growFor(1)
			t.Fatal(err)
		}
		if got := g.MemoryUsed(); got != valueSize {
			t.Errorf("MemoryUsed = %d, want the array delta %d", got, valueSize)
		}
	})
	t.Run("setHash charges the entry estimate", func(t *testing.T) {
		tbl, g := grouped(t)
		if err := tbl.Set(value.Str("k"), value.Int(1)); err != nil {
			t.Fatal(err)
		}
		if got := g.MemoryUsed(); got != hashEntrySize {
			t.Errorf("MemoryUsed = %d, want the entry estimate %d", got, hashEntrySize)
		}
	})
	t.Run("array growth rejects past MemLimit", func(t *testing.T) {
		tbl, g := grouped(t)
		// Exactly one growth's worth of headroom.
		g.MemLimit = valueSize
		if err := tbl.Set(value.Int(1), value.Int(1)); err != nil {
			t.Fatalf("first growth within the limit: %v", err)
		}
		err := tbl.Set(value.Int(2), value.Int(2)) // growFor(2): delta 32, projection 64 > 32
		if err == nil {
			t.Fatal("the growth past MemLimit was not rejected")
		}
		terr, ok := err.(*Error)
		if !ok || terr.Msg != "memory budget exhausted" {
			t.Fatalf("err = %v, want the registered memory message", err)
		}
		if got := tbl.ArrayLen(); got != 1 {
			t.Errorf("ArrayLen after rejection = %d, want 1 (unchanged)", got)
		}
	})
	t.Run("hash append rejects past MemLimit", func(t *testing.T) {
		tbl, g := grouped(t)
		g.MemLimit = hashEntrySize
		if err := tbl.Set(value.Str("k1"), value.Int(1)); err != nil {
			t.Fatalf("first append within the limit: %v", err)
		}
		err := tbl.Set(value.Str("k2"), value.Int(2))
		if err == nil {
			t.Fatal("the append past MemLimit was not rejected")
		}
		terr, ok := err.(*Error)
		if !ok || terr.Msg != "memory budget exhausted" {
			t.Fatalf("err = %v, want the registered memory message", err)
		}
		if got := tbl.HashLen(); got != 1 {
			t.Errorf("HashLen after rejection = %d, want 1 (unchanged)", got)
		}
	})
}

// TestHostOwnedExempt pins the native-boundary caliber: a table that
// never joined a group carries no caps and grows unbounded — the host
// manages its own side (ADR-0010).
func TestHostOwnedExempt(t *testing.T) {
	tbl := New() // no Join — t.gc == nil
	for i := range 100 {
		if err := tbl.Set(value.Int(int64(i)+1), value.Int(int64(i))); err != nil {
			t.Fatalf("host-owned int key %d: %v", i+1, err)
		}
		if err := tbl.Set(value.Str(string(rune('a'+i))), value.Int(int64(i))); err != nil {
			t.Fatalf("host-owned string key %d: %v", i, err)
		}
	}
}

// TestReviveNotGated pins the revive path: re-setting a dead hash entry
// is not a growth (the node slot is reused in place), so the ceiling
// does not gate it even at a full table.
func TestReviveNotGated(t *testing.T) {
	const cap = 4
	tbl, g := grouped(t)
	g.TableNodeLimit = cap
	for i := range cap {
		k := value.Str(string(rune('a' + i)))
		if err := tbl.Set(k, value.Int(int64(i))); err != nil {
			t.Fatal(err)
		}
	}
	// Kill one entry (the node stays), then revive it at the full table.
	if err := tbl.Set(value.Str("c"), value.Nil()); err != nil {
		t.Fatal(err)
	}
	if err := tbl.Set(value.Str("c"), value.Int(99)); err != nil {
		t.Fatalf("the revive at a full table was gated: %v", err)
	}
	if got := tbl.HashLen(); got != cap {
		t.Errorf("HashLen = %d, want %d (the revive added no node)", got, cap)
	}
	if v := tbl.Get(value.Str("c")); v.IsNil() || v.Int() != 99 {
		t.Errorf("Get(c) = %v, want 99", v)
	}
}

// TestEmptyGCSize pins the probe estimate the VM's OP_NEWTABLE memory
// probe uses: the GCSize caliber at zero entries.
func TestEmptyGCSize(t *testing.T) {
	if got, want := EmptyGCSize(), gc.SizeObjectBase+tableStructBase; got != want {
		t.Errorf("EmptyGCSize = %d, want %d", got, want)
	}
}
