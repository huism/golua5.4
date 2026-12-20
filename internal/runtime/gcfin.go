package runtime

import (
	"fmt"
	"strings"

	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-006 — the finalizer (__gc) engine: the official lgc.c finalization
// machinery, read verbatim from the 5.4.9 reference on 2026-12-15 and pinned
// by the 20-probe battery (/tmp/gc006, GOLDENS.txt: f01-f17 + g01-g03).
//
// Official mirror map:
//
//	official                            golua54              notes
//	luaC_checkfinalizer (lgc.c:1023)    CheckFinalizer       registration seam
//	hasGC gate (gfasttm TM_GC)          hasGC                raw read, no cache
//	correctpointers (lgc.c:1012)        correctPointers      boundary fixup
//	findlast (lgc.c:967)                findLast             chain helper
//	separatetobefnz (lgc.c:978)         separateToBeFnz      atomic arm
//	markbeingfnz (lgc.c:345)            markBeingFnz         atomic arm
//	udata2finalize (lgc.c:890)          udata2finalize       tobefnz -> allgc
//	GCTM (lgc.c:913)                    GCTM                 one finalizer call
//	runafewfinalizers (lgc.c:944)       runAfewFinalizers    GCScallfin batch
//	callallpendingfinalizers (lgc.c:955) callallpendingfinalizers  gen cycle
//	luaD_checkminstack (ldo.c:213)      checkMinStack        Go-ized (TD-005)
//	luaE_warning (lstate.c:431)         Warn                 warning channel
//	luaE_warnerror (lstate.c:441)       WarnError            five-part emission
//	lua_setwarnf (lapi.c:1328)          SetWarnFunction      handler installation
//	checkcontrol (lauxlib.c:1079)       warnCheckControl     "@off"/"@on" protocol
//	warnfoff/warnfon/warnfcont          warnOffFn/warnOnFn/  display protocol
//	  (lauxlib.c:1092-1119)             warnContFn          (STD-001)
//
// The lifecycle a registered table walks (f01 golden: fires exactly once):
//
//  1. setmetatable(t, mt) with __gc -> CheckFinalizer moves t from allgc to
//     the finobj HEAD and sets FINALIZEDBIT (the bit lives outside
//     maskGCBits, so every sweep recolor preserves it).
//  2. The cycle's atomic phase: separatetobefnz moves the WHITE finobj
//     objects to the tobefnz TAIL (walking finobj head-first, so the order
//     reverses — f05 golden c,b,a), markBeingFnz marks every tobefnz object
//     (resurrection for marking: a finalizer may store its argument, making
//     it live again — f04), propagateAll re-traverses, and the sweep passes
//     recolor the tobefnz survivors back to white WITHOUT clearing the
//     FINALIZEDBIT.
//  3. GCScallfin (incremental) / finishgenCycle (generational): GCTM pops
//     the tobefnz HEAD, udata2finalize returns the object to the allgc head
//     and resets FINALIZEDBIT ("normal again"), and the __gc metamethod is
//     re-read RAW from the object's CURRENT metatable and called under a
//     protection boundary with gcstp |= GCSTPGC (every lua_gc option then
//     reads -1 — f03) and CIST_FIN on the frame.
//  4. An error inside one finalizer warns ("error in __gc (msg)", five
//     luaE_warning parts — f02/f11) and does NOT stop the others (each GCTM
//     is independently protected — f17). A finalized object never
//     re-finalizes: the bit reset + the allgc return mean only a NEW
//     setmetatable re-registers it (f01/f04).
//
// Go-izations (registered, TD-005):
//
//   - The lazy registration net: officially every collectable object always
//     sits on allgc, so checkfinalizer's linear search is well-defined.
//     golua54 chains objects on first Lua-visible sighting (GC-001 design
//     D); CheckFinalizer chains first-sight objects before the search, which
//     is observationally identical (the object was invisible to collection
//     until then).
//   - checkMinStack keeps only the official's first arm (getCcalls >=
//     LUAI_MAXCCALLS-2): the CI-extension and stack-space arms grow Go
//     slices on demand (CheckStack -> growStack), so there is no fixed
//     budget to check.
//   - allowhook = 0 (GCTM): golua54 has no debug hooks yet; the save/restore
//     arrives with the hook phase.
//   - The error object rides the *Error (pcall.go's Go-ization of the
//     official stack-placed errobj): WarnError reads it from the returned
//     error instead of s2v(top-1), and GCTM forces top back to T after the
//     pcall so the net stack effect matches the official's success/error
//     paths (both end at the pre-push top).

// --- registration ------------------------------------------------------------------------

// hasGC mirrors the gfasttm(g, mt, TM_GC) != NULL gate of
// luaC_checkfinalizer (lgc.c:1025) and the notm test of GCTM (lgc.c:920):
// the metatable carries a NON-NIL __gc field. golua54 has no metamethod
// cache (the official's et->flags), so the field is read RAW every time —
// the same caliber as GC-005's __mode read. Only tables carry metatables in
// the bare core (strings/numbers get type-metatables from the string library,
// Phase 8; userdata arrives with the userdata library), and there is NO
// inheritance through a metatable's own metatable (luaT_gettmbyobj, ltm.c:
// 60-85: the lookup is one level deep). A non-nil non-function __gc (e.g.
// false) counts as present — notm is ttisnil only — and the call attempt
// then errors inside GCTM's protection boundary exactly like the official.
func hasGC(mt *table.Table) bool {
	if mt == nil {
		return false
	}
	return !mt.Get(value.Str("__gc")).IsNil()
}

// CheckFinalizer mirrors luaC_checkfinalizer (lgc.c:1023-1045, verbatim):
// register o for finalization under metatable mt. The three gates return
// without work — the object is already marked (FINALIZEDBIT), the metatable
// carries no __gc, or the state is closing (GCSTPCLS; GC-007 sets it for
// real). Otherwise the object LEAVES allgc and joins the finobj HEAD:
//
//   - sweep phase: makewhite(o) ("sweep" the object — it must not read as
//     dead to the passes still running) and, when the sweep resume slot
//     points INTO o's next field, re-seat it with sweeptolive (the official
//     's "should not remove 'sweepgc' object");
//   - otherwise: correctPointers advances any generation boundary that
//     points at o (the object is leaving allgc, so the boundary must not
//     dangle onto it).
//
// The allgc search is linear in the chain (the official's for-loop — there
// is no back-pointer). The splice keeps the accounting: the object stays
// allocated (only its LIST membership moves), and FINALIZEDBIT is set last.
//
// Call sites: the official lua_setmetatable (lapi.c:950 table arm, :958
// userdata arm) — only when the new metatable is non-nil (a nil metatable is
// a removal and un-registers nothing: the object keeps whatever
// finalization state it has until the next registration). golua54's seam is
// the harness setmetatable fixture until Phase 8 lands the real library.
func (L *State) CheckFinalizer(obj value.Value, mt *table.Table) {
	g := L.gc
	o := obj.Object()
	if o == nil {
		return // not collectable: nothing to register
	}
	h := &o.GC
	if gc.IsFinalized(h) || !hasGC(mt) || g.GcStp&gc.GcStpCls != 0 {
		return // tofinalize(o) || gfasttm == NULL || GCSTPCLS (lgc.c:1024-1028)
	}
	// Lazy-net adaptation (documented above): chain a first-sight object so
	// the search and the sweep fixups below have a well-defined position.
	if !h.IsLinked() {
		g.Link(h, sizeOfObject(o), o)
	}
	if gc.IsSweepPhase(g.GcState) {
		gc.SetWhite(h, g.CurWhite) // makewhite(g, o): "sweep" object 'o'
		if g.SweepGC == &h.Next {
			// should not remove 'sweepgc' object (lgc.c:1035-1036)
			g.SweepGC = L.sweepToLive(g.SweepGC)
		}
	} else {
		L.correctPointers(h)
	}
	// search for pointer pointing to 'o' (lgc.c:1038-1040)
	pp := &g.AllGC
	for *pp != h {
		pp = &(*pp).Next
	}
	*pp = h.Next // remove 'o' from 'allgc' list (no accounting change)
	h.Next = g.Finobj
	g.Finobj = h // link it in 'finobj' list (HEAD)
	gc.SetFinalized(h)
}

// correctPointers mirrors correctpointers (lgc.c:1012-1018): when o is
// leaving allgc, advance any generation boundary that points AT o to its
// successor (checkpointer, lgc.c:1001-1006). The boundaries are nil in
// incremental mode (GC-002 caliber) — the pointer test reads them as no-ops
// there; generational mode keeps them real (GC-004).
func (L *State) correctPointers(o *gc.Header) {
	g := L.gc
	checkPointer(&g.Survival, o)
	checkPointer(&g.Old1, o)
	checkPointer(&g.ReallyOld, o)
	checkPointer(&g.FirstOld1, o)
}

// checkPointer mirrors checkpointer (lgc.c:1001-1006): if slot *pp points at
// o, move it to o's successor.
func checkPointer(pp **gc.Header, o *gc.Header) {
	if o == *pp {
		*pp = o.Next
	}
}

// --- the atomic-phase arm ------------------------------------------------------------------

// findLast mirrors findlast (lgc.c:967-972): walk to the 'next' field slot
// at the end of the chain (the tail-append position).
func findLast(p **gc.Header) **gc.Header {
	for *p != nil {
		p = &(*p).Next
	}
	return p
}

// separateToBeFnz mirrors separatetobefnz (lgc.c:978-999, verbatim): move
// every object of finobj that needs finalization THIS cycle to the tobefnz
// TAIL. The walk runs finobj -> finobjOld1 (nil in incremental mode, so the
// whole list; objects past finobjOld1 cannot be white — the generational
// age discipline protects them). A WHITE object (or every object when all)
// moves: its finobj slot is spliced, the object appends at the tobefnz tail,
// and the finobjSurv boundary is corrected when the moved object IS the
// boundary. The tail-append order walking finobj head-first is what makes
// the finalization order the REVERSE of registration (f05/f14 goldens).
//
// The extra nil guard deviates from the official's bare walk on a stale
// boundary (the same policy as Group.SweepGen): the official relies on the
// boundary invariant, golua54 stops gracefully instead of dereferencing.
func (L *State) separateToBeFnz(all bool) {
	g := L.gc
	p := &g.Finobj
	lastnext := findLast(&g.Tobefnz)
	for *p != g.FinobjOld1 && *p != nil {
		curr := *p
		if !(gc.IsWhite(curr) || all) {
			p = &curr.Next // not being collected? don't bother with it
			continue
		}
		if curr == g.FinobjSurv { // removing 'finobjsur'? correct it
			g.FinobjSurv = curr.Next
		}
		*p = curr.Next // remove 'curr' from 'finobj' list
		curr.Next = *lastnext
		*lastnext = curr // link at the end of 'tobefnz' list
		lastnext = &curr.Next
	}
}

// markBeingFnz mirrors markbeingfnz (lgc.c:345-353, verbatim): mark every
// tobefnz object — the resurrection arm's marking half. A finalizer may
// store its argument somewhere live (f04), so the object must survive the
// sweep even though the mutator dropped it; marking here (before the white
// flip) makes it black, and the following propagateAll re-traverses it to
// propagate whatever the finalizer chain can reach. Returns the count (the
// official's work estimate for atomic).
func (L *State) markBeingFnz() int {
	count := 0
	for o := L.gc.Tobefnz; o != nil; o = o.Next {
		count++
		if obj, ok := o.Owner.(*value.Object); ok {
			L.markObject(obj) // markobject(g, o)
		}
	}
	return count
}

// --- the finalizer call ------------------------------------------------------------------

// udata2finalize mirrors udata2finalize (lgc.c:890-903, verbatim): pop the
// tobefnz HEAD, return the object to the allgc HEAD, and reset
// FINALIZEDBIT — the object is "normal" again (only a NEW setmetatable
// re-registers it; f01/f04 goldens). The sweep-phase arm makewhites the
// object ("sweep" it — inert in the incremental GCScallfin position, which
// is post-sweep, but mirrored verbatim); the generational arm re-establishes
// firstOld1 when the object is G_OLD1.
func (L *State) udata2finalize() *gc.Header {
	g := L.gc
	o := g.Tobefnz // get first element
	g.Tobefnz = o.Next
	o.Next = g.AllGC // return it to 'allgc' list
	g.AllGC = o
	gc.ResetFinalized(o) // object is "normal" again
	if gc.IsSweepPhase(g.GcState) {
		gc.SetWhite(o, g.CurWhite) // makewhite(g, o): "sweep" object
	} else if gc.Age(o) == gc.GOld1 {
		g.FirstOld1 = o // it is the first OLD1 object in the list
	}
	return o
}

// GCTM mirrors GCTM (lgc.c:913-941, verbatim): run ONE pending finalizer.
// The object comes off the tobefnz head (udata2finalize), its __gc is
// re-read RAW from the object's CURRENT metatable (the metamethod may have
// been removed between registration and collection — then the call is
// silently skipped and the object stays on allgc as "normal"), and the call
// runs under:
//
//   - gcstp |= GCSTPGC ("avoid GC steps"): the collector is frozen for the
//     duration — a nested collectgarbage reads -1 for every option (the
//     lua_gc entry gate, lapi.c:1138-1141, -> f03 golden nil×5), and a
//     CheckGC inside the finalizer parks the debt (gcrunning false);
//   - CIST_FIN on the current frame (the funcnamefromcall consumer —
//     "__gc"/"metamethod" traceback naming — arrives Phase 8/10);
//   - the protection boundary: an error warns ("error in __gc (msg)") and
//     does NOT propagate to the mutator (f02/f11/f17).
//
// The stack protocol (the official's net effect): tm and the object are
// pushed at T/T+1, dothecall = callnoyield(top-2, 0) runs the finalizer with
// the object as its single argument and ZERO results, and the top lands back
// at T on BOTH paths — on success the poscall's wanted=0 reposition does it
// (moveResults, ldo.c:459-470), on error the official places the error
// object at old_top and GCTM pops it (top--); golua54's Pcall restores the
// saved top on error instead (the error rides the *Error), so SetTop(T)
// normalizes both paths here. The allowhook save/restore (lgc.c:924/929) is
// inert (no debug hooks yet — TD-005).
//
// A push failure folds into the warning channel like a finalizer error: the
// object is already back on allgc, the finalizer is lost for this cycle, and
// the collector must not stall. This is a DOCUMENTED DIVERGENCE (TD-005): the
// official luaD_checkminstack (ldo.c:213-225) reserves BASIC_STACK_SIZE slots
// before a finalizer batch and DEFERS the whole batch (GCScallfin -> GCSpause)
// when the stack cannot grow, so the official NEVER runs a finalizer whose
// push would fail. golua54's checkMinStack keeps only the C-call-depth arm
// (the Go value stack grows on demand via CheckStack -> growStack), so a
// finalizer CAN run with the stack at MaxStack and its push fail. Reachable
// only under that stack-exhaustion edge (a MaxStack-sized mutator stack); not
// covered by a test (it would need a 1M-slot stack) — registered as a coverage
// gap (GC-006 登记顺延).
func (L *State) GCTM() {
	g := L.gc
	h := L.udata2finalize()
	obj, ok := h.Owner.(*value.Object)
	if !ok {
		return // defensive: only objects ride finobj/tobefnz
	}
	v := value.Ref(obj)
	// tm = luaT_gettmbyobj(L, &v, TM_GC) (ltm.c:60-85): the RAW __gc read.
	tm, hasTM := lookupTM(v, "__gc")
	if !hasTM {
		return // notm(tm): no finalizer anymore — silent skip (lgc.c:920)
	}
	T := L.Top()
	if err := L.Push(tm); err != nil { // push finalizer...
		L.warnFinalizerFailure(err)
		return
	}
	if err := L.Push(v); err != nil { // ... and its argument
		L.warnFinalizerFailure(err)
		return
	}
	funcIdx := T // dothecall: luaD_callnoyield(L, top-2, 0) (lgc.c:906-909)
	oldStp := g.GcStp
	g.GcStp |= gc.GcStpGc    // avoid GC steps (lgc.c:923)
	oldAH := L.allowHook     // lgc.c:920: save the hook permission
	L.allowHook = false      // stop debug hooks during GC metamethod (lgc.c:923)
	L.Ci().Status |= CistFin // will run a finalizer (lgc.c:926)
	// CONF-001/B1: the official old_top is top-2 — the finalizer function's
	// slot (lgc.c:925) — not the entry top (finalizer + argument): the
	// finalizer's first parameter sits at funcIdx+1, below the entry top,
	// and a closure capturing it must be closed at the boundary (same leak
	// class as the pcall boundary). PcallAt(funcIdx) mirrors it.
	err := L.PcallAt(funcIdx, func() error { return L.CallNoYield(funcIdx, 0) })
	L.Ci().Status &^= CistFin // not running a finalizer anymore (lgc.c:928)
	L.allowHook = oldAH       // restore hooks (lgc.c:929)
	g.GcStp = oldStp          // restore state (lgc.c:930)
	_ = L.SetTop(T)           // net top = T on both paths (official: poscall / top--)
	if err != nil {
		// l_unlikely(status != LUA_OK): luaE_warnerror(L, "__gc") + top--
		// (lgc.c:932-935). The error object rides the *Error here.
		if luaErr, ok := asLuaError(err); ok {
			L.WarnError("__gc", luaErr.Value)
		}
	}
}

// runAfewFinalizers mirrors runafewfinalizers (lgc.c:944-949, verbatim):
// call at most n finalizers while tobefnz is non-empty; the GCScallfin arm
// charges gcFinalizeCost work units per call (GCFINALIZECOST). Returns the
// count actually run (the official's i).
func (L *State) runAfewFinalizers(n int) int {
	g := L.gc
	i := 0
	for i < n && g.Tobefnz != nil {
		L.GCTM() // call one finalizer
		i++
	}
	return i
}

// callallpendingfinalizers mirrors callallpendingfinalizers (lgc.c:955-959,
// verbatim): run EVERY pending finalizer — the generational cycle's shape
// (finishgencycle) and the full-incremental close-out.
func (L *State) callallpendingfinalizers() {
	for L.gc.Tobefnz != nil {
		L.GCTM()
	}
}

// checkMinStack mirrors luaD_checkminstack (ldo.c:213-225) Go-ized: the
// official asks three questions before a finalizer batch — enough C-stack
// slots (getCcalls < LUAI_MAXCCALLS-2), two free CallInfo slots (extendCI),
// and BASIC_STACK_SIZE free stack slots (growstack). golua54's frame chain
// and value stack are Go slices that grow on demand (CheckStack ->
// growStack), so only the first arm has a real budget here; the other two
// are structural no-ops (registered deviation, TD-005).
func (L *State) checkMinStack() bool {
	return (L.nCCalls & 0xffff) < MaxCCalls-2
}

// warnFinalizerFailure folds a GCTM push failure (stack overflow at this
// site — reachable only under stack exhaustion, see GCTM's doc) into the
// warning channel: a Lua error warns like a finalizer error; a Go-level
// failure drops silently (the official's raw pushes cannot fail — it defers
// the whole batch instead — so it has no counterpart).
func (L *State) warnFinalizerFailure(err error) {
	if luaErr, ok := asLuaError(err); ok {
		L.WarnError("__gc", luaErr.Value)
	}
}

// --- the warning channel ------------------------------------------------------------------

// Warn mirrors luaE_warning (lstate.c:431-435, verbatim): dispatch one
// message part through the group's warnf hook. A nil Warnf IS the official
// warnfoff default (luaL_newstate installs it — "default is warnings off",
// lauxlib.c:1121-1128): the part goes through checkcontrol below (a
// "@off"/"@on" control message switches the handler) and is dropped
// otherwise. Producers: the `warn` library global (STD-001 — luaB_warn's
// composition, lbaselib.c:45-55) and the finalizer error path (WarnError
// below).
func (L *State) Warn(msg string, tocont bool) {
	g := L.gc
	if g == nil {
		return
	}
	if g.Warnf == nil {
		// The warnfoff default: control messages only. The ud caliber is the
		// official's — luaL_newstate installs with the main thread's State
		// (lauxlib.c:1126), so the handlers write through the MAIN thread's
		// stderr even when warn() runs on a coroutine.
		L.warnCheckControl(L.mainthread, msg, tocont)
		return
	}
	g.Warnf(g.UdWarn, msg, tocont)
}

// SetWarnFunction mirrors lua_setwarnf (lapi.c:1328-1332, verbatim): it
// installs (f != nil) or clears (f == nil) the group's warning handler and
// its userdata. Clearing restores the warnfoff default (nil Warnf — Warn's
// control-message arm). Producers: the protocol handlers below, hosts, and
// with Phase 10 the CLI's -W flag (lua.c:367 lua_warning "@on").
func (L *State) SetWarnFunction(f func(ud any, msg string, tocont bool), ud any) {
	g := L.gc
	if g == nil {
		return // defensive: a constructed State always carries its group
	}
	g.Warnf = f
	g.UdWarn = ud
}

// The warnfoff/warnfon/warnfcont protocol (lauxlib.c:1064-1119, STD-001):
// the official handlers the default and the "@on" switch install. The
// display path writes through lua_writestringerror — the process stderr;
// golua54 writes the ud State's stderr slot (the harness routes it to the
// test buffer like every other channel). Probe: warn("@on"); warn("hello")
// prints "Lua warning: hello"; warn("a","b") composes one line "Lua
// warning: ab" (the tocont chunking, lbaselib.c:51-53).
//
// warnCheckControl mirrors checkcontrol (lauxlib.c:1079-1089): a
// non-continuation part starting with '@' is a control message — "off"
// switches to warnOffFn, "on" to warnOnFn, unknown ones are ignored; the
// result reports "was a control message" (the caller then has nothing else
// to do). The re-installation keeps the ud (the official
// lua_setwarnf((lua_State*)ud, ...) re-installs the same ud).
func (L *State) warnCheckControl(ud any, message string, tocont bool) bool {
	if tocont || !strings.HasPrefix(message, "@") {
		return false // not a control message
	}
	switch message[1:] {
	case "off":
		L.SetWarnFunction(warnOffFn, ud)
	case "on":
		L.SetWarnFunction(warnOnFn, ud)
	}
	return true // it was a control message (known or unknown)
}

// warnOffFn mirrors warnfoff (lauxlib.c:1092-1094): consume control
// messages, drop everything else.
func warnOffFn(ud any, message string, tocont bool) {
	if L, ok := ud.(*State); ok {
		L.warnCheckControl(ud, message, tocont)
	}
}

// warnContFn mirrors warnfcont (lauxlib.c:1101-1111): write the message
// part; a continuation stays warnfcont, the last part appends the
// end-of-line and re-arms warnfon for the next message. The write errors
// are ignored — the official's fprintf to stderr checks none.
func warnContFn(ud any, message string, tocont bool) {
	L, ok := ud.(*State)
	if !ok {
		return // defensive: the protocol handlers install a *State ud
	}
	w := L.Stderr()
	fmt.Fprint(w, message) // lua_writestringerror("%s", message)
	if tocont {
		L.SetWarnFunction(warnContFn, ud) // to be continued
		return
	}
	fmt.Fprint(w, "\n")             // finish the message with end-of-line
	L.SetWarnFunction(warnOnFn, ud) // next call is a new message
}

// warnOnFn mirrors warnfon (lauxlib.c:1113-1119): a control message is
// consumed; anything else starts a new warning ("Lua warning: ") and hands
// the part to warnContFn.
func warnOnFn(ud any, message string, tocont bool) {
	L, ok := ud.(*State)
	if !ok {
		return
	}
	if L.warnCheckControl(ud, message, tocont) {
		return // nothing else to be done
	}
	fmt.Fprint(L.Stderr(), "Lua warning: ") // start a new warning
	warnContFn(ud, message, tocont)         // finish processing
}

// WarnError mirrors luaE_warnerror (lstate.c:441-450, verbatim): the
// "error in %s (%s)" warning as FIVE luaE_warning parts — "error in ",
// where, " (", msg, ")" — with tocont 1,1,1,1,0 (the continuation flag the
// official's warnfcont protocol consumes; the hook here receives the parts
// raw). The message is the error object's string content when it IS a
// string, else the official's fixed "error object is not a string" (f11
// golden). golua54 reads the error object from the *Error (pcall.go's
// Go-ization) instead of the official's stack slot s2v(top-1).
func (L *State) WarnError(where string, errobj value.Value) {
	msg := "error object is not a string"
	if errobj.IsString() {
		msg = errobj.Str()
	}
	// produce warning "error in %s (%s)" (where, msg)
	L.Warn("error in ", true)
	L.Warn(where, true)
	L.Warn(" (", true)
	L.Warn(msg, true)
	L.Warn(")", false)
}
