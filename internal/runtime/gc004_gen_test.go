package runtime

// GC-004 unit tests for the generational engine (gcgen.go) — the minor
// cycle, the mode switches, the step dispatch, the bad/good collection
// paths and the barrier age arms. Golden anchors: the official lgc.c
// verbatim reads of 2026-12-15 and the /tmp/gc004 probe goldens (official
// 5.4.9 binary, captured 2026-12-15 BEFORE the implementation) — the
// script-visible shapes (gn01-gn05) live in tests/integration; these tests
// pin the mechanism the goldens expose.
//
// The state-machine expectations below are heap-independent (boundary
// pointers, age transitions, state positions, debt signs) — the absolute
// KB calibers stay registered (TD-005(7)), so the tests assert relations
// (garbage reclaimed to baseline, growth past a threshold) not bytes.

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// --- test scaffolding -----------------------------------------------------------------

// rootTable creates a table, joins + wraps it (chained and accounted) and
// PUSHES it (a stack root — traverseThread marks [0, top), which is what
// keeps it alive across a minor collection's atomic phase).
func rootTable(t *testing.T, L *State) *table.Table {
	t.Helper()
	tb := table.New()
	L.JoinTable(tb)
	if err := L.Push(tb.Wrap()); err != nil {
		t.Fatal(err)
	}
	return tb
}

// newTable creates an UNROOTED table (white garbage at the next sweep —
// nothing on the stack or in a live container reaches it).
func newTable(t *testing.T, L *State) *table.Table {
	t.Helper()
	tb := table.New()
	L.JoinTable(tb)
	tb.Wrap()
	return tb
}

func tableHeader(tb *table.Table) *gc.Header {
	return &tb.Wrap().Object().GC
}

// enterGenState returns a fresh state already switched to generational mode
// (changeMode(KGCGen) -> entergen: the atomic cycle + atomic2gen).
func enterGenState(t *testing.T) *State {
	t.Helper()
	L := NewState()
	L.changeMode(gc.KGCGen)
	return L
}

// --- the mode switches ------------------------------------------------------------------

func TestGCEnterGenAtomic2Gen(t *testing.T) {
	// atomic2gen's post-shape (lgc.c:1296-1316) via changeMode: the kind,
	// the collapsed boundaries, the memory base, the parked debt and the
	// age/color discipline — every survivor OLD, threads gray on grayagain
	// ("threads must be watched"), everything else black.
	L := NewState()
	g := L.gc
	L.changeMode(gc.KGCGen)
	if g.GcKind != gc.KGCGen {
		t.Errorf("kind = %d, want KGCGen", g.GcKind)
	}
	if g.GcState != gc.GCSpropagate {
		t.Errorf("gcstate = %d, want GCSpropagate (finishgenCycle 'skip restart')", g.GcState)
	}
	if g.ReallyOld != g.AllGC || g.Old1 != g.AllGC || g.Survival != g.AllGC {
		t.Error("boundaries did not collapse onto the chain head (everything alive is old)")
	}
	if g.FirstOld1 != nil {
		t.Error("FirstOld1 non-nil after atomic2gen (no OLD1 objects anywhere)")
	}
	if g.GCestimate != g.Ledger.Total() {
		t.Errorf("GCestimate = %d, want the post-collection total %d (memory base)",
			g.GCestimate, g.Ledger.Total())
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (atomic2gen reset)", g.LastAtomic)
	}
	// setminordebt: -(total/100 * genminormul), the RAW field (lgc.c:1322-1324).
	wantDebt := -((g.Ledger.Total() / 100) * int64(g.GenMinorMul))
	if g.Ledger.GCDebt != wantDebt {
		t.Errorf("debt = %d, want %d (setminordebt with genminormul=%d)",
			g.Ledger.GCDebt, wantDebt, g.GenMinorMul)
	}
	// The chain discipline: threads gray + on grayagain, everything else
	// black + OLD.
	threadH := &L.mainthread.threadObj.GC
	if !gc.IsGray(threadH) || g.Grayagain == nil {
		t.Errorf("thread: gray=%v, grayagain=%v; want gray + queued (watched)",
			gc.IsGray(threadH), g.Grayagain != nil)
	}
	if gc.Age(threadH) != gc.GOld {
		t.Errorf("thread age = %d, want G_OLD", gc.Age(threadH))
	}
	for h := g.AllGC; h != nil; h = h.Next {
		if h == threadH {
			continue
		}
		if gc.Age(h) != gc.GOld {
			t.Errorf("object age = %d, want G_OLD (sweep2old)", gc.Age(h))
		}
		if !gc.IsBlack(h) {
			t.Error("non-thread survivor not black (sweep2old's nw2black)")
		}
	}
}

func TestGCEnterincWhitelist(t *testing.T) {
	// enterinc (lgc.c:1349-1357) via changeMode back: whitelist clears color
	// AND age (every object 'new' again), the boundaries nil out ("to avoid
	// invalid pointers"), the machine parks at GCSpause, the kind flips.
	// The gray lists are NOT cleared here (the official's restartCollection
	// does that when the next cycle starts).
	L := enterGenState(t)
	g := L.gc
	L.changeMode(gc.KGCInc)
	if g.GcKind != gc.KGCInc {
		t.Errorf("kind = %d, want KGCInc", g.GcKind)
	}
	if g.GcState != gc.GCSpause {
		t.Errorf("gcstate = %d, want GCSpause", g.GcState)
	}
	if g.ReallyOld != nil || g.Old1 != nil || g.Survival != nil || g.FirstOld1 != nil {
		t.Error("boundaries not nilled by enterinc")
	}
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0", g.LastAtomic)
	}
	for h := g.AllGC; h != nil; h = h.Next {
		if gc.Age(h) != gc.GNew {
			t.Errorf("object age = %d after whitelist, want G_NEW", gc.Age(h))
		}
		if !gc.IsWhite(h) || gc.IsBlack(h) {
			t.Error("object not white after whitelist (color cleared)")
		}
	}
}

func TestGCChangeModeSameKindTail(t *testing.T) {
	// changemode (lgc.c:1364-1373): the SAME kind skips the engine switch —
	// only the unconditional tail runs (lastatomic = 0, "indicate up-to-
	// date atomic value"). Probe gn03: the official CLI's generational call
	// on a generational state is exactly this no-op + tail.
	L := enterGenState(t)
	g := L.gc
	estimate := g.GCestimate
	debt := g.Ledger.GCDebt
	g.LastAtomic = 5 // a stale excursion marker
	L.changeMode(gc.KGCGen)
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (the unconditional tail)", g.LastAtomic)
	}
	if g.GCestimate != estimate || g.Ledger.GCDebt != debt {
		t.Error("same-kind changemode re-ran the engine (estimate/debt moved)")
	}
	if g.GcState != gc.GCSpropagate {
		t.Errorf("gcstate = %d, want GCSpropagate (untouched)", g.GcState)
	}
}

// --- the minor cycle ---------------------------------------------------------------------

func TestGCYoungCollectionRotation(t *testing.T) {
	// youngcollection (lgc.c:1250-1291): the boundary rotation
	// (reallyold = old1; old1 = first old survivor; survival = allgc — "all
	// news are survivals"), the G_NEW survivors recolored white + G_SURVIVAL,
	// the unrooted garbage freed exactly (the GC-001/002 reclamation caliber),
	// and the thread still watched (gray + grayagain).
	L := enterGenState(t)
	g := L.gc
	oldHead := g.AllGC // the boundary head entergen left
	rooted := rootTable(t, L)
	garbage := newTable(t, L)
	garbageSize := int64(tableHeader(garbage).Size)
	totalBefore := g.Ledger.Total()

	L.Step() // genStep -> the regular minor branch (debt parked negative)

	if g.Survival != g.AllGC {
		t.Error("survival boundary not reset to the chain head")
	}
	if g.Old1 != oldHead || g.ReallyOld != oldHead {
		t.Error("old1/reallyold did not rotate onto the previous head")
	}
	if g.FirstOld1 != nil {
		t.Error("FirstOld1 established in the first minor (region 1 only makes G_SURVIVAL)")
	}
	rh := tableHeader(rooted)
	if !rh.IsLinked() {
		t.Error("rooted table was swept (the stack root did not protect it)")
	}
	if gc.Age(rh) != gc.GSurvival || !gc.IsWhite(rh) {
		t.Errorf("rooted survivor: age=%d white=%v, want (G_SURVIVAL, white recolor)",
			gc.Age(rh), gc.IsWhite(rh))
	}
	gh := tableHeader(garbage)
	if gh.IsLinked() {
		t.Error("unrooted garbage survived the minor collection")
	}
	if got := g.Ledger.Total(); got != totalBefore-garbageSize {
		t.Errorf("total = %d, want %d (garbage de-accounted exactly)", got, totalBefore-garbageSize)
	}
	// The thread keeps its watch through the cycle.
	threadH := &L.mainthread.threadObj.GC
	if !gc.IsGray(threadH) || gc.Age(threadH) != gc.GOld {
		t.Error("thread lost its gray/OLD watch through the minor collection")
	}
}

func TestGCSetminordebtArith(t *testing.T) {
	// setminordebt (lgc.c:1322-1324): -(total/100 * genminormul) with the
	// RAW multiplier — a generational(10) switch parks the debt at exactly
	// -10% of the total (the next minor fires when memory grows 10%).
	L := NewState()
	L.GC(GCGen, 10, 0) // minormul 10 RAW (lapi.c:1203)
	g := L.gc
	if g.GenMinorMul != 10 {
		t.Errorf("GenMinorMul = %d, want 10 (raw)", g.GenMinorMul)
	}
	want := -((g.Ledger.Total() / 100) * 10)
	if g.Ledger.GCDebt != want {
		t.Errorf("debt = %d, want %d", g.Ledger.GCDebt, want)
	}
}

// --- the step dispatch and the bad/good paths ----------------------------------------------

func TestGCStepGenModeSignal(t *testing.T) {
	// The gn02 mechanism (official probe, captured 2026-12-15): the step
	// cycle-end signal is debt > 0 AND gcstate == GCSpause — a generational
	// step ends at GCSpropagate (finishgenCycle "skip restart"), so gen
	// reports FALSE where incremental reports TRUE on the same small heap.
	L := NewState()
	if res, _ := L.GC(GCStep, 0); res != 1 {
		t.Errorf("inc step(0) = %d, want 1", res)
	}
	if res, _ := L.GC(GCGen); res != GCInc {
		t.Errorf("GCGen res = %d, want GCInc (the previous mode)", res)
	}
	if res, _ := L.GC(GCStep, 0); res != 0 {
		t.Errorf("gen step(0) = %d, want 0 (the minor ends at GCSpropagate)", res)
	}
	if L.gc.GcState != gc.GCSpropagate {
		t.Errorf("gcstate = %d, want GCSpropagate", L.gc.GcState)
	}
	if res, _ := L.GC(GCInc); res != GCGen {
		t.Errorf("GCInc res = %d, want GCGen (the previous mode)", res)
	}
	if res, _ := L.GC(GCStep, 0); res != 1 {
		t.Errorf("inc step(0) after the excursion = %d, want 1", res)
	}
}

func TestGCGenStepMajorBad(t *testing.T) {
	// genstep's major branch's BAD path (lgc.c:1455-1462): the synthetic
	// estimate 500 makes the live baseline (1544+) look like a huge growth
	// over the base — fullgen collects nothing, total stays above
	// majorbase + majorinc/2, so the collection was "bad": lastatomic takes
	// the traversed count and setpause parks the long wait.
	L := enterGenState(t)
	g := L.gc
	g.GCestimate = 500      // synthetic small base
	g.Ledger.SetDebt(10000) // positive debt: the CheckGC trigger shape
	L.Step()                // genStep -> major -> bad
	if g.LastAtomic <= 0 {
		t.Errorf("LastAtomic = %d, want > 0 (the bad-collection signal)", g.LastAtomic)
	}
	if g.GcKind != gc.KGCGen {
		t.Errorf("kind = %d, want KGCGen (fullgen's entergen re-entered it)", g.GcKind)
	}
	if g.GcState != gc.GCSpropagate {
		t.Errorf("gcstate = %d, want GCSpropagate (the bad branch does not move the state)",
			g.GcState)
	}
	if g.Ledger.GCDebt > 0 {
		t.Errorf("debt = %d, want <= 0 (setpause parked it)", g.Ledger.GCDebt)
	}
}

func TestGCGenStepMajorGood(t *testing.T) {
	// genstep's major branch's GOOD path (lgc.c:1455-1458): a synthetic
	// estimate of 2000 against ~450KB of UNROOTED garbage — fullgen reclaims
	// it all, the post-collection total lands under majorbase + majorinc/2,
	// so the collector keeps doing minor collections (lastatomic stays 0).
	L := enterGenState(t)
	g := L.gc
	for range 3000 {
		newTable(t, L) // unrooted garbage
	}
	g.GCestimate = 2000
	L.Step() // genStep -> major -> good
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (the good collection keeps the minor cadence)", g.LastAtomic)
	}
	if g.GcKind != gc.KGCGen {
		t.Errorf("kind = %d, want KGCGen", g.GcKind)
	}
	if g.GCestimate != g.Ledger.Total() {
		t.Errorf("GCestimate = %d, want the reclaimed total %d (atomic2gen's base)",
			g.GCestimate, g.Ledger.Total())
	}
	if g.Ledger.GCDebt >= 0 {
		t.Errorf("debt = %d, want < 0 (setminordebt after the good collection)", g.Ledger.GCDebt)
	}
}

func TestGCStepgenfullGood(t *testing.T) {
	// stepgenfull's good path (lgc.c:1416-1419): lastatomic 1000 against a
	// tiny traversed count — "good collection" — atomic2gen returns the
	// collector to generational mode and setminordebt restarts the cadence.
	L := enterGenState(t)
	g := L.gc
	g.LastAtomic = 1000 // a synthetic bad-collection marker
	L.Step()
	if g.LastAtomic != 0 {
		t.Errorf("LastAtomic = %d, want 0 (atomic2gen reset)", g.LastAtomic)
	}
	if g.GcKind != gc.KGCGen {
		t.Errorf("kind = %d, want KGCGen (returned to generational mode)", g.GcKind)
	}
	if g.GcState != gc.GCSpropagate {
		t.Errorf("gcstate = %d, want GCSpropagate", g.GcState)
	}
	if g.Ledger.GCDebt >= 0 {
		t.Errorf("debt = %d, want < 0 (setminordebt)", g.Ledger.GCDebt)
	}
	if g.ReallyOld != g.AllGC || g.Survival != g.AllGC {
		t.Error("boundaries not re-established by atomic2gen")
	}
}

func TestGCStepgenfullBad(t *testing.T) {
	// stepgenfull's stay-incremental path (lgc.c:1420-1426): lastatomic 1
	// against a traversed count >= 1 — another "bad collection", so the
	// collector STAYS in incremental mode (kind KGCInc) with a fresh
	// lastatomic count, parked at GCSpause. The temporary excursion:
	// isdecGCmodegen stays true through LastAtomic (lgc.h:149).
	L := NewState()
	g := L.gc
	g.LastAtomic = 1
	L.Step() // genStep -> stepgenfull (kind is KGCInc: no enterinc)
	if g.GcKind != gc.KGCInc {
		t.Errorf("kind = %d, want KGCInc (stay in incremental mode)", g.GcKind)
	}
	if g.LastAtomic < 1 {
		t.Errorf("LastAtomic = %d, want >= 1 (the fresh traversed count)", g.LastAtomic)
	}
	if g.GcState != gc.GCSpause {
		t.Errorf("gcstate = %d, want GCSpause (entersweep + runtilstate finished it)", g.GcState)
	}
	if g.Ledger.GCDebt > 0 {
		t.Errorf("debt = %d, want <= 0 (setpause)", g.Ledger.GCDebt)
	}
	if !g.IsDecGCmodeGen() {
		t.Error("isdecGCmodeGen false during the excursion — the next step must reach stepgenfull")
	}
}

func TestGCFullGenDispatch(t *testing.T) {
	// luaC_fullgc's kind dispatch (lgc.c:1735-1747): the generational kind
	// runs fullGen (enterinc + entergen) — garbage reclaimed to the baseline,
	// the machine parked at GCSpropagate; the incremental kind keeps
	// fullInc's GCSpause + setPause ending.
	L := enterGenState(t)
	g := L.gc
	base := g.Ledger.Total()
	for range 500 {
		newTable(t, L)
	}
	if g.Ledger.Total() <= base {
		t.Fatal("garbage did not grow the ledger")
	}
	L.FullGC(false)
	if got := g.Ledger.Total(); got != base {
		t.Errorf("total after fullGen = %d, want baseline %d (exact reclamation)", got, base)
	}
	if g.GcKind != gc.KGCGen || g.GcState != gc.GCSpropagate {
		t.Errorf("kind/state = (%d, %d), want (KGCGen, GCSpropagate)", g.GcKind, g.GcState)
	}
	// The incremental side: fullInc ends at GCSpause with the debt parked.
	L2 := NewState()
	for range 500 {
		newTable(t, L2)
	}
	L2.FullGC(false)
	if L2.gc.GcState != gc.GCSpause {
		t.Errorf("inc fullgc state = %d, want GCSpause", L2.gc.GcState)
	}
	if got := L2.gc.Ledger.Total(); got != L2.gc.Ledger.TotalBytes+L2.gc.Ledger.GCDebt {
		t.Error("total invariant broken")
	}
}

// --- the barrier age arms -------------------------------------------------------------------

func TestGCBarrierForwardGenArm(t *testing.T) {
	// luaC_barrier_'s generational arm (lgc.c:213-218): an OLD parent taking
	// in a white child marks the child AND ages it G_OLD0 ("restore
	// generational invariant" — OLD0 -> OLD1 next cycle -> OLD). The
	// incremental regression: a G_NEW parent ages nothing.
	L := NewState()
	parent := rootTable(t, L) // rooted BEFORE the switch: entergen marks it OLD + black
	L.changeMode(gc.KGCGen)
	ph := tableHeader(parent)
	if gc.Age(ph) != gc.GOld || !gc.IsBlack(ph) {
		t.Fatalf("parent age/color = (%d, black=%v), want (G_OLD, true)", gc.Age(ph), gc.IsBlack(ph))
	}
	child := newTable(t, L) // unrooted white G_NEW
	ch := tableHeader(child)
	L.barrierForward(ph, child.Wrap())
	// reallymarkobject's table arm queues the child for traversal (gray, on
	// the Gray list — the leaf strings would blacken directly); the aging is
	// the generational addition.
	if !gc.IsGray(ch) {
		t.Error("child not queued for marking by the forward barrier (linkobjgclist)")
	}
	if gc.Age(ch) != gc.GOld0 {
		t.Errorf("child age = %d, want G_OLD0 (the old-parent aging)", gc.Age(ch))
	}
	L.propagateAll() // the queue drains: the child blackens
	if !gc.IsBlack(ch) {
		t.Error("child not black after propagation")
	}
	// The incremental regression: the same shape inside a keepinvariant
	// window (the fresh state sits at GCSpause — the makewhite branch — so
	// the state is set to GCSpropagate, the mark branch's window) — the
	// child marks, the age stays G_NEW (isold(parent) false).
	L2 := NewState()
	L2.gc.GcState = gc.GCSpropagate
	p2 := table.New()
	L2.JoinTable(p2)
	p2h := tableHeader(p2)
	gc.SetBlack(p2h) // synthetic: a visited parent
	c2 := newTable(t, L2)
	c2h := tableHeader(c2)
	L2.barrierForward(p2h, c2.Wrap())
	if !gc.IsGray(c2h) {
		t.Error("incremental forward barrier did not queue the child")
	}
	if gc.Age(c2h) != gc.GNew {
		t.Errorf("incremental forward barrier aged the child to %d, want G_NEW", gc.Age(c2h))
	}
}

func TestGCBarrierRetentionStress(t *testing.T) {
	// The task's barrier stress (docs/TASKS.md GC-004 acceptance): a
	// LONG-LIVED (old, black) container taking in a NEW object across two
	// minor collections — the full watch lifecycle:
	//
	//  1. the store's backward barrier grays the parent, marks it TOUCHED1
	//     and links it on grayagain;
	//  2. the minor's atomic pops it, re-traverses it (the child marks) and
	//     genLink re-links the TOUCHED1 parent to grayagain; the sweep
	//     recolors the marked child white G_SURVIVAL (survives, re-marked
	//     next cycle);
	//  3. correctgraylist advances the parent TOUCHED1 -> TOUCHED2 and keeps
	//     it watched;
	//  4. the second minor: the quiet TOUCHED2 parent advances to OLD via
	//     genLink (no re-link), the child ages up to G_OLD1 and establishes
	//     FirstOld1, grayagain holds the thread alone;
	//  5. the third minor: markOld restart-marks the black G_OLD1 child
	//     (G_OLD + reMarkObject re-link) and FirstOld1 resets.
	//
	// Without the barrier arms (or genLink's re-link) the child would be
	// white garbage at the second sweep.
	L := NewState()
	parent := rootTable(t, L) // rooted BEFORE the switch: entergen ages it OLD + black
	L.changeMode(gc.KGCGen)
	g := L.gc
	child := newTable(t, L) // white G_NEW garbage...
	ph := tableHeader(parent)
	ch := tableHeader(child)
	totalBefore := g.Ledger.Total()

	// The store fires table.barrierBackward (the wired site, table.go:209).
	// The INTEGER key keeps the accounting exact: a string key would ride
	// the lazy net at the minor's atomic traversal (first MARK links it —
	// the GC-003 finding), and the reconstructed integer keys mark as
	// plain values (no link).
	if err := parent.Set(value.Int(1), child.Wrap()); err != nil {
		t.Fatal(err)
	}
	if !gc.IsGray(ph) || gc.Age(ph) != gc.GTouched1 {
		t.Errorf("parent after the store: gray=%v age=%d, want (true, G_TOUCHED1)",
			gc.IsGray(ph), gc.Age(ph))
	}
	if g.Grayagain == nil {
		t.Error("parent not queued on grayagain")
	}

	L.Step() // the minor collection

	if !ch.IsLinked() {
		t.Fatal("the new child was swept — the backward barrier did not protect it")
	}
	if gc.Age(ch) != gc.GSurvival {
		t.Errorf("child age = %d, want G_SURVIVAL (survived the nursery)", gc.Age(ch))
	}
	if !gc.IsBlack(ph) || gc.Age(ph) != gc.GTouched2 {
		t.Errorf("parent after correctgraylist: black=%v age=%d, want (true, G_TOUCHED2)",
			gc.IsBlack(ph), gc.Age(ph))
	}
	if got := g.Ledger.Total(); got != totalBefore {
		t.Errorf("total = %d, want %d (nothing reclaimed — both objects live)", got, totalBefore)
	}
	// Functional sanity: the reference reads back through the container.
	if v := parent.Get(value.Int(1)); v.Kind() != value.KindTable {
		t.Errorf("parent[1] = %s, want table", v.TypeName())
	}

	// The second minor collection — the watch closes the lifecycle:
	// genLink advances the quiet TOUCHED2 parent to OLD (no re-link), the
	// atomic re-traverses it from grayagain and re-marks the child (white
	// G_SURVIVAL from the first sweep's recolor), sweepgen ages the child
	// G_SURVIVAL -> G_OLD1 and establishes FirstOld1 (the markOld restart
	// set of the NEXT minor), and grayagain holds the thread alone.
	L.Step()
	if !ch.IsLinked() {
		t.Fatal("the child was swept in the second minor — the watch chain broke")
	}
	if gc.Age(ch) != gc.GOld1 {
		t.Errorf("child age = %d, want G_OLD1 (survived up a generation)", gc.Age(ch))
	}
	if gc.Age(ph) != gc.GOld {
		t.Errorf("parent age = %d, want G_OLD (genLink advanced TOUCHED2)", gc.Age(ph))
	}
	if g.FirstOld1 != ch {
		t.Error("FirstOld1 not established on the child (the first G_OLD1 of the walk)")
	}
	threadH := &L.mainthread.threadObj.GC
	if g.Grayagain != threadH {
		t.Error("grayagain is not the thread alone (the parent went quiet and left)")
	}

	// The third minor collection — the markOld restart arm: the child
	// (G_OLD1, black) advances to G_OLD and reMarkObject re-links it onto
	// the gray list, so the atomic phase re-traverses its content (the
	// restart-mark of objects written before they aged); FirstOld1 resets
	// and the child leaves the restart set.
	L.Step()
	if !ch.IsLinked() {
		t.Fatal("the child was swept in the third minor")
	}
	if gc.Age(ch) != gc.GOld {
		t.Errorf("child age = %d, want G_OLD (markOld advanced the restart set)", gc.Age(ch))
	}
	if g.FirstOld1 != nil {
		t.Error("FirstOld1 not reset by the third minor")
	}
}

func TestGCTraverseThreadIsOldArm(t *testing.T) {
	// traversethread's generational arm (lgc.c:633-637): an OLD thread
	// returns to grayagain regardless of the phase ("it is not new — which
	// can only happen in generational mode"). The incremental shape
	// (GCSpropagate only) is the GC-002 mirror; here the thread is OLD and
	// the state is GCSatomic — the arm must still fire.
	L := enterGenState(t)
	g := L.gc
	threadH := &L.mainthread.threadObj.GC
	g.GcState = gc.GCSatomic // not the propagate phase
	g.Grayagain = nil
	L.traverseThread(L) // the official's atomic phase runs this on the running thread
	if g.Grayagain == nil {
		t.Error("old thread did not return to grayagain during the atomic phase")
	}
	if !gc.IsGray(threadH) {
		t.Error("old thread not gray after the re-link (linkgclist's set2gray)")
	}
	if gc.Age(threadH) != gc.GOld {
		t.Errorf("thread age = %d, want G_OLD (unchanged by the traverse)", gc.Age(threadH))
	}
}
