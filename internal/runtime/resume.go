package runtime

import (
	"errors"
	"fmt"

	"golua54/internal/value"
)

// COR-002 — yield/resume core mechanism (Phase 6, ADR-0005).
//
// This file ports the official suspend/resume machinery:
//
//	official                                  golua54            notes
//	lua_yieldk (ldo.c:901-929)                Yield              suspension
//	luaD_throw(L, LUA_YIELD) (ldo.c:926)      *YieldError        explicit sentinel
//	lua_resume (ldo.c:861-893)                Resume             resume entry
//	resume worker (ldo.c:811-839)             resumeWorker       body call / re-entry
//	unroll (ldo.c:762-773)                    unroll             chain continuation
//	precover (ldo.c:850-858)                  — (COR-003/004)    recovery walk
//	resume_error (ldo.c:795-801)              resumeError        pre-check failure
//	luaD_rawrunprotected (ldo.c:135-147)      rawRunProtected    net + count restore
//	ci->u2.nyield (lstate.h:197-199)          CallInfo.Nyield    suspension result count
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

// Yield suspends the running coroutine — the official lua_yieldk
// (ldo.c:901-929) in its COR-002 shape (k = NULL: the sole producer today
// is luaB_yield, lcorolib.c:110-112; the continuation save at ldo.c:923-925
// arrives with COR-003's yieldable protected calls).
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
//  4. the isLua branch (ldo.c:918-922) is hook-only — a yield inside a hook
//     returns to luaD_hook without throwing; hooks are Phase 7/8, so a
//     Lua-frame yield today is a loud boundary (CLAUDE.md §6), reported
//     AFTER the status writes (the official order);
//  5. otherwise the throw: luaD_throw(L, LUA_YIELD) (ldo.c:926) — here the
//     explicit *YieldError. The official k/ctx continuation save
//     (ci->u.c.k/ctx, ldo.c:923-925) has no COR-002 consumer: every yield
//     comes from a native with k = NULL.
//
// The official lua_yieldk returns 0 to its C caller after the throw is
// impossible (longjmp leaves the frame); golua54 returns the sentinel up
// the Go chain instead — the native function returns it as its error, the
// precallC frame leaks exactly like the official longjmp skips its pop, and
// the protection boundaries between here and lua_resume see a value they
// must pass through (Pcall does; COR-003's path-2 pcall will as well).
func (L *State) Yield(nresults int) error {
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
		// ldo.c:918-922: hook-only branch (CIST_HOOKED/CIST_HOOKYIELD);
		// hooks are Phase 7/8.
		return &ErrUnimplemented{
			What: "Lua-frame yield (hook suspension, Phase 7/8)",
		}
	}
	// ldo.c:923-927: k == NULL today (luaB_yield, lcorolib.c:110-112) —
	// the continuation save and the conditional throw simplification land
	// with COR-003. The throw:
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
//	(StatusErrRun, 0, err)    the body failed: err is the Lua error value
//	                          (*Error) or the Go-level failure. COR-004
//	                          boundary — see the classification below.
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
	if L.NCCalls() >= MaxCCalls { // ldo.c:875-876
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
	// precover (ldo.c:882, ldo.c:850-858) is omitted: it walks the chain to
	// a yieldable pcall (CIST_YPCALL, findpcall ldo.c:780-787) and recovers
	// there — machinery that does not exist until COR-003, and a no-op
	// before it (findpcall never finds a recovery point). Errors therefore
	// surface directly; the dead marking (ldo.c:883-888) is COR-004.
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
		return L.status, L.GetTop(), nil
	default:
		// COR-004 boundary: the official marks the thread dead here
		// (ldo.c:883-888: L->status = errcode; luaD_seterrorobj;
		// L->ci->top.p = L->top.p) after precover failed to recover. Until
		// then the error surfaces to the Go caller on the error channel,
		// the frame chain keeps the post-throw shape, and StatusErrRun is
		// provisional — every raise site today carries a run error, and
		// the errcode classification (LUA_ERRMEM/ERRERR/ERRSYNTAX) lands
		// with COR-004. A re-resume of the errored thread reports
		// "non-suspended" (status still OK) instead of the official
		// "dead" — the registered interim divergence.
		return StatusErrRun, 0, err
	}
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
	L.top -= narg                // L->top.p -= narg (ldo.c:796)
	L.Set(L.top, value.Str(msg)) // setsvalue2s (ldo.c:797)
	L.top++                      // api_incr_top (ldo.c:798)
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
//     (ldo.c:821-827, CIST_HOOKYIELD — Phase 7/8 boundary); the common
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
		// ldo.c:821-827: the hook-yield shape (the official asserts
		// CIST_HOOKYIELD here). Hooks are Phase 7/8.
		return &ErrUnimplemented{
			What: "hook-yield resume re-entry (CIST_HOOKYIELD, Phase 7/8)",
		}
	}
	// The common yield (ldo.c:828-835): the continuation function k
	// (ci->u.c.k) would run with LUA_YIELD and replace n — COR-003. With
	// k == NULL (every yield today: luaB_yield passes no continuation,
	// lcorolib.c:110-112), n stays nargs and poscall delivers the resume
	// arguments as the yield's return values.
	L.Poscall(n) // luaD_poscall(L, ci, n) (ldo.c:834)
	return L.unroll()
}

// unroll mirrors the official unroll (ldo.c:762-773): after the yielding
// frame is poscalled, walk the remaining chain resuming execution — C
// frames continue through their continuations (finishCcall, ldo.c:734-754),
// Lua frames through the interrupted instruction (luaV_finishOp +
// luaV_execute, ldo.c:768-770). The loop re-reads L.ci each iteration: a
// frame that completes pops itself and the walk continues below it.
//
// COR-002 scope: the Lua-frame arm runs through the registered seams
// (luaFinishOp + luaExecute). The C-frame arm is the finishCcall boundary —
// the official reaches it only through yieldable C calls (lua_call is
// callnoyield, lapi.c:1020 — TD-002), which COR-003 wires; golua54's
// CallNoYield forbids the yield earlier, so the shape cannot arise yet.
// The precover recovery loop around unroll (ldo.c:850-858) is COR-003/004.
func (L *State) unroll() error {
	for L.ci != 0 {
		ci := L.Ci()
		if ci.IsC() {
			return &ErrUnimplemented{
				What: "unroll C-frame continuation (finishCcall, COR-003)",
			}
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
	err := protectedRun(f)
	L.nCCalls = oldNCCalls // ldo.c:145 — unconditional
	return err
}
