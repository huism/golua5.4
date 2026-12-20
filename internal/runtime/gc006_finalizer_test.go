package runtime

import (
	"reflect"
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-006 engine tests: the official finalizer (__gc) behaviors pinned by the
// 2026-12-15 probe battery (/tmp/gc006, official 5.4.9, GOLDENS.txt) are
// mirrored here at the Go level. The Lua-level probes (f01-f17) observe through
// print/collectgarbage; these tests inspect the finobj/tobefnz lists, the
// FINALIZEDBIT lifecycle, the warning channel and the protected-call error path
// DIRECTLY, which is the only way to pin the engine mechanics before the base
// library's real setmetatable lands (Phase 8).
//
// Probe map (goldens in /tmp/gc006/GOLDENS.txt):
//
//	f01 table __gc fires exactly once; no re-fire after re-death
//	f02 __gc error is silent by default (nil warnf)
//	f02 __gc error warns "error in __gc (msg)" via the hook
//	f03 collectgarbage inside a finalizer -> -1 (pushfail)
//	f04 resurrection: __gc stores its arg; no re-finalization
//	f05/f14 finalization order = REVERSE of registration
//	f11 non-string error object -> "error object is not a string"
//	f17 an error in one finalizer does not stop the others
//	f09 generational mode runs finalizers
//	f10 weak value cleared this cycle finalized the same cycle
//	f12 weak key with __gc finalized
//
// Engine facts pinned (lgc.c verbatim, 2026-12-15):
//   - checkfinalizer (lgc.c:1023-1045): gate = tofinalize || no __gc ||
//     GCSTPCLS; else sweep-phase makewhite+sweepgc fix OR correctpointers,
//     linear-search allgc, unlink, link finobj HEAD, set FINALIZEDBIT.
//   - separatetobefnz (lgc.c:978-999): walk finobj (to finobjold1; NULL in
//     incremental = whole list), move white (or all) to tobefnz TAIL.
//   - markbeingfnz (lgc.c:345-353): mark every tobefnz object; return count.
//   - udata2finalize (lgc.c:890-903): pop tobefnz head -> allgc head, reset
//     FINALIZEDBIT ("normal again"), sweep-phase makewhite / else G_OLD1 arm.
//   - GCTM (lgc.c:913-941): gcstp |= GCSTPGC, CIST_FIN on, protected
//     callnoyield(finalizer, obj); error -> luaE_warnerror("__gc").
//   - GCScallfin (lgc.c:1632-1645): tobefnz && !gcemergency && checkminstack
//     -> runafewfinalizers(GCFINMAX)*GCFINALIZECOST; else GCSpause.
//
// Order derivation (f05 golden c,b,a): checkfinalizer links each table at the
// finobj HEAD (a,b,c -> finobj c->b->a); separatetobefnz appends each to the
// tobefnz TAIL walking finobj head-first (-> tobefnz c->b->a); GCTM pops the
// tobefnz HEAD -> execution order c,b,a = reverse of registration.
//
// Coroutine-interaction (f13) and the __close ordering (f06) need the Lua-level
// coroutine library / <close> syntax and are pinned by the integration battery
// (tests/integration/gc006_finalizer_test.go), not here.

// --- helpers --------------------------------------------------------------------------

// gc006Counter builds a native __gc function that increments *count. store, when
// non-nil, receives the finalized object at key 1 (the resurrection shape, f04).
// onErr, when non-nil, is returned as the call error INSTEAD of counting (the
// __gc error shape, f02/f17).
func gc006Counter(count *int, store *table.Table, onErr func() error) value.Value {
	return WrapFunction(&Function{Native: func(L *State) (int, error) {
		if onErr != nil {
			return 0, onErr()
		}
		*count++
		if store != nil {
			obj := L.Get(L.Ci().Func + 1) // the finalized object (first arg)
			if err := store.Set(value.Int(1), obj); err != nil {
				return 0, err
			}
		}
		return 0, nil
	}})
}

// gc006Logger builds a native __gc function that appends name to *log.
func gc006Logger(log *[]string, name string) value.Value {
	return WrapFunction(&Function{Native: func(L *State) (int, error) {
		*log = append(*log, name)
		return 0, nil
	}})
}

// gc006Finalizable builds a table carrying metatable {__gc: fn}, joins both to
// L's group, registers the finalizer through the CheckFinalizer seam, and
// returns the table value. The table is left UNROOTED, so the next collection
// finalizes it.
func gc006Finalizable(t *testing.T, L *State, fn value.Value) value.Value {
	t.Helper()
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), fn); err != nil {
		t.Fatalf("set __gc: %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)
	L.CheckFinalizer(tv, mt)
	return tv
}

// gc006WarnCollector installs a warnf hook on L's group that appends every
// message part to *msgs.
func gc006WarnCollector(L *State, msgs *[]string) {
	L.GCGroup().Warnf = func(_ any, msg string, _ bool) {
		*msgs = append(*msgs, msg)
	}
}

// --- f01: the finalizer fires exactly once ----------------------------------------------

func TestFinalizerFiresOnce(t *testing.T) {
	L := NewState()
	count := 0
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))

	L.Collect()
	if count != 1 {
		t.Errorf("after 1st collect: __gc fired %d times, want 1", count)
	}
	// Re-death must NOT re-fire: udata2finalize reset FINALIZEDBIT and the
	// object is back on allgc as "normal" (no checkfinalizer re-registration).
	L.Collect()
	L.Collect()
	if count != 1 {
		t.Errorf("after re-death collects: __gc fired %d times, want 1 (no re-finalization)", count)
	}
}

// --- f01 engine: checkfinalizer registration ------------------------------------------

func TestCheckFinalizerMovesToFinobj(t *testing.T) {
	L := NewState()
	count := 0
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
		t.Fatalf("set __gc: %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)

	h := &tv.Object().GC
	if gc.IsFinalized(h) {
		t.Fatal("FinalizedBit set before checkfinalizer")
	}
	L.CheckFinalizer(tv, mt)

	g := L.GCGroup()
	if g.Finobj == nil {
		t.Fatal("checkfinalizer did not link the table onto finobj")
	}
	if !gc.IsFinalized(h) {
		t.Fatal("checkfinalizer did not set FINALIZEDBIT")
	}
	if g.Finobj != h {
		t.Error("table not at the finobj HEAD (checkfinalizer links head-first)")
	}
}

// --- engine: a NON-head registration walks the allgc linear search ----------------------
//
// checkfinalizer's allgc search is a linear walk with no back-pointer
// (lgc.c:1038-1040): `for (pp = &g->allgc; *pp != o; pp = &(*pp)->next)`.
// Every other registration test joins the finalizable table LAST, which makes
// it the allgc HEAD (gc.Link head-inserts, gc.go:519-527), so the loop exits
// on its first test and the body never runs. In a real program setmetatable
// lands on a table at an arbitrary chain position (any table that is not the
// most-recently-allocated object getting a __gc metatable), so the walk is the
// common case. This test puts one plain table AFTER the finalizable on the
// allgc chain (Wrap links it — table.go:383-391), making the finalizable
// non-head, so the registration forces the search across at least one link,
// and pins the splice invariant: the object leaves allgc, joins the finobj
// head, and finalizes as usual (the walk did not corrupt the chain).
func TestCheckFinalizerNonHeadRegistration(t *testing.T) {
	L := NewState()
	count := 0
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
		t.Fatalf("set __gc: %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)

	// Join AND wrap one more plain table so `tv` is no longer the allgc head.
	// Objects link onto allgc only on their first Wrap (table.go:383-391, the
	// same lazy net CheckFinalizer adapts to), so a bare New+Join would leave
	// `other` invisible to the search. `other` carries no metatable, so it is
	// inert: never registered, swept as ordinary garbage at the Collect below.
	other := table.New()
	L.JoinTable(other)
	_ = other.Wrap() // links `other` at the allgc HEAD, ahead of `tv`

	h := &tv.Object().GC
	g := L.GCGroup()
	if g.AllGC == h {
		t.Fatal("precondition: tv is still the allgc head (linear-search body would not run)")
	}
	L.CheckFinalizer(tv, mt)

	if g.Finobj != h {
		t.Error("table not at the finobj HEAD after a non-head registration")
	}
	if !gc.IsFinalized(h) {
		t.Error("FINALIZEDBIT not set by the non-head registration")
	}
	// Splice invariant: the registered object left allgc.
	for o := g.AllGC; o != nil; o = o.Next {
		if o == h {
			t.Error("registered object still on allgc after the splice")
		}
	}
	// And it finalizes as usual (the walk did not corrupt the chain).
	L.Collect()
	if count != 1 {
		t.Errorf("__gc fired %d times, want 1 (non-head registration finalizes)", count)
	}
}

// --- engine: a __gc removed before collection is silently skipped (lgc.c:920) ----------
//
// GCTM re-reads __gc RAW from the object's CURRENT metatable (lookupTM,
// call.go:269-283). If the metamethod was removed between registration and
// collection — the metatable cleared, or __gc set to nil — the official's
// notm(tm) test (lgc.c:920) skips the call: the object was ALREADY returned to
// allgc and had FINALIZEDBIT reset by udata2finalize ("normal" again), but the
// finalizer does not run and no error surfaces. This pins that silent skip:
// the count stays 0 and the bit is reset even though no __gc fired.
func TestFinalizerRemovedBeforeCollection(t *testing.T) {
	L := NewState()
	count := 0
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
		t.Fatalf("set __gc: %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)
	L.CheckFinalizer(tv, mt) // registered on finobj, FINALIZEDBIT set

	// Remove the finalizer BEFORE the collection: __gc := nil. The registration
	// (bit) persists, but the metamethod read at GCTM time will find nothing.
	if err := mt.Set(value.Str("__gc"), value.Nil()); err != nil {
		t.Fatalf("remove __gc: %v", err)
	}

	L.Collect() // tbl dead -> tobefnz -> GCTM -> udata2finalize (bit reset) -> lookupTM finds no __gc -> skip
	if count != 0 {
		t.Errorf("__gc fired %d times, want 0 (finalizer removed before collection)", count)
	}
	// udata2finalize still ran on the silent-skip path: the object is back on
	// allgc and FINALIZEDBIT is reset ("normal" again).
	if gc.IsFinalized(&tv.Object().GC) {
		t.Error("FINALIZEDBIT not reset by udata2finalize on the silent-skip path")
	}
}

// --- f02: the error path is silent by default ------------------------------------------

func TestFinalizerErrorSilentByDefault(t *testing.T) {
	L := NewState()
	// No warnf hook installed: the default is OFF (luaL_newstate installs
	// warnfoff; a bare golua54 group has nil warnf -> luaE_warning drops).
	gc006Finalizable(t, L, gc006Counter(new(int), nil, func() error {
		return &Error{Value: value.Str("boom")}
	}))
	// Must not panic and must not surface the error to the mutator; the warning
	// is dropped because warnf is nil (the f02 default golden is just "done").
	L.Collect()
}

// --- f02 mechanism: the warning hook receives the five parts ---------------------------

func TestFinalizerErrorWarnHook(t *testing.T) {
	L := NewState()
	var msgs []string
	gc006WarnCollector(L, &msgs)
	gc006Finalizable(t, L, gc006Counter(new(int), nil, func() error {
		return &Error{Value: value.Str("boom")}
	}))
	L.Collect()

	// luaE_warnerror emits "error in " + where + " (" + msg + ")" as five
	// luaE_warning calls (tocont 1,1,1,1,0) — lstate.c:441-450.
	want := []string{"error in ", "__gc", " (", "boom", ")"}
	if !reflect.DeepEqual(msgs, want) {
		t.Errorf("warn parts = %q, want %q", msgs, want)
	}
}

// --- f11: a non-string error object ----------------------------------------------------

func TestFinalizerNonStringError(t *testing.T) {
	L := NewState()
	var msgs []string
	gc006WarnCollector(L, &msgs)
	gc006Finalizable(t, L, gc006Counter(new(int), nil, func() error {
		// error({code=1}) — a table object, not a string.
		return &Error{Value: value.Ref(value.NewRefObject(value.KindTable, table.New()))}
	}))
	L.Collect()

	want := []string{"error in ", "__gc", " (", "error object is not a string", ")"}
	if !reflect.DeepEqual(msgs, want) {
		t.Errorf("warn parts = %q, want %q", msgs, want)
	}
}

// --- f03: collectgarbage inside a finalizer -> pushfail (-1) ---------------------------

func TestCollectgarbageInsideFinalizer(t *testing.T) {
	L := NewState()
	var results []int
	fn := WrapFunction(&Function{Native: func(L *State) (int, error) {
		// GCTM set gcstp |= GCSTPGC: the lua_gc entry gate (lapi.c:1140)
		// invalidates EVERY option -> -1 -> the library maps it to nil.
		for _, opt := range []int{GCCollect, GCCount, GCIsRunning, GCStep, GCGen} {
			r, _ := L.GC(opt)
			results = append(results, r)
		}
		return 0, nil
	}})
	gc006Finalizable(t, L, fn)
	L.Collect()

	if len(results) != 5 {
		t.Fatalf("finalizer ran %d option probes, want 5", len(results))
	}
	for i, r := range results {
		if r != -1 {
			t.Errorf("option %d inside finalizer = %d, want -1 (pushfail)", i, r)
		}
	}
}

// --- f04: resurrection ------------------------------------------------------------------

func TestFinalizerResurrection(t *testing.T) {
	L := NewState()
	count := 0
	store := table.New()
	L.JoinTable(store)
	L.Push(store.Wrap()) // root the store so a resurrected object stays reachable

	gc006Finalizable(t, L, gc006Counter(&count, store, nil))
	L.Collect()
	if count != 1 {
		t.Fatalf("__gc fired %d times, want 1", count)
	}
	if store.Get(value.Int(1)).IsNil() {
		t.Fatal("finalizer did not resurrect its argument into the store")
	}

	// Drop the resurrection: the object dies again but must NOT re-finalize
	// (FINALIZEDBIT was reset by udata2finalize; no checkfinalizer re-fires).
	if err := store.Set(value.Int(1), value.Nil()); err != nil {
		t.Fatalf("clear store: %v", err)
	}
	L.Collect()
	L.Collect()
	if count != 1 {
		t.Errorf("object re-finalized after resurrection+re-death: count = %d, want 1", count)
	}
}

// --- f05/f14: order = reverse of registration ------------------------------------------

func TestFinalizerOrderReverse(t *testing.T) {
	L := NewState()
	var log []string
	for _, name := range []string{"a", "b", "c"} {
		gc006Finalizable(t, L, gc006Logger(&log, name))
	}
	L.Collect()

	want := []string{"c", "b", "a"} // finobj head-insert + tobefnz tail-append + head-pop
	if !reflect.DeepEqual(log, want) {
		t.Errorf("finalization order = %v, want %v (reverse of registration)", log, want)
	}
}

// --- f17: an error in one finalizer does not stop the others ---------------------------

func TestFinalizerErrorContinues(t *testing.T) {
	L := NewState()
	s := 0
	for i := 1; i <= 4; i++ {
		n := i
		fn := WrapFunction(&Function{Native: func(L *State) (int, error) {
			if n == 2 {
				return 0, &Error{Value: value.Str("mid")}
			}
			s++
			return 0, nil
		}})
		gc006Finalizable(t, L, fn)
	}
	L.Collect()

	// Execution order is reverse (4,3,2,1): 4 ok (s=1), 3 ok (s=2), 2 errors,
	// 1 ok (s=3). The error in #2 must not abort #1.
	if s != 3 {
		t.Errorf("s = %d, want 3 (finalizers 1,3,4 ran; 2 errored)", s)
	}
}

// --- gates: checkfinalizer does nothing without a finalizer ----------------------------

func TestCheckFinalizerGates(t *testing.T) {
	t.Run("no __gc", func(t *testing.T) {
		L := NewState()
		mt := table.New()
		L.JoinTable(mt) // empty metatable: no __gc
		tbl := table.New()
		L.JoinTable(tbl)
		tv := tbl.Wrap()
		tbl.SetMetatable(mt)
		L.CheckFinalizer(tv, mt)
		if L.GCGroup().Finobj != nil {
			t.Error("table linked onto finobj without a __gc metamethod")
		}
		if gc.IsFinalized(&tv.Object().GC) {
			t.Error("FINALIZEDBIT set without a __gc metamethod")
		}
	})

	t.Run("already finalized", func(t *testing.T) {
		L := NewState()
		count := 0
		mt := table.New()
		L.JoinTable(mt)
		if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
			t.Fatalf("set __gc: %v", err)
		}
		tbl := table.New()
		L.JoinTable(tbl)
		tv := tbl.Wrap()
		tbl.SetMetatable(mt)
		L.CheckFinalizer(tv, mt) // first registration
		h := &tv.Object().GC
		before := L.GCGroup().Finobj
		L.CheckFinalizer(tv, mt) // second: tofinalize(o) gate -> no-op
		if L.GCGroup().Finobj != before {
			t.Error("re-checkfinalizer re-linked an already-finalized object")
		}
		if !gc.IsFinalized(h) {
			t.Error("FINALIZEDBIT cleared by the tofinalize gate (should persist)")
		}
	})

	t.Run("GCSTPCLS", func(t *testing.T) {
		L := NewState()
		count := 0
		mt := table.New()
		L.JoinTable(mt)
		if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
			t.Fatalf("set __gc: %v", err)
		}
		tbl := table.New()
		L.JoinTable(tbl)
		tv := tbl.Wrap()
		tbl.SetMetatable(mt)
		L.GCGroup().GcStp |= gc.GcStpCls // closing state (GC-007 sets this for real)
		L.CheckFinalizer(tv, mt)
		if L.GCGroup().Finobj != nil {
			t.Error("table linked onto finobj while GCSTPCLS (closing) is set")
		}
		L.GCGroup().GcStp &^= gc.GcStpCls
	})
}

// --- engine: a rooted finalizable table survives, a dead one finalizes ----------------

func TestFinalizerRootedSurvivesDeadFinalizes(t *testing.T) {
	L := NewState()
	count := 0
	// alive: rooted -> survives the cycle, stays on finobj.
	mtAlive := table.New()
	L.JoinTable(mtAlive)
	mtAlive.Set(value.Str("__gc"), gc006Counter(&count, nil, nil))
	alive := table.New()
	L.JoinTable(alive)
	av := alive.Wrap()
	alive.SetMetatable(mtAlive)
	L.Push(av)
	L.CheckFinalizer(av, mtAlive)

	// dead: unrooted -> finalized this cycle.
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))

	L.Collect()
	if count != 1 {
		t.Errorf("dead finalizable fired %d times, want 1 (only the dead table)", count)
	}
	// The alive table survived (rooted) and stays on finobj.
	if L.GCGroup().Finobj == nil {
		t.Error("rooted finalizable table vanished from finobj")
	}
}

// --- engine: an emergency collection defers finalizers to the next cycle ----------------
//
// The official GCScallfin arm gates on !gcemergency (lgc.c:1633): a full
// EMERGENCY collection (luaC_fullgc's flag, consumed by FullGC(true)) parks
// at GCSpause with tobefnz still pending, and the NEXT cycle's
// restartcollection marks the carry-over ("mark any finalizing object left
// from previous cycle", lgc.c:408) before GCScallfin runs it. The findLast
// tail-append then orders the carry-over AHEAD of newly separated objects
// (tobefnz is a FIFO queue across cycles).

func TestFinalizerEmergencyDefers(t *testing.T) {
	L := NewState()
	count := 0
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))

	L.FullGC(true) // emergency: GCScallfin skips the finalizer batch
	if count != 0 {
		t.Errorf("emergency collection ran the finalizer (%d), want deferred", count)
	}
	if L.GCGroup().Tobefnz == nil {
		t.Fatal("tobefnz not pending after the emergency collection")
	}

	L.Collect() // next full cycle: restart marks the carry-over, GCScallfin runs it
	if count != 1 {
		t.Errorf("carry-over finalizer ran %d times, want 1", count)
	}
}

// --- engine: CheckFinalizer during the sweep phase (makewhite arm) ----------------------
//
// The official checkfinalizer has a sweep-phase arm (lgc.c:1033-1037):
// makewhite(o) so the object does not read as dead to the sweep passes
// still running, plus the sweepgc re-seat when the resume slot points into
// o's next field. golua54 reaches this arm the same way: a setmetatable
// landing while an incremental sweep is in flight. The sweepgc re-seat
// sub-branch needs the resume slot to sit exactly at o->next — not
// deterministically arrangeable without poking SweepGC by hand (registered
// as a coverage gap; the arm is mirrored verbatim).

func TestCheckFinalizerDuringSweep(t *testing.T) {
	L := NewState()
	count := 0
	mt := table.New()
	L.JoinTable(mt)
	if err := mt.Set(value.Str("__gc"), gc006Counter(&count, nil, nil)); err != nil {
		t.Fatalf("set __gc: %v", err)
	}
	tbl := table.New()
	L.JoinTable(tbl)
	tv := tbl.Wrap()
	tbl.SetMetatable(mt)

	// Drive a cycle into the sweep phase (GCSswpallgc), then register.
	L.RunUntilState(1 << gc.GCSswpallgc)
	if L.GCGroup().GcState != gc.GCSswpallgc {
		t.Fatalf("state = %d, want GCSswpallgc", L.GCGroup().GcState)
	}
	h := &tv.Object().GC
	wasWhite := gc.IsWhite(h)
	L.CheckFinalizer(tv, mt)

	if L.GCGroup().Finobj == nil {
		t.Fatal("sweep-phase checkfinalizer did not link onto finobj")
	}
	if !gc.IsFinalized(h) {
		t.Fatal("sweep-phase checkfinalizer did not set FINALIZEDBIT")
	}
	if !gc.IsWhite(h) {
		t.Error("makewhite arm did not recolor the object to the current white")
	}
	if wasWhite && !gc.IsWhite(h) {
		t.Error("makewhite changed the whiteness of an already-white object")
	}
	// The registration lands AFTER this cycle's separatetobefnz (the object
	// was still on allgc/finobj-side when the atomic ran), so the official
	// defers it to the NEXT cycle: it survives the in-flight sweeps (current
	// white, FINALIZEDBIT intact) and finalizes at the following collection.
	L.RunUntilState(1 << gc.GCSpause)
	if count != 0 {
		t.Errorf("sweep-registered finalizer ran %d times in the registration cycle, want 0 (deferred)", count)
	}
	if !gc.IsFinalized(h) {
		t.Error("FINALIZEDBIT lost across the registration cycle")
	}
	L.Collect()
	if count != 1 {
		t.Errorf("sweep-registered finalizer ran %d times after the next cycle, want 1", count)
	}
}

// --- f09: generational mode runs finalizers --------------------------------------------

func TestFinalizerGenerational(t *testing.T) {
	L := NewState()
	if _, err := L.GC(GCGen); err != nil {
		t.Fatalf("switch to gen mode: %v", err)
	}
	count := 0
	gc006Finalizable(t, L, gc006Counter(&count, nil, nil))
	L.Collect() // fullGen -> enterinc + enterGen -> atomic2Gen + finishgenCycle
	if count != 1 {
		t.Errorf("gen-mode __gc fired %d times, want 1", count)
	}
}

// --- f10: a weak value cleared this cycle is finalized the same cycle ------------------
//
// Probe shape mirrored: the official f10 keeps kt live (a local never nil'd —
// rooted here via Push) and nil's k and v. kt survives as a weak-VALUE table,
// so the cycle exercises the real weak path: traverseWeakvalue marks the
// strong key k, the weak value v is NOT marked, atomic's clearbyvalues empties
// the slot, and v — registered on finobj — is finalized by markbeingfnz +
// GCTM in the SAME cycle.

func TestFinalizerWeakValueSameCycle(t *testing.T) {
	L := NewState()
	count := 0
	kt := table.New()
	L.JoinTable(kt)
	ktMT := table.New()
	L.JoinTable(ktMT)
	ktMT.Set(value.Str("__mode"), value.Str("v"))
	kt.SetMetatable(ktMT)
	L.Push(kt.Wrap()) // root the weak table (the official's live local)

	k := table.New()
	L.JoinTable(k)
	kv := k.Wrap()

	v := table.New()
	L.JoinTable(v)
	vv := v.Wrap()
	vMT := table.New()
	L.JoinTable(vMT)
	vMT.Set(value.Str("__gc"), gc006Counter(&count, nil, nil))
	v.SetMetatable(vMT)
	L.CheckFinalizer(vv, vMT)

	if err := kt.Set(kv, vv); err != nil {
		t.Fatalf("store: %v", err)
	}
	// Drop k and v (the weak slot + finobj are the only references left).
	L.Collect()
	if count != 1 {
		t.Errorf("weak-value __gc fired %d times, want 1 (same-cycle finalization)", count)
	}
	// The weak value slot was cleared this cycle (clearbyvalues, lgc.c:1550).
	// (golua54 node-retention: the dead entry keeps its key node — the
	// official clearkey release is a registered GC-005 deviation — and
	// Traverse skips dead entries, so the cleared value is the observable.)
	if got := kt.Get(kv); !got.IsNil() {
		t.Error("weak value not cleared from the weak table (clearbyvalues)")
	}
}

// --- f12: a weak KEY with __gc is finalized --------------------------------------------
//
// Probe shape mirrored: the official f12 keeps kt live (rooted here via
// Push) and nil's k and v. The weak key k is not marked by the table (keys
// are weak), but it rides finobj -> tobefnz, so markbeingfnz marks it and
// GCTM finalizes it in the same cycle. (The entry is NOT cleared afterwards:
// k is black when clearbykeys runs — resurrected by the finalizer marking —
// so iscleared(k) is false and the [k -> v] entry survives; the value v is
// then marked by the second convergeephemerons pass. The official probe
// observes exactly this: a single "1".)

func TestFinalizerWeakKey(t *testing.T) {
	L := NewState()
	count := 0
	kt := table.New()
	L.JoinTable(kt)
	ktMT := table.New()
	L.JoinTable(ktMT)
	ktMT.Set(value.Str("__mode"), value.Str("k"))
	kt.SetMetatable(ktMT)
	L.Push(kt.Wrap()) // root the weak table (the official's live local)

	k := table.New()
	L.JoinTable(k)
	kv := k.Wrap()
	kMT := table.New()
	L.JoinTable(kMT)
	kMT.Set(value.Str("__gc"), gc006Counter(&count, nil, nil))
	k.SetMetatable(kMT)
	L.CheckFinalizer(kv, kMT)

	v := table.New()
	L.JoinTable(v)
	if err := kt.Set(kv, v.Wrap()); err != nil {
		t.Fatalf("store: %v", err)
	}
	// Drop k and v: the weak key k rides finobj -> markbeingfnz resurrects
	// it for finalization (the weak-key path marks it via tobefnz).
	L.Collect()
	if count != 1 {
		t.Errorf("weak-key __gc fired %d times, want 1", count)
	}
}
