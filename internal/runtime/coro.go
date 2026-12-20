package runtime

import (
	"errors"
	"fmt"

	"github.com/huism/golua54/internal/value"
)

// COR-001 — coroutine state model and thread object (Phase 6, ADR-0005).
//
// This file ports the official thread-state machinery that the coroutine
// library and the yield/resume path stand on:
//
//	official                              golua54            notes
//	L->status (lua.h:48-54)               status/ThreadStatus  thread state codes
//	lua_newthread (lstate.c:293-317)      NewThread            coroutine thread
//	L == G(L)->mainthread (lstate.c:387)  IsMain               main-thread test
//	LUA_TTHREAD object (lstate.h:320-327) NewThreadValue       thread value
//	lua_tothread (lapi.c:462-465)         AsThread             thread extraction
//	lua_gettop (lapi.c:176-178)           GetTop (state.go)    RELATIVE top
//	lua_getstack level 0 (ldebug.c:163)   HasFrames (state.go) frame probe
//	auxstatus (lcorolib.c:127-146)        CoroutineStatus      four-state machine
//	COS_* + statname (lcorolib.c:117-124) Cos*/CoStateName     status codes
//	luaE_resetthread (lstate.c:330-347)   ResetThread          unwind base
//	lua_closethread (lstate.c:350-357)    CloseThread          close entry
//	lua_xmove (lapi.c:128-141)            XMove                cross-thread move
//
// Ground truth (verified 2026-12-14 against the official 5.4.9 reference
// build): the status values and the errorstatus predicate (lua.h:48-54 +
// LUA_ERRFILE lauxlib.h:27); the stack_init layout shared by lua_newstate
// and lua_newthread (lstate.c:185-205 — base sentinel func = stack+0, nil
// 'function' slot, top=1); preinit_thread's status=LUA_OK / nCcalls=0
// (lstate.c:254-268); the mainthread assignment (lstate.c:387); auxstatus's
// exact branch order (lcorolib.c:127-146).
//
// Probe-pinned geometry (/tmp/cor001, official binaries + liblua.a,
// 2026-12-14) — the unlock that resolves the source-trace contradiction
// recorded in docs/TASKS.md «Phase 6»: lua_gettop is RELATIVE,
// top - (ci->func + 1) (lapi.c:176-178), NOT top - stack. Therefore:
//
//   - a fresh coroutine ([nil@0, f@1], top=2, base func=stack+0) reports
//     gettop=1 -> auxstatus's initial-state branch -> "suspended";
//   - a completed coroutine (results moved onto the function slot by
//     moveresults, then xmove'd away by auxresume; top=1 at base) reports
//     gettop=0 -> auxstatus's dead branch -> "dead" for ANY result count;
//   - lua_resume's dead check "top - (func+1) == nargs" (ldo.c:868, the
//     "no function?" comment) is literally gettop == nargs, so a completed
//     coroutine (gettop=0, then nargs args xmove'd in) fires "cannot resume
//     dead coroutine" for every nargs — matching probe s01;
//   - a yielded coroutine keeps status=LUA_YIELD with frames alive
//     (hasframe=1) -> "suspended" regardless of top.
//
// The task line's earlier guess "base_ci.func = stack-1 dummy" is
// DISPROVEN by both the verbatim source (ci->func.p = L1->top.p while top
// = stack+0, lstate.c:196) and the probes: base_ci.func = stack+0.

// ThreadStatus mirrors the official L->status byte (lua.h:48-54;
// LUA_ERRFILE lauxlib.h:27, returned by the loader family). The codes drive
// the coroutine status state machine (auxstatus) and lua_resume's dead
// checks; COR-004's dead marking assigns them on the error paths.
type ThreadStatus uint8

const (
	StatusOK        ThreadStatus = 0 // LUA_OK (lua.h:49)
	StatusYield     ThreadStatus = 1 // LUA_YIELD (lua.h:50)
	StatusErrRun    ThreadStatus = 2 // LUA_ERRRUN (lua.h:51)
	StatusErrSyntax ThreadStatus = 3 // LUA_ERRSYNTAX (lua.h:52)
	StatusErrMem    ThreadStatus = 4 // LUA_ERRMEM (lua.h:53)
	StatusErrErr    ThreadStatus = 5 // LUA_ERRERR (lua.h:54)
	StatusErrFile   ThreadStatus = 6 // LUA_ERRFILE = LUA_ERRERR+1 (lauxlib.h:27)
)

// IsError reports the official errorstatus predicate — (s) > LUA_YIELD
// (the test behind lua_resume's "ended with errors?" dead branch, ldo.c:871,
// and precover's recovery loop, ldo.c:851).
func (s ThreadStatus) IsError() bool { return s > StatusYield }

// Coroutine status codes — the official COS_* enum (lcorolib.c:117-120).
// The statname table (lcorolib.c:123-124) maps them to the strings
// coroutine.status reports; the order is NOT alphabetical: "dead" is index 1.
const (
	CosRun       = 0 // "running"   — co is the thread calling status()
	CosDead      = 1 // "dead"      — finished or errored
	CosSuspended = 2 // "suspended" — yielded, or fresh (initial state)
	CosNormal    = 3 // "normal"    — running, observed from another thread
)

// coStateNames is the official statname table verbatim (lcorolib.c:123-124).
var coStateNames = [4]string{"running", "dead", "suspended", "normal"}

// CoStateName returns the official status string for a CoState code
// (coroutine.status's result vocabulary).
func CoStateName(code int) string { return coStateNames[code] }

// RawStatus returns L.status verbatim — the official lua_status (lapi.c:
// 1126-1128, `return L->status`), the thread's coroutine state WITHOUT
// auxstatus's four-state projection. Consumer: auxwrap's error branch
// (lcorolib.c:77) must distinguish "died from an error" (ERRRUN/ERRERR —
// run the close pass) from "completed" (OK) and "suspended" (YIELD):
// CoroutineStatus folds the completed shape into COS_DEAD, and routing the
// completed-recall case into the closethread branch would run ResetThread's
// success branch (top = stack+1, coro.go:282), DISCARDING the resume-error
// message auxresume already placed on L. Probe case3 (official 5.4.9): a
// wrap whose body errored, recalled a second time, reports the bare
// "cannot resume dead coroutine" — resetthread left status OK, so auxwrap
// skips the close pass and decorates nothing (the level-1 frame is a C
// frame).
func (L *State) RawStatus() ThreadStatus { return L.status }

// CoroutineStatus mirrors auxstatus (lcorolib.c:127-146) branch for branch:
//
//	self == co      -> running    (the L==co branch: a thread is always
//	                           "running" as far as itself is concerned)
//	co.status YIELD -> suspended
//	co.status OK:
//	  has frames    -> normal     (lua_getstack(co, 0) — it is running,
//	                           observed from another thread)
//	  gettop == 0   -> dead       (no frames and the stack emptied: the
//	                           function slot is gone — completed)
//	  else          -> suspended  (initial state: the function slot is present)
//	other status    -> dead       (some error occurred)
//
// The frame and top tests use the official primitives' golua54 mirrors:
// HasFrames (lua_getstack level 0, ldebug.c:163-177) and GetTop (the
// RELATIVE lua_gettop, lapi.c:176-178). Probe-pinned outcomes
// (/tmp/cor001/s01.lua + cprobe3, official 5.4.9): fresh -> suspended;
// completed with 0/1/3 results -> dead in all cases; yielded -> suspended;
// self-observed (including the main thread observing itself) -> running.
func CoroutineStatus(self, co *State) int {
	if self == co {
		return CosRun
	}
	switch co.status {
	case StatusYield:
		return CosSuspended
	case StatusOK:
		if co.HasFrames() {
			return CosNormal // it is running
		}
		if co.GetTop() == 0 {
			return CosDead
		}
		return CosSuspended // initial state
	default:
		return CosDead // some error occurred
	}
}

// NewThread creates a coroutine thread — the official lua_newthread
// (lstate.c:293-317): an independent State with the same stack_init layout
// as the main thread (stack_init is shared by lua_newstate and
// lua_newthread: base sentinel, nil 'function' slot at stack+0, top=1 —
// lstate.c:185-205), status LUA_OK and nCcalls 0 from preinit_thread
// (lstate.c:254-268), and the main-thread link inherited from the creator
// (the official shares one global_State per group, so G(L1)->mainthread ==
// G(L)->mainthread even when the creator is itself a coroutine).
//
// Registered deviations:
//
//   - The official anchors the new thread on the creator's stack
//     (setthvalue2s + api_incr_top, lstate.c:303-304) so the Lua GC keeps
//     it reachable; the coroutine library's cocreate pushes the thread
//     value as part of creation (COR-006), and the public CreateThread
//     mirrors the same stack anchor (API-003). This function itself does
//     NOT anchor: reachability is the caller's responsibility, exactly as
//     upstream — an unanchored thread is reclaimed by the Lua GC with its
//     stack untraversed (g03 golden, TestGCOpenUpvalueResurrection; the
//     yielded-abandoned form is the f13 golden, corpus p124). A Go-side
//     handle keeps the *State object alive (Go GC) but is invisible to
//     the Lua-layer collector: hosts anchor thread VALUES through the
//     stack or a registry Reference (ADR-0006's "host-held references
//     须 use Reference" rule).
//   - The hook inheritance (hookmask/basehookcount/hook, lstate.c:306-310)
//     lands with STD-009 below; the extraspace copy (lstate.c:311-312) has
//     no golua54 counterpart — extraspace is Go-managed.
func NewThread(parent *State) *State {
	// GC-002: the official lua_newthread steps the collector BEFORE
	// creating the thread (lstate.c:298 luaC_checkGC — the new thread's
	// allocation rides the debt like every other object).
	parent.CheckGC()
	// newState(parent) covers everything lua_newthread does (lstate.c:
	// 293-317): preinit_thread (nCcalls = 0, status LUA_OK), the
	// mainthread-link inheritance, the creator's global_State share (GC-001:
	// the official lua_newthread inherits the creator's G — coroutines are
	// born yieldable because lua_newstate's incnny is main-only,
	// lstate.c:382), and the eager chained thread object (the official
	// chains every thread from birth — the thread GC object IS the LX
	// header, luaM_newobject(LUA_TTHREAD)).
	L1 := newState(parent)
	// SEC-001: take the live-coroutine slot — the budget cell exists only
	// when a coroutine cap is configured (takeCoroutineSlot no-ops
	// otherwise); the slot releases on the thread's first permanent finish
	// (completion / error death / close / GC sweep). The cap itself is
	// enforced at the creation entry points (cocreate, CreateThread) via
	// CheckCoroutineLimit BEFORE this runs — NewThread is the slot taker,
	// not the gate.
	L1.takeCoroutineSlot()
	// Hook inheritance (lua_newthread, lstate.c:306-310): the new thread
	// arms the creator's hook function, mask and period — a coroutine
	// created under a tracing main thread is traced too (the official
	// coroutine.lua:349-380 hook-across-yield probes depend on it).
	// allowhook stays at the preinit 1 and oldpc at 0: the creator's
	// mid-trace positions do not carry over.
	L1.hookMask = parent.hookMask
	L1.baseHookCount = parent.baseHookCount
	L1.hook = parent.hook
	L1.ResethookCount()
	return L1
}

// IsMain reports whether L is the main thread of its group — the official
// L == G(L)->mainthread (lstate.c:387). Consumers: corunning's ismain flag
// (luaB_corunning, lcorolib.c:163-167) and yield's message distinction
// (ldo.c:908-913: "attempt to yield across a C-call boundary" when L is a
// coroutine vs "attempt to yield from outside a coroutine" on the main
// thread).
func (L *State) IsMain() bool { return L.mainthread == L }

// NewThreadValue wraps a thread State as a Lua thread value (the official
// LUA_TTHREAD object: the LX GC record, lstate.h:320-327; thread values are
// produced by lua_newthread and moved between states by lua_xmove,
// lapi.c:128-141). The payload is the *State itself; per ADR-0005's Phase 6
// rooting, Go GC reachability of the value roots the suspended stack
// (Lua-layer root traversal = Phase 7, ADR-0004).
//
// The object is the per-State cache field (State.threadObj), created
// EAGERLY and chained into the group allgc by newState (GC-001): the
// official thread GC object IS the lua_State's own LX header — one per
// lua_State, so every push of the same thread yields the same object
// pointer (lua_pushthread, lapi.c:624-630: setthvalue stores L itself).
// Caching preserves value identity across calls (value.Equal compares
// reference kinds by object pointer), which coroutine.running() ==
// coroutine.running() requires (official suite coroutine.lua:788). This
// function is a pure identity accessor since GC-001 made creation eager.
func NewThreadValue(L *State) value.Value {
	return value.Ref(L.threadObj)
}

// AsThread extracts the thread State from a thread value — the official
// lua_tothread's ttisthread check (lapi.c:462-465; consumed by getco's
// argument check, lcorolib.c:21-25, and coroutine.running's thread result).
// ok=false for non-thread values and for a typed-nil payload (the ADR-0008
// trap: a nil *State boxed in an any interface is non-nil).
func AsThread(v value.Value) (*State, bool) {
	if v.Kind() != value.KindThread {
		return nil, false
	}
	s, ok := v.Object().Payload.(*State)
	return s, ok && s != nil
}

// ResetThread mirrors luaE_resetthread (lstate.c:330-347) — the unwind base
// shared by lua_closethread (lstate.c:350-357, COR-005's close entry) and
// the official thread destruction path:
//
//   - unwind the frame chain to the base sentinel (L->ci = &L->base_ci);
//     the stale frames above stay in the chain — the official reuses its ci
//     list the same way (freestack runs only on destruction)
//   - restore the nil 'function' entry at stack+0 and the base frame's
//     func/CIST_C fields
//   - normalize YIELD to OK, then set status=OK UNCONDITIONALLY — "so it
//     can run __close metamethods" (lstate.c:337): the close chain may
//     itself yield or error
//   - clear errfunc ("stack unwind can throw away the error function")
//   - close the to-be-closed variables from level 1 (CloseProtected — the
//     VM-008 mirror of luaD_closeprotected, ldo.c:954-972; level 1 =
//     stack+1, slot 0 being the function entry). The NORMALIZED status
//     carries into the close pass: a dead-from-error thread (ERRRUN/ERRERR)
//     hands its original error to the __close methods as their err argument
//     — the official's prepcallclosemth reaches it via luaD_seterrorobj
//     copying top-1, the dead-marking object (probe p4b: the __close runs,
//     and the close still returns the ORIGINAL error). Only YIELD
//     normalizes to OK; ERRRUN/ERRERR pass through (lstate.c:335-336).
//   - error branch (lstate.c:340-341): luaD_seterrorobj(L, status, stack+1)
//     — the object lands at stack[1], top lifts to 2. The official's
//     seterrorobj copies top-1; golua54 carries the object on *Error
//     (ADR-0008), so the branch places the classified error's value.
//     Status: no replacement -> the normalized INPUT status (closeprotected
//     returns pcl.status = the passed status, preserving ERRERR distinctly
//     from ERRRUN); replacement -> the replacement's errcode (errcodeOf).
//   - success branch (lstate.c:342-344): top = stack+1, ci->top = top + LUA_MINSTACK
//
// Registered deviations:
//
//   - The trailing luaD_reallocstack shrink (lstate.c:345) has no golua54
//     counterpart: Go GC reclaims the grown slice, and reallocStack only
//     grows.
//   - A Go-level (non-*Error) close failure has no official counterpart (C
//     has no Go errors): the unwind is completed so the thread stays
//     consistent, and the diagnostic rides the error channel.
//   - The dead-from-error error object is read from top-1 defensively
//     (guarded L.top >= 1): the official reads top-1 unconditionally (a
//     top==0 dead thread is unreachable — dead marking always pushes).
//
// The returned status is the normalized one (YIELD -> OK) on success, or the
// error status (input or replacement's errcode) on the close-error branch,
// alongside the *Error so callers can distinguish "reset happened" from
// "close failed" and read the message.
func (L *State) ResetThread(status ThreadStatus) (ThreadStatus, error) {
	L.ci = 0                   // unwind CallInfo list (ci = &L->base_ci)
	L.stack[0] = value.Nil()   // 'function' entry for basic 'ci'
	L.frames[0].Func = 0       // ci->func.p = L->stack.p
	L.frames[0].Status = CistC // ci->callstatus = CIST_C
	if status == StatusYield {
		status = StatusOK
	}
	L.status = StatusOK  // "so it can run __close metamethods"
	L.errfunc = slotNone // L->errfunc = 0
	// SEC-001: the reset makes the thread finished whatever the __close
	// pass below returns (a failed close still leaves the reset done — the
	// registered divergence's "close failed" arm) — release the slot; the
	// bool guard no-ops when an earlier finish already released it.
	L.releaseThreadCount()
	// The error object for the errobj placement: a dead-from-error thread
	// carries it at top (COR-004's seterrorobj pushed it there); the
	// official's seterrorobj copies it from top-1 (probe p4b). Declared as
	// error (not *Error): a nil *Error boxed in the interface would be
	// NON-nil — CloseProtected's contract asks for an untyped nil (the
	// typed-nil trap it documents).
	var closeErr error
	if status != StatusOK && L.top >= 1 {
		closeErr = &Error{Value: L.Get(L.top - 1)}
	}
	passed := L.CloseProtected(1, closeErr)
	var luaErr *Error
	if errors.As(passed, &luaErr) {
		// Error branch (lstate.c:340-341): place the object at stack[1],
		// top = 2 (the official seterrorobj sets top = oldtop+1).
		if e := L.SetTopUnfilled(2); e != nil {
			return status, e
		}
		L.Set(1, luaErr.Value)
		L.frames[0].Top = 2 + MinStack
		if closeErr != nil && luaErr == closeErr {
			// No replacement: closeprotected returned the passed status —
			// preserve it (ERRERR stays distinct from ERRRUN).
			return status, luaErr
		}
		// Replacement: its errcode — classified on the FULL passed error
		// (the official carries the replacement's status verbatim, ldo.c:963;
		// the extracted luaErr would flatten an ErrErrHandling replacement
		// to ErrRun — the errcode rides the TYPE).
		return errcodeOf(passed), luaErr
	}
	// OK branch (lstate.c:342-344), or a Go-level failure (complete the unwind,
	// ride the diagnostic on the error channel — registered divergence).
	L.top = 1
	L.frames[0].Top = L.top + MinStack
	return status, passed
}

// CloseThread mirrors lua_closethread (lstate.c:350-357): the close entry
// point behind coroutine.close (luaB_close, lcorolib.c:170-189). It inherits
// the caller's MASKED C-call depth — getCcalls(from), lstate.h:107 — so the
// noyield half is NOT inherited and the close pass starts yieldable-neutral
// (the yy flag on each __close call decides yieldability; probe c06). A nil
// from is the C-API shape (lua_resetthread, lstate.c:363-365): depth 0.
func (L *State) CloseThread(from *State) (ThreadStatus, error) {
	if from != nil {
		L.nCCalls = from.NCCalls() // getCcalls(from) — masked depth only
	} else {
		L.nCCalls = 0
	}
	return L.ResetThread(L.status)
}

// XMove mirrors lua_xmove (lapi.c:128-141): moves the top n values from
// `from`'s stack onto `to` (the receiver — the official's second argument).
// from == to is a no-op (lapi.c:130). The official's debug asserts become
// explicit checks (ADR-0008): api_checknelems (from holds n values,
// lapi.h:32-34 — n <= from's gettop) and the destination room (the official
// api_checks to->ci->top - to->top >= n, lapi.c:134; golua54 grows via
// CheckStack instead of assuming the reserved margin). The G(from)==G(to)
// "independent states" check (lapi.c:133) has no golua54 counterpart: a
// process is a single Lua state and NewThread always shares its creator's
// (registered divergence).
func (to *State) XMove(from *State, n int) error {
	if from == to {
		return nil
	}
	if n > from.GetTop() {
		// api_checknelems violation — the official is a debug assert with no
		// release counterpart; golua54 reports a Go-level diagnostic.
		return fmt.Errorf("xmove: not enough elements (n=%d, gettop=%d)", n, from.GetTop())
	}
	if err := to.CheckStack(n); err != nil {
		return err
	}
	from.top -= n // lapi.c:135 — drop the moved values from the source first
	for i := 0; i < n; i++ {
		to.Set(to.top+i, from.Get(from.top+i)) // setobjs2s + api_incr_top
	}
	to.top += n
	return nil
}
