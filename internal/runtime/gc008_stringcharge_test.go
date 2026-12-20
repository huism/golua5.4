package runtime

// GC-008 unit pins — the string creation-charge caliber (the CONF-001
// official-suite finding): NewString charges the ledger and eagerly
// chains the object, mirroring the official createstrobj -> luaC_newobj
// path (lgc.c:143-152 -> lmem.c:212: `g->GCdebt += sizelstring(l)`) with
// luaC_newobjdt's eager allgc insert (lgc.c:258-268). The lazy net's
// markObject string arm must NOT double-charge (the IsLinked guard).

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// TestNewStringChargesAndLinks pins the creation side: value correctness,
// the exact charge (SizeObjectBase + len — sizeOfObject's Go-side estimate
// caliber, TD-005(7)), and the eager chain.
func TestNewStringChargesAndLinks(t *testing.T) {
	L := NewState()
	debt0 := L.GCGroup().Ledger.GCDebt
	v := L.NewString("abc")
	if v.Kind() != value.KindString {
		t.Fatalf("kind = %v, want string", v.Kind())
	}
	if v.Str() != "abc" {
		t.Fatalf("content = %q, want %q", v.Str(), "abc")
	}
	if want := debt0 + int64(gc.SizeObjectBase+3); L.GCGroup().Ledger.GCDebt != want {
		t.Errorf("GCDebt = %d, want %d (SizeObjectBase + len)", L.GCGroup().Ledger.GCDebt, want)
	}
	o := v.Object()
	if o == nil {
		t.Fatal("string value carries no object")
	}
	if !o.GC.IsLinked() {
		t.Error("string object not eagerly chained (official luaC_newobjdt caliber)")
	}
}

// TestNewStringSweptWhenDead pins the release side: an unreferenced
// creation-charged string is swept like any other allgc member — the
// ledger returns to baseline exactly (official freeobj string arm,
// lgc.c:805-810: luaM_freemem(sizelstring) => debt -= size; the g02
// exact-reclamation discipline).
func TestNewStringSweptWhenDead(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total()
	L.NewString("dead-string-content-long-enough-to-be-visible")
	if got := L.GCGroup().Ledger.Total(); got <= base {
		t.Fatalf("ledger did not grow on string creation: base=%d after=%d", base, got)
	}
	L.Collect()
	if got := L.GCGroup().Ledger.Total(); got != base {
		t.Errorf("Total after collect = %d, want %d (exact reclamation golden)", got, base)
	}
}

// TestNewStringSurvivesWhenReachable pins the mark side: a string rooted
// on the stack survives the cycle — charged once at creation, never
// released (official reallymarkobject string arm: set2black, "nothing to
// visit", lgc.c:299-303), and the lazy net must not double-charge it.
func TestNewStringSurvivesWhenReachable(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total()
	v := L.NewString("reachable-content")
	if err := L.Push(v); err != nil {
		t.Fatalf("push: %v", err)
	}
	afterCreation := L.GCGroup().Ledger.Total()
	if afterCreation <= base {
		t.Fatalf("ledger did not grow on string creation: base=%d after=%d", base, afterCreation)
	}
	L.Collect()
	if got := L.GCGroup().Ledger.Total(); got != afterCreation {
		t.Errorf("Total after collect = %d, want %d (rooted string must survive unreleased)", got, afterCreation)
	}
	if !v.Object().GC.IsLinked() {
		t.Error("surviving string object unlinked after collect")
	}
}

// TestNewStringNoDoubleCharge pins the dedup: the lazy-net markObject
// string arm (the IsLinked guard at the Link call) must not re-charge an
// already-chained creation-charged string — a full cycle over a rooted
// string keeps the ledger exactly at the creation-charged total.
func TestNewStringNoDoubleCharge(t *testing.T) {
	L := NewState()
	base := L.GCGroup().Ledger.Total()
	v := L.NewString("dedup-check")
	if err := L.Push(v); err != nil {
		t.Fatalf("push: %v", err)
	}
	charged := L.GCGroup().Ledger.GCDebt
	if charged <= base {
		t.Fatalf("ledger did not grow on string creation: base=%d charged=%d", base, charged)
	}
	// markObject via the weak-clearing string arm (iscleared marks the
	// string): the object is already chained — the arm must skip Link.
	if cleared := L.isCleared(v); cleared {
		t.Error("creation-charged string reported cleared (strings are never weak)")
	}
	if got := L.GCGroup().Ledger.GCDebt; got != charged {
		t.Errorf("GCDebt after mark = %d, want %d (lazy net must not double-charge)", got, charged)
	}
}
