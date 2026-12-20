package runtime

import (
	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// GC-004 — the generational engine (ADR-0004): the official lgc.c
// generational machinery, read verbatim from the 5.4.9 reference on
// 2026-12-15. The incremental state machine (gc.go) stays the workhorse;
// the generational mode adds a minor-collection cycle that skips the
// incremental mark and sweeps the nursery in one stop-the-world pass, plus
// the age discipline (G_NEW..G_TOUCHED2) the barriers and sweeps consume.
//
// Official mirror map:
//
//	official                              golua54           notes
//	genstep (lgc.c:1446-1470)             genStep           minor/major/bad dispatch
//	stepgenfull (lgc.c:1406-1427)         stepgenfull       bad-collection excursion
//	youngcollection (lgc.c:1250-1291)     youngCollection   the minor cycle
//	atomic2gen (lgc.c:1296-1316)          atomic2Gen        sweep2old + boundaries
//	setminordebt (lgc.c:1322-1324)        setminordebt      -total/100*genminormul
//	entergen (lgc.c:1333-1341)            enterGen          atomic cycle -> old
//	enterinc (lgc.c:1349-1357)            enterinc          whitelist -> new
//	luaC_changemode (lgc.c:1364-1373)     changeMode        mode switch + lastatomic
//	fullgen (lgc.c:1379-1382)             fullGen           enterinc + entergen
//	sweep2old (lgc.c:1081-1105)           sweep2Old         survivors -> G_OLD
//	sweepgen (lgc.c:1119-1152)            Group.SweepGen    gc package (chain op)
//	whitelist (lgc.c:1159-1164)           Group.Whitelist   gc package (chain op)
//	correctgraylist (lgc.c:1170-1203)     correctGrayList   post-sweep list fixup
//	correctgraylists (lgc.c:1208-1217)    correctGraylists  weak coalescing = GC-005
//	genlink (lgc.c:429-438)               genLink           touched-container re-link (gc.go)
//	markold (lgc.c:1222-1233)             markOld           OLD1 restart-mark
//	finishgencycle (lgc.c:1238-1244)      finishgenCycle    correct + propagate state
//	reallymarkobject (lgc.c:297-329)      reMarkObject      markold's restart visitor
//	atomic (lgc.c:1529-1571)              atomicPhase       work count -> lastatomic
//
// The finobj/tobefnz generational passes (the youngcollection/atomic2gen/
// enterinc finobj segments, lgc.c:1268-1288/1307-1311/1352-1355) landed with
// GC-006: the finalizer lists ride the same age discipline as allgc, with
// their own boundaries (finobjsur/finobjold1/finobjrold) and the dummy
// firstold1 slot ("no firstold1 optimization for finobj lists").
//
// Work counts (atomicPhase's return) follow the official traverses'
// counting calibers, Go-ized — they pace the debt arithmetic and the
// lastatomic good/bad comparison, not correctness (the GC-002 caliber,
// unchanged).

// --- the step dispatch ------------------------------------------------------------

// genStep mirrors genstep (lgc.c:1446-1470, verbatim): the generational
// "step". Usually a minor collection plus the debt reset for the next one
// ("when memory grows genminormul% larger"). Exceptions:
//
//   - lastatomic != 0 (the last major collection was "bad" — it freed too
//     few objects): stepgenfull runs the full-collection machinery until a
//     good collection returns to generational mode.
//   - GCdebt > 0 AND total > GCestimate + majorinc%: a MAJOR collection
//     (fullgen). Afterwards, if at least half of the memory growth since the
//     last major was reclaimed, keep doing minor collections; otherwise the
//     collection was bad: lastatomic records the traversed count and
//     setpause parks a long wait for the next major.
//   - otherwise (including the explicit step(0) shape, "GCdebt <= 0"): the
//     regular minor collection, preserving the major base value.
//
// Post-condition: isdecGCmodegen (the official lua_assert).
func (L *State) genStep() {
	g := L.gc
	if g.LastAtomic != 0 { // last collection was a bad one?
		L.stepgenfull() // do a full step
		return
	}
	majorbase := g.GCestimate                              // memory after last major collection
	majorinc := (majorbase / 100) * int64(g.GetMajorMul()) // genmajormul% of the base
	if g.Ledger.GCDebt > 0 && g.Ledger.Total() > majorbase+majorinc {
		numobjs := L.fullGen() // do a major collection
		if g.Ledger.Total() < majorbase+(majorinc/2) {
			// collected at least half of memory growth since last major
			// collection; keep doing minor collections. (The official's
			// lua_assert(lastatomic == 0) holds by construction.)
		} else { // bad collection
			g.LastAtomic = int64(numobjs) // signal that last collection was bad
			L.setPause()                  // do a long wait for next (major) collection
		}
	} else { // regular case; do a minor collection
		L.youngCollection()
		L.setminordebt()
		g.GCestimate = majorbase // preserve base value
	}
	// lua_assert(isdecGCmodegen(g)) — holds: the minor branch keeps the kind,
	// the major branch's good path re-enters gen, the bad path sets lastatomic.
}

// stepgenfull mirrors stepgenfull (lgc.c:1406-1427, verbatim): the full
// (major) collection machinery, reached after a "bad collection". The
// official's comment block is the mode-switch policy: when the program
// builds a big structure with little garbage, major collections waste time,
// so the collector STAYS in incremental mode after a bad collection and
// returns to generational mode only after a good one — "good" meaning it
// traversed less than 9/8 of the previous collection's object count
// (newatomic < lastatomic + lastatomic>>3), the traversed count standing in
// for the unknown real memory. lastatomic != 0 also means the last
// collection was bad.
func (L *State) stepgenfull() {
	g := L.gc
	lastatomic := g.LastAtomic // count from last collection
	if g.GcKind == gc.KGCGen { // still in generational mode?
		L.enterinc() // enter incremental mode (whitelist everything)
	}
	L.RunUntilState(1 << gc.GCSpropagate)              // start new cycle
	newatomic := L.atomicPhase()                       // mark everybody
	if int64(newatomic) < lastatomic+(lastatomic>>3) { // good collection?
		L.atomic2Gen()   // return to generational mode
		L.setminordebt() // next cycle will be minor
	} else { // another bad collection; stay in incremental mode
		g.GCestimate = g.Ledger.Total() // first estimate
		L.enterSweep()
		L.RunUntilState(1 << gc.GCSpause) // finish collection
		L.setPause()
		g.LastAtomic = int64(newatomic)
	}
}

// --- the minor cycle ----------------------------------------------------------------

// youngCollection mirrors youngcollection (lgc.c:1250-1291, verbatim): the
// young (minor) generation collection. First the OLD1 restart-mark (the
// black OLD1 objects re-enter the gray list so the atomic phase re-traverses
// their content — children written before the parent aged), then the atomic
// phase, then the two-region nursery sweep with the boundary rotation:
//
//	reallyold = old1; old1 = first old survivor; survival = allgc
//	("all news are survivals")
//
// The finobj/tobefnz passes (lgc.c:1268-1288, GC-006) repeat the same
// rotation for the finalizer lists with a dummy firstold1 slot ("no
// firstold1 optimization for finobj lists"), then walk tobefnz. Post-condition:
// the state machine sits at GCSpropagate (finishgenCycle "skip restart").
func (L *State) youngCollection() {
	g := L.gc
	// lua_assert(g->gcstate == GCSpropagate) — genStep only runs it there.
	if g.FirstOld1 != nil { // are there regular OLD1 objects?
		L.markOld(g.FirstOld1, g.ReallyOld) // mark them
		g.FirstOld1 = nil                   // no more OLD1 objects (for now)
	}
	L.markOld(g.Finobj, g.FinobjRold) // markold(finobj, finobjrold) (GC-006)
	L.markOld(g.Tobefnz, nil)         // markold(tobefnz, NULL) (GC-006)
	L.atomicPhase()                   // do the atomic part collecting the young gen

	// sweep nursery and get a pointer to its last live element
	g.GcState = gc.GCSswpallgc // skip restart (incremental mark)
	psurvival := g.SweepGen(&g.AllGC, g.Survival, &g.FirstOld1, sweepOnDead)
	// sweep 'survival'
	g.SweepGen(psurvival, g.Old1, &g.FirstOld1, sweepOnDead)
	g.ReallyOld = g.Old1
	g.Old1 = *psurvival  // 'survival' survivals are old now
	g.Survival = g.AllGC // all news are survivals

	// repeat for 'finobj' lists (GC-006, lgc.c:1277-1285)
	var dummy *gc.Header // no 'firstold1' optimization for 'finobj' lists
	psurvival = g.SweepGen(&g.Finobj, g.FinobjSurv, &dummy, sweepOnDead)
	// sweep 'survival'
	g.SweepGen(psurvival, g.FinobjOld1, &dummy, sweepOnDead)
	g.FinobjRold = g.FinobjOld1
	g.FinobjOld1 = *psurvival // 'survival' survivals are old now
	g.FinobjSurv = g.Finobj   // all news are survivals

	g.SweepGen(&g.Tobefnz, nil, &dummy, sweepOnDead) // sweep 'tobefnz'
	L.finishgenCycle()
}

// finishgenCycle mirrors finishgencycle (lgc.c:1238-1244, verbatim): correct
// the gray lists (the age discipline's post-sweep fixup), skip the
// string-table checkSizes (Go owns the strings — the GC-002 caliber), park
// the state machine at GCSpropagate ("skip restart"), and — GC-006 — run
// EVERY pending finalizer when tobefnz is non-empty, no emergency collection
// is in flight and the C-call budget allows. The generational mode has no
// GCScallfin state, so the young collection's finalizer batch is unbounded
// (callallpendingfinalizers, not runafewfinalizers × GCFINMAX).
func (L *State) finishgenCycle() {
	g := L.gc
	L.correctGraylists()
	g.GcState = gc.GCSpropagate // skip restart
	if g.Tobefnz != nil && !g.GcEmergency && L.checkMinStack() {
		L.callallpendingfinalizers()
	}
}

// correctGraylists mirrors correctgraylists (lgc.c:1208-1217): correct
// grayagain and coalesce the weak lists into it. The official splices weak/
// allweak/ephemeron at the corrected list's tail before walking each (GC-005):
// the gray weak tables from the just-finished major cycle are corrected and
// folded into the grayagain chain so the next cycle re-visits them. Each
// correctGrayList call returns the slot where the corrected list ends; the next
// list is spliced there.
func (L *State) correctGraylists() {
	g := L.gc
	list := L.correctGrayList(&g.Grayagain)
	*list = g.Weak
	g.Weak = nil
	list = L.correctGrayList(list)
	*list = g.AllWeak
	g.AllWeak = nil
	list = L.correctGrayList(list)
	*list = g.Ephemeron
	g.Ephemeron = nil
	L.correctGrayList(list)
}

// correctGrayList mirrors correctgraylist (lgc.c:1170-1203, verbatim): the
// post-sweep gray-list fixup. Young objects turned white by the sweep are
// only removed; G_TOUCHED1 objects advance to G_TOUCHED2, blacken ("make it
// black, for next barrier") and REMAIN on the list (they may be touched
// again); non-white threads remain ("threads must be watched"); everything
// else is old — a G_TOUCHED2 object advances to G_OLD, blackens, and is
// removed. Returns the slot where the corrected list ends (the official's
// coalescing out-parameter).
func (L *State) correctGrayList(p **gc.Header) **gc.Header {
	for *p != nil {
		curr := *p
		next := curr.Gray // getgclist(curr)
		switch {
		case gc.IsWhite(curr): // ignored object? remove all white objects
		case gc.Age(curr) == gc.GTouched1: // touched in this cycle?
			// lua_assert(isgray(curr)) — the barriers gray before linking.
			gc.SetBlack(curr) // nw2black: make it black, for next barrier
			gc.ChangeAge(curr, gc.GTouched1, gc.GTouched2)
			p = &curr.Gray // keep it in the list and go to next element
			continue
		case isThreadHeader(curr): // non-white threads remain
			// lua_assert(isgray(curr))
			p = &curr.Gray
			continue
		default: // everything else is removed
			// lua_assert(isold(curr)) — young objects are white here.
			if gc.Age(curr) == gc.GTouched2 { // advance from TOUCHED2...
				gc.ChangeAge(curr, gc.GTouched2, gc.GOld) // ... to OLD
			}
			gc.SetBlack(curr) // nw2black: make object black (to be removed)
		}
		*p = next // remove: the successor takes the slot (p does not advance)
	}
	return p
}

// markOld mirrors markold (lgc.c:1222-1233, verbatim): the OLD1 restart-mark
// that opens a young collection. Every G_OLD1 object in [from, to) becomes
// G_OLD ("now they are old"); the BLACK ones re-enter the gray list through
// reMarkObject so the atomic phase re-traverses their content (gray objects
// are already on some gray list and will be visited in the atomic step).
// The walk follows the chain links; the boundary invariant (to reachable
// from from, nil-terminated) is the official's, and the extra nil guard
// stops gracefully on a stale boundary instead of dereferencing.
func (L *State) markOld(from, to *gc.Header) {
	for p := from; p != to && p != nil; p = p.Next {
		if gc.Age(p) == gc.GOld1 {
			// lua_assert(!iswhite(p))
			gc.ChangeAge(p, gc.GOld1, gc.GOld) // now they are old
			if gc.IsBlack(p) {
				L.reMarkObject(p) // restart mark
			}
		}
	}
}

// reMarkObject is reallymarkobject's dispatch (lgc.c:297-329) WITHOUT the
// markobject white gate — the visitor markOld's black restart calls. Strings
// blacken (leaf); a closed upvalue marks its stored content. An open
// upvalue can also arrive black (design #4's pop blackens every popped
// carrier), but its content lives in the owner's live stack slot — re-marked
// by the thread's grayagain rescan — so the arm is a no-op for it. Every
// other carrier relinks to the gray list for re-traversal (the official's
// linkobjgclist(g->gray) — the object was black, so the relink's set2gray is
// exactly the re-visit choreography).
func (L *State) reMarkObject(h *gc.Header) {
	g := L.gc
	switch c := h.Owner.(type) {
	case *value.Object:
		if c.Kind() == value.KindString {
			gc.SetBlack(h) // nothing to visit
			return
		}
		L.linkGray(h, &g.Gray) // to be visited later
	case *Upvalue:
		// reallymarkobject's UPVAL arm: the content marking. Closed
		// upvalues store their value; open ones keep StackIdx (never black
		// — markOld filtered on isblack).
		if c.StackIdx == slotNone {
			L.markValue(c.Value)
		}
	}
}

// --- the mode switches ----------------------------------------------------------------

// atomic2Gen mirrors atomic2gen (lgc.c:1296-1316, verbatim): clear the gray
// lists, sweep everything to old (sweep2Old), set the generation boundaries
// (everything alive now is old — no OLD1 objects anywhere), switch the kind
// to KGC_GEN, reset lastatomic, and take the memory-control base (GCestimate
// = gettotalbytes). finishgenCycle closes the shape (state -> GCSpropagate).
func (L *State) atomic2Gen() {
	g := L.gc
	g.Gray = nil // cleargraylists (weak lists: GC-005)
	g.Grayagain = nil
	// sweep all elements making them old
	g.GcState = gc.GCSswpallgc
	L.sweep2Old(&g.AllGC)
	// everything alive now is old: all three boundaries collapse onto the
	// chain head (the official's single assignment, lgc.c:1303-1304) — the
	// nursery and survival regions are empty, nothing is OLD1.
	g.ReallyOld = g.AllGC
	g.Old1 = g.AllGC
	g.Survival = g.AllGC
	g.FirstOld1 = nil // there are no OLD1 objects anywhere
	// repeat for 'finobj' lists (GC-006, lgc.c:1307-1311)
	L.sweep2Old(&g.Finobj)
	// everything alive is old: all three boundaries collapse onto the head
	// (the official's single chained assignment, lgc.c:1309)
	g.FinobjRold = g.Finobj
	g.FinobjOld1 = g.Finobj
	g.FinobjSurv = g.Finobj
	L.sweep2Old(&g.Tobefnz)
	g.GcKind = gc.KGCGen
	g.LastAtomic = 0
	g.GCestimate = g.Ledger.Total() // base for memory control
	L.finishgenCycle()
}

// sweep2Old mirrors sweep2Old (lgc.c:1081-1105, verbatim): the enter-gen
// sweep — delete dead objects and turn every survivor OLD. Threads "must be
// watched": they go back to grayagain (gray) for re-traversal in every
// future atomic phase; open upvalues stay gray ("open upvalues are always
// gray"); everything else blackens (nw2black). Called right after an atomic
// phase, so the survivors are black and the whites are dead.
func (L *State) sweep2Old(pp **gc.Header) {
	g := L.gc
	for *pp != nil {
		curr := *pp
		if gc.IsWhite(curr) { // is 'curr' dead?
			sweepOnDead(curr) // freeobj carrier destructor (thread upvalue closing; finalizers ride tobefnz, not run here)
			g.UnlinkAt(pp, curr)
		} else { // all surviving objects become old
			gc.SetAge(curr, gc.GOld)
			switch {
			case isThreadHeader(curr): // threads must be watched
				L.linkGray(curr, &g.Grayagain) // insert into 'grayagain' list
			case isOpenUpvalueHeader(curr):
				gc.SetGray(curr) // open upvalues are always gray
			default:
				gc.SetBlack(curr) // everything else is black (nw2black)
			}
			pp = &curr.Next // go to next element
		}
	}
}

// setminordebt mirrors setminordebt (lgc.c:1322-1324, verbatim): set the
// debt for the next minor collection, which happens when memory grows
// genminormul% larger — -(total/100 * genminormul), the RAW field (no ÷4;
// lstate.c:413). luaE_setdebt's MaxLMEM clamp rides Ledger.SetDebt.
func (L *State) setminordebt() {
	g := L.gc
	g.Ledger.SetDebt(-((g.Ledger.Total() / 100) * int64(g.GenMinorMul)))
}

// enterGen mirrors entergen (lgc.c:1333-1341, verbatim): enter generational
// mode. Must go until the end of an atomic cycle to ensure that all objects
// are correctly marked (and weak tables cleared — GC-005), then turn all
// objects old and finish the collection. Returns the traversed count the
// callers store in lastatomic for the good/bad comparison.
func (L *State) enterGen() int {
	L.RunUntilState(1 << gc.GCSpause)     // prepare to start a new cycle
	L.RunUntilState(1 << gc.GCSpropagate) // start new cycle
	numobjs := L.atomicPhase()            // propagates all and then do the atomic stuff
	L.atomic2Gen()
	L.setminordebt() // set debt assuming next cycle will be minor
	return numobjs
}

// enterinc mirrors enterinc (lgc.c:1349-1357, verbatim): enter incremental
// mode. Turn all objects white (whitelist clears color AND age — every
// object becomes 'new' again), make all intermediate pointers nil ("to
// avoid invalid pointers") and go to the pause state. The finobj/tobefnz
// whitelists (GC-006) keep the finalizer lists consistent across the mode
// switch: a registered-but-unfinalized object returns to the all-white
// incremental heap, and the generation boundaries nil out with it.
func (L *State) enterinc() {
	g := L.gc
	g.Whitelist(g.AllGC)
	g.ReallyOld = nil
	g.Old1 = nil
	g.Survival = nil
	g.Whitelist(g.Finobj)
	g.Whitelist(g.Tobefnz)
	g.FinobjRold = nil
	g.FinobjOld1 = nil
	g.FinobjSurv = nil
	g.GcState = gc.GCSpause
	g.GcKind = gc.KGCInc
	g.LastAtomic = 0
}

// changeMode mirrors luaC_changemode (lgc.c:1364-1373, verbatim): switch the
// collector mode — entergen when entering KGC_GEN, enterinc otherwise — only
// when the kind actually differs; then the UNCONDITIONAL tail: lastatomic = 0
// ("indicate up-to-date atomic value"). The lua_gc GCGEN/GCINC arms call
// this (lapi.c:1207/1223).
func (L *State) changeMode(newmode int) {
	g := L.gc
	if newmode != g.GcKind { // need to change mode?
		if newmode == gc.KGCGen { // entering generational mode?
			L.enterGen()
		} else { // entering incremental mode
			L.enterinc()
		}
	}
	g.LastAtomic = 0
}

// fullGen mirrors fullgen (lgc.c:1379-1382, verbatim): a full collection in
// generational mode — enterinc (whitelist everything) then entergen (the
// atomic cycle + atomic2gen). luaC_fullgc's generational branch (lgc.c:
// 1740-1743) and genStep's major branch consume it.
func (L *State) fullGen() int {
	L.enterinc()
	return L.enterGen()
}

// --- carrier-type predicates (the official tt dispatch, Go-ized) -------------------------

// isThreadHeader reports the LUA_VTHREAD case (the official's curr->tt
// check): the chain object's carrier is a thread State.
func isThreadHeader(h *gc.Header) bool {
	o, ok := h.Owner.(*value.Object)
	return ok && o.Kind() == value.KindThread
}

// isOpenUpvalueHeader reports the LUA_VUPVAL && upisopen case: the carrier
// is an upvalue still riding a live stack slot (StackIdx != slotNone).
func isOpenUpvalueHeader(h *gc.Header) bool {
	uv, ok := h.Owner.(*Upvalue)
	return ok && uv.StackIdx != slotNone
}
