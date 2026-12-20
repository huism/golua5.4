package runtime

import (
	"errors"
	"fmt"
)

// COR-002 — yield/resume core mechanism (Phase 6, ADR-0005).
//
// This file ports the official suspend/resume machinery:
//
//	official                                  golua54            notes
//	lua_yieldk (ldo.c:901-929)                YieldK/Yield       suspension
//	luaD_throw(L, LUA_YIELD) (ldo.c:926)      *YieldError        explicit sentinel
//	lua_resume (ldo.c:861-893)                Resume             resume entry
//	resume worker (ldo.c:811-839)             resumeWorker       body call / re-entry
//	unroll (ldo.c:762-773)                    unroll             chain continuation
//	precover (ldo.c:850-858)                  cont.go precover   recovery walk
//	resume_error (ldo.c:795-801)              resumeError        pre-check failure
//	luaD_rawrunprotected (ldo.c:135-147)      rawRunProtected    net + count restore
//	ci->u2.nyield (lstate.h:197-199)          CallInfo.Nyield    suspension result count
//
// The C-continuation machinery the worker/unroll/precover lean on (lua_pcallk,
// finishpcallk, finishCcall, findpcall, adjustresults) lives in cont.go.
//
// Ground truth (verified 2026-12-14 against the official 5.4.9 source,
// verbatim citations inline): the worker's k==NULL poscall delivers the
// resume ARGUMENTS as the yield's return values (ldo.c:833-834 — probes
// y01/y04); a completed coroutine reports dead for ANY nargs because
// lua_resume's dead check is literally gettop == nargs (ldo.c:867-869 —
// probe s01); the main thread is never yieldable (incnny, lstate.c:382 —
// probe y03); resume_error leaves *nresults UNSET (the early return at
// ldo.c:866/869/871 happens before the assignment at ldo.c:889), which is
// why the coroutine library's error branch hardcodes a one-value xmove
// (lcorolib.c:50).
//
// Error taxonomy note (ADR-0008): *YieldError is a third category — neither
// a Lua error value (no handler sees it) nor a Go-level failure (no defect):
// it is the official luaD_throw(L, LUA_YIELD) made explicit, the suspension
// signal that travels the Go return chain while the State keeps the
// suspended geometry (frames, ci, top, status). Pcall passes it through
// untouched (pcall.go); Resume consumes it. The protection boundaries in
// between — the official lua_pcallk path 2 (lapi.c:1063-1079, CIST_YPCALL)
// that lets a yield cross a pcall — arrive with COR-003.

// YieldError is the official luaD_throw(L, LUA_YIELD) (ldo.c:926) as an
// explicit Go value: the suspension signal a yield raises and the resume
// path consumes. It carries the result count so the error value alone
// describes the suspension (the frame copy in CallInfo.Nyield is the
// authoritative one lua_resume reads, ldo.c:889-890).
type YieldError struct {
	// Nresults mirrors ci->u2.nyield — the result count lua_yieldk saved
	// (ldo.c:916): what the resumer will receive from the suspension.
	Nresults int
}

func (e *YieldError) Error() string {
	return fmt.Sprintf("coroutine yield (%d results)", e.Nresults)
}

// Yield suspends the running coroutine with no continuation — the official
// lua_yield macro (ldo.c:928 / lapi.h: lua_yield(L,n) == lua_yieldk(L,n,0,NULL)):
// the sole Lua-reachable producer today is luaB_yield (lcorolib.c:110-112,
// which passes no continuation). See YieldK for the full mechanism.
func (L *State) Yield(nresults int) error {
	return L.YieldK(nresults, 0, nil)
}

// YieldK is the official lua_yieldk (ldo.c:901-929) in full: the suspension
// entry point, optionally saving a continuation k to resume into.
//
// The official order is kept exactly:
//
//  1. the yieldable guard (ldo.c:905-913) fires BEFORE anything else — a
//     coroutine inside a non-yieldable C call raises "attempt to yield
//     across a C-call boundary"; the main thread, permanently marked
//     non-yieldable at creation (incnny, lstate.c:382), raises "attempt to
//     yield from outside a coroutine";
//  2. L->status = LUA_YIELD (ldo.c:915);
//  3. ci->u2.nyield = nresults (ldo.c:916);
//  4. the isLua branch (ldo.c:918-922) is hook-only — a yield inside a
//     CIST_HOOKED frame returns to luaD_hook without throwing (the throw
//     is deferred to traceexec's LUA_YIELD arm, ldebug.c:966-971); an
//     isLua frame without the bit is an internal-invariant violation (the
//     VM never yields from a Lua frame directly), reported loudly per
//     CLAUDE.md §6 — both arms run AFTER the status writes (the official
//     order);
//  5. otherwise the continuation save + the throw: ci->u.c.k = k, and ci->u.c.ctx
//     = ctx only when k != NULL (ldo.c:923-925 — the official writes
//     `if ((ci->u.c.k = k) != NULL) ci->u.c.ctx = ctx;`, k assigned
//     unconditionally, ctx conditionally), then luaD_throw(L, LUA_YIELD)
//     (ldo.c:926) — here the explicit *YieldError.
//
// The official lua_yieldk returns 0 to its C caller after the throw is
// impossible (longjmp leaves the frame); golua54 returns the sentinel up
// the Go chain instead — the native function returns it as its error, the
// precallC frame leaks exactly like the official longjmp skips its pop, and
// the protection boundaries between here and lua_resume see a value they
// must pass through (Pcall, PcallK path 2 and precover all do).
//
// The k producer: no Lua-reachable code passes a continuation today (luaB_yield
// passes k = NULL). The consumers are wired — finishCcall (ldo.c:749) and the
// resume worker's common shape (ldo.c:829-833) run a saved k — and the
// lua_yieldk-with-k / lua_callk C API that produces one is Phase 10; the k
// branches are pinned by hand-built-frame unit tests (runtime/cont_test.go).
func (L *State) YieldK(nresults int, ctx KContext, k KFunction) error {
	if !L.Yieldable() {
		if !L.IsMain() {
			return L.raiseRunError("attempt to yield across a C-call boundary")
		}
		return L.raiseRunError("attempt to yield from outside a coroutine")
	}
	L.status = StatusYield // ldo.c:915
	ci := L.Ci()
	ci.Nyield = nresults // ci->u2.nyield = nresults (ldo.c:916)
	if ci.IsLua() {
		if ci.Status&CistHooked != 0 {
			// ldo.c:918-922: yield inside a hook — NO throw: the status
			// stays LUA_YIELD and the function returns 0 to luaD_hook
			// ("return to 'luaD_hook'", ldo.c:928), whose caller is
			// luaG_traceexec's status check (ldebug.c:966-971): it sets
			// CIST_HOOKYIELD and throws there instead. The official's
			// api_checks (nresults == 0: "hooks cannot yield values";
			// k == NULL: "hooks cannot continue after yielding") are
			// debug-build only; a host hook passing them owns the
			// contract.
			return nil
		}
		// isLua without CistHooked: the VM never yields from a Lua frame
		// directly — yields ride native frames (luaB_yield's C frame) or
		// hook dispatch (CIST_HOOKED above). Reaching this arm is an
		// internal invariant violation; report it loudly (CLAUDE.md §6)
		// rather than mirror the official's silent api_check no-op.
		return &ErrUnimplemented{
			What: "Lua-frame yield outside a hook (internal invariant)",
		}
	}
	ci.K = k // (ci->u.c.k = k) (ldo.c:923)
	if k != nil {
		ci.Ctx = ctx // ci->u.c.ctx = ctx (ldo.c:924)
	}
	return &YieldError{Nresults: nresults}
}

// Resume mirrors lua_resume (ldo.c:861-893): the resume entry point. It
// runs the coroutine's worker (resume) inside the rawrunprotected net, then
// classifies the outcome. The official signature carries *nresults; the Go
// form returns (status, nresults, error) with the taxonomy documented on the
// method.
//
// Precondition (the official api_checknelems, ldo.c:878 — a debug assert
// with no release-build counterpart): the nargs arguments already sit on
// the coroutine's stack above the function slot — the caller xmove'd them
// (auxresume, lcorolib.c:44). A violation trips a Go runtime bounds panic,
// converted at protection boundaries per ADR-0008 case (a).
//
// The hook state event (luai_userstateresume, ldo.c:877) is Phase 7/8.
//
// Return contract:
//
//	(StatusOK, nres, nil)       the body completed: nres = top -
//	                          (ci->func+1) (ldo.c:891); the results sit
//	                          above the function slot
//	(StatusYield, n, nil)     the body suspended: n = ci->u2.nyield
//	                          (ldo.c:889-890)
//	(StatusErrRun, 0, nil)    a pre-check failed (ldo.c:864-871): the
//	                          message was pushed on THIS stack by
//	                          resumeError; *nresults is unset in the
//	                          official too (the early returns precede
//	                          ldo.c:889), and the coroutine library's
//	                          error branch hardcodes a one-value xmove
//	                          (lcorolib.c:50) — nres is unused there
//	(errcode, GetTop(), err)  the body failed with a Lua error value
//	                          (*Error — COR-004's dead marking, ldo.c:
//	                          883-888): errcode is the classified status
//	                          (StatusErrRun, or StatusErrErr for
//	                          ErrErrHandling), the thread is marked DEAD
//	                          (status = errcode), the error object sits
//	                          at the top (seterrorobj), nres = top -
//	                          (ci->func+1) — the official sets *nresults
//	                          on every post-worker path (ldo.c:889-891).
//	                          err also rides the Go channel (documented
//	                          divergence: the official carries only the
//	                          stack object; golua54 boundaries read the
//	                          error channel — ADR-0008).
//	(StatusErrRun, 0, err)    the body failed with a Go-level error (not
//	                          a Lua value): NO dead marking — the thread
//	                          is not official-killable by a diagnostic;
//	                          the frame chain survives for the enclosing
//	                          boundary and a later resume reports
//	                          "non-suspended" (status still OK). The
//	                          status is meaningless when err != nil (the
//	                          official has no Go errors).
func (L *State) Resume(from *State, nargs int) (ThreadStatus, int, error) {
	// Pre-checks (ldo.c:864-871), in the official order:
	if L.status == StatusOK { // may be starting a coroutine
		if L.HasFrames() { // not in base level?
			L.resumeError("cannot resume non-suspended coroutine", nargs)
			return StatusErrRun, 0, nil
		} else if L.GetTop() == nargs { // "no function?"
			// The completed shape: results xmove'd away, stack back at the
			// base — dead for ANY nargs (probe s01: nargs 0 and 1 alike).
			L.resumeError("cannot resume dead coroutine", nargs)
			return StatusErrRun, 0, nil
		}
	} else if L.status != StatusYield { // ended with errors?
		L.resumeError("cannot resume dead coroutine", nargs)
		return StatusErrRun, 0, nil
	}
	// Depth inheritance (ldo.c:873): only the MASKED depth propagates —
	// getCcalls(from), never the noyield half (a coroutine resumed from
	// inside a noyield region is itself yieldable). A C-level resume (the
	// official from == NULL) starts from 0.
	if from != nil {
		L.nCCalls = from.NCCalls()
	} else {
		L.nCCalls = 0
	}
	if L.NCCalls() >= L.maxCCalls { // ldo.c:875-876
		L.resumeError("C stack overflow", nargs)
		return StatusErrRun, 0, nil
	}
	L.nCCalls++ // ldo.c:876 — persists until the next resume overwrites it
	// The worker runs inside the rawrunprotected net (ldo.c:881): the
	// panic safety net + the unconditional nCcalls restore (ldo.c:145).
	// NOT Pcall: the official restores frames/ci/top nowhere on this path —
	// the suspended geometry and COR-004's post-throw chain must survive
	// (rawrunprotected restores only the count, ldo.c:135-147).
	err := L.rawRunProtected(func() error { return L.resumeWorker(nargs) })
	// precover (ldo.c:882 "continue running after recoverable errors", the
	// loop at ldo.c:850-858): walk the chain to a yieldable protected call
	// (CIST_YPCALL, findpcall ldo.c:780-787) and recover there. Before COR-003
	// no frame carried YPCALL, so findpcall never found a recovery point and
	// this was a no-op; now a protected error inside the coroutine is caught at
	// its pcall/xpcall and the body runs on (probe p03). The dead marking for
	// an UNRECOVERABLE error (ldo.c:883-888: status = errcode, seterrorobj,
	// ci->top = top) is COR-004 — precover returns the error when findpcall
	// finds nothing, and the classification below surfaces it.
	err = L.precover(err)
	var yieldErr *YieldError
	switch {
	case errors.As(err, &yieldErr):
		// Suspended: *nresults = ci->u2.nyield (ldo.c:889-890). The
		// status was written by Yield (ldo.c:915) — the official's
		// lua_assert(status == L->status, ldo.c:885) holds.
		return L.status, L.Ci().Nyield, nil
	case err == nil:
		// Completed: the official rawrunprotected returns 0 (the worker is
		// void; L->status stays LUA_OK) and *nresults = top-(ci->func+1)
		// (ldo.c:891) — GetTop, the relative lua_gettop (lapi.c:176-178).
		// SEC-001: a completed coroutine is finished — release its
		// live-coroutine slot (the official auxstatus reports "dead" for
		// the completed shape; the bool guard keeps the release
		// idempotent against a later close).
		L.releaseThreadCount()
		return L.status, L.GetTop(), nil
	default:
		var luaErr *Error
		if errors.As(err, &luaErr) {
			// Unrecoverable error — the official dead marking (ldo.c:
			// 883-888): the thread is marked dead with the classified
			// errcode, the error object is placed at the top
			// (luaD_seterrorobj), and the frame top pins to the live
			// top. *nresults IS set on this path (ldo.c:889-891 runs
			// after the branch): nres = top - (ci->func+1).
			errcode := errcodeOf(err)
			L.status = errcode // ldo.c:884 — "mark thread as 'dead'"
			// SEC-001: error death is permanent ("cannot resume dead
			// coroutine" on every later resume) — release the slot.
			L.releaseThreadCount()
			// The official raise-site copy invariant (ldo.c:104-107):
			// seterrorobj's default arm copies top-1 with setobjs2s (copies
			// without moving), so a dead thread keeps the error object BOTH
			// at oldtop-1 (the raise site's copy) and at oldtop. The library
			// error xmove (lcorolib.c:50) removes only the TOP copy — leaving
			// top-1 = the object for luaE_resetthread's top-1 read
			// (lstate.c:342-343). Probe n09 pins the consequence:
			// coroutine.close after a LIBRARY resume error returns the
			// DECORATED object ("chunk:line: msg"), while COR-005's p4b
			// (direct Resume, no xmove) never exercised the gap. golua54's
			// protection boundaries restore the stack under the *Error
			// channel (ADR-0008), discarding the raise-site push — so the
			// invariant is re-established explicitly before the top copy is
			// placed. (COR-006 registered the duplicate as "read by no live
			// path"; n09 corrects that registration — the close pass reads
			// it.)
			if L.top >= 1 {
				L.Set(L.top-1, luaErr.Value)
			}
			if serr := L.seterrorobj(luaErr); serr != nil {
				// Structural edge (registered): Push failed only on
				// budget exhaustion, and growStack then moved the
				// stack to ErrorStackSize (state.go — the official
				// "reserve the error stack so the message can still
				// be built", ldo.c:289-294), so the raw placement is
				// in range in the overflow case. If the stack was
				// ALREADY at ErrorStackSize and completely full, the
				// placement is structurally impossible — the thread
				// is dead regardless (the status was assigned above)
				// and the object rides the error channel. The
				// official cannot fail here (EXTRA_STACK invariant);
				// frames reserve MinStack headroom in practice.
				if L.top < len(L.stack) {
					L.stack[L.top] = luaErr.Value
					L.top++
				}
			}
			L.Ci().Top = L.top // ldo.c:886
			return errcode, L.GetTop(), err
		}
		// A Go-level failure (not a Lua value): no official counterpart —
		// the official has no Go errors. NO dead marking: a diagnostic
		// must not kill the thread (the frame chain survives for the
		// enclosing boundary — rawrunprotected restored only the count),
		// and a later resume reports "non-suspended" (status still OK),
		// not "dead". Documented divergence; the status is meaningless
		// when err != nil.
		return StatusErrRun, 0, err
	}
}

// errcodeOf classifies a boundary error into the official luaD_throw
// errcode (ldo.c:112-129) that the dead marking (ldo.c:884) assigns to
// L->status:
//
//	*ErrErrHandling -> StatusErrErr   (luaD_errerr, ldo.c:200-211 —
//	                                   "error in error handling", the
//	                                   handler-recursion ceiling)
//	*Error          -> StatusErrRun   (every golua54 raise site today:
//	                                   luaG_runerror ldebug.c:848-862 /
//	                                   luaG_errormsg ldebug.c:835-845 /
//	                                   lua_error all throw LUA_ERRRUN)
//
// The remaining official codes have no golua54 producer on this path
// (registered): LUA_ERRMEM carries the preregistered "not enough memory"
// message (ldo.c:93-96) and fires on allocation failure — Go allocation
// failure is a runtime fatal (process-level), never a Lua error value;
// LUA_ERRSYNTAX is a load-time code (the compiler reports it on its own
// channel), never a resume status.
func errcodeOf(err error) ThreadStatus {
	var eeh *ErrErrHandling
	if errors.As(err, &eeh) {
		return StatusErrErr
	}
	return StatusErrRun
}

// seterrorobj mirrors luaD_seterrorobj (ldo.c:91-109) for the dead
// marking's call (ldo.c:885 — luaD_seterrorobj(L, status, L->top.p)):
// the error object lands at the top and top lifts one above it, so
// *nresults (ldo.c:889-891) counts the object.
//
// The official switch has three arms:
//
//	LUA_ERRMEM -> the preregistered "not enough memory" message
//	              (ldo.c:93-96) — no golua54 producer on this path
//	              (errcodeOf never returns it; registered above).
//	LUA_OK     -> nil, "special case only for closing upvalues"
//	              (ldo.c:97-99) — not a resume path.
//	default    -> setobjs2s copies the object sitting at top-1 (the
//	              raise site pushed it there — luaG_runerror's
//	              luaO_pushvfstring, ldebug.c:854, or luaD_errerr's
//	              setsvalue2s, ldo.c:202).
//
// golua54 diverges in the channel (ADR-0008): the error object rides the
// *Error, not the stack — protection boundaries restore the stack
// underneath it (pcall.go). The default arm therefore Pushes luaErr.Value
// instead of copying top-1; the observable end state is identical (the
// object at oldtop, top = oldtop+1, nresults the same formula). The
// official also leaves the raise site's copy at oldtop-1 (setobjs2s
// copies, it does not move) — and a LIVE path reads it: the dead marking
// re-establishes that duplicate before this call (see resume.go's
// invariant note), so the library error xmove (lcorolib.c:50 — the top
// copy only) leaves top-1 = the object for luaE_resetthread's top-1 read
// (lstate.c:342-343; probe n09: close after a library resume error
// returns the decorated object). COR-006 originally registered the
// duplicate as unread; n09 corrected that registration.
func (L *State) seterrorobj(luaErr *Error) error {
	return L.Push(luaErr.Value)
}

// resumeError mirrors resume_error (ldo.c:795-801): remove the resume
// arguments from the stack, push the message ON THE COROUTINE's stack, and
// report the run status. The official returns LUA_ERRRUN directly from
// lua_resume WITHOUT touching L->status and WITHOUT setting *nresults (the
// early returns at ldo.c:866/869/871 precede the assignment) — Resume
// mirrors exactly that: the message rides on the stack for the caller's
// xmove (the coroutine library hardcodes one value, lcorolib.c:50), and the
// returned nres is 0 because the official leaves it unset.
//
// Precondition: narg arguments sit above top (the api_checknelems layout).
// A violation underflows top and trips the bounds check at the Set below —
// ADR-0008 case (a), converted at protection boundaries.
func (L *State) resumeError(msg string, narg int) {
	L.top -= narg                  // L->top.p -= narg (ldo.c:796)
	L.Set(L.top, L.NewString(msg)) // setsvalue2s (ldo.c:797) — the official luaS_new(msg) charges (GC-010)
	L.top++                        // api_incr_top (ldo.c:798)
}

// resumeWorker is the official resume worker (ldo.c:811-839), the function
// luaD_rawrunprotected runs. Two shapes:
//
//   - first resume (status OK): call the body — ccall(L, firstArg-1,
//     LUA_MULTRET, 0) (ldo.c:815-816). The increment is 0: lua_resume
//     already did the ++ (ldo.c:876), so the body call touches neither
//     half of nCcalls and the coroutine stays yieldable inside it.
//   - re-entry after a yield: status YIELD -> OK (ldo.c:820, "mark that it
//     is running (again)"); the isLua shape is the hook-yield branch
//     (ldo.c:821-827 — STD-009: continue the frame at its saved pc, discard
//     the resume arguments, then unroll); the common
//     shape runs the continuation k when present (ldo.c:829-833 — COR-003:
//     yieldable protected calls) and poscalls with n = nargs, so the resume
//     ARGUMENTS become the yield's return values (moveresults onto the
//     frame's function slot — the y01/y04 pin); then unroll runs the rest
//     of the chain (ldo.c:836).
//
// The official worker is void — the status rides in L->status and the
// longjmp channel; golua54 returns the error explicitly (nil = completed).
func (L *State) resumeWorker(nargs int) error {
	n := nargs
	firstArg := L.top - n // ldo.c:813
	ci := L.Ci()
	if L.status == StatusOK { // starting a coroutine?
		// ldo.c:815-816: just call its body.
		return L.ccall(firstArg-1, MultRet, 0)
	}
	// Resuming from a previous yield (ldo.c:817-838).
	L.status = StatusOK // ldo.c:820
	if ci.IsLua() {
		// ldo.c:821-827: yielded inside a hook — continue the frame. The
		// official undoes traceexec's savedpc increment ("instruction was
		// not executed yet", savedpc--); golua54's SavedPc IS the current
		// instruction (no bracket — hook.go's offset-mapping note), so
		// there is nothing to undo: the VM re-enters at ci.SavedPc and
		// TraceExec's CistHookYield arm clears the mark without calling the
		// hook again ("VM yielded, so it did not move", ldebug.c:946-949).
		// L->top.p = firstArg discards the resume arguments (ldo.c:824) —
		// a hook yield carries none (hooks cannot yield values). The
		// official's CIST_HOOKYIELD assert is structural: the mark is set
		// by TraceExec's status arm before the throw that suspended here.
		if err := L.SetTopUnfilled(firstArg); err != nil {
			return err
		}
		if luaExecute == nil {
			return &ErrUnimplemented{What: "Lua frame execution (VM not wired)"}
		}
		if err := luaExecute(L, ci); err != nil { // ldo.c:826: just continue running Lua code
			return err
		}
		return L.unroll() // ldo.c:836: run continuation
	}
	// The common yield (ldo.c:828-835): when the yielding frame saved a
	// continuation k (ci->u.c.k — lua_yieldk from a C function, ldo.c:923, or
	// lua_callk's save on the caller's frame, lapi.c:1015), it runs here with
	// LUA_YIELD and replaces n with its result count (ldo.c:829-833). With
	// k == NULL (every Lua-reachable yield today: luaB_yield passes no
	// continuation, lcorolib.c:110-112), n stays nargs and poscall delivers
	// the resume arguments as the yield's return values. The k producer is the
	// Phase 10 C API; the branch is pinned by a hand-built-frame unit test.
	if ci.K != nil {
		kn, kerr := ci.K(L, StatusYield, ci.Ctx) // ldo.c:830-831
		if kerr != nil {
			return kerr
		}
		n = kn
	}
	if err := L.Poscall(n); err != nil { // luaD_poscall(L, ci, n) (ldo.c:834)
		return err
	}
	return L.unroll()
}

// unroll mirrors the official unroll (ldo.c:762-773): after the yielding
// frame is poscalled, walk the remaining chain resuming execution — C
// frames continue through their continuations (finishCcall, ldo.c:734-754),
// Lua frames through the interrupted instruction (luaV_finishOp +
// luaV_execute, ldo.c:768-770). The loop re-reads L.ci each iteration: a
// frame that completes pops itself and the walk continues below it.
//
// The Lua-frame arm runs through the registered seams (luaFinishOp +
// luaExecute); the C-frame arm through finishCcall (cont.go — the saved
// continuation, or finishpcallk for a yieldable protected call). unroll is
// called both by the resume worker (ldo.c:836) and by precover's recovery
// retry (ldo.c:855).
func (L *State) unroll() error {
	for L.ci != 0 {
		ci := L.Ci()
		if ci.IsC() {
			// ldo.c:766-767: finishCcall completes the frame; its Poscall pops
			// it and the loop CONTINUES below (the official while re-reads
			// L->ci). A finishCcall error (a failing __close during
			// finishpcallk) leaves unroll here — the official longjmps past
			// it to the rawrunprotected boundary, and precover retries.
			if err := L.finishCcall(ci); err != nil {
				return err
			}
			continue
		}
		if luaFinishOp == nil {
			return &ErrUnimplemented{
				What: "yield re-entry instruction completion (VM not wired)",
			}
		}
		if err := luaFinishOp(L, ci); err != nil {
			return err
		}
		if luaExecute == nil {
			return &ErrUnimplemented{What: "Lua frame execution (VM not wired)"}
		}
		if err := luaExecute(L, ci); err != nil {
			return err
		}
	}
	return nil
}

// rawRunProtected mirrors luaD_rawrunprotected (ldo.c:135-147): the panic
// safety net (protectedRun, ADR-0008 case (b)) plus the nCcalls
// save/restore around a run. It is deliberately NOT Pcall: the official
// restores only the count (ldo.c:145 — "L->nCcalls = oldnCcalls" runs on
// both the normal return and the longjmp path), never the frames/ci/top —
// the resume path needs the post-throw chain intact for precover/unroll
// (COR-003/004) and the suspended geometry for resume#2.
func (L *State) rawRunProtected(f func() error) error {
	oldNCCalls := L.nCCalls // ldo.c:136
	err := protectedRun(L, f)
	L.nCCalls = oldNCCalls // ldo.c:145 — unconditional
	return err
}
