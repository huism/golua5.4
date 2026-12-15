package gc

import "testing"

// GC-002 primitive tests: the incremental engine's gc-package surface —
// the set2black regression (2026-12-15 first-run defect), sweeplist
// verbatim semantics (lgc.c:828-849), the backward barrier gates
// (lgc.c:230-240), the newstate construction defaults (lstate.c:380-411),
// the setdebt MaxLMEM clamp (lstate.c:89-96), the getgcparam/setgcparam
// caliber (lgc.h:135-136) and the state predicates (lgc.h:42-54).
//
// Official references were read verbatim on 2026-12-15 (lgc.c/lgc.h/
// lstate.c line numbers in the doc comments of the code under test).

// --- set2black regression ----------------------------------------------------

// TestSetBlackClearsWhiteBits pins the official set2black caliber verbatim
// (lgc.c:79-80: `(marked & ~WHITEBITS) | BLACKBIT`) — the white-bit clear
// is load-bearing. GC-002's first-run defect (2026-12-15): an OR-only
// SetBlack let a string blackened straight from white (reallymarkobject's
// leaf shortcut, lgc.c:301) keep its current white bit; after the atomic
// flip that stale bit IS the otherwhite, so sweeplist's isdeadm (lgc.h:95)
// freed every marked string. The cycle-context assertions below reproduce
// exactly that shape.
func TestSetBlackClearsWhiteBits(t *testing.T) {
	g := NewGroup()
	var h Header
	g.Link(&h, 16, &h) // birth color: the group's current white
	// reallymarkobject's string leaf: blacken straight from white.
	SetBlack(&h)
	if h.Marked&BlackBit == 0 {
		t.Error("SetBlack did not set BLACKBIT")
	}
	if h.Marked&(White0Bit|White1Bit) != 0 {
		t.Errorf("white bits survived SetBlack: %08b (set2black clears WHITEBITS, lgc.c:79-80)", h.Marked)
	}
	// The sweep's dead test after the atomic flip: the flipped current
	// white's opposite IS the birth white — a correctly blackened object
	// must not read dead against it.
	flipped := OtherWhite(g.CurWhite)
	other := OtherWhite(flipped)
	if IsDeadm(h.Marked, other) {
		t.Error("marked object reads DEAD after the flip (set2black must clear WHITEBITS)")
	}
	// Age survives the recolor (set2black touches colors only).
	SetAge(&h, GTouched2)
	SetBlack(&h)
	if Age(&h) != GTouched2 {
		t.Errorf("SetBlack lost the age bits: %d, want %d", Age(&h), GTouched2)
	}
	if IsDeadm(h.Marked, other) {
		t.Error("black+age object reads DEAD after the flip")
	}
}

// --- sweeplist verbatim semantics ---------------------------------------------

// TestSweepListSemantics pins sweeplist (lgc.c:828-849) operation by
// operation: the dead test (isdeadm against otherwhite), the splice WITHOUT
// slot advance (a dead object's successor is examined at the same slot —
// the official `*p = curr->next` with p unmoved), the survivor recolor
// (maskgcbits: color AND age cleared, new current white OR'd in), the
// scanned count (dead and alive alike — lgc.c:847), the per-object onDead
// hook, the de-accounting, and the nil return at end-of-chain (sweepstep's
// state-transition trigger, lgc.c:848).
func TestSweepListSemantics(t *testing.T) {
	g := NewGroup()
	ow := OtherWhite(g.CurWhite)
	var objs [4]Header // LIFO chain: d -> c -> b -> a
	for i := range objs {
		g.Link(&objs[i], 10*(i+1), &objs[i])
	}
	// Colors: b and a dead (the other white), d and c survivors. d carries
	// an age that must reset; c is black (marked this cycle).
	SetWhite(&objs[1], ow) // b — dead
	SetWhite(&objs[0], ow) // a — dead
	SetAge(&objs[3], GOld) // d — survivor with age
	SetBlack(&objs[2])     // c — survivor, black
	total := g.Ledger.Total()

	var dead []any
	next, count := g.SweepList(&g.AllGC, 10, func(h *Header) { dead = append(dead, h.Owner) })
	if count != 4 {
		t.Errorf("scanned count = %d, want 4 (dead and alive alike, lgc.c:847)", count)
	}
	if next != nil {
		t.Error("end-of-chain must return nil (the sweepstep DONE trigger, lgc.c:848)")
	}
	// onDead order: the walk meets d, c, b, a (LIFO); dead are b... the
	// walk order is d(survivor) c(survivor) b(dead) a(dead).
	if len(dead) != 2 || dead[0] != any(&objs[1]) || dead[1] != any(&objs[0]) {
		t.Errorf("onDead carriers = %v, want [b a] in walk order", dead)
	}
	// Chain: d -> c only (b and a spliced out), LIFO order preserved.
	if g.AllGC != &objs[3] || objs[3].Next != &objs[2] || objs[2].Next != nil {
		t.Error("sweep did not splice correctly (expected d -> c)")
	}
	// De-accounting: 20 (b) + 10 (a) freed.
	if want := total - 30; g.Ledger.Total() != want {
		t.Errorf("ledger = %d, want %d", g.Ledger.Total(), want)
	}
	for _, i := range []int{0, 1} {
		if objs[i].IsLinked() || objs[i].Owner != nil || objs[i].Size != 0 {
			t.Errorf("dead header %d not fully cleared", i)
		}
	}
	// Survivor recolor: color AND age cleared (maskgcbits), new current
	// white OR'd in — d's GOld age resets to G_NEW (lgc.c:842).
	if Age(&objs[3]) != GNew {
		t.Errorf("survivor age = %d, want G_NEW (maskgcbits resets age)", Age(&objs[3]))
	}
	if objs[3].Marked&(White0Bit|White1Bit) == 0 || objs[3].Marked&g.CurWhite == 0 {
		t.Errorf("survivor d not recolored to the current white: %08b", objs[3].Marked)
	}
	if objs[3].Marked&BlackBit != 0 {
		t.Errorf("survivor d kept BLACKBIT (recolor clears all color bits): %08b", objs[3].Marked)
	}
	if !IsWhite(&objs[2]) || objs[2].Marked&BlackBit != 0 {
		t.Errorf("survivor c not recolored: %08b", objs[2].Marked)
	}
}

// TestSweepListDeadSpliceNoAdvance pins the no-advance rule with CONSECUTIVE
// dead objects at the head: after splicing the head out, its successor is
// examined at the SAME slot (the official `*p = curr->next` without p++ —
// lgc.c:838-841), so two adjacent dead objects both go in one pass.
func TestSweepListDeadSpliceNoAdvance(t *testing.T) {
	g := NewGroup()
	ow := OtherWhite(g.CurWhite)
	var a, b, c Header // chain c -> b -> a
	g.Link(&a, 10, &a)
	g.Link(&b, 20, &b)
	g.Link(&c, 30, &c)
	SetWhite(&c, ow) // dead
	SetWhite(&b, ow) // dead — adjacent to c
	// a survives.
	next, count := g.SweepList(&g.AllGC, 10, nil)
	if count != 3 {
		t.Errorf("count = %d, want 3 (all scanned despite two head splices)", count)
	}
	if next != nil {
		t.Error("end-of-chain must return nil")
	}
	if g.AllGC != &a || a.Next != nil {
		t.Errorf("chain = %v, want a only", g.AllGC)
	}
	if g.Ledger.Total() != 10 {
		t.Errorf("ledger = %d, want 10 (a only)", g.Ledger.Total())
	}
}

// TestSweepListCountCapAndResumeSlot pins the batch cap and the resume-slot
// return: count bounds the SCAN (dead entries included), and a non-nil
// return is the **Header slot where the next batch resumes (sweepstep keeps
// it across calls — lgc.c:1572-1586).
func TestSweepListCountCapAndResumeSlot(t *testing.T) {
	g := NewGroup()
	var objs [5]Header
	for i := range objs {
		g.Link(&objs[i], 10, &objs[i])
	}
	// Chain e d c b a (LIFO). Cap at 2: e and d scanned, resume slot must
	// point at c's predecessor slot (d.Next).
	next, count := g.SweepList(&g.AllGC, 2, nil)
	if count != 2 {
		t.Errorf("count = %d, want 2 (cap)", count)
	}
	if next == nil {
		t.Fatal("mid-chain resume slot must not be nil")
	}
	if *next != &objs[2] {
		t.Errorf("resume slot holds %p, want c", *next)
	}
	// The second batch finishes the chain and reports nil.
	next2, count2 := g.SweepList(next, 10, nil)
	if count2 != 3 || next2 != nil {
		t.Errorf("second batch: count=%d next=%v, want 3/nil", count2, next2)
	}
	// No dead objects: the chain stays intact (sweep splices only the
	// dead) and the ledger is untouched.
	if g.AllGC != &objs[4] || objs[4].Next != &objs[3] {
		t.Error("survivor chain broken (sweep keeps survivors)")
	}
	if g.Ledger.Total() != 50 {
		t.Errorf("ledger = %d, want 50 (nothing freed)", g.Ledger.Total())
	}
}

// --- backward barrier gates ----------------------------------------------------

// TestBarrierBackwardGates pins the luaC_barrierback call-site macro gates
// (lgc.h:182-186: isblack(p) && iscollectable(v) && iswhite(o)) and the
// linkobjgclist effect (grayagain prepend + set2gray, lgc.c:230-240).
func TestBarrierBackwardGates(t *testing.T) {
	g := NewGroup()
	var blackParent, whiteChild Header
	g.Link(&blackParent, 16, &blackParent)
	SetBlack(&blackParent)
	g.Link(&whiteChild, 16, &whiteChild) // born the current white

	// Gate: nil parent (no object) — no-op.
	BarrierBackward(g, nil, &whiteChild)
	if g.Grayagain != nil {
		t.Error("nil parent fired the barrier")
	}
	// Gate: non-black parent (white / gray / unlinked) — no-op.
	var whiteParent, grayParent, zeroParent Header
	g.Link(&whiteParent, 16, nil)
	SetGray(&grayParent)
	BarrierBackward(g, &whiteParent, &whiteChild)
	BarrierBackward(g, &grayParent, &whiteChild)
	BarrierBackward(g, &zeroParent, &whiteChild)
	if g.Grayagain != nil {
		t.Error("non-black parent fired the barrier")
	}
	// Gate: non-collectable child (nil) — no-op.
	BarrierBackward(g, &blackParent, nil)
	if g.Grayagain != nil {
		t.Error("nil child fired the barrier")
	}
	// Gate: non-white child (black / gray) — no-op.
	var blackChild, grayChild Header
	SetBlack(&blackChild)
	SetGray(&grayChild)
	BarrierBackward(g, &blackParent, &blackChild)
	BarrierBackward(g, &blackParent, &grayChild)
	if g.Grayagain != nil {
		t.Error("non-white child fired the barrier")
	}
	// Fire: black parent + white child — parent grays and queues.
	BarrierBackward(g, &blackParent, &whiteChild)
	if g.Grayagain != &blackParent {
		t.Errorf("grayagain = %p, want the black parent", g.Grayagain)
	}
	if !IsGray(&blackParent) {
		t.Errorf("parent not grayed: %08b (set2gray)", blackParent.Marked)
	}
	// LIFO prepend: a second event links ahead of the first.
	var blackParent2 Header
	g.Link(&blackParent2, 16, nil)
	SetBlack(&blackParent2)
	var whiteChild2 Header
	g.Link(&whiteChild2, 16, nil)
	BarrierBackward(g, &blackParent2, &whiteChild2)
	if g.Grayagain != &blackParent2 || blackParent2.Gray != &blackParent {
		t.Error("grayagain list not LIFO-prepended")
	}
}

// --- construction defaults ------------------------------------------------------

// TestNewGroupDefaults pins the newstate construction values (lstate.c:
// 380-411, verified verbatim 2026-12-15): the cycle starts at GCSpause with
// the incremental kind, gcstp = GCSTPGC (not running until the state is
// fully built — f_luaopen clears it, lstate.c:244), and the parameters ride
// the ÷4 storage caliber (gcpause 200, gcstepmul 100, gcstepsize 13).
func TestNewGroupDefaults(t *testing.T) {
	g := NewGroup()
	if g.CurWhite != White0Bit {
		t.Errorf("CurWhite = %08b, want WHITE0BIT", g.CurWhite)
	}
	if g.GcState != GCSpause {
		t.Errorf("GcState = %d, want GCSpause", g.GcState)
	}
	if g.GcKind != KGCInc {
		t.Errorf("GcKind = %d, want KGC_INC", g.GcKind)
	}
	if g.GcStp != GcStpGc || g.GcRunning() {
		t.Errorf("GcStp = %d, want GCSTPGC (not running)", g.GcStp)
	}
	if got := g.GetPause(); got != 200 {
		t.Errorf("GetPause = %d, want 200 (LUAI_GCPAUSE)", got)
	}
	if got := g.GetStepMul(); got != 100 {
		t.Errorf("GetStepMul = %d, want 100 (LUAI_GCMUL)", got)
	}
	if g.GcStepSize != 13 {
		t.Errorf("GcStepSize = %d, want 13 (LUAI_GCSTEPSIZE)", g.GcStepSize)
	}
	if g.GcPause != 50 || g.GcStepMul != 25 {
		t.Errorf("stored bytes = %d/%d, want 50/25 (the ÷4 caliber)", g.GcPause, g.GcStepMul)
	}
	if g.LastAtomic != 0 || g.GcEmergency {
		t.Error("lastatomic/gcemergency must start zero/false")
	}
	if g.AllGC != nil || g.Gray != nil || g.Grayagain != nil || g.SweepGC != nil {
		t.Error("lists must start empty")
	}
	if g.Ledger.Total() != 0 {
		t.Errorf("ledger = %d, want 0", g.Ledger.Total())
	}
}

// TestSetDebtClamp pins luaE_setdebt's MaxLMEM clamp (lstate.c:92-93:
// `if (debt < tb - MAX_LMEM) debt = tb - MAX_LMEM`) and the total
// preservation (the comment's invariant: totalbytes + GCdebt stays put).
func TestSetDebtClamp(t *testing.T) {
	var l Ledger
	l.Add(100)
	total := l.Total()
	l.SetDebt(-MaxLMEM - 1000) // beyond the clamp bound
	want := total - MaxLMEM    // tb - MAX_LMEM
	if l.GCDebt != want {
		t.Errorf("GCDebt = %d, want the clamp bound %d", l.GCDebt, want)
	}
	if l.Total() != total {
		t.Errorf("clamp broke the total: %d, want %d", l.Total(), total)
	}
	// A debt inside the bound passes through untouched.
	l.SetDebt(-500)
	if l.GCDebt != -500 || l.Total() != total {
		t.Errorf("SetDebt(-500): debt=%d total=%d, want -500/%d", l.GCDebt, l.Total(), total)
	}
}

// TestParamRoundTrip pins the getgcparam/setgcparam caliber (lgc.h:135-136:
// the stored byte is the value ÷4; the getter multiplies by 4) — values
// above 4092 truncate into the byte (the API-boundary range validation is
// GC-003's collectgarbage("setpause"/"setstepmul")).
func TestParamRoundTrip(t *testing.T) {
	g := NewGroup()
	g.SetPause(200)
	if g.GetPause() != 200 || g.GcPause != 50 {
		t.Errorf("pause round-trip: get=%d stored=%d, want 200/50", g.GetPause(), g.GcPause)
	}
	g.SetPause(202) // ÷4 truncates: 50
	if g.GetPause() != 200 {
		t.Errorf("truncate round-trip: get=%d, want 200", g.GetPause())
	}
	g.SetStepMul(400)
	if g.GetStepMul() != 400 || g.GcStepMul != 100 {
		t.Errorf("stepmul round-trip: get=%d stored=%d, want 400/100", g.GetStepMul(), g.GcStepMul)
	}
	// gcrunning (lgc.h:158): gcstp == 0.
	if g.GcRunning() {
		t.Error("GCSTPGC must read not-running")
	}
	g.GcStp = 0
	if !g.GcRunning() {
		t.Error("gcstp=0 must read running")
	}
	g.GcStp = GcStpUsr
	if g.GcRunning() {
		t.Error("GCSTPUSR must read not-running")
	}
}

// TestStatePredicates pins keepinvariant (lgc.h:54: gcstate <= GCSatomic)
// and issweepphase (lgc.h:42-43: GCSswpallgc..GCSswpend).
func TestStatePredicates(t *testing.T) {
	for s := GCSpropagate; s <= GCSatomic; s++ {
		if !KeepInvariant(s) {
			t.Errorf("KeepInvariant(%d) = false, want true (state <= GCSatomic)", s)
		}
	}
	for s := GCSswpallgc; s <= GCSatomic+6; s++ {
		if KeepInvariant(s) {
			t.Errorf("KeepInvariant(%d) = true, want false", s)
		}
	}
	for s := GCSswpallgc; s <= GCSswpend; s++ {
		if !IsSweepPhase(s) {
			t.Errorf("IsSweepPhase(%d) = false, want true", s)
		}
	}
	for _, s := range []int{GCSpropagate, GCSenteratomic, GCSatomic, GCScallfin, GCSpause} {
		if IsSweepPhase(s) {
			t.Errorf("IsSweepPhase(%d) = true, want false", s)
		}
	}
}
