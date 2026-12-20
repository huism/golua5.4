package runtime

import (
	"strings"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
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
	// gcFinMax is GCFINMAX (lgc.c:35): finalizers run per GCScallfin batch.
	gcFinMax = 10
	// gcFinalizeCost is GCFINALIZECOST (lgc.c:36): work charged per finalized
	// object (pace the debt arithmetic; the official's own caliber).
	gcFinalizeCost = 50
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
	// KindUserdata (STD-007) and any unlisted kind: the official sizeudata
	// counts the Udata0 header + payload bytes; golua54's payload is a
	// Go-owned pointer (the bytes live on the Go heap — userdata.go's
	// caliber note), so the ledger counts the object base only.
	return gc.SizeObjectBase
}

// ClosureMemoryEstimate returns the creation-time memory estimate of a
// closure over a proto with nUpvalues descriptors, of which nNewUpvalues
// instack descriptors would create a fresh open upvalue: the sizeOfObject
// function caliber (object base + function base + descriptor bytes) plus
// the birth charge each new open upvalue carries (FindUpvalue links
// immediately). The SEC-002 OP_CLOSURE probe uses it — the closure object
// itself charges lazily (its Link runs at the next marking traversal), so
// the probe is the only gate at creation time. The calibers live here;
// the VM cannot reach the private sizes.
func ClosureMemoryEstimate(nUpvalues, nNewUpvalues int) int64 {
	return int64(gc.SizeObjectBase + functionBase + nUpvalues*8 + nNewUpvalues*upvalueGCSize)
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

// NewString creates a string value and registers it with the group — the
// creation-side mirror of the official string path (GC-008, CONF-001):
// luaS_newlstr -> internshrstr (miss) -> createstrobj -> luaC_newobj =>
// `g->GCdebt += sizelstring(l)` (lmem.c:212; lstring.h:26), with
// luaC_newobjdt's eager allgc insert (lgc.c:258-268) — the table analogue
// being OP_NEWTABLE's Join-at-creation. The eager chain also dedups the
// lazy net's charge: markObject's string arm and isCleared's string arm
// skip Link for an already-chained object (the IsLinked guard), so every
// string is charged exactly once — at creation here, or at first
// collector sight for the creation sites that do not route through it
// (registered caliber, gc-memory.md TD-005).
//
// Why creation-side charging is load-bearing: the official collector
// paces on debt, and debt is charged at EVERY string creation — so a
// loop that only builds and discards strings still steps the collector
// and runs finalizers (the official suite's gc.lua GC1/GC2, gc.lua:57-96;
// gc.lua:68 spins on `repeat u = tostring(i) .. tostring(i) until
// finish`). The lazy net alone never sees such strings (the collector
// reaches only strings something references), so string-only churn left
// the debt at or below zero and CheckGC never stepped — the hang the
// CONF-001 official-suite run hit at gc.lua:68.
//
// Registered caliber deviations (gc-memory.md TD-005(3)/(7)): the
// official charges only on intern misses and golua54 does not intern
// (every creation is a miss); the size is the Go-side structural
// estimate (sizeOfObject: SizeObjectBase + len, NUL dropped), not the C
// offsetof. Both deviations run conservative: the collector steps at
// least as often as the official one.
func (L *State) NewString(s string) value.Value {
	v := value.Str(s)
	g := L.gc
	if g == nil {
		return v // no group: nothing Lua-managed (CheckGC's posture)
	}
	o := v.Object()
	if o == nil {
		return v // unreachable for KindString; defensive
	}
	h := &o.GC
	if !h.IsLinked() {
		g.Link(h, sizeOfObject(o), o)
	}
	return v
}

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
// allocation-failure model has no OOM-retry emergency path; the GCScallfin
// arm lifts it for the duration of a finalizer batch ("ok collections
// during finalizers", lgc.c:1637). The GCSswpend checkSizes (string-table
// shrink, lgc.c:875-884) has no golua54 counterpart (the string table is
// Go-owned). The GCScallfin arm (lgc.c:1632-1645, GC-006): while tobefnz is
// non-empty and the C-call budget allows, run a batch of at most gcFinMax
// finalizers and charge gcFinalizeCost work units each (the state STAYS at
// GCScallfin across batches); otherwise finish the collection.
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
		// call remaining finalizers (lgc.c:1632-1645, GC-006)
		if g.Tobefnz != nil && !g.GcEmergency && L.checkMinStack() {
			g.GcStopEm = false // ok collections during finalizers
			return L.runAfewFinalizers(gcFinMax) * gcFinalizeCost
		}
		g.GcState = gc.GCSpause // no more finalizers / emergency / no stack
		return 0
	}
	return 0 // unreachable: the nine states are exhaustively covered
}

// restartCollection mirrors restartcollection (lgc.c:399-410): clear the
// gray lists and mark the root set. The official marks the main thread, the
// registry (markvalue(g, &g->l_registry), lgc.c:406), the global-metatable
// array (markmt) and being-finalized objects (markbeingfnz, lgc.c:408 —
// "mark any finalizing object left from previous cycle"). golua54 now has the
// registry (STD-006) and marks it; the stdlib metatables are host-owned Go
// objects outside the chain (the StringMeta slot is marked by atomicPhase's
// markmt arm instead), but the tobefnz carry-over is real — a cycle that
// parked at GCSpause with finalizers still pending (the checkMinStack or
// gcemergency gate of GCScallfin) leaves them for the next cycle's restart to
// mark. The running thread is NOT a root here — the official marks it inside
// atomic() (lgc.c:1538), and atomicPhase mirrors that split.
func (L *State) restartCollection() {
	g := L.gc
	// cleargraylists (lgc.c:394-397): reset every gray list. The weak tables
	// riding Weak/AllWeak/Ephemeron are gray from the previous cycle's atomic;
	// unlinking them here is safe because the inter-cycle sweep recolored each
	// survivor to the current white (SweepList's `(marked &^ maskGCBits)|white`),
	// so the next cycle's root marking re-grays them (w17 multi-cycle stability).
	g.Gray = nil
	g.Grayagain = nil
	g.Weak = nil
	g.AllWeak = nil
	g.Ephemeron = nil
	L.markObject(L.mainthread.threadObj) // markobject(g, g->mainthread)
	// markvalue(g, &g->l_registry) (lgc.c:406, STD-006): the registry is a
	// group-level root — marking it roots the global table, package.loaded /
	// package.preload and the _CLIBS list against every collection.
	if reg := L.Registry(); reg != nil {
		L.markObject(reg.Wrap().Object())
	}
	L.markBeingFnz() // markbeingfnz: finalizers left over (GC-006)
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

// atomicPhase mirrors atomic (lgc.c:1529-1571), reduced to the arms golua54
// has. The official order (verbatim): save and clear grayagain; mark the
// RUNNING thread; drain gray; drain grayagain — the re-visit list (threads
// traversed during propagate, barrier-grayed parents, and every weak table,
// which links itself onto Weak/AllWeak/Ephemeron during this drain);
// convergeephemerons to a fixpoint; clearbyvalues on Weak and AllWeak (BEFORE
// the finalizer arm); the GC-006 resurrection arm (separatetobefnz,
// markbeingfnz, propagateall, second convergeephemerons — gcfin.go);
// clearbykeys on Ephemeron and AllWeak (dead keys); clearbyvalues on the
// saved weak/allweak heads; flip the current white.
//
// Reduced arms: markvalue(&g->l_registry) (Phase 8 / host-owned — the
// registry itself is TD-005(6)), remarkupvals between the two propagatealls
// — SUBSUMED by design #4 (golua54 upvalues ride the Gray list, so their pop
// re-reads the content and the gray-upvalue revisit happens through the
// normal drain), luaS_clearcache (strings are Go-owned). The markmt arm
// landed with STD-002 (the string type's default metatable slot; tables
// carry per-object metatables traversed by traverseObject, userdata's slot
// arrives with its library).
func (L *State) atomicPhase() int {
	g := L.gc
	work := 0
	grayagain := g.Grayagain // save original list (lgc.c:1533-1534)
	g.Grayagain = nil
	// lua_assert(g->ephemeron == NULL && g->weak == NULL) (lgc.c:1535): holds
	// structurally — restartCollection's cleargraylists reset them and nothing
	// links a weak table before the atomic phase.
	// lua_assert(!iswhite(g->mainthread)): restartCollection marked it and
	// propagate blackened it (or it sits gray on grayagain) — never white.
	g.GcState = gc.GCSatomic
	L.markObject(L.threadObj) // mark running thread (lgc.c:1538)
	// markvalue(g, &g->l_registry) (lgc.c:1540, STD-006 — "registry and global
	// metatables may be changed by API"): the registry table is a group-level
	// root; marking it roots the global table, package.loaded/preload and the
	// _CLIBS list. The official marks it BEFORE markmt (lgc.c:1540-1541).
	if reg := L.Registry(); reg != nil {
		L.markObject(reg.Wrap().Object())
	}
	// markmt (lgc.c:335-339, called at :1541 — "registry and global
	// metatables may be changed by API"): the official marks every per-type
	// default metatable G(L)->mt[]. golua54's populated slot is the string
	// one (STD-002); markobjectN is the nil-guarded markobject (lgc.c:105),
	// so the white-gated markObject is the exact mirror. The slot is written
	// only at library-open time (no barrier needed — the official default
	// arm of lua_setmetatable has none either).
	if mt := L.StringMetatable(); mt != nil {
		L.markObject(mt.Wrap().Object())
	}
	work += L.propagateAll() // empties 'gray'
	g.Gray = grayagain
	work += L.propagateAll() // traverse 'grayagain' (lgc.c:1546-1547); weak tables link here
	// At this point all strongly accessible objects are marked.
	L.convergeEphemerons() // white->white ephemeron fixpoint (lgc.c:1548)
	// Clear values from weak tables, before checking finalizers (lgc.c:1550-1551).
	L.clearByValues(&g.Weak, nil)
	L.clearByValues(&g.AllWeak, nil)
	origWeak, origAll := g.Weak, g.AllWeak // resurrected heads (lgc.c:1552)
	// --- GC-006 resurrection arm (lgc.c:1553-1560) ---
	L.separateToBeFnz(false) // separatetobefnz(g, 0): move white finobj objects
	work += L.markBeingFnz() // markbeingfnz: mark objects that will be finalized
	work += L.propagateAll() // remark, to propagate 'resurrection'
	L.convergeEphemerons()   // second convergeephemerons (resurrected ephemerons)
	// --- remove dead objects from weak tables (lgc.c:1561-1562) ---
	L.clearByKeys(&g.Ephemeron)
	L.clearByKeys(&g.AllWeak)
	// Clear values from resurrected weak tables (lgc.c:1564-1565): the
	// official walks the segment [g->weak, origweak) — a table that
	// re-linked itself onto the weak list during the resurrection
	// propagation sits ahead of origweak and gets cleared here; a no-op
	// while the heads are unchanged (clearbyvalues, lgc.c:748-767).
	L.clearByValues(&g.Weak, origWeak)
	L.clearByValues(&g.AllWeak, origAll)
	// luaS_clearcache (lgc.c:1566): strings are Go-owned — no hash cache.
	g.CurWhite = gc.OtherWhite(g.CurWhite) // flip current white (lgc.c:1567)
	// lua_assert(g->gray == NULL): the drain runs to the fixpoint and no
	// mutator interleaves inside the step, so it holds by construction.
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
// Finalizer runs are NOT here: the official freeobj never calls __gc —
// finalized objects ride the tobefnz list and GCTM runs them post-sweep
// (GC-006, lgc.c:913; gcfin.go).
//
// SEC-001: a reclaimed thread also releases its live-coroutine slot —
// the official reclaims unanchored threads (g03/f13 goldens), so the
// group's coroutine budget must not count a thread the collector has
// already freed. The release is idempotent (the threadCounted bool): a
// thread that finished earlier released its slot at the finish.
func sweepOnDead(h *gc.Header) {
	if o, ok := h.Owner.(*value.Object); ok {
		if st, ok := o.Payload.(*State); ok {
			st.CloseUpvalues(0) // level 0: close ALL open upvalues
			st.releaseThreadCount()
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
	// Light userdata (STD-009): the official LUA_TLIGHTUSERDATA is a bare
	// pointer with no GC header — reallymarkobject never sees it and the
	// collector never traces it (lobject.h; luaC objects only). The token
	// object stays OUT of the Lua-layer chain entirely: no ledger cost, no
	// traversal, and weak-table keys of this kind clear on the next cycle
	// exactly as in the official (an unmarked key is dead to traversetable).
	// Reclamation rides the Go GC through the owning field (Upvalue.idObj
	// and any user-held Value).
	if o.Kind() == value.KindLightUserdata {
		return
	}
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
		// Weak-mode dispatch (traversetable, lgc.c:548-566). The mode is read
		// RAW from the metatable every traversal — 5.4.9 Tables carry no weak
		// bits and golua54 has no TM cache to invalidate.
		weakkey, weakvalue, weak := L.weakMode(t)
		if !weak {
			// Strong arm (traversestrongtable, lgc.c:523-539): every live
			// entry's key and value. Official work: 1 + alimit +
			// 2*allocsizenode; golua54 estimate: 1 + 2×(live entries).
			// markkey rides the retained key objects (GC-009): strings are
			// marked through their birth object (the official node holds
			// the TString itself — iscleared's string-arm caliber),
			// references through their own object; int/float/bool keys are
			// non-collectable (keyObj nil). Array values are marked (holes
			// no-op). The old content-reconstruction caliber is gone — no
			// per-cycle fresh-object charge (TD-005(3) superseded).
			count := 0
			t.ForEachGC(
				func(v value.Value) { // array part
					L.markValue(v)
					count++
				},
				func(keyObj *value.Object, val value.Value) { // hash part
					if keyObj != nil {
						L.markObject(keyObj) // markkey
					}
					L.markValue(val)
					count++
				},
			)
			L.genLink(&o.GC) // the official's tail call (lgc.c:538)
			return 1 + 2*count
		}
		switch {
		case !weakkey:
			L.traverseWeakvalue(t, o) // weak VALUE: strong keys, weak values
		case !weakvalue:
			L.traverseEphemeron(t, o) // weak KEY: ephemeron
		default:
			// all-weak (kv): traversetable links WITHOUT marking entries
			// (both sides are weak — alive only if reachable otherwise);
			// "must visit again its metatable" in propagate, "must clear
			// collected entries" in atomic (lgc.c:559-563).
			if L.gc.GcState == gc.GCSpropagate {
				L.linkGray(&o.GC, &L.gc.Grayagain)
			} else {
				L.linkGray(&o.GC, &L.gc.AllWeak)
			}
		}
		// Uniform work estimate (traversetable's tail return, lgc.c:565):
		// 1 + alimit + 2*sizenode, independent of the weak arm taken.
		return 1 + t.ArrayLen() + 2*t.HashLen()
	case value.KindFunction:
		f, ok := o.Payload.(*Function)
		if !ok || f.Closure == nil {
			// traverseCclosure (lgc.c:599-604): 1 + nupvalues — the native's
			// C-closure upvalue slots (Function.Upvals; the math random family
			// carries the shared RanState userdata, KI-030) are marked as plain
			// values. Empty for every other native — the common case.
			work := 1
			for _, up := range f.Upvals {
				L.markValue(up)
				work++
			}
			return work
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
	case value.KindUserdata:
		// traverseudata (lgc.c:569-577, STD-007): mark the per-object
		// metatable (markobjectN — the nil-guarded mark, so the explicit
		// check mirrors it), then the uv[] user values (STD-009 — every
		// Lua-visible userdata carries nuvalue=0 today, so the loop is a
		// no-op until the Phase 10 host creation API lands), then genlink.
		// The payload is Go-owned — userdata.go's caliber note: work = 1 +
		// uv slots.
		if mt := UserdataMetatable(value.Ref(o)); mt != nil {
			L.markObject(mt.Wrap().Object())
		}
		if u, ok := o.Payload.(*UserDataObj); ok {
			for _, uv := range u.UVals {
				L.markValue(uv)
			}
		}
		L.genLink(&o.GC)
		return 1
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
// luaD_shrinkstack's counterpart runs in the atomic arm below (skipped only
// in an emergency cycle, lgc.c:647-648), and the twups relink (lgc.c:
// 651-655) is absorbed by design #4 (no twups registry). Work: official
// 1+stacksize, golua54 estimate 1+top.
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
		if !g.GcEmergency {
			// luaD_shrinkstack (lgc.c:648): "do not change stack in
			// emergency cycle" — a thread that overflowed earlier in the
			// cycle gets its stack restored here too, not only at the
			// pcall/finishpcallk error boundaries (ldo.c:710/989).
			st.shrinkStack()
		}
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

// --- weak tables & ephemerons (GC-005) ---------------------------------------
//
// 5.4.9 derives a table's weakness from its metatable's __mode on EVERY
// traversal (traversetable, lgc.c:542-567): a Table carries NO weak bits
// (lobject.h:737-747 — `flags` is the TM-absence cache, bit 7 is BITRAS), and
// there is no TM cache to invalidate because golua54 has no gfasttm
// absence-bit cache — a late-added __mode is automatically visible (the
// official's invalidateTMcache, ltable.h:23, has no counterpart). Three weak
// shapes exist, each with its own traversal arm and atomic clearing:
//
//	__mode with 'v' only -> weak VALUE:  keys strong (markkey), values weak
//	                                 (cleared when white)      [traverseweakvalue]
//	__mode with 'k' only -> weak KEY (ephemeron): keys weak,
//	                                 values strong while key lives [traverseephemeron]
//	__mode with both     -> all-weak:    both weak; an entry clears when
//	                                 either side dies          [link-only + clearby*]
//
// The official's three gray lists (g->weak / g->allweak / g->ephemeron) are
// gc.Group.Weak / AllWeak / Ephemeron. They are consumed inside the atomic
// phase (clearbyvalues before the finalizer arm, clearbykeys after it) and
// coalesced into grayagain by correctgraylists after a generational sweep
// (lgc.c:1208-1217); cleargraylists (lgc.c:394-397) resets them on restart.

// shortModeLen is LUAI_MAXSHORTLEN (luaconf.h:216). traversetable's weak-mode
// test requires ttisshrstring(mode) (lgc.c:549): a __mode longer than this is
// a long string and is IGNORED — the table stays strong. golua54 strings are
// Go slices (no interned short/long distinction), so the caliber is the length
// itself (probe w10: 39/40 chars weak, 41 chars strong).
const shortModeLen = 40

// weakMode reports the table's weak dispatch from its metatable's __mode
// (traversetable, lgc.c:548-556). ok is false when the table is strong: no
// metatable, __mode is not a string, __mode is a long string (> shortModeLen),
// or __mode contains neither 'k' nor 'v'. The mode characters use strchr
// semantics — searched at ANY position, not just a prefix (probe w11:
// "kx"/"vk"/"xkv" all weak). The mode is read RAW on every traversal (no
// weak-bit caching, no TM cache).
func (L *State) weakMode(t *table.Table) (weakkey, weakvalue, ok bool) {
	mt := t.Metatable()
	if mt == nil {
		return false, false, false
	}
	mode := mt.Get(value.Str("__mode"))
	if mode.Kind() != value.KindString {
		return false, false, false // non-string __mode (e.g. a number) -> strong
	}
	s := mode.Str()
	if len(s) > shortModeLen {
		return false, false, false // long string: ttisshrstring fails -> strong
	}
	weakkey = strings.IndexByte(s, 'k') >= 0
	weakvalue = strings.IndexByte(s, 'v') >= 0
	return weakkey, weakvalue, weakkey || weakvalue
}

// isCleared mirrors iscleared (lgc.c:185-192) for a value, reference key, or
// retained string key (GC-009 — ClearKeys passes the table's retained key
// object as a Ref): it reports whether the object is collectable AND
// currently white (so clearbyvalues/clearbykeys will remove it).
// Non-collectable values (Object()==nil: int/float/bool/nil) are never
// cleared. STRINGS ARE VALUES — never weak: they are marked here (the lazy
// net chains them, exactly like the official's markobject arm) and reported
// not-cleared (probe w06). Reference objects are cleared exactly when white.
// An UNCHAINED object reads non-white (Marked == 0) and is therefore never
// cleared — which is why weak-table reference children are eagerly registered
// at store time (RegisterTableStore).
func (L *State) isCleared(v value.Value) bool {
	o := v.Object()
	if o == nil {
		return false // non-collectable
	}
	if v.Kind() == value.KindString {
		L.markObject(o) // iscleared's string arm: markobject + return 0
		return false
	}
	return gc.IsWhite(&o.GC)
}

// valIsWhite mirrors valiswhite (iscollectable(v) && iswhite(gcvalue(v))): a
// pure whiteness check with NO marking — traverseephemeron's array/value arms
// call it before a separate reallymarkobject. Non-collectable values and
// unlinked objects read non-white.
func (L *State) valIsWhite(v value.Value) bool {
	o := v.Object()
	return o != nil && gc.IsWhite(&o.GC)
}

// traverseWeakvalue mirrors traverseweakvalue (lgc.c:446-466): a weak-VALUE
// table marks its (STRONG) keys and detects white values, then links itself for
// the atomic phase. Keys are marked (markkey — strong, they stay alive while
// the table lives; GC-009: string keys ride their retained birth object —
// the official's markkey colors the node's TString itself); values are NOT
// marked (weak) — a white value sets hasclears.
// The array part is never traversed here ("it is not worth traversing it now
// just to check", lgc.c:450-451): an existing array part conservatively sets
// hasclears (the official reads h->alimit; golua54 reads ArrayLen). Linking:
// GCSatomic && hasclears -> Weak (clearbyvalues will sweep its values);
// otherwise -> Grayagain (re-traverse in the atomic phase).
func (L *State) traverseWeakvalue(t *table.Table, o *value.Object) {
	g := L.gc
	hasclears := t.ArrayLen() > 0
	t.ForEachGC(nil, func(keyObj *value.Object, val value.Value) {
		if keyObj != nil {
			L.markObject(keyObj) // markkey: strong keys are marked (white-gated)
		}
		// non-reference keys (int/float/bool/string) are never cleared.
		if !hasclears && L.isCleared(val) {
			hasclears = true // a white value: the table will have to be cleared
		}
	})
	if g.GcState == gc.GCSatomic && hasclears {
		L.linkGray(&o.GC, &g.Weak) // has to be cleared later
	} else {
		L.linkGray(&o.GC, &g.Grayagain) // must re-traverse it in the atomic phase
	}
}

// traverseEphemeron mirrors traverseephemeron (lgc.c:480-519): a weak-KEY
// (ephemeron) table. Returns true iff any object was marked during this
// traversal (convergence must continue). ARRAY values that are white are marked
// (integer keys are non-collectable). HASH entries: a dead (white reference)
// key sets hasclears — plus hasww when its value is also white; a string key
// is MARKED by iscleared's string arm (GC-009 — the retained birth object)
// and, like any marked key, keeps its STRONG value, so a white value is
// marked. Linking: GCSpropagate -> Grayagain (re-traverse in atomic);
// hasww -> Ephemeron (re-propagate: the white key may turn black); hasclears ->
// AllWeak (may have to clean white keys); otherwise -> genLink (generational
// watch discipline, lgc.c:518 — the weak genlink site GC-004 registered).
//
// The official's 'inv' reverse-order parameter is a convergence SPEEDUP for
// chains within one table (convergeephemerons flips dir each round); golua54
// converges in forward order — the fixpoint loop is order-independent.
func (L *State) traverseEphemeron(t *table.Table, o *value.Object) bool {
	g := L.gc
	marked := false
	hasclears := false
	hasww := false
	t.ForEachGC(
		func(v value.Value) { // array part: mark white values
			if L.valIsWhite(v) {
				marked = true
				L.markValue(v) // reallymarkobject
			}
		},
		func(keyObj *value.Object, val value.Value) { // hash part (live entries)
			if keyObj != nil && keyObj.Kind() == value.KindString {
				// iscleared's string arm (lgc.c:186-193): a string key is
				// MARKED (never cleared) and keeps its value strong (GC-009
				// — the retained birth object, yielded by ForEachGC).
				L.markObject(keyObj)
				if L.valIsWhite(val) {
					marked = true
					L.markValue(val) // reallymarkobject
				}
			} else if keyObj != nil && gc.IsWhite(&keyObj.GC) {
				// iscleared(key): the key is not marked (yet)
				hasclears = true
				if L.valIsWhite(val) {
					hasww = true // white-key -> white-value entry
				}
			} else if L.valIsWhite(val) {
				// key marked (or non-collectable); value not marked yet
				marked = true
				L.markValue(val) // reallymarkobject
			}
			// dead entries (nil value) are skipped by ForEachGC; the
			// official clearkey(n) for them is a no-op in golua54.
		},
	)
	switch {
	case g.GcState == gc.GCSpropagate:
		L.linkGray(&o.GC, &g.Grayagain) // must re-traverse it in the atomic phase
	case hasww:
		L.linkGray(&o.GC, &g.Ephemeron) // have to propagate again
	case hasclears:
		L.linkGray(&o.GC, &g.AllWeak) // may have to clean white keys
	default:
		L.genLink(&o.GC) // check whether the collector still needs to see it
	}
	return marked
}

// convergeEphemerons mirrors convergeephemerons (lgc.c:695-715): ephemeron
// tables with white->white entries must be re-propagated to a fixpoint — a key
// that was white in one round may turn black in another (via a different table's
// marking), which then keeps its value alive. Each round blackens every queued
// table (nw2black) and re-traverses it; a table that marks anything forces a
// propagateall and another round. The official flips the traversal direction
// each round to speed up chain convergence; golua54 converges in forward order.
func (L *State) convergeEphemerons() {
	g := L.gc
	changed := true
	for changed {
		changed = false
		next := g.Ephemeron
		g.Ephemeron = nil
		for next != nil {
			h := next
			next = h.Gray  // getgclist(h)
			gc.SetBlack(h) // nw2black
			if obj, ok := h.Owner.(*value.Object); ok {
				if tbl, ok := obj.Payload.(*table.Table); ok {
					if L.traverseEphemeron(tbl, obj) {
						L.propagateAll()
						changed = true
					}
				}
			}
			// defensive: only table carriers ride the ephemeron list
		}
	}
}

// clearByValues mirrors clearbyvalues (lgc.c:748-766): for every table on the
// weak list rooted at *list (stopping before the sentinel `until`), clear the
// entries whose VALUE is collectable-white. The official walks `for (; l != f;
// l = gclist)`; golua54 walks the Header.Gray chain. The list head is NOT
// cleared here (cleargraylists/correctgraylists own that).
func (L *State) clearByValues(list **gc.Header, until *gc.Header) {
	for l := *list; l != nil && l != until; l = l.Gray {
		if obj, ok := l.Owner.(*value.Object); ok {
			if tbl, ok := obj.Payload.(*table.Table); ok {
				tbl.ClearValues(L.isCleared)
			}
		}
	}
}

// clearByKeys mirrors clearbykeys (lgc.c:729-740): for every table on the weak
// list, clear the entries whose KEY is collectable-white (hash part only — the
// array is untouched, integer keys being non-collectable). String keys are
// never cleared but ARE marked — iscleared's string arm runs through the
// retained key object (GC-009; table.ClearKeys). Walks the whole list (the
// official clearbykeys has no sentinel).
func (L *State) clearByKeys(list **gc.Header) {
	for l := *list; l != nil; l = l.Gray {
		if obj, ok := l.Owner.(*value.Object); ok {
			if tbl, ok := obj.Payload.(*table.Table); ok {
				tbl.ClearKeys(L.isCleared)
			}
		}
	}
}

// RegisterTableStore eagerly chains the reference-kind children of a grouped
// table store — GC-001's registered deferral, now REQUIRED: weak-table dead-key
// detection reads a child's color, and an UNCHAINED object reads non-white
// (Marked == 0), so isCleared would report it never-cleared and a dead entry
// would leak. Chaining reference children at store time gives them a meaningful
// birth color. Host-owned tables (GCGroup() == nil) are Go GC territory and are
// skipped. Strings are NOT chained here: key strings are retained by the
// table itself (hkeysObj — GC-009) and marked through the iscleared string
// arm at traversal/clearing; value strings ride markObject's lazy net at
// first sight. Neither is ever cleared. Non-collectables have no object.
// The Link is idempotent for objects already chained at Wrap (the common
// VM case).
func (L *State) RegisterTableStore(t *table.Table, k, v value.Value) {
	g := t.GCGroup()
	if g == nil {
		return // host-owned: Go GC territory
	}
	L.registerChildIn(g, k)
	L.registerChildIn(g, v)
}

// RegisterTableSetList is RegisterTableStore for OP_SETLIST: the keys are
// integer array slots (never collectable), so only the VALUES are chained.
func (L *State) RegisterTableSetList(t *table.Table, vals []value.Value) {
	g := t.GCGroup()
	if g == nil {
		return
	}
	for _, v := range vals {
		L.registerChildIn(g, v)
	}
}

// registerChildIn chains one reference-kind child into group g if it is not
// already chained. Sizing goes through the runtime's sizeOfObject (centralized
// to avoid a table -> runtime import inversion, GC-001's note).
func (L *State) registerChildIn(g *gc.Group, v value.Value) {
	o := v.Object()
	if o == nil || v.Kind() == value.KindString {
		return // non-collectable, or a string (lazy net / iscleared handles it)
	}
	h := &o.GC
	if !h.IsLinked() {
		g.Link(h, sizeOfObject(o), o)
	}
}

// ObjBarrier mirrors lua_setmetatable's luaC_objbarrier (lapi.c:944-948): after
// a table's metatable is stored, the forward barrier protects the new reference
// (a black obj pointing at a white mt must mark the mt). Exported as the GC
// seam for the setmetatable library/harness — 5.4.9 has NO OP_SETMETATABLE
// (setmetatable is library-only), so this is the only barrier site for the
// metatable link. luaC_checkfinalizer (lapi.c:947) is CheckFinalizer
// (gcfin.go, GC-006) — the harness calls both in lua_setmetatable's order.
// A nil mt (removal) is a no-op (barrierForward's child.Object() == nil gate).
func (L *State) ObjBarrier(obj, mt value.Value) {
	o := obj.Object()
	if o == nil {
		return
	}
	L.barrierForward(&o.GC, mt)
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
// Sites (the official matrix): OP_SETUPVAL (lvm.c:1254 — WriteUpvalue),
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

// barrierUpvalue is the object-child sibling of barrierForward: the official
// luaC_objbarrier (lgc.c) for a write whose child is a GC object rather than
// a TValue. Its one site is debug.upvaluejoin's `*up1 = *up2;
// luaC_objbarrier(L, f1, *up1)` (lapi.c:1460-1461) — a black closure taking
// in a white upvalue. Same black-parent / white-child gating, the same
// keepinvariant mark and GC-004 generational arm; the mark is markUpvalue
// (the reallymarkobject UPVAL arm) instead of markObject. An unlinked child
// (Marked == 0) reads as non-white and skips, exactly as in barrierForward.
func (L *State) barrierUpvalue(parent *gc.Header, uv *Upvalue) {
	g := L.gc
	if g == nil || !gc.IsBlack(parent) {
		return
	}
	h := &uv.GC
	if !gc.IsWhite(h) {
		return
	}
	if gc.KeepInvariant(g.GcState) {
		L.markUpvalue(uv) // restore the invariant
		if gc.IsOld(parent) {
			gc.SetAge(h, gc.GOld0) // GC-004: age the young child G_OLD0
		}
	} else if g.GcKind == gc.KGCInc {
		gc.SetWhite(parent, g.CurWhite) // makewhite: avoid other barriers
	}
}
