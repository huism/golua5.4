package runtime

// GC-009 — string-key liveness: weak and strong tables must keep a string
// key's OBJECT alive exactly like the official. The official node holds the
// TString itself (keyfromnode -> gckeyN), and iscleared's string arm
// (lgc.c:186-193: "Strings behave as 'values', so are never removed too")
// MARKS it (markobject) on every path that reads a key: traversestrongtable
// (markkey), traverseweakvalue (markkey), traverseephemeron (iscleared), and
// clearbykeys (iscleared). Pre-fix golua54 stored string keys by content
// only (TD-005(3)): the entry was never CLEARED (w06 pinned that half), but
// the key's object went unmarked and the sweep reclaimed it — collectgarbage
// ("count") dropped under the official suite's gc.lua:466-487 battery and
// gc.lua:473's `count > m + 2^13` window failed.
//
// The fix retains the key value's birth object in a slice parallel to the
// hash part (table.hkeysObj) and marks it through the iscleared string arm
// at every key-reading path, gated on IsLinked (an unlinked bare-Str
// constant stays invisible to Lua-level collection — the registered
// TD-005(2)/(3) caliber, no ledger movement).
//
// These tests observe the object color DIRECTLY (the gc005 discipline):
// a swept object is unlinked by the sweep (w01's assertion shape), a marked
// survivor stays linked across cycles.

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// gc009LinkedKey builds a charged+linked string key through L.NewString —
// the GC-008 creation caliber, the mirror of the official's
// luaS_newlstr -> createstrobj -> luaC_newobj (charged, allgc-linked at
// birth). string.rep/fmt/capture production in the suite battery flows
// through exactly this path.
func gc009LinkedKey(t *testing.T, L *State, content string) value.Value {
	t.Helper()
	return L.NewString(content)
}

// TestWeakStringKeyObjectSurvivesCycle pins the GC-009 fix across the three
// weak shapes and the strong table: after a full collection the linked
// string key object is still linked (marked every cycle, never swept), and
// the entry is alive.
func TestWeakStringKeyObjectSurvivesCycle(t *testing.T) {
	cases := []struct{ name, mode string }{
		{"allweak-kv", "kv"},
		{"weakvalue-v", "v"},
		{"ephemeron-k", "k"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := NewState()
			tw := gc005WeakTable(t, L, value.Str(c.mode))
			k := gc009LinkedKey(t, L, strings.Repeat("k", 64))
			gc005Store(t, tw, k, value.Int(25))
			L.Collect()
			if got := tw.Get(k); got.IsNil() {
				t.Error("string-key entry cleared (strings are never weak)")
			}
			if !k.Object().GC.IsLinked() {
				t.Error("string key object swept (iscleared's string arm must mark it every cycle)")
			}
		})
	}
	t.Run("strong-table", func(t *testing.T) {
		L := NewState()
		tbl := table.New()
		L.JoinTable(tbl)
		if err := L.Push(tbl.Wrap()); err != nil { // root the strong table
			t.Fatalf("root strong table: %v", err)
		}
		k := gc009LinkedKey(t, L, strings.Repeat("k", 64))
		gc005Store(t, tbl, k, value.Int(25))
		L.Collect()
		if !k.Object().GC.IsLinked() {
			t.Error("string key object swept in strong table (traversestrongtable markkey)")
		}
		if got := tbl.Get(k); got.IsNil() {
			t.Error("strong-table string-key entry cleared")
		}
	})
}

// TestWeakStringKeyDiesWithClearedEntry pins the official "bbb" half of the
// gc.lua:466-487 battery: in an all-weak table the entry whose VALUE is
// white is cleared first (clearbyvalues, lgc.c:748-766), the released key is
// no longer marked, and the sweep reclaims the key string in the SAME cycle.
// Node retention must not over-retain the key object.
func TestWeakStringKeyDiesWithClearedEntry(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("kv"))
	k := gc009LinkedKey(t, L, strings.Repeat("k", 64))
	_, vv := gc005Ref(t, L, false) // white value: only the weak slot holds it
	gc005Store(t, tw, k, vv)
	L.Collect()
	if got := tw.Get(k); !got.IsNil() {
		t.Errorf("entry not cleared: t[key] = %v", got.TypeName())
	}
	if k.Object().GC.IsLinked() {
		t.Error("key object of a cleared entry still linked (the sweep must reclaim it)")
	}
}

// TestWeakStringKeyMultiCycle is the w17 stability shape for string keys:
// repeated cycles re-mark the key (iscleared's string arm runs every cycle;
// the white flip must not strand it).
func TestWeakStringKeyMultiCycle(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("kv"))
	k := gc009LinkedKey(t, L, "multicycle-key")
	gc005Store(t, tw, k, value.Int(7))
	for i := 1; i <= 3; i++ {
		L.Collect()
		if !k.Object().GC.IsLinked() {
			t.Fatalf("cycle %d: string key swept", i)
		}
		if got := tw.Get(k); got.IsNil() {
			t.Fatalf("cycle %d: entry cleared", i)
		}
	}
}

// TestWeakStringKeyRehashAlignment: the retained key objects ride a slice
// parallel to the hash part — growFor's rehash (forced here through
// SetList's exact-size growth) must keep them aligned; a misalignment would
// strand or mis-mark key objects.
func TestWeakStringKeyRehashAlignment(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("kv"))
	keys := make([]value.Value, 8)
	for i := range keys {
		keys[i] = gc009LinkedKey(t, L, "key-"+"abcdefgh"[:i+1])
		gc005Store(t, tw, keys[i], value.Int(1))
	}
	if err := tw.SetList(4, value.Int(1), value.Int(2), value.Int(3), value.Int(4)); err != nil {
		t.Fatalf("setlist growth: %v", err) // growFor(4) rehashes the hash part
	}
	L.Collect()
	for i, k := range keys {
		if !k.Object().GC.IsLinked() {
			t.Errorf("key %d swept after rehash (hkeysObj misaligned?)", i)
		}
		if got := tw.Get(k); got.IsNil() {
			t.Errorf("key %d entry cleared after rehash", i)
		}
	}
}

// TestStringKeyConstantUntracked pins the registered deviation caliber
// (TD-005(2)/(3)): a bare value.Str constant key (no creation charge — the
// official's intern-hit analogue) stays invisible to Lua-level collection:
// no ledger movement across cycles, entry alive.
func TestStringKeyConstantUntracked(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("kv"))
	// Warmup cycle first: the lazy net charges first-sight objects (the
	// metatable's "__mode"/mode strings ride traversetable's metatable
	// mark) — the probe (2026-12-19) shows the ledger stable from cycle #2
	// on, and the constant key's store + cycle move nothing.
	L.Collect()
	k := value.Str("constant-key")
	base := L.GCGroup().Ledger.Total()
	gc005Store(t, tw, k, value.Int(1))
	L.Collect()
	if got := tw.Get(k); got.IsNil() {
		t.Error("constant string-key entry cleared")
	}
	if got := L.GCGroup().Ledger.Total(); got != base {
		t.Errorf("Total moved %d -> %d (constant keys stay uncharged/untracked)", base, got)
	}
}

// TestWeakLinkedStringValueSurvives: a charged (linked) string VALUE in a
// weak-value table is never cleared (iscleared's string arm marks it) —
// the GC-008 creation caliber must not change the strings-are-never-weak
// rule for values.
func TestWeakLinkedStringValueSurvives(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, kv := gc005Ref(t, L, true) // rooted key
	sv := gc009LinkedKey(t, L, "weak-value")
	gc005Store(t, tw, kv, sv)
	L.Collect()
	got := tw.Get(kv)
	if got.IsNil() || got.Str() != "weak-value" {
		t.Errorf("linked string value cleared/altered: %v", got.TypeName())
	}
	if !sv.Object().GC.IsLinked() {
		t.Error("linked string value object swept (strings are never weak)")
	}
}
