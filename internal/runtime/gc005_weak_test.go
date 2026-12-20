package runtime

import (
	"strings"
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-005 engine tests: the official weak-table / ephemeron behaviors pinned by
// the 2026-12-15 probe battery (/tmp/gc005, official 5.4.9, GOLDENS.txt) are
// mirrored here at the Go level. The Lua-level probes observe clearing through
// pairs/next (Phase 8); these tests inspect the table structure and object
// colors DIRECTLY, which is the only way to observe weak-KEY clearing before
// the base library lands (a dead key cannot index the table from Lua).
//
// Probe map (goldens in /tmp/gc005/GOLDENS.txt):
//
//	w01 weak-value dead value cleared + idempotence + strong key survives
//	w02 weak-key dead key cleared, rooted value survives
//	w03 all-weak (kv): rooted pair survives, dead pair cleared
//	w04 ephemeron: live key keeps its value alive via the table
//	w05 20-link ephemeron chain converges (fixpoint loop)
//	w06 strings are values/keys — never cleared
//	w07 int/float/bool values are non-collectable — never cleared
//	w08 invalid __mode (number / no-kv / empty mt / no mt) -> strong
//	w09 generational mode weak clearing (covered by TestWeakGenerationalMode)
//	w10 short-string caliber: 40 chars weak, 41 strong
//	w11 strchr semantics: 'k'/'v' at ANY position ("kx"/"vk"/"xkv")
//	w12 the metatable itself survives (marked by traversetable)
//	w13 partial clearing: rooted value survives, dead value cleared
//	w14 weak-value array part: dead array value cleared
//	w15 official mixed geometry (lim=15)
//	w16 ephemeron + string value: string value never cleared
//	w17 multi-cycle stability: a rooted weak table survives repeated cycles
//
// Color lifecycle (the key correctness insight): Link births objects WHITE
// (SetWhite(h, CurWhite)); a gray weak table survives sweep (gray != otherwhite)
// and is recolored to the current white, so the NEXT cycle's root marking
// re-grays it — multi-cycle stability needs no extra code (w17).

// --- test helpers -------------------------------------------------------------------

// gc005WeakTable builds a table carrying metatable {__mode: mode}, joins it to
// L's group, and roots it on the stack (so it is traversed). The metatable is
// fresh per call. mode is the RAW __mode value (string, number, ...).
func gc005WeakTable(t *testing.T, L *State, mode value.Value) *table.Table {
	t.Helper()
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__mode"), mode); err != nil {
		t.Fatalf("set __mode: %v", err)
	}
	tw := table.New()
	L.JoinTable(tw)
	tw.SetMetatable(mt)
	tv := tw.Wrap()
	if err := L.Push(tv); err != nil { // root the weak table
		t.Fatalf("root weak table: %v", err)
	}
	return tw
}

// gc005Ref builds a table joined to L's group and wrapped (chained, born
// white). root=true also pushes it on the stack (Lua-reachable); root=false
// leaves it reachable only through whatever stores it.
func gc005Ref(t *testing.T, L *State, root bool) (*table.Table, value.Value) {
	t.Helper()
	c := table.New()
	L.JoinTable(c)
	cv := c.Wrap()
	if root {
		if err := L.Push(cv); err != nil {
			t.Fatalf("root child: %v", err)
		}
	}
	return c, cv
}

// gc005Store stores key->val in tw, failing loudly on a bad key.
func gc005Store(t *testing.T, tw *table.Table, k, v value.Value) {
	t.Helper()
	if err := tw.Set(k, v); err != nil {
		t.Fatalf("table store: %v", err)
	}
}

// --- w01/w13/w14: weak VALUE clears dead values, keeps strong keys ------------------

func TestWeakValueClearsDeadValue(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	// Strong key: rooted. Weak value: NOT rooted (only the weak slot holds it).
	_, kv := gc005Ref(t, L, true)  // key rooted -> survives (strong)
	_, vv := gc005Ref(t, L, false) // value dead -> cleared

	gc005Store(t, tw, kv, vv)
	L.Collect()

	if got := tw.Get(kv); !got.IsNil() {
		t.Errorf("weak-value entry not cleared: t[k] = %v, want nil", got.TypeName())
	}
	// The value object was collected (unlinked by sweep); the key survived.
	if vv.Object().GC.IsLinked() {
		t.Error("dead weak value object still linked (should be swept)")
	}
	if !kv.Object().GC.IsLinked() {
		t.Error("strong key object unlinked (markkey must keep it alive)")
	}
	// w01 idempotence: a second collection changes nothing.
	L.Collect()
	if got := tw.Get(kv); !got.IsNil() {
		t.Errorf("after 2nd collect: t[k] = %v, want nil (idempotent)", got.TypeName())
	}
}

func TestWeakValueRootedValueSurvives(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, kv := gc005Ref(t, L, true) // key rooted
	_, vv := gc005Ref(t, L, true) // value ALSO rooted -> survives

	gc005Store(t, tw, kv, vv)
	L.Collect()

	got := tw.Get(kv)
	if got.IsNil() {
		t.Fatal("rooted weak value was cleared (should survive)")
	}
	if got.Object() != vv.Object() {
		t.Error("rooted weak value identity mismatch")
	}
}

func TestWeakValuePartialClearing(t *testing.T) {
	// w13: mixed geometry — one rooted value (survives), one dead (cleared).
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, k1 := gc005Ref(t, L, true)
	_, v1 := gc005Ref(t, L, true) // rooted -> survives
	_, k2 := gc005Ref(t, L, true)
	_, v2 := gc005Ref(t, L, false) // dead -> cleared

	gc005Store(t, tw, k1, v1)
	gc005Store(t, tw, k2, v2)
	L.Collect()

	if got := tw.Get(k1); got.IsNil() || got.Object() != v1.Object() {
		t.Errorf("rooted value entry lost: %v", got.TypeName())
	}
	if got := tw.Get(k2); !got.IsNil() {
		t.Errorf("dead value entry not cleared: %v", got.TypeName())
	}
}

func TestWeakValueArrayPart(t *testing.T) {
	// w14: integer keys land in the ARRAY part; traverseweakvalue never marks
	// them ("not worth traversing"), but ClearValues still clears white ones.
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, va := gc005Ref(t, L, true)  // array value rooted -> survives
	_, vb := gc005Ref(t, L, false) // array value dead -> cleared

	gc005Store(t, tw, value.Int(1), va)
	gc005Store(t, tw, value.Int(2), vb)
	if tw.ArrayLen() < 2 {
		t.Fatalf("expected array part (len=%d), want >=2", tw.ArrayLen())
	}
	L.Collect()

	if got := tw.Get(value.Int(1)); got.IsNil() || got.Object() != va.Object() {
		t.Errorf("rooted array value lost: %v", got.TypeName())
	}
	if got := tw.Get(value.Int(2)); !got.IsNil() {
		t.Errorf("dead array value not cleared: %v", got.TypeName())
	}
}

// --- w02/w16: weak KEY clears dead keys (Go-level inspection) -----------------------

func TestWeakKeyClearsDeadKey(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("k"))
	// The key is NOT rooted (only the weak slot holds it) -> dead -> cleared.
	// The Go reference kv keeps the object physically alive for inspection.
	_, kv := gc005Ref(t, L, false)
	_, vv := gc005Ref(t, L, false) // value: strong while key lives, but key dies

	gc005Store(t, tw, kv, vv)
	L.Collect()

	if got := tw.Get(kv); !got.IsNil() {
		t.Errorf("weak-key entry not cleared: t[k] = %v, want nil", got.TypeName())
	}
	// Next must report no live entries (dead entries are skipped).
	if _, _, more, err := tw.Next(value.Nil()); err != nil || more {
		t.Errorf("Next after key-clear: more=%v err=%v, want no live entries", more, err)
	}
	// The dead key object was swept.
	if kv.Object().GC.IsLinked() {
		t.Error("dead weak-key object still linked (should be swept)")
	}
}

func TestWeakKeyStringKeySurvives(t *testing.T) {
	// w16: a string KEY is content-stored and never collectable -> the entry
	// survives even though the table is weak-key.
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("k"))
	_, vv := gc005Ref(t, L, false) // value dead...
	gc005Store(t, tw, value.Str("skey"), vv)
	L.Collect()

	// The string key is never cleared, so the entry survives; the VALUE is
	// strong-while-key-lives, but the value itself is dead (not rooted) and the
	// key is a string (marked, survives) — so the value is kept (strong value).
	got := tw.Get(value.Str("skey"))
	if got.IsNil() {
		t.Error("string-key entry cleared (string keys are never collectable)")
	}
}

// --- w04: ephemeron guarantee — live key keeps its value alive ----------------------

func TestWeakKeyEphemeronValueSurvives(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("k"))
	_, kv := gc005Ref(t, L, true)  // key ROOTED -> alive
	_, vv := gc005Ref(t, L, false) // value only via the table (no root)

	gc005Store(t, tw, kv, vv)
	L.Collect()

	got := tw.Get(kv)
	if got.IsNil() {
		t.Fatal("ephemeron value cleared despite live key (should survive)")
	}
	if got.Object() != vv.Object() {
		t.Error("ephemeron value identity mismatch")
	}
	if !vv.Object().GC.IsLinked() {
		t.Error("ephemeron value object unlinked (should survive via live key)")
	}
}

// --- w03: all-weak (kv) — entry survives only if BOTH sides live ---------------------

func TestWeakKeyAllWeak(t *testing.T) {
	t.Run("both-rooted-survives", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str("kv"))
		_, kv := gc005Ref(t, L, true) // key rooted
		_, vv := gc005Ref(t, L, true) // value rooted
		gc005Store(t, tw, kv, vv)
		L.Collect()
		got := tw.Get(kv)
		if got.IsNil() || got.Object() != vv.Object() {
			t.Errorf("all-weak both-rooted entry lost: %v", got.TypeName())
		}
	})
	t.Run("dead-value-clears", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str("kv"))
		_, kv := gc005Ref(t, L, true)  // key rooted
		_, vv := gc005Ref(t, L, false) // value dead -> clearbyvalues clears it
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); !got.IsNil() {
			t.Errorf("all-weak dead-value entry not cleared: %v", got.TypeName())
		}
	})
	t.Run("dead-key-clears", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str("kv"))
		_, kv := gc005Ref(t, L, false) // key dead -> clearbykeys clears it
		_, vv := gc005Ref(t, L, true)  // value rooted
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); !got.IsNil() {
			t.Errorf("all-weak dead-key entry not cleared: %v", got.TypeName())
		}
	})
}

// --- w05: ephemeron chain convergence (fixpoint loop) -------------------------------

func TestEphemeronChainConvergence(t *testing.T) {
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("k")) // chain table 'a', weak-key

	const N = 3
	nodes := make([]*table.Table, N)
	for i := range N {
		nodes[i], _ = gc005Ref(t, L, false) // nodes NOT rooted (only via chain)
		inner, _ := gc005Ref(t, L, false)   // {prev}
		if i > 0 {
			gc005Store(t, inner, value.Int(1), nodes[i-1].Wrap())
		}
		val, _ := gc005Ref(t, L, false) // {k = inner}
		gc005Store(t, val, value.Str("k"), inner.Wrap())
		gc005Store(t, tw, nodes[i].Wrap(), val.Wrap()) // a[node[i]] = val
	}
	// Root only the head node[N-1]; the rest are reachable only via the chain.
	head := nodes[N-1].Wrap()
	if err := L.Push(head); err != nil {
		t.Fatalf("root head: %v", err)
	}

	L.Collect()

	// Walk head -> a[head].k[1] -> ... must traverse all N links.
	n := head
	count := 0
	for !n.IsNil() && count <= N+2 {
		valV := tw.Get(n)
		valT, ok := table.AsTable(valV)
		if !ok {
			break // chain broken (a value was cleared)
		}
		innerV := valT.Get(value.Str("k"))
		innerT, ok := table.AsTable(innerV)
		if !ok {
			break
		}
		n = innerT.Get(value.Int(1))
		count++
	}
	if count != N {
		t.Errorf("chain convergence: walked %d links, want %d (all ephemeron values must survive)", count, N)
	}
}

// --- w06/w07: strings and non-collectables are never cleared ------------------------

func TestWeakStringsNeverCleared(t *testing.T) {
	t.Run("weak-value-string-value", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str("v"))
		_, kv := gc005Ref(t, L, true)
		gc005Store(t, tw, kv, value.Str("hello")) // string value
		L.Collect()
		got := tw.Get(kv)
		if got.IsNil() || got.Str() != "hello" {
			t.Errorf("string value cleared/altered: %v (strings are never weak)", got.TypeName())
		}
	})
	t.Run("weak-key-string-key", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str("k"))
		_, vv := gc005Ref(t, L, false)
		gc005Store(t, tw, value.Str("skey"), vv) // string key
		L.Collect()
		if got := tw.Get(value.Str("skey")); got.IsNil() {
			t.Error("string-key entry cleared (string keys are never collectable)")
		}
	})
}

func TestWeakNonCollectableValuesSurvive(t *testing.T) {
	// w07: int/float/bool values have no object -> Object()==nil -> never cleared.
	cases := []struct {
		name string
		v    value.Value
	}{
		{"int", value.Int(42)},
		{"float", value.Float(3.5)},
		{"bool-true", value.Bool(true)},
		{"bool-false", value.Bool(false)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := NewState()
			tw := gc005WeakTable(t, L, value.Str("v"))
			_, kv := gc005Ref(t, L, true)
			gc005Store(t, tw, kv, c.v)
			L.Collect()
			got := tw.Get(kv)
			if got.IsNil() {
				t.Errorf("%s value cleared (non-collectable, should survive)", c.name)
			}
		})
	}
}

// --- w08: invalid __mode -> strong table --------------------------------------------

func TestWeakModeInvalidStrong(t *testing.T) {
	cases := []struct {
		name string
		mode value.Value
	}{
		{"number", value.Int(42)},
		{"no-kv-string", value.Str("xyz")},
		{"empty-string", value.Str("")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			L := NewState()
			tw := gc005WeakTable(t, L, c.mode)
			_, kv := gc005Ref(t, L, true)
			_, vv := gc005Ref(t, L, false) // dead, but table is STRONG -> survives
			gc005Store(t, tw, kv, vv)
			L.Collect()
			got := tw.Get(kv)
			if got.IsNil() {
				t.Errorf("%s __mode: value cleared, but table should be STRONG", c.name)
			}
		})
	}
	t.Run("no-metatable", func(t *testing.T) {
		L := NewState()
		tw := table.New()
		L.JoinTable(tw)
		tv := tw.Wrap()
		if err := L.Push(tv); err != nil {
			t.Fatalf("root: %v", err)
		}
		_, kv := gc005Ref(t, L, true)
		_, vv := gc005Ref(t, L, false)
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); got.IsNil() {
			t.Error("no-metatable: value cleared, but table should be STRONG")
		}
	})
	t.Run("empty-metatable", func(t *testing.T) {
		L := NewState()
		mt := table.New() // no __mode field
		L.JoinTable(mt)
		tw := table.New()
		L.JoinTable(tw)
		tw.SetMetatable(mt)
		tv := tw.Wrap()
		if err := L.Push(tv); err != nil {
			t.Fatalf("root: %v", err)
		}
		_, kv := gc005Ref(t, L, true)
		_, vv := gc005Ref(t, L, false)
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); got.IsNil() {
			t.Error("empty-metatable: value cleared, but table should be STRONG")
		}
	})
}

// --- w10: short-string caliber (LUAI_MAXSHORTLEN = 40) ------------------------------

func TestWeakModeShortStringBoundary(t *testing.T) {
	// A __mode of exactly shortModeLen (40) chars is still a "short" string ->
	// weak. One char longer (41) is a long string -> ttisshrstring fails -> strong.
	mode40 := strings.Repeat("v", shortModeLen)   // 40 'v's -> weak-value
	mode41 := strings.Repeat("v", shortModeLen+1) // 41 'v's -> strong

	t.Run("40-weak", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str(mode40))
		wk, wv, ok := L.weakMode(tw)
		if !ok || !wv || wk {
			t.Errorf("40-char mode: weakkey=%v weakvalue=%v ok=%v, want weak-value", wk, wv, ok)
		}
		_, kv := gc005Ref(t, L, true)
		_, vv := gc005Ref(t, L, false)
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); !got.IsNil() {
			t.Error("40-char mode: value not cleared (should be weak)")
		}
	})
	t.Run("41-strong", func(t *testing.T) {
		L := NewState()
		tw := gc005WeakTable(t, L, value.Str(mode41))
		if _, _, ok := L.weakMode(tw); ok {
			t.Error("41-char mode: reported weak, want strong (long string)")
		}
		_, kv := gc005Ref(t, L, true)
		_, vv := gc005Ref(t, L, false)
		gc005Store(t, tw, kv, vv)
		L.Collect()
		if got := tw.Get(kv); got.IsNil() {
			t.Error("41-char mode: value cleared, want strong (survives)")
		}
	})
}

// --- w11: strchr semantics — 'k'/'v' at ANY position --------------------------------

func TestWeakModeStrchrSemantics(t *testing.T) {
	cases := []struct {
		mode      string
		wantKey   bool
		wantValue bool
		wantOK    bool
	}{
		{"kx", true, false, true}, // 'k' then junk -> weak-key only
		{"vx", false, true, true}, // 'v' then junk -> weak-value only
		{"vk", true, true, true},  // both -> all-weak
		{"xkv", true, true, true}, // junk first, both later -> all-weak
		{"xk", true, false, true}, // 'k' only
		{"kv", true, true, true},  // canonical all-weak
		{"v", false, true, true},  // weak-value
		{"k", true, false, true},  // weak-key
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			L := NewState()
			tw := gc005WeakTable(t, L, value.Str(c.mode))
			wk, wv, ok := L.weakMode(tw)
			if wk != c.wantKey || wv != c.wantValue || ok != c.wantOK {
				t.Errorf("mode %q: got (k=%v v=%v ok=%v), want (k=%v v=%v ok=%v)",
					c.mode, wk, wv, ok, c.wantKey, c.wantValue, c.wantOK)
			}
		})
	}
}

// --- w12: the metatable survives (marked by traversetable) --------------------------

func TestWeakMetatableSurvives(t *testing.T) {
	L := NewState()
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__mode"), value.Str("v")); err != nil {
		t.Fatalf("set __mode: %v", err)
	}
	tw := table.New()
	L.JoinTable(tw)
	tw.SetMetatable(mt)
	tv := tw.Wrap()
	if err := L.Push(tv); err != nil {
		t.Fatalf("root: %v", err)
	}
	_, kv := gc005Ref(t, L, true)
	_, vv := gc005Ref(t, L, false)
	gc005Store(t, tw, kv, vv)

	L.Collect()

	// The metatable is still attached and its object survived (marked).
	if tw.Metatable() == nil {
		t.Fatal("metatable detached after collect")
	}
	mtv := mt.Wrap()
	if !mtv.Object().GC.IsLinked() {
		t.Error("metatable object unlinked (traversetable must mark it)")
	}
	// The __mode field is still readable (weak dispatch still works next cycle).
	if mode := tw.Metatable().Get(value.Str("__mode")); mode.Kind() != value.KindString {
		t.Errorf("__mode lost: %v", mode.TypeName())
	}
}

// --- w17: multi-cycle stability -----------------------------------------------------

func TestWeakMultiCycleStability(t *testing.T) {
	// A rooted weak-value table with a rooted key and a LIVE value must survive
	// repeated collections. The gray weak table is recolored to white by each
	// sweep, so the next cycle's root marking re-grays it (no stranded-gray bug).
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, kv := gc005Ref(t, L, true) // key rooted
	_, vv := gc005Ref(t, L, true) // value rooted (LIVE)

	gc005Store(t, tw, kv, vv)
	for cycle := 1; cycle <= 3; cycle++ {
		L.Collect()
		got := tw.Get(kv)
		if got.IsNil() || got.Object() != vv.Object() {
			t.Fatalf("cycle %d: live weak-value entry lost: %v", cycle, got.TypeName())
		}
		if !tw.Wrap().Object().GC.IsLinked() {
			t.Fatalf("cycle %d: weak table unlinked", cycle)
		}
	}
}

// --- w09: generational mode weak clearing -------------------------------------------

func TestWeakGenerationalMode(t *testing.T) {
	// Switch to generational mode, then verify weak-value clearing still works
	// (the minor/major cycles both run the atomic phase's weak wiring).
	L := NewState()
	L.changeMode(gc.KGCGen)
	if L.gc.GcKind != gc.KGCGen {
		t.Fatalf("mode switch: got %v, want generational", L.gc.GcKind)
	}
	tw := gc005WeakTable(t, L, value.Str("v"))
	_, kv := gc005Ref(t, L, true)
	_, vv := gc005Ref(t, L, false) // dead value
	gc005Store(t, tw, kv, vv)

	L.Collect() // fullGen in generational mode
	if got := tw.Get(kv); !got.IsNil() {
		t.Errorf("generational weak-value entry not cleared: %v", got.TypeName())
	}
	// Switch back to incremental; clearing still works.
	L.changeMode(gc.KGCInc)
	_, kv2 := gc005Ref(t, L, true)
	_, vv2 := gc005Ref(t, L, false)
	gc005Store(t, tw, kv2, vv2)
	L.Collect()
	if got := tw.Get(kv2); !got.IsNil() {
		t.Errorf("incremental weak-value entry not cleared after mode switch: %v", got.TypeName())
	}
}

// --- unit tests for the internal weak-table helpers ---------------------------------

func TestWeakModeDispatch(t *testing.T) {
	L := NewState()
	// No metatable -> strong.
	tNoMT := table.New()
	L.JoinTable(tNoMT)
	if _, _, ok := L.weakMode(tNoMT); ok {
		t.Error("no-metatable table reported weak")
	}
	// Non-string __mode -> strong.
	mt := table.New()
	L.JoinTable(mt)
	mt.Set(value.Str("__mode"), value.Int(1))
	tNonStr := table.New()
	L.JoinTable(tNonStr)
	tNonStr.SetMetatable(mt)
	if _, _, ok := L.weakMode(tNonStr); ok {
		t.Error("non-string __mode reported weak")
	}
}

func TestRegisterTableStoreGating(t *testing.T) {
	// Host-owned table (gc == nil): RegisterTableStore is a no-op (Go GC
	// territory) — an unchained child stays unchained.
	L := NewState()
	host := table.New()   // NOT joined -> host-owned
	orphan := table.New() // NOT joined -> Wrap will NOT chain its object
	ov := orphan.Wrap()
	if ov.Object().GC.IsLinked() {
		t.Fatal("precondition: orphan should be unlinked (unjoined Wrap)")
	}
	L.RegisterTableStore(host, value.Nil(), ov) // nil key skipped; host.gc == nil
	if ov.Object().GC.IsLinked() {
		t.Error("host-owned table store chained the child (should be a no-op)")
	}

	// Grouped table: an unchained reference child gets chained.
	L2 := NewState()
	grouped := table.New()
	L2.JoinTable(grouped)
	orphan2 := table.New() // NOT joined
	ov2 := orphan2.Wrap()  // unchained
	if ov2.Object().GC.IsLinked() {
		t.Fatal("precondition: orphan2 should be unlinked")
	}
	L2.RegisterTableStore(grouped, value.Nil(), ov2)
	if !ov2.Object().GC.IsLinked() {
		t.Error("grouped table store did not chain the child")
	}

	// Strings are never chained here (iscleared's markObject arm nets them).
	L3 := NewState()
	grouped3 := table.New()
	L3.JoinTable(grouped3)
	sv := value.Str("s") // string value, no table object chain concern
	L3.RegisterTableStore(grouped3, value.Nil(), sv)
	// (no assertion on sv's chain state — strings ride the lazy net)
}

func TestObjBarrierNilNoop(t *testing.T) {
	L := NewState()
	tbl, tv := gc005Ref(t, L, false)
	_ = tbl
	// A nil metatable (removal) must be a no-op (barrierForward's nil gate).
	L.ObjBarrier(tv, value.Nil())
	// A non-table object is also a no-op.
	L.ObjBarrier(value.Int(7), value.Nil())
	// Sanity: a real barrier on a white parent grays the child (no panic).
	mt := table.New()
	L.JoinTable(mt)
	mtv := mt.Wrap()
	L.ObjBarrier(tv, mtv) // should not panic
}

func TestIsClearedValIsWhite(t *testing.T) {
	L := NewState()
	// Non-collectable: never cleared, never white.
	if L.isCleared(value.Int(1)) {
		t.Error("int reported cleared")
	}
	if L.valIsWhite(value.Int(1)) {
		t.Error("int reported white")
	}
	// A chained white object: cleared == white.
	obj, ov := gc005Ref(t, L, false)
	_ = obj
	if !L.valIsWhite(ov) {
		t.Error("fresh chained object should be white")
	}
	if !L.isCleared(ov) {
		t.Error("fresh chained object should be cleared (white)")
	}
	// A string: marked (blackened) and never cleared.
	sv := value.Str("s")
	if L.isCleared(sv) {
		t.Error("string reported cleared (strings are values)")
	}
	if !gc.IsBlack(&sv.Object().GC) {
		t.Error("isCleared should mark (blacken) a string")
	}
}

// --- traverseEphemeron array arm + RegisterTableSetList ----------------------------

func TestWeakKeyArrayValueSurvives(t *testing.T) {
	// An ephemeron table's ARRAY values are marked by traverseephemeron's array
	// arm (integer keys are non-collectable), so an unrooted array value still
	// survives — the weak-KEY mirror of the weak-value array part (w14).
	L := NewState()
	tw := gc005WeakTable(t, L, value.Str("k"))
	_, vv := gc005Ref(t, L, false) // array value, NOT rooted
	gc005Store(t, tw, value.Int(1), vv)
	if tw.ArrayLen() < 1 {
		t.Fatalf("expected array part (len=%d), want >=1", tw.ArrayLen())
	}
	L.Collect()
	got := tw.Get(value.Int(1))
	if got.IsNil() {
		t.Error("ephemeron array value cleared (traverseephemeron must mark array values)")
	}
	if !vv.Object().GC.IsLinked() {
		t.Error("ephemeron array value object unlinked (should survive)")
	}
}

func TestRegisterTableSetList(t *testing.T) {
	// RegisterTableSetList chains the VALUES of a grouped table store (the keys
	// are integer array slots, never collectable). Host-owned tables are skipped.
	L := NewState()
	grouped := table.New()
	L.JoinTable(grouped)
	orphan := table.New() // unjoined -> Wrap leaves it unchained
	ov := orphan.Wrap()
	if ov.Object().GC.IsLinked() {
		t.Fatal("precondition: orphan should be unlinked")
	}
	// A nil value is skipped (no object); the table child gets chained.
	L.RegisterTableSetList(grouped, []value.Value{value.Nil(), ov})
	if !ov.Object().GC.IsLinked() {
		t.Error("RegisterTableSetList did not chain the value child")
	}

	// Host-owned table: no-op (Go GC territory).
	host := table.New()
	orphan2 := table.New()
	ov2 := orphan2.Wrap()
	L.RegisterTableSetList(host, []value.Value{ov2})
	if ov2.Object().GC.IsLinked() {
		t.Error("host-owned RegisterTableSetList chained the child (should be a no-op)")
	}
}
