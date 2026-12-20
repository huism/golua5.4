package runtime

import (
	"testing"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-002 engine tests: the incremental state machine, the debt arithmetic
// (incstep/setPause/Step's gcrunning gate), both write-barrier branches,
// and the intrusive-list mechanics (grayagain rewalks). The probe goldens
// they pin were captured against the official 5.4.9 CLI (/tmp/gc002,
// s02/s03/s07b/s11/s12/s13 — see docs/PROGRESS.md «验证记录»):
//
//	s02: stopped collector -> debt parked, count rises, restart reclaims
//	s03: a table written mid-cycle keeps the value (backward barrier +
//	     atomic grayagain rewalk)
//	s11: SETUPVAL into a closed black upvalue mid-cycle survives (forward
//	     barrier, keepinvariant branch)
//	s13: post-cycle debt is negative and gates the next automatic step
//
// Driving the machine with singlestep between assertions is the Go-level
// equivalent of the official debt-triggered stepping: the state machine is
// deterministic, so the mid-cycle moments are observable without racing.

// --- helpers -------------------------------------------------------------------

// driveToPause runs singlesteps until the machine parks at GCSpause.
func driveToPause(t *testing.T, L *State, budget int) {
	t.Helper()
	for i := 0; i < budget; i++ {
		if i > 0 && L.gc.GcState == gc.GCSpause {
			return
		}
		L.singlestep()
	}
	t.Fatalf("cycle did not reach GCSpause within %d steps (state=%d)", budget, L.gc.GcState)
}

// driveUntil runs singlesteps until pred holds (checked BEFORE each step).
func driveUntil(t *testing.T, L *State, budget int, pred func() bool) {
	t.Helper()
	for i := 0; i < budget; i++ {
		if pred() {
			return
		}
		L.singlestep()
	}
	t.Fatalf("condition not met within %d steps (state=%d)", budget, L.gc.GcState)
}

// --- state machine ----------------------------------------------------------------

// TestGCStateMachineFullSequence pins the nine-state cycle shape (lgc.h:
// 31-39): pause -> restart -> propagate (one step per gray pop) ->
// enteratomic (the atomic phase INSIDE the step) -> the three sweep passes
// -> swpend -> callfin -> pause. GCSatomic is internal to the enteratomic
// step (atomicPhase sets it, enterSweep leaves it) — no step boundary ever
// observes it.
func TestGCStateMachineFullSequence(t *testing.T) {
	L := NewState()
	g := L.gc
	if g.GcState != gc.GCSpause {
		t.Fatalf("initial state = %d, want GCSpause", g.GcState)
	}
	visited := map[int]bool{}
	steps := 0
	for steps < 200 {
		visited[g.GcState] = true
		L.singlestep()
		steps++
		if g.GcState == gc.GCSpause && steps > 1 {
			break
		}
	}
	if g.GcState != gc.GCSpause {
		t.Fatalf("cycle did not return to GCSpause (state=%d after %d steps)", g.GcState, steps)
	}
	for _, s := range []int{gc.GCSpropagate, gc.GCSenteratomic, gc.GCSswpallgc,
		gc.GCSswpfinobj, gc.GCSswptobefnz, gc.GCSswpend, gc.GCScallfin, gc.GCSpause} {
		if !visited[s] {
			t.Errorf("state %d never observed (official sequence broken)", s)
		}
	}
	if visited[gc.GCSatomic] {
		t.Error("GCSatomic observed at a step boundary (must be internal to enteratomic)")
	}
}

// TestGCFreeReclaimsToBaselineAndParks pins the collection outcome through
// the incremental engine (the GC-001 g01/g02 goldens now riding FullGC)
// plus the two post-cycle invariants: the debt parks NEGATIVE (s13: the
// parked remainder gates the next automatic step) and the estimate equals
// the live total at the callfin phase (the official fullinc assert,
// lgc.c:1724).
func TestGCFreeReclaimsToBaselineAndParks(t *testing.T) {
	L := NewState()
	g := L.gc
	base := g.Ledger.Total()
	g0 := table.New()
	L.JoinTable(g0)
	// Hold the *Object, not the header VALUE: gc.Header is an embedded
	// struct, so `...Object().GC` copies the header — a stale snapshot
	// that never sees the sweep's unlink. The pointer-receiver method call
	// on the addressable field reads the LIVE header (the g01 pattern).
	h0 := g0.Wrap().Object()
	for range 100 {
		tb := table.New()
		L.JoinTable(tb)
		tb.Wrap()
	}
	L.Collect()
	if got := g.Ledger.Total(); got != base {
		t.Errorf("total after full reclamation = %d, want baseline %d (g02 golden)", got, base)
	}
	if h0.GC.IsLinked() {
		t.Error("unreachable table still chained (not reclaimed)")
	}
	if g.Ledger.GCDebt >= 0 {
		t.Errorf("debt after cycle = %d, want negative (setpause parks below the threshold, s13)", g.Ledger.GCDebt)
	}
	if g.GCestimate != g.Ledger.Total() {
		t.Errorf("GCestimate = %d, want %d (lgc.c:1724 caliber)", g.GCestimate, g.Ledger.Total())
	}
}

// TestGCStepGatingNotRunning pins the luaC_step gcrunning gate (lgc.c:
// 1695-1705: stopped -> luaE_setdebt(-2000), no cycle) and the s02 golden
// shape: stop, allocate (the count rises — no automatic collection), then
// restart + explicit collect reclaims. luaC_fullgc does NOT consult
// gcrunning (an explicit user request always runs).
func TestGCStepGatingNotRunning(t *testing.T) {
	L := NewState()
	g := L.gc
	g0 := table.New()
	L.JoinTable(g0)
	h0 := g0.Wrap().Object() // *Object: .GC reads the live header (not a copy)
	// The collectgarbage("stop") shape: gcstp != 0.
	g.GcStp = gc.GcStpUsr
	total := g.Ledger.Total()
	L.CheckGC() // debt > 0 (base objects + g0) -> Step -> the gate
	if g.Ledger.GCDebt != -2000 {
		t.Errorf("debt after gated step = %d, want -2000 (luaC_step's park)", g.Ledger.GCDebt)
	}
	if g.Ledger.Total() != total {
		t.Errorf("gate broke the total: %d, want %d", g.Ledger.Total(), total)
	}
	if g.GcState != gc.GCSpause {
		t.Errorf("state = %d, want GCSpause (no cycle while stopped)", g.GcState)
	}
	if !h0.GC.IsLinked() {
		t.Error("cycle ran while the collector was stopped (gate broken — s02)")
	}
	// Restart + explicit collect (the s02 "restarted" half).
	g.GcStp = 0
	L.Collect()
	if h0.GC.IsLinked() {
		t.Error("table survived the explicit collect after restart")
	}
}

// TestGCSetPauseThreshold pins setpause's three branches (lgc.c:1063-1074):
// the normal threshold (estimate/PAUSEADJ × pause — "wait memory to double"
// for the default pause=200), the positive-debt clamp, and the MaxLMEM
// overflow truncation. The total is preserved across every park
// (luaE_setdebt, lstate.c:89-96).
func TestGCSetPauseThreshold(t *testing.T) {
	L := NewState()
	g := L.gc
	total := g.Ledger.Total()
	// Normal: threshold = (5000/100) * 200 = 10000 -> debt = total - 10000.
	g.GCestimate = 5000
	L.setPause()
	if want := total - 10000; g.Ledger.GCDebt != want {
		t.Errorf("debt = %d, want %d (total - 2*estimate)", g.Ledger.GCDebt, want)
	}
	// Clamp: estimate 1 -> threshold 200 -> total - 200 > 0 -> clamped 0.
	g.GCestimate = 100
	L.setPause()
	if g.Ledger.GCDebt != 0 {
		t.Errorf("debt = %d, want 0 (positive debt clamps, lgc.c:1072-1073)", g.Ledger.GCDebt)
	}
	// Overflow: a huge estimate truncates the threshold to MaxLMEM.
	g.GCestimate = gc.MaxLMEM
	L.setPause()
	if want := total - gc.MaxLMEM; g.Ledger.GCDebt != want {
		t.Errorf("debt = %d, want %d (MaxLMEM threshold)", g.Ledger.GCDebt, want)
	}
	if g.Ledger.Total() != total {
		t.Errorf("total drifted: %d, want %d", g.Ledger.Total(), total)
	}
}

// --- write barriers -----------------------------------------------------------------

// TestGCBarrierForwardKeepInvariantMark pins luaC_barrier_'s keepinvariant
// branch (lgc.c:216-219): mid-cycle (state <= GCSatomic) a black parent
// taking a white child MARKS the child immediately (reallymarkobject). The
// marked child must survive the rest of the cycle.
func TestGCBarrierForwardKeepInvariantMark(t *testing.T) {
	L := NewState()
	g := L.gc
	tbl := table.New()
	L.JoinTable(tbl)
	if err := L.Push(tbl.Wrap()); err != nil {
		t.Fatal(err)
	}
	tobj := tbl.Wrap().Object()
	// Drive into the mark phase until the table is black this cycle.
	driveUntil(t, L, 200, func() bool { return gc.IsBlack(&tobj.GC) })
	if g.GcState != gc.GCSpropagate && g.GcState != gc.GCSenteratomic {
		t.Fatalf("not mid-mark: state=%d", g.GcState)
	}
	child := table.New()
	L.JoinTable(child)
	cho := child.Wrap().Object()
	L.barrierForward(&tobj.GC, child.Wrap())
	if !gc.IsGray(&cho.GC) {
		t.Errorf("child = %08b, want gray (reallymarkobject via the barrier)", cho.GC.Marked)
	}
	if !gc.IsBlack(&tobj.GC) {
		t.Error("the forward barrier demoted the parent (that is the SWEEP branch, not keepinvariant)")
	}
	driveToPause(t, L, 500)
	if !cho.GC.IsLinked() {
		t.Error("barrier-marked child was swept (keepinvariant branch broken)")
	}
}

// TestGCBarrierForwardSweepMakewhite pins the OTHER luaC_barrier_ branch
// (lgc.c:220-222): in the sweep phase (and — the release-build caliber —
// states 7-8) the black parent demotes to WHITE instead (makewhite) and
// the child stays unmarked; the invariant is waived because the sweep turns
// survivors back to white. Also pins the macro gates (non-black parent,
// non-collectable child: no-ops).
func TestGCBarrierForwardSweepMakewhite(t *testing.T) {
	L := NewState()
	g := L.gc
	parent := table.New()
	L.JoinTable(parent)
	pobj := parent.Wrap().Object()
	child := table.New()
	L.JoinTable(child)
	cho := child.Wrap().Object()

	// Sweep state: makewhite the parent, the child untouched, no queueing.
	gc.SetBlack(&pobj.GC)
	g.GcState = gc.GCSswpallgc
	L.barrierForward(&pobj.GC, child.Wrap())
	if !gc.IsWhite(&pobj.GC) || gc.IsBlack(&pobj.GC) {
		t.Errorf("sweep-state parent = %08b, want makewhite (current white)", pobj.GC.Marked)
	}
	if !gc.IsWhite(&cho.GC) || gc.IsGray(&cho.GC) {
		t.Errorf("child = %08b, want untouched white", cho.GC.Marked)
	}
	if g.Gray != nil {
		t.Error("sweep-state barrier queued work (must not)")
	}
	// Pause state: states 7-8 fall into the makewhite branch exactly like
	// the official release build (the debug assert would flag state 7).
	gc.SetBlack(&pobj.GC)
	g.GcState = gc.GCSpause
	L.barrierForward(&pobj.GC, child.Wrap())
	if !gc.IsWhite(&pobj.GC) {
		t.Errorf("pause-state parent = %08b, want makewhite", pobj.GC.Marked)
	}
	// Gates: a non-black parent and a non-collectable child are no-ops.
	gc.SetGray(&pobj.GC)
	L.barrierForward(&pobj.GC, child.Wrap())
	if !gc.IsGray(&pobj.GC) || g.Gray != nil {
		t.Error("gray parent fired the forward barrier")
	}
	gc.SetBlack(&pobj.GC)
	L.barrierForward(&pobj.GC, value.Int(5)) // non-collectable child
	if !gc.IsBlack(&pobj.GC) || g.Gray != nil {
		t.Error("non-collectable child fired the forward barrier")
	}
}

// TestGCBarrierBackwardRewalkSurvives pins the s03 golden end to end: a
// table BLACK from this cycle's marking takes in a white child mid-cycle —
// the value barrier is BACKWARD (luaC_barrierback_, lgc.c:230-240; the
// table-write sites lvm.c:347/lvm.h:110): the table grays and queues on
// grayagain, and the atomic phase's grayagain drain re-traverses it, so the
// child is marked and survives. (Threads have no barriers — the same
// rewalk covers stack writes; see TestGCGrayAgainThreadRewalk.)
func TestGCBarrierBackwardRewalkSurvives(t *testing.T) {
	L := NewState()
	g := L.gc
	tbl := table.New()
	L.JoinTable(tbl)
	if err := L.Push(tbl.Wrap()); err != nil {
		t.Fatal(err)
	}
	tobj := tbl.Wrap().Object()
	driveUntil(t, L, 200, func() bool { return gc.IsBlack(&tobj.GC) })
	child := table.New()
	L.JoinTable(child)
	cho := child.Wrap().Object()
	if err := tbl.Set(value.Str("k"), child.Wrap()); err != nil {
		t.Fatal(err)
	}
	if !gc.IsGray(&tobj.GC) {
		t.Errorf("black parent = %08b, want gray (barrierback set2gray)", tobj.GC.Marked)
	}
	if g.Grayagain == nil {
		t.Error("grayagain list empty (barrierback did not queue the parent)")
	}
	driveToPause(t, L, 500)
	if !cho.GC.IsLinked() {
		t.Error("mid-cycle child was swept (grayagain rewalk broken — s03 golden)")
	}
	if v := tbl.Get(value.Str("k")); v.Object() != cho {
		t.Errorf("table read = %v, want the child object", v.Kind())
	}
}

// TestGCSetUpvalueMidCycleBarrier pins the s11 golden through the real
// OP_SETUPVAL path: an upvalue BLACK from this cycle's marking takes in a
// white value — the forward barrier (lvm.c:1254) marks the child now
// (keepinvariant). The open upvalue also writes through to the owner's
// slot (setobj(uv->v.p)).
func TestGCSetUpvalueMidCycleBarrier(t *testing.T) {
	L := NewState()
	L.Set(1, value.Str("orig"))
	uv := L.FindUpvalue(1) // open, chained at birth (GC-001)
	cl := WrapFunction(&Function{Closure: &Closure{Upvalues: []*Upvalue{uv}}})
	if err := L.Push(cl); err != nil {
		t.Fatal(err)
	}
	// Drive until the upvalue is black: the closure/upvalue traversal
	// marks it (design #4 — upvalues ride the Gray list).
	driveUntil(t, L, 200, func() bool { return gc.IsBlack(&uv.GC) })
	child := table.New()
	L.JoinTable(child)
	cho := child.Wrap().Object()
	L.WriteUpvalue(uv, child.Wrap())
	if !gc.IsBlack(&uv.GC) {
		t.Error("the forward barrier demoted the parent (that is the SWEEP branch, not keepinvariant)")
	}
	if !gc.IsGray(&cho.GC) {
		t.Errorf("child = %08b, want gray (reallymarkobject via the barrier)", cho.GC.Marked)
	}
	driveToPause(t, L, 500)
	if !cho.GC.IsLinked() {
		t.Error("SETUPVAL child was swept (s11 golden broken)")
	}
	if v := L.Get(1); v.Object() != cho {
		t.Errorf("slot 1 = %v, want the child (open-upvalue write-through)", v.Kind())
	}
}

// TestGCCloseUpvaluesColorDiscipline pins luaF_closeupval's color rules
// (lfunc.c:193-207): a WHITE upvalue closes untouched (the iswhite gate
// skips the blackening and the barrier — "closed upvalues cannot be gray"
// only concerns non-white ones); a BLACK upvalue blackens (no-op) and fires
// the forward barrier on the moved value — marking it in keepinvariant
// states, makewhite-ing the upvalue in the sweep/pause states (the release
// caliber).
func TestGCCloseUpvaluesColorDiscipline(t *testing.T) {
	// White close: untouched.
	L := NewState()
	L.Set(1, value.Str("v"))
	uv := L.FindUpvalue(1)
	L.CloseUpvalues(0)
	if !gc.IsWhite(&uv.GC) {
		t.Errorf("closed white upvalue = %08b, want untouched white", uv.GC.Marked)
	}
	if v := L.UpvalueValue(uv); !v.IsString() || v.Str() != "v" {
		t.Errorf("closed value = %v, want 'v'", v)
	}
	// Black close, keepinvariant state: the moved value is marked.
	L2 := NewState()
	child := table.New()
	L2.JoinTable(child)
	cho := child.Wrap().Object()
	L2.Set(1, child.Wrap())
	uv2 := L2.FindUpvalue(1)
	gc.SetBlack(&uv2.GC)
	L2.gc.GcState = gc.GCSpropagate
	L2.CloseUpvalues(0)
	if !gc.IsBlack(&uv2.GC) {
		t.Errorf("closed black upvalue = %08b, want still black", uv2.GC.Marked)
	}
	if !gc.IsGray(&cho.GC) {
		t.Errorf("moved value = %08b, want gray (barrier marked it)", cho.GC.Marked)
	}
	// Black close at PAUSE: the upvalue demotes (makewhite), the value
	// stays unmarked (the next cycle re-marks everything from white).
	L3 := NewState()
	child3 := table.New()
	L3.JoinTable(child3)
	child3.Wrap()
	L3.Set(1, child3.Wrap())
	uv3 := L3.FindUpvalue(1)
	gc.SetBlack(&uv3.GC)
	L3.CloseUpvalues(0) // state = GCSpause (default)
	if !gc.IsWhite(&uv3.GC) {
		t.Errorf("pause-state close: upvalue = %08b, want makewhite", uv3.GC.Marked)
	}
	cho3 := child3.Wrap().Object()
	if !gc.IsWhite(&cho3.GC) || gc.IsGray(&cho3.GC) {
		t.Errorf("pause-state close: moved value = %08b, want untouched white", cho3.GC.Marked)
	}
}

// TestGCGrayAgainThreadRewalk pins the no-barrier thread design: a thread
// traversed during GCSpropagate links to grayagain (lgc.c:636-637 — "the
// thread can still be modified before the end of the cycle"), the atomic
// drain re-traverses it, and a stack write made BETWEEN the two traversals
// is marked by the second one — even though stack writes carry no barrier.
func TestGCGrayAgainThreadRewalk(t *testing.T) {
	L := NewState()
	co := NewThread(L)
	if err := L.Push(NewThreadValue(co)); err != nil {
		t.Fatal(err)
	}
	s1 := value.Str("first")
	if err := co.Push(s1); err != nil {
		t.Fatal(err)
	}
	s1obj := s1.Object()
	// Drive until the coroutine's first traversal completed: the propagate
	// traversal blackens the string leaf. (The thread's own color is NOT
	// the signal — traversethread re-grays it onto grayagain during the
	// same traverse.)
	driveUntil(t, L, 200, func() bool { return gc.IsBlack(&s1obj.GC) })
	// A stack write with no barrier: only the grayagain re-traversal can
	// see it.
	s2 := value.Str("second")
	if err := co.Push(s2); err != nil {
		t.Fatal(err)
	}
	s2obj := s2.Object()
	driveToPause(t, L, 500)
	if !s1obj.GC.IsLinked() {
		t.Error("first value swept (coroutine stack traversal broken)")
	}
	if !s2obj.GC.IsLinked() {
		t.Error("post-traverse write swept (grayagain thread rewalk broken — the no-barrier design relies on it)")
	}
	if v := co.Get(2); !v.IsString() || v.Str() != "second" {
		t.Errorf("coroutine slot 2 = %v, want 'second'", v.Kind())
	}
}

// TestGCFullFromMidCycle pins fullInc's keepinvariant prologue (lgc.c:
// 1715-1727): an interrupted half-marked cycle is swept back to white
// FIRST (entersweep), finished, and then a COMPLETE new cycle runs — the
// reachable object survives the interruption, the garbage dies in the new
// cycle's sweep, and the machine parks at GCSpause.
func TestGCFullFromMidCycle(t *testing.T) {
	L := NewState()
	g := L.gc
	tbl := table.New()
	L.JoinTable(tbl)
	if err := L.Push(tbl.Wrap()); err != nil {
		t.Fatal(err)
	}
	tobj := tbl.Wrap().Object()
	g0 := table.New()
	L.JoinTable(g0)
	h0 := g0.Wrap().Object() // *Object: .GC reads the live header (not a copy)
	// Partial cycle: restart + the first propagate pops.
	L.singlestep()
	L.singlestep()
	if g.GcState == gc.GCSpause {
		t.Fatal("cycle completed within two steps (test geometry)")
	}
	L.Collect()
	if g.GcState != gc.GCSpause {
		t.Errorf("state = %d, want GCSpause", g.GcState)
	}
	if !tobj.GC.IsLinked() {
		t.Error("reachable table swept by the interrupted-then-resumed full cycle")
	}
	if h0.GC.IsLinked() {
		t.Error("garbage survived the full cycle")
	}
	if v := L.Get(1); v.Object() != tobj {
		t.Errorf("slot 1 = %v, want the table", v.Kind())
	}
}
