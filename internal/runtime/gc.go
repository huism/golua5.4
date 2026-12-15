package runtime

import (
	"golua54/internal/gc"
	"golua54/internal/table"
	"golua54/internal/value"
)

// GC engine (GC-002, ADR-0004): the official incremental mark/sweep state
// machine — GC-001's stop-the-world cycle was a full drain; the official
// collector spreads one cycle over many allocation-driven steps.
//
// Official mirror map (5.4.9 reference, verbatim reads of 2026-12-15):
//
//	official                                golua54            notes
//	singlestep (lgc.c:1589-1650)            singleStep         nine-state machine
//	incstep (lgc.c:1672-1688)               incStep            debt↔work arithmetic
//	luaC_step (lgc.c:1695-1705)             Step               gcrunning gate (−2000)
//	setpause (lgc.c:1063-1074)              setPause           doubling threshold
//	luaC_fullgc/fullinc (lgc.c:1715-1744)   FullGC/fullInc     complete cycle now
//	luaC_runtilstate (lgc.c:1657-1661)      RunUntilState      bitmask states
//	restartcollection (lgc.c:403-409)       restartCollection  root set + clear lists
//	atomic (lgc.c:1529-1568)                atomicPhase        grayagain + flip
//	entersweep/sweeptolive (lgc.c:855-860, 1490-1495) enterSweep/sweepToLive resume slot
//	sweepstep (lgc.c:1572-1586)             sweepStep          batch or transition
//	sweeplist (lgc.c:828-849)               Group.SweepList    verbatim + NULL end
//	markobject (lgc.c:99) / reallymarkobject (lgc.c:297-329) markObject white-gate + dispatch
//	linkgclist_ (lgc.c:148-153)             linkGray           prepend + set2gray
//	propagatemark/propagateall (lgc.c:664-685) propagateMark/All gray-list pop
//	traversethread (lgc.c:633-658)          traverseThread     grayagain + dead slice
//	luaC_barrier_ (lgc.c:208-223)           barrierForward     mark child / makewhite parent
//	luaC_barrierback_ (lgc.c:230-240)       gc.BarrierBackward gray parent → grayagain
//	twups/remarkupvals (lgc.c:367-391)      SUBSUMED           design #4 (upvalues ride Gray)
//	luaE_setdebt (lstate.c:89-96)           Ledger.SetDebt     + MaxLMEM clamp
//
// Incremental marking interleaves with the mutator, so every mark entry
// point is white-gated FIRST (markobject, lgc.c:99: `if (iswhite(t))
// reallymarkobject`): a gray object is already queued on a gray list and
// re-linking it would corrupt the intrusive chain — the invariant the
// official's linkgclist_ assert(!isgray) (lgc.c:149) enforces. GC-001's
// Go-slice worklist tolerated duplicates; the intrusive lists do not.
//
// Stack-slot writes carry NO barrier in the official either: threads
// traversed during GCSpropagate re-link to grayagain and the atomic phase
// re-traverses them ("the thread can still be modified before the end of
// the cycle", lgc.c:627-630) — traverseThread mirrors that rule.
//
// Work counts follow the official traverses' counting calibers, Go-ized
// (documented estimates: they pace the debt arithmetic, not correctness).

// --- engine constants ---------------------------------------------------------

const (
	// work2mem converts bytes to work units — the official WORK2MEM is
	// sizeof(TValue) = 16 (lgc.c:53); golua54's value.Value is 32 bytes, so
	// the same byte debt converts to half the work units (step pacing is
	// coarser; registered caliber, design decision 11 in docs/TASKS.md).
	work2mem = gcValueSize
	// gcSweepMax is GCSWEEPMAX (lgc.c): objects scanned per sweep batch.
	gcSweepMax = 100
	// pauseAdj is PAUSEADJ (lgc.c:60): 'pause' is used like pause/PAUSEADJ.
	pauseAdj = 100
	// log2MaxS is log2maxs(l_mem) = sizeof(int64)*8 - 2 = 62 (llimits.h):
	// gcstepsize above it overflows the shift and clamps to MaxLMEM.
	log2MaxS = 62
	// debtParkedNotRunning is the -2000 luaC_step parks when the collector
	// is stopped (lgc.c:1697-1698: "set a reasonable debt to avoid it being
	// called at every single check").
	debtParkedNotRunning = -2000
)

// --- GC size estimates (GC-001, unchanged caliber) ------------------------------
//
// The official per-type size functions (sizelstring lstring.h:33,
// sizetable, sizeLclosure/sizeCclosure lobject.h, sizeudata, the thread's
// LX+stack) have no Go counterparts — Go's allocator owns the physical
// layout. These are documented struct-layout ESTIMATES: the tests assert
// relative deltas (a collected graph returns the ledger to its baseline),
// and the absolute count caliber is registered for GC-007.

const (
	gcValueSize   = 32  // value.Value: tag+pad 8 + int 8 + float 8 + object ptr 8
	upvalueGCSize = 104 // Upvalue{Value 32, StackIdx 8, Owner 8, Header 56} (GC-002 grew Header by Gray: 96 -> 104)
	stateBase     = 160 // State struct estimate (see threadGCSize)
	functionBase  = 56  // Function{16} + Closure{Proto iface 16 + Upvalues slice 24}
)

// threadGCSize returns the estimated accounting size of this thread's
// object: object base + State estimate + the stack region at birth (the
// official thread object counts the LX header plus its stack, lstate.c
// stack_init; stack growth is NOT re-accounted — registered estimate
// deviation, TD-005).
func (L *State) threadGCSize() int {
	return gc.SizeObjectBase + stateBase + cap(L.stack)*gcValueSize
}

// sizeOfObject returns the estimated accounting size of o — the official
// freeobj/sweeplist size caliber, Go-ized (see the estimate block above).
func sizeOfObject(o *value.Object) int {
	switch o.Kind() {
	case value.KindString:
		// official sizelstring = sizeof(TString) + l + 1 (lstring.h:33);
		// Go strings carry no NUL, so the +1 is dropped (estimate).
		return gc.SizeObjectBase + len(o.String())
	case value.KindTable:
		if t, ok := o.Payload.(*table.Table); ok {
			return t.GCSize()
		}
	case value.KindFunction:
		if f, ok := o.Payload.(*Function); ok {
			if f.Closure != nil {
				return gc.SizeObjectBase + functionBase + len(f.Closure.Upvalues)*8
			}
			return gc.SizeObjectBase + 8 // native function pointer only
		}
	case value.KindThread:
		if st, ok := o.Payload.(*State); ok {
			return st.threadGCSize()
		}
	}
	return gc.SizeObjectBase
}

// --- group accessors ---------------------------------------------------------

// GCGroup returns the thread's GC group — the official G(L), shared by
// every thread of the lua_State group (lstate.h: the global_State link;
// lua_newthread inherits the creator's G, lstate.c:293-317).
func (L *State) GCGroup() *gc.Group { return L.gc }

// JoinTable binds t to this thread's group (GC-001 design D): called where
// a table enters a Lua context (the VM's OP_NEWTABLE does this at creation;
// host-built tables join lazily through the collector's net).
func (L *State) JoinTable(t *table.Table) { t.Join(L.gc) }

// --- the step machinery ----------------------------------------------------------

// CheckGC mirrors luaC_checkGC / luaC_condGC (lgc.h:167-172): run a step
// when the debt goes positive. The official macro's pre/post hooks (savepc,
// the top bump, updatetrap) serve the OOM error-message context and the
// instruction trap — neither exists in golua54 (Go allocation failure is
// process-fatal; no trap hooks), and condchangemem is a no-op outside
// HARDMEMTESTS (llimits.h:374-376).
func (L *State) CheckGC() {
	g := L.gc
	if g == nil {
		return // no group: nothing Lua-managed (cannot happen post-newState)
	}
	if g.Ledger.GCDebt > 0 {
		L.Step()
	}
}

// Step mirrors luaC_step (lgc.c:1695-1705, verbatim): when the collector is
// not running (gcstp != 0), park the debt at -2000 so the checkGC sites
// don't retry at every allocation — the s02 golden "count rises while
// stopped" (automatic GC never runs while stopped). Otherwise dispatch on
// isdecGCmodegen (lgc.h:149: gckind == KGC_GEN || lastatomic != 0): the
// generational step (genStep, gcgen.go) or the incremental step (incStep).
// GC-002 always ran KGC_INC with lastatomic zero; GC-004 adds the branch.
func (L *State) Step() {
	g := L.gc
	if g == nil {
		return
	}
	if !g.GcRunning() {
		g.Ledger.SetDebt(debtParkedNotRunning)
		return
	}
	if g.IsDecGCmodeGen() {
		L.genStep()
	} else {
		L.incStep()
	}
}

// incStep mirrors incstep (lgc.c:1672-1688) with the official arithmetic
// verbatim: the debt converts from bytes to work units (÷work2mem ×stepmul,
// stepmul |1 against division by zero), the loop runs singlesteps until the
// budget (-stepsize) runs out OR a cycle completes (GCSpause — the do-while
// condition, lgc.c:1681), and the leftover debt converts back to bytes.
// On completion setPause parks the debt at the doubling threshold instead
// ("prevent many cycles in case this step done many cycles", lgc.c:1683).
//
// The stepsize is (1 << gcstepsize) / work2mem * stepmul, clamped to
// MaxLMEM when the shift would overflow (lgc.c:1675-1677).
func (L *State) incStep() {
	g := L.gc
	stepmul := int64(g.GetStepMul()) | 1 // avoid division by 0 (verbatim)
	debt := (g.Ledger.GCDebt / work2mem) * stepmul
	var stepsize int64
	if int(g.GcStepSize) <= log2MaxS {
		stepsize = (int64(1) << g.GcStepSize) / work2mem * stepmul
	} else {
		stepsize = gc.MaxLMEM // overflow; keep maximum value
	}
	for {
		work := L.singlestep()
		debt -= int64(work)
		if debt <= -stepsize || g.GcState == gc.GCSpause {
			break // the official do-while exit condition
		}
	}
	if g.GcState == gc.GCSpause {
		L.setPause() // pause until next cycle
	} else {
		debt = (debt / stepmul) * work2mem // convert work units back to bytes
		g.Ledger.SetDebt(debt)
	}
}

// setPause mirrors setpause (lgc.c:1063-1074): park the debt so the next
// cycle starts when memory use hits the threshold — estimate × pause /
// PAUSEADJ, "wait memory to double" for the default gcpause=200 (threshold
// = 2 × GCestimate). The debt lands NEGATIVE after a cycle (total minus
// the doubled threshold): that negative remainder is exactly what gates
// the next automatic step (the s07b golden — small step(data) calls
// accumulate 1024 bytes each until the debt crosses zero and checkGC
// fires again).
func (L *State) setPause() {
	g := L.gc
	pause := int64(g.GetPause())
	estimate := g.GCestimate / pauseAdj // adjust 'estimate'
	if estimate <= 0 {
		estimate = 1 // lua_assert(estimate > 0): the state cannot exist below PAUSEADJ bytes
	}
	var threshold int64
	if pause < gc.MaxLMEM/estimate { // overflow?
		threshold = estimate * pause
	} else {
		threshold = gc.MaxLMEM // overflow; truncate to maximum
	}
	debt := g.Ledger.Total() - threshold
	if debt > 0 {
		debt = 0
	}
	g.Ledger.SetDebt(debt)
}

// singleStep mirrors singlestep (lgc.c:1589-1650): one state-machine
// transition, returning the work estimate incstep spends. gcstopem
// (no emergency collections while collecting) is shape-only here — Go's
// allocation-failure model has no OOM-retry emergency path. The
// GCSswpend checkSizes (string-table shrink, lgc.c:875-884) has no
// golua54 counterpart (the string table is Go-owned), and GCScallfin
// always falls through to GCSpause: Tobefnz is structurally nil until
// GC-006, so the official's finalizer arm (runafewfinalizers ×
// GCFINALIZECOST) is inert.
func (L *State) singlestep() int {
	g := L.gc
	g.GcStopEm = true
	defer func() { g.GcStopEm = false }()
	switch g.GcState {
	case gc.GCSpause:
		L.restartCollection()
		g.GcState = gc.GCSpropagate
		return 1
	case gc.GCSpropagate:
		if g.Gray == nil { // no more gray objects?
			g.GcState = gc.GCSenteratomic
			return 0
		}
		return L.propagateMark() // traverse one gray object
	case gc.GCSenteratomic:
		work := L.atomicPhase()
		L.enterSweep()
		g.GCestimate = g.Ledger.Total() // first estimate (lgc.c:1613)
		return work
	case gc.GCSswpallgc:
		return L.sweepStep(gc.GCSswpfinobj, &g.Finobj)
	case gc.GCSswpfinobj:
		return L.sweepStep(gc.GCSswptobefnz, &g.Tobefnz)
	case gc.GCSswptobefnz:
		return L.sweepStep(gc.GCSswpend, nil)
	case gc.GCSswpend:
		g.GcState = gc.GCScallfin
		return 0
	case gc.GCScallfin:
		g.GcState = gc.GCSpause // finish collection
		return 0
	}
	return 0 // unreachable: the nine states are exhaustively covered
}

// restartCollection mirrors restartcollection (lgc.c:403-409): clear the
// gray lists and mark the root set. The official also marks the registry,
// the global-metatable array (markmt) and being-finalized objects
// (markbeingfnz) — golua54 has no registry yet (Phase 8), the stdlib
// metatables are host-owned Go objects outside the chain, and finalizers
// arrive with GC-006 (all registered, docs/TASKS.md GC-002). The running
// thread is NOT a root here — the official marks it inside atomic()
// (lgc.c:1538), and atomicPhase mirrors that split.
func (L *State) restartCollection() {
	g := L.gc
	g.Gray = nil
	g.Grayagain = nil
	// weak/allweak/ephemeron (cleargraylists, lgc.c:394-397): GC-005.
	L.markObject(L.mainthread.threadObj) // markobject(g, g->mainthread)
}

// propagateMark mirrors propagatemark (lgc.c:664-677): pop the gray-list
// head, turn it black (nw2black — the head is gray, never white), unlink
// it BEFORE traversing (the traverse may re-link the carrier onto another
// list — grayagain for threads during propagate), dispatch by carrier, and
// return the work estimate. The official reads the next link through the
// per-type gclist field; golua54's unified Header.Gray plays both roles.
func (L *State) propagateMark() int {
	g := L.gc
	h := g.Gray
	gc.SetBlack(h) // nw2black (lgc.h:99-100)
	g.Gray = h.Gray
	h.Gray = nil
	switch c := h.Owner.(type) {
	case *value.Object:
		return L.traverseObject(c)
	case *Upvalue:
		return L.traverseUpvalue(c)
	}
	return 0 // unreachable: only object/upvalue carriers ride the gray list
}

// propagateAll mirrors propagateall (lgc.c:680-685): drain the gray list.
func (L *State) propagateAll() int {
	tot := 0
	for L.gc.Gray != nil {
		tot += L.propagateMark()
	}
	return tot
}

// atomicPhase mirrors atomic (lgc.c:1529-1568), reduced to the arms
// golua54 has: save and clear grayagain, mark the RUNNING thread, drain
// the gray list, then drain grayagain — objects a backward barrier grayed
// during propagate plus every thread traversed during GCSpropagate
// (traversethread's re-visit rule, lgc.c:636-637: "the thread can still be
// modified before the end of the cycle, and therefore it must be visited
// again in the atomic phase"). The white flip closes the phase; the
// official's gray==NULL assert then holds by construction (the drain runs
// to the fixpoint and no mutator interleaves inside the step).
//
// Reduced arms (all registered): markvalue(&g->l_registry) + markmt (Phase
// 8 / host-owned), remarkupvals between the two propagatealls — SUBSUMED
// by design #4 (golua54 upvalues ride the Gray list, so their pop re-reads
// the content and the gray-upvalue revisit happens through the normal
// drain), convergeephemerons/clearbyvalues/clearbykeys (GC-005),
// separatetobefnz/markbeingfnz (GC-006), luaS_clearcache (strings are
// Go-owned).
func (L *State) atomicPhase() int {
	g := L.gc
	work := 0
	grayagain := g.Grayagain // save original list (lgc.c:1533-1534)
	g.Grayagain = nil
	// lua_assert(!iswhite(g->mainthread)): restartCollection marked it and
	// propagate blackened it (or it sits gray on grayagain) — never white.
	g.GcState = gc.GCSatomic
	L.markObject(L.threadObj) // mark running thread (lgc.c:1538)
	work += L.propagateAll()  // empties 'gray'
	g.Gray = grayagain
	work += L.propagateAll()               // traverse 'grayagain' (lgc.c:1546-1547)
	g.CurWhite = gc.OtherWhite(g.CurWhite) // flip current white (lgc.c:1566)
	return work
}

// enterSweep mirrors entersweep (lgc.c:1490-1495): the sweep state starts
// at GCSswpallgc with the resume slot walked to the first live object
// (sweepToLive). The official assert (sweepgc == NULL) holds
// structurally: the previous cycle's last transition (sweepStep →
// GCSswpend with the nil list) cleared it.
func (L *State) enterSweep() {
	g := L.gc
	g.GcState = gc.GCSswpallgc
	g.SweepGC = L.sweepToLive(&g.AllGC)
}

// sweepToLive mirrors sweeptolive (lgc.c:855-860): sweep one object at a
// time until a live object is reached (its successor slot returned) or the
// chain is exhausted (nil — the done state). Dead objects freed along the
// way run the same onDead hook as batched sweeps (the official freeobj).
func (L *State) sweepToLive(pp **gc.Header) **gc.Header {
	for {
		old := pp
		next, _ := L.gc.SweepList(pp, 1, sweepOnDead)
		if next == old {
			continue // a dead object was spliced out; same slot, retry
		}
		return next
	}
}

// sweepStep mirrors sweepstep (lgc.c:1572-1586): sweep one batch from the
// resume slot — GCestimate tracks the debt delta (freed bytes lower the
// estimate, lgc.c:1578) — or transition to the next list when the current
// one reports done (nil slot). The official's three lists (allgc, finobj,
// tobefnz) walk in order; golua54's finobj/tobefnz are structurally nil
// until GC-006, so those passes are zero-work transitions.
func (L *State) sweepStep(nextState int, nextList **gc.Header) int {
	g := L.gc
	if g.SweepGC != nil {
		olddebt := g.Ledger.GCDebt
		var count int
		g.SweepGC, count = g.SweepList(g.SweepGC, gcSweepMax, sweepOnDead)
		g.GCestimate += g.Ledger.GCDebt - olddebt // update estimate
		return count
	}
	g.GcState = nextState
	g.SweepGC = nextList
	return 0 // no work done
}

// sweepOnDead is the sweeplist freeobj hook for golua54 carriers: a dead
// thread closes its open upvalues BEFORE going away (the luaE_freethread
// luaF_closeupval mirror, lstate.c:320-327 — the g03 resurrection
// golden), and physical reclamation stays with the Go GC (ADR-0004).
// Finalizer runs arrive with GC-006 (the tobefnz list).
func sweepOnDead(h *gc.Header) {
	if o, ok := h.Owner.(*value.Object); ok {
		if st, ok := o.Payload.(*State); ok {
			st.CloseUpvalues(0) // level 0: close ALL open upvalues
		}
	}
}

// RunUntilState mirrors luaC_runtilstate (lgc.c:1657-1661): run
// singlesteps until the state matches a bit in the mask (bitmask(b) =
// 1<<b, lgc.h:63 — the caller passes 1<<GCSstate).
func (L *State) RunUntilState(mask int) {
	g := L.gc
	for g.GcState >= 0 && mask&(1<<uint(g.GcState)) == 0 {
		L.singlestep()
	}
}

// Collect runs one full GC cycle — the entry point GC-001's tests and the
// Phase 8 host API (lua_gc LUA_GCCOLLECT) consume. GC-002 delegates to
// FullGC, so the GC-001 goldens (exact reclamation, white alternation,
// resurrection, main-thread immunity) hold through the incremental state
// machine instead of a stop-the-world shortcut.
func (L *State) Collect() {
	L.FullGC(false)
}

// FullGC mirrors luaC_fullgc (lgc.c:1735-1747, GC-004 verbatim): the
// emergency flag shapes the finalizer-run and stack-shrink arms (GC-006 /
// KI-017 — inert here), then the KIND dispatches the full cycle —
// `gckind == KGC_INC` runs fullInc, otherwise fullGen (enterinc +
// entergen). Note the dispatch reads gckind directly, NOT isdecGCmodegen:
// a temporary incremental excursion (lastatomic != 0, kind still KGC_INC)
// takes fullInc like any incremental state. The flag clears after either.
func (L *State) FullGC(isEmergency bool) {
	g := L.gc
	if g == nil {
		return
	}
	g.GcEmergency = isEmergency // set flag
	if g.GcKind == gc.KGCInc {
		L.fullInc()
	} else {
		L.fullGen()
	}
	g.GcEmergency = false
}

// fullInc mirrors fullinc (lgc.c:1715-1727): sweep back to white when
// black objects exist (keepinvariant — "sweep all objects to turn them
// back to white"), finish any pending sweep, start a fresh cycle, jump
// straight to the atomic phase, finish it, and park at the pause
// threshold. The official's post-condition assert (GCestimate ==
// gettotalbytes, lgc.c:1724) holds by construction: enteratomic sets the
// estimate to the total and every sweepstep's debt delta tracks the frees.
func (L *State) fullInc() {
	g := L.gc
	if gc.KeepInvariant(g.GcState) { // black objects?
		L.enterSweep() // sweep everything to turn them back to white
	}
	// finish any pending sweep phase to start a new cycle
	L.RunUntilState(1 << gc.GCSpause)
	L.RunUntilState(1 << gc.GCSpropagate) // start new cycle
	g.GcState = gc.GCSenteratomic         // go straight to atomic phase
	L.RunUntilState(1 << gc.GCScallfin)   // run up to finalizers
	L.RunUntilState(1 << gc.GCSpause)     // finish collection
	L.setPause()
}

// --- mark phase -------------------------------------------------------------------

// markValue mirrors markvalue (lgc.c:94-95): collectable values delegate
// to markObject (the official checkliveness is a debug assert). The lazy
// registration net (GC-001 design D) lives inside markObject.
func (L *State) markValue(v value.Value) {
	if o := v.Object(); o != nil {
		L.markObject(o)
	}
}

// markObject mirrors the markobject macro (lgc.c:99: `if (iswhite(t))
// reallymarkobject`) + reallymarkobject's dispatch (lgc.c:297-329). The
// WHITE gate comes first and is load-bearing: gray objects are already
// queued on a gray list (re-linking would corrupt the intrusive chain —
// the official's linkgclist_ assert(!isgray)), black objects are done.
// Strings take the leaf shortcut (set2black — nothing to visit); every
// other carrier joins the gray worklist. The unlinked-object lazy net
// chains first-sight objects with their estimated size (design D: a pure
// constructor has no State context, so an object invisible to the chain
// stays invisible to Lua-level collection until first Lua-visible
// sighting).
func (L *State) markObject(o *value.Object) {
	g := L.gc
	h := &o.GC
	if !h.IsLinked() {
		g.Link(h, sizeOfObject(o), o)
	}
	if !gc.IsWhite(h) {
		return // markobject's iswhite gate
	}
	switch o.Kind() {
	case value.KindString:
		gc.SetBlack(h) // leaf: set2black (lgc.c:299-303)
	default:
		// VTABLE/VTHREAD/VLCL/VCCL/VPROTO (and userdata when the API
		// arrives): linkobjgclist(o, g->gray) (lgc.c:322-325). Prototypes
		// are not GC objects in golua54 (unchained Go structs — TD-005);
		// markProto walks their content directly.
		L.linkGray(h, &g.Gray)
	}
}

// markUpvalue mirrors the UPVAL arm of reallymarkobject (lgc.c:304-312)
// with design decision #4: golua54 upvalues ride the Gray list like every
// other carrier. The official keeps OPEN upvalues off-list gray (revisited
// by the thread or remarkupvals) and closes them black with immediate
// content marking; here the pop re-reads the content (open: the owner's
// live slot; closed: the stored value) AFTER any barrier-skipped write —
// which subsumes the remarkupvals arm (the dangling-gray-upvalue hole
// stays plugged: a SETUPVAL into a gray upvalue needs no barrier, and the
// pop happens before the cycle can end).
func (L *State) markUpvalue(uv *Upvalue) {
	if uv == nil {
		return
	}
	g := L.gc
	h := &uv.GC
	if !h.IsLinked() {
		g.Link(h, upvalueGCSize, uv)
	}
	if !gc.IsWhite(h) {
		return
	}
	L.linkGray(h, &g.Gray)
}

// linkGray mirrors linkgclist_ (lgc.c:148-153): prepend to the list, then
// set2gray. The official assert (!isgray — "cannot be in a gray list")
// holds structurally at every call site: markObject's white gate filters
// gray objects, and the barriers gate on isblack(parent) before graying.
func (L *State) linkGray(h *gc.Header, list **gc.Header) {
	h.Gray = *list
	*list = h
	gc.SetGray(h) // now it is gray
}

// traverseObject runs on gray-list pop (propagateMark already turned the
// carrier black) — the official propagatearm dispatch (lgc.c:668-676).
// Work estimates follow the official traverse counting calibers, Go-ized
// (they pace the debt arithmetic; correctness rides the color dance).
func (L *State) traverseObject(o *value.Object) int {
	switch o.Kind() {
	case value.KindTable:
		t, ok := o.Payload.(*table.Table)
		if !ok {
			return 0
		}
		if mt := t.Metatable(); mt != nil {
			// traversetable marks the metatable (lgc.c:545); Wrap gives
			// the object, the lazy net chains it.
			L.markObject(mt.Wrap().Object())
		}
		// Strong arm (traversestrongtable, lgc.c:523-539): every live
		// entry's key and value. Official work: 1 + alimit +
		// 2*allocsizenode; golua54 estimate: 1 + 2×(live entries). Weak
		// modes ('k'/'v', allweak/ephemeron) are GC-005.
		count := 0
		t.Traverse(func(k, v value.Value) {
			L.markValue(k)
			L.markValue(v)
			count++
		})
		L.genLink(&o.GC) // the official's tail call (lgc.c:538)
		return 1 + 2*count
	case value.KindFunction:
		f, ok := o.Payload.(*Function)
		if !ok || f.Closure == nil {
			return 1 // native leaf (traverseCclosure: 1 + nupvalues; golua54 natives carry none)
		}
		// traverseLclosure (lgc.c:610-618): 1 + nupvalues — the proto
		// object marking becomes the direct content walk (protos are not
		// GC objects; traverseproto's caliber, Go-ized).
		work := 1
		for _, uv := range f.Closure.Upvalues {
			L.markUpvalue(uv)
			work++
		}
		return work + L.markProto(f.Closure.Proto)
	case value.KindThread:
		st, ok := o.Payload.(*State)
		if !ok {
			return 0
		}
		return L.traverseThread(st)
	}
	return 0 // strings never ride the gray list (markObject blackened them)
}

// traverseUpvalue runs on gray-list pop: mark the upvalue's content —
// open: the owner's live stack slot (the read follows Owner like every
// upvalue access, probe x10/p06); closed: the stored value. (The official
// marks content inside reallymarkobject; design #4 defers it to the pop,
// which re-reads after any barrier-skipped write.)
func (L *State) traverseUpvalue(uv *Upvalue) int {
	if uv.StackIdx != slotNone {
		L.markValue(uv.Owner.Get(uv.StackIdx))
	} else {
		L.markValue(uv.Value)
	}
	return 1
}

// traverseThread mirrors traversethread (lgc.c:633-658): link the thread
// to grayagain when it must be re-visited in the atomic phase — "threads
// have no barriers": in incremental mode every thread traversed during
// GCSpropagate returns (the thread can still be modified before the end of
// the cycle, lgc.c:627-630), and in generational mode every OLD thread
// returns regardless of the phase (GC-004's isold arm, lgc.c:633-637: an
// old thread "is not new (which can only happen in generational mode)" —
// stack writes carry no barrier, so the watch is permanent). Then mark the
// live stack and the open-upvalue chain ("open upvalues cannot be
// collected", lgc.c:644-645), and in the atomic state nil-clear the dead
// stack slice [top, len) so stale slots hold no references (lgc.c:649-650;
// the official clears to stack_last+EXTRA_STACK — Go slices own the bound).
// luaD_shrinkstack has no counterpart (KI-017: boundaries never shrink)
// and the twups relink (lgc.c:651-655) is absorbed by design #4 (no twups
// registry). Work: official 1+stacksize, golua54 estimate 1+top.
func (L *State) traverseThread(st *State) int {
	g := L.gc
	if gc.IsOld(&st.threadObj.GC) || g.GcState == gc.GCSpropagate {
		L.linkGray(&st.threadObj.GC, &g.Grayagain)
	}
	for i := 0; i < st.top; i++ {
		L.markValue(st.stack[i])
	}
	for _, uv := range st.openupvals {
		L.markUpvalue(uv)
	}
	if g.GcState == gc.GCSatomic { // final traversal
		for i := st.top; i < len(st.stack); i++ {
			st.stack[i] = value.Nil()
		}
	}
	return 1 + st.top
}

// genLink mirrors genlink (lgc.c:429-438, verbatim): the post-traverse
// list discipline for the generational age scheme. A container that takes
// writes (table, userdata) is re-linked ONLY when it still needs watching:
// G_TOUCHED1 goes back on grayagain (set2gray rides the link — correctgraylist
// then advances it to G_TOUCHED2 and keeps it watched); G_TOUCHED2 advances
// to G_OLD and leaves the list (the object went quiet for one cycle);
// everything else needs no link-back ("more efficient to avoid adding
// elements that will be removed"). In incremental mode every age is G_NEW
// (whitelist caliber), so genLink is a no-op — the TOUCHED ages only exist
// in generational mode (barrierback_'s isold arm).
//
// lua_assert(isblack(o)): the call site is the propagate pop (propagateMark
// blackens before traversing) — structurally true here. The official's other
// call sites are the weak-table traversals (lgc.c:518, GC-005 — weak tables
// are not implemented yet) and traverseudata (lgc.c:574 — userdata GC
// objects arrive with the userdata API).
func (L *State) genLink(h *gc.Header) {
	if gc.Age(h) == gc.GTouched1 { // touched in this cycle?
		L.linkGray(h, &L.gc.Grayagain) // link it back in 'grayagain'
	} else if gc.Age(h) == gc.GTouched2 {
		gc.ChangeAge(h, gc.GTouched2, gc.GOld) // advance age
	}
}

// markProto walks a prototype's markable content (official traverseproto
// caliber, Go-ized: the k[] literals and the nested p[] children — the
// source string and locvar names are plain Go strings, not objects).
// Prototypes are NOT GC objects in golua54 (unchained Go structs; TD-005
// registered deviation), so there is no proto object to mark and the
// walk recurses directly. Returns the work estimate (official:
// 1+sizek+sizeupvalues+sizep+sizelocvars; golua54: 1+lits+subs).
func (L *State) markProto(p ProtoInfo) int {
	gp, ok := p.(GCProto)
	if !ok {
		return 0 // proto without the GC view: literals stay invisible
	}
	work := 1
	for _, lit := range gp.GCLiterals() {
		L.markValue(lit)
		work++
	}
	for _, sub := range gp.GCChildProtos() {
		if sub != nil {
			work += L.markProto(sub)
		}
	}
	return work
}

// --- write barriers ----------------------------------------------------------------

// barrierForward mirrors the luaC_barrier / luaC_barrier_ chain (lgc.h:
// 175-180 call-site macros + lgc.c:208-223): a BLACK parent taking in a
// WHITE collectable child either marks the child now (keepinvariant
// states — restore "black never points to white") or, during incremental
// sweep, demotes the parent to white (makewhite — later barriers skip it
// because isblack fails, and the child is re-marked by the next cycle,
// which starts from the all-white heap).
//
// States 7-8 (callfin/pause) fall into the makewhite branch exactly like
// the official release build (the debug assert would flag state 7; GC-002
// has no finalizers, making callfin a single zero-work step).
//
// The GC-004 generational arms (lgc.c:208-223, verbatim): in the
// keepinvariant branch, an OLD parent taking in a white child ages the
// child G_OLD0 ("restore generational invariant" — the child is now part
// of the old generation's protection: OLD0 -> OLD1 next cycle -> OLD, by
// which time anything it points to is old too). In the sweep-phase branch
// only KGC_INC demotes the parent (makewhite); KGC_GEN does NOTHING — its
// sweep does not distinguish whites from deads (the official's comment).
//
// Sites (the official matrix): OP_SETUPVAL (lvm.c:1254 — SetUpvalue),
// luaF_closeupval (lfunc.c:204 — CloseUpvalues), pushclosure's defensive
// per-upvalue barrier (lvm.c:814 — a no-op in golua54: the new closure is
// white and no step site runs inside the fill loop), luaF_initupvals
// (lfunc.c:56 — likewise white-at-birth). Host-API sites (lapi.c) arrive
// with Phase 8; parser sites (lparser.c) have no counterpart (compilation
// runs outside the stepping loop and protos are not GC objects).
func (L *State) barrierForward(parent *gc.Header, child value.Value) {
	// Macro conditions: iscollectable(child) && isblack(parent) &&
	// iswhite(child). An unlinked child (Marked == 0) reads as non-white
	// and skips — consistent with the lazy net (an invisible object needs
	// no protection; the Go GC owns it).
	g := L.gc
	if g == nil || !gc.IsBlack(parent) {
		return
	}
	o := child.Object()
	if o == nil || !gc.IsWhite(&o.GC) {
		return
	}
	if gc.KeepInvariant(g.GcState) {
		L.markObject(o) // reallymarkobject(v): restore the invariant
		if gc.IsOld(parent) {
			// GC-004: the old parent now points to a young child — age the
			// child G_OLD0 ("restore generational invariant", lgc.c:215-218).
			// The official's lua_assert(!isold(v)) holds by the white⇒young
			// invariant: whitelist and sweepgen's !isold dead assert leave no
			// white object above G_SURVIVAL.
			gc.SetAge(&o.GC, gc.GOld0)
		}
	} else if g.GcKind == gc.KGCInc {
		gc.SetWhite(parent, g.CurWhite) // makewhite: avoid other barriers
	}
	// KGC_GEN sweep phase: NOTHING — its sweep does not distinguish whites
	// from deads (lgc.c:222 comment).
}
