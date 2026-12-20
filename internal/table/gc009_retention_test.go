package table

// GC-009 — retention structure: string keys store their birth object in a
// slice parallel to the hash part (hkeysObj), because the key struct stays
// content-compared (the map[key]int equality caliber — key.go's
// "exactly one field is meaningful per tag"). The official node holds the
// TString itself, so iscleared's string arm marks it; golua54's retained
// object is the mirror. These tests pin the structure directly (same
// package): append retention, node-key retention on overwrite, parallel
// rebuild through rehash, and the IsLinked yield gate.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

func TestStringKeyRetentionAppend(t *testing.T) {
	tbl := New()
	k1 := value.Str("k1")
	if err := tbl.Set(k1, value.Int(1)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if len(tbl.hkeysObj) != len(tbl.hkeys) {
		t.Fatalf("parallel slice length = %d, want %d", len(tbl.hkeysObj), len(tbl.hkeys))
	}
	if tbl.hkeys[0].t != keyStr {
		t.Fatalf("key tag = %v, want keyStr", tbl.hkeys[0].t)
	}
	if tbl.hkeysObj[0] != k1.Object() {
		t.Error("retained object != the key value's birth object")
	}
	// Non-string keys retain nothing.
	if err := tbl.Set(value.Int(7), value.Int(2)); err != nil {
		t.Fatalf("set int: %v", err)
	}
	if tbl.hkeysObj[1] != nil {
		t.Error("integer key retained an object slot")
	}
}

func TestStringKeyRetentionOverwriteKeepsFirst(t *testing.T) {
	// The official node's key pointer is never replaced by a value
	// overwrite (luaH_finishset updates the value only) — the retained
	// object must stay the FIRST key value's object even when a later
	// store passes a distinct Object with equal content.
	tbl := New()
	k1 := value.Str("k1")
	k1b := value.Str("k1") // distinct Object, equal content (no interning)
	if k1.Object() == k1b.Object() {
		t.Fatal("value.Str must not share objects between calls")
	}
	if err := tbl.Set(k1, value.Int(1)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := tbl.Set(k1b, value.Int(2)); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if tbl.hkeysObj[0] != k1.Object() {
		t.Error("overwrite replaced the retained key object (node-key retention violated)")
	}
	if got := tbl.hvals[0]; got.Int() != 2 {
		t.Errorf("overwrite value = %v, want 2", got)
	}
}

func TestStringKeyRetentionRehash(t *testing.T) {
	tbl := New()
	for i, k := range []string{"a", "b", "c"} {
		if err := tbl.Set(value.Str(k), value.Int(int64(i))); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	// A dead entry keeps its key node AND its retained object slot
	// (marking paths skip dead entries; the rehash purges both together).
	if err := tbl.Set(value.Str("a"), value.Nil()); err != nil {
		t.Fatalf("nil set: %v", err)
	}
	if tbl.hkeysObj[0] == nil {
		t.Error("dead entry lost its retained object slot early")
	}
	// Exact-size array growth runs the growFor rehash: dead entries purge,
	// survivors rebuild — the parallel slice must stay aligned.
	if err := tbl.SetList(4, value.Int(1), value.Int(2), value.Int(3), value.Int(4)); err != nil {
		t.Fatalf("setlist: %v", err)
	}
	if len(tbl.hkeysObj) != len(tbl.hkeys) {
		t.Fatalf("parallel slice length after rehash = %d, want %d", len(tbl.hkeysObj), len(tbl.hkeys))
	}
	found := 0
	for i, k := range tbl.hkeys {
		if k.t != keyStr {
			continue
		}
		found++
		if tbl.hkeysObj[i] == nil {
			t.Errorf("surviving string key %q lost its retained object", k.s)
		}
	}
	if found != 2 {
		t.Errorf("string keys after rehash = %d, want 2 (b/c; dead a purged)", found)
	}
}

func TestForEachGCStringKeyYieldGate(t *testing.T) {
	tbl := New()
	g := gc.NewGroup()
	tbl.Join(g)
	k := value.Str("sk")
	if err := tbl.Set(k, value.Int(1)); err != nil {
		t.Fatalf("set: %v", err)
	}
	// Unlinked (bare-Str constant caliber): the yield gate keeps it
	// invisible to Lua-level collection — TD-005(2)/(3).
	var gotUnlinked *value.Object
	tbl.ForEachGC(nil, func(ko *value.Object, v value.Value) { gotUnlinked = ko })
	if gotUnlinked != nil {
		t.Error("unlinked string key yielded (IsLinked gate violated)")
	}
	// Linked: yielded — the retained object IS the key object.
	g.Link(&k.Object().GC, 64, k.Object())
	var gotLinked *value.Object
	tbl.ForEachGC(nil, func(ko *value.Object, v value.Value) { gotLinked = ko })
	if gotLinked != k.Object() {
		t.Errorf("linked string key yield = %v, want the retained object", gotLinked)
	}
}
