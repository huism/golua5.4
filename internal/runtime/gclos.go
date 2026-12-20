package runtime

import (
	"github.com/huism/golua54/internal/gc"
)

// GC-007 — state close: the official lua_close -> close_state ->
// luaC_freeallobjects teardown, read verbatim from the 5.4.9 reference on
// 2026-12-15 (lua_close lstate.c:424-428, close_state lstate.c, deletelist +
// luaC_freeallobjects lgc.c:1502-1526, freeobj lgc.c:776-808) and pinned by
// the official C probe battery (/tmp/gc007, GOLDENS.txt: c01-c05 — the
// finalizer fires at close, in reverse registration order).
//
// Official mirror map:
//
//	official                          golua54             notes
//	lua_close (lstate.c:424)          CloseState          redirect to main
//	close_state (lstate.c)            closeState          unwind+close+empty
//	luaC_freeallobjects (lgc.c:1515)  freeAllObjects      teardown engine
//	deletelist (lgc.c:1502)           Group.DeleteList    free up to limit
//	freeobj (lgc.c:776)               sweepOnDead         carrier destructor
//	luaD_closeprotected (ldo.c:954)   CloseProtected      existing (tbc.go)
//
// The teardown a closed state walks (c01 golden: the finalizer fires at
// close even though the object was never collected during normal GC):
//
//  1. CloseState redirects to the group's main thread ("only the main thread can
//     be closed", lstate.c:426) and runs closeState. Every coroutine shares
//     the creator's group (lstate.c:293-317), so closing the main state tears
//     down the coroutines too — they all ride the one allgc chain.
//  2. closeState unwinds the CallInfo list (ci = base sentinel), clears
//     errfunc, runs the protected close at level 1 (closes the <close>
//     variables and open upvalues), empties the stack (top = 1) so the
//     finalizers start from a clean top, then calls freeAllObjects.
//  3. freeAllObjects sets GCSTPCLS (no new finalizer can register), switches
//     to incremental mode (changemode KGC_INC nils the generational finobj
//     boundaries), separates ALL finalizable objects to tobefnz
//     (separatetobefnz(g, 1) — the all=true argument GC-006 registered as
//     deferred; luaC_freeallobjects is its only producer), runs every pending
//     finalizer (callallpendingfinalizers), then DeleteList frees every object
//     but the main thread (deletelist(allgc, mainthread)).
//  4. closeState drops the dead references (stack / frames beyond the base
//     sentinel / openupvals / tbcList) so a still-referenced closed State pins
//     no freed object — the freestack mirror; physical reclamation stays with
//     the Go GC (ADR-0004).
//
// The official splits close_state on completestate(g) (lstate.h:28264 —
// ttisnil(&g->nilvalue)): a PARTIALLY built state (one whose f_luaopen hit an
// allocation error, lstate.c:415-419) only frees its objects, skipping the
// unwind. golua54's newState never fails partway through construction (Go
// allocation either succeeds or panics), so there is NO partial-state
// counterpart — every Close runs the fully-built branch. Registered (TD-005).
//
// Go-izations (registered, TD-005):
//
//   - deletelist: the official frees each object (freeobj) and steps to the
//     saved successor WITHOUT splicing the list — the allgc head is left
//     dangling, harmless because close_state tears the state down right after.
//     golua54 has no manual free, so Group.DeleteList splices each object out,
//     de-accounts it and drops its carrier reference. The observable end state
//     matches (everything before limit gone, the ledger back to its baseline)
//     while the chain stays clean: after the call g.AllGC == limit.
//   - the fixedgc deletelist (lgc.c:1524) and the strt.nuse == 0 assert
//     (lgc.c:1525) have NO golua54 counterpart: golua54 has no interned fixed
//     strings and no string table (TD-005(5)) — strings are ordinary allgc
//     objects, already freed by the main deletelist. The equivalent invariant:
//     the chain holds only the main thread afterwards.
//   - the final frealloc of the main block (sizeof(LG), lstate.c) is the Go
//     GC's job: once the host drops the closed State the L <-> Group reference
//     cycle is unreachable and Go reclaims it. The ledger mirror of
//     gettotalbytes(g) == sizeof(LG) is freeAllObjects returning the ledger to
//     the main thread's own footprint (every object but the main thread
//     de-accounted — the registry and global tables (STD-006) included).
//   - luai_userstateclose (lstate.c) is a user macro — no golua54 counterpart.
//   - the official's lua_assert(g->finobj == NULL) (lgc.c:1520/:1523) are
//     documented invariants, not panicked (the gc.go:377 convention; ADR-0008
//     reserves panic for the unrecoverable): separateToBeFnz(true) empties
//     finobj, and the GCSTPCLS gate blocks any re-registration during the
//     finalizer run.

// CloseState mirrors lua_close (lstate.c:424-428, verbatim): only the main
// thread can be closed — it redirects to the group's main thread (L =
// G(L)->mainthread) and tears the whole state down. Closing a coroutine
// therefore closes the main state AND every coroutine: they share the one
// group whose allgc chain freeAllObjects empties. After CloseState the State
// is inert (the official leaves use-after-close undefined; golua54 drops the
// dead references so a still-held closed State is harmless and pins no freed
// object).
//
// Naming: the runtime's tbc Close (level, status, err, yy — tbc.go) is the
// luaF_close mirror (close the <close> variables at a stack level); THIS is
// the lua_close mirror (tear the whole state down), so it takes a distinct
// name. The Phase 10 public lua/ package will wrap it as the lua_close
// equivalent.
func (L *State) CloseState() {
	L.mainthread.closeState()
}

// closeState mirrors the fully-built branch of close_state (lstate.c): unwind
// the CallInfo list, clear the error function, run the protected close, empty
// the stack, free all objects, then drop the dead references.
func (L *State) closeState() {
	// L->ci = &L->base_ci: unwind the CallInfo list to the base sentinel.
	L.ci = 0
	// L->errfunc = 0: "stack unwind can throw away the error function".
	L.errfunc = slotNone
	// luaD_closeprotected(L, 1, LUA_OK) (ldo.c:954-968): close the <close>
	// variables and open upvalues at stack level >= 1, protected — a failing
	// __close replaces the error in flight and the loop retries until no more
	// errors (CloseProtected, tbc.go). yy=0: the protected close is NOT
	// yieldable (closepaux, ldo.c:946). The official DISCARDS the return
	// (close_state ignores it) — so do we: the state is being torn down, and a
	// Go-level failure here has no Lua error object to weigh (registered).
	_ = L.CloseProtected(1, nil)
	// L->top.p = L->stack.p + 1: empty the stack so the finalizers
	// freeAllObjects is about to run start from a clean top (GCTM pushes the
	// metamethod and the object at T/T+1 from this top).
	L.top = 1
	// luaC_freeallobjects(L) (lgc.c:1515): collect all objects.
	L.freeAllObjects()
	// luai_userstateclose(L): a user macro — no golua54 counterpart.
	//
	// Drop the dead references (the freestack mirror — lstate.c frees the ci
	// list and the stack array here; physical reclamation is the Go GC's job,
	// ADR-0004): the stack region, the call frames beyond the base sentinel,
	// and the now-closed upvalue/tbc lists. Without this a still-referenced
	// closed State would pin every freed object's Go carrier through its stale
	// stack links. freeAllObjects has already unlinked + de-accounted every
	// object but the main thread — the registry and global tables (STD-006)
	// included, they are ordinary allgc objects the official deletelist frees
	// too — so the ledger is back to the main thread's own footprint (the
	// gettotalbytes == sizeof(LG) mirror).
	L.frames = L.frames[:1] // keep the base sentinel; drop the call frames
	L.openupvals = nil
	L.tbcList = nil
	L.stack = nil
}

// freeAllObjects mirrors luaC_freeallobjects (lgc.c:1515-1526, verbatim): the
// state-close teardown. Sets the closing stop, switches to incremental, runs
// EVERY pending finalizer (even for objects never collected during normal GC),
// then frees every object but the main thread. L is the main thread (CloseState
// redirected), so the deletelist limit is L's own thread object.
func (L *State) freeAllObjects() {
	g := L.gc
	// g->gcstp = GCSTPCLS: "no extra finalizers after here" (lgc.c:1517). The
	// CheckFinalizer gate (gcfin.go:124) reads this bit, so no finalizer running
	// now can register another — the lgc.c:1523 finobj == NULL invariant holds.
	g.GcStp = gc.GcStpCls
	// luaC_changemode(L, KGC_INC) (lgc.c:1518): switch to incremental so the
	// generational finobj boundaries are nilled (enterinc, gcgen.go) and
	// separateToBeFnz walks the WHOLE finobj list rather than stopping at
	// finobjOld1.
	L.changeMode(gc.KGCInc)
	// separatetobefnz(g, 1) (lgc.c:1519): move ALL finalizable objects to
	// tobefnz regardless of color — the all=true argument GC-006 registered as
	// deferred (luaC_freeallobjects is its only producer). After changeMode the
	// finobjOld1 boundary is nil, so the walk covers the whole list and the
	// lgc.c:1520 lua_assert(g->finobj == NULL) invariant holds (documented, not
	// panicked — separateToBeFnz(true) empties finobj).
	L.separateToBeFnz(true)
	// callallpendingfinalizers(L) (lgc.c:1521): run every pending finalizer.
	// Each GCTM freezes the collector (gcstp |= GCSTPGC, on top of the GCSTPCLS
	// already set) and runs under the protection boundary, so an erroring __gc
	// warns and does NOT stop the others (the f17 error-isolation, carried to
	// close). udata2finalize returns each finalized object to the allgc HEAD,
	// so the deletelist below frees it too.
	L.callallpendingfinalizers()
	// deletelist(L, g->allgc, obj2gco(g->mainthread)) (lgc.c:1522): free every
	// object up to but NOT including the main thread. The main thread is chained
	// FIRST (newState, lstate.c:380) and Link is head-insert, so it sits at the
	// chain TAIL — the walk from the head frees everything before it and stops
	// AT it (g.AllGC == &L.threadObj.GC afterwards). sweepOnDead is the freeobj
	// carrier destructor: a dead thread closes its open upvalues before going
	// away (the luaE_freethread mirror, lstate.c:320-327).
	g.DeleteList(&L.threadObj.GC, sweepOnDead)
	// The lgc.c:1523 lua_assert(g->finobj == NULL) ("no new finalizers") holds —
	// the GCSTPCLS gate above blocks any registration during the finalizer run.
	//
	// deletelist(L, g->fixedgc, NULL) (lgc.c:1524) and the
	// lua_assert(g->strt.nuse == 0) (lgc.c:1525) have NO golua54 counterpart:
	// golua54 has no interned fixed strings and no string table (TD-005(5)) —
	// strings are ordinary allgc objects, already freed by the deletelist above.
}
