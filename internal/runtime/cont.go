package runtime

import (
	"errors"
)

// COR-003 — the C continuation machinery (Phase 6, ADR-0005/ADR-0008): the
// official path that lets a coroutine yield CROSS a protected call, and the
// recovery walk that brings an error back to a yieldable protected call.
//
//	official                                   golua54          source
//	lua_KContext / lua_KFunction (lua.h:56-57) KContext/KFunction
//	lua_pcallk (lapi.c:1043-1082)              PcallK           both paths
//	finishpcallk (ldo.c:701-718)               finishpcallk     recst + close
//	finishCcall (ldo.c:734-754)                finishCcall      CLSRET / k
//	findpcall (ldo.c:780-787)                  findpcall        YPCALL walk
//	precover (ldo.c:850-858)                   precover         recovery loop
//	adjustresults (lapi.h:26-28)               adjustresults    ci->top lift
//
// The shape (verified verbatim 2026-12-14 against the official 5.4.9 source
// and probes /tmp/cor003 p01-p12, /tmp/cor001 y01-y04): a yieldable protected
// call (lua_pcallk path 2) marks its frame CIST_YPCALL and saves the caller's
// continuation k on it; when the call suspends, resume#2's unroll reaches that
// frame and finishCcall runs k with the suspension/error status (finishpcallk
// for the YPCALL frame). When the call errors instead, the throw skips the
// YPCALL clear (the official longjmp past lapi.c:1078-1080), lua_resume's
// precover walks the chain to the YPCALL frame (findpcall), stores the error
// (setcistrecst -> CallInfo.RecvErr) and unrolls into finishpcallk, which
// closes the region, places the error object and clears the mark.

// KContext mirrors the official lua_KContext (lua.h:56: a ptrdiff_t) — the
// opaque value a C continuation carries across a suspension. The official
// passes the caller's own context through (luaB_xpcall passes 2, the number
// of values finishpcall must skip). golua54 types it as int: the same
// ptrdiff_t width on every supported platform, no unsafe needed.
type KContext int

// KFunction mirrors the official lua_KFunction (lua.h:57):
//
//	typedef int (*lua_KFunction) (lua_State *L, int status, lua_KContext ctx);
//
// the continuation a yielded or erroring protected call resumes into. It
// receives the thread, the status the call ended with (LUA_YIELD for a
// suspension, the error status for a caught error, LUA_OK for normal
// completion) and the saved context, and returns the number of results it
// left on the stack.
//
// golua54 divergence (documented): the Go signature adds an error return.
// The official returns int only — a C continuation cannot fail except by
// longjmp. A golua54 continuation is Go code and a Go-level failure (never a
// Lua error value) travels the error channel instead; the protection boundary
// converts a panic per ADR-0008. The status/ctx/result contract is identical.
type KFunction func(L *State, status ThreadStatus, ctx KContext) (int, error)

// PcallK mirrors lua_pcallk (lapi.c:1043-1082): a protected call that may
// carry a continuation k across a suspension. Two paths, selected exactly as
// the official (lapi.c:1062: `k == NULL || !yieldable(L)`):
//
//   - path 1 (no continuation, or the thread is not yieldable): a conventional
//     protected call — luaD_pcall over f_call (luaD_callnoyield). The error is
//     caught here, the error object placed at the function slot by the
//     luaD_seterrorobj equivalent, and the caught error's official errcode
//     returned (errcodeOf: StatusErrRun, or StatusErrErr for the
//     handler-recursion ceiling — luaD_pcall returns the luaD_closeprotected
//     status verbatim, ldo.c:987-990). This is the main-thread shape (probe
//     p05/p06) and the pcall shape (COR-002's Pcall).
//   - path 2 (a continuation on a yieldable thread): the frame is marked
//     CIST_YPCALL and k/ctx/funcidx/old_errfunc saved on it; the call runs
//     yieldable (luaD_call). A suspension or error is NOT cleaned up here —
//     the official longjmp skips the CIST_YPCALL clear and the errfunc restore
//     (lapi.c:1078-1080 runs only on the normal path), so the mark and the
//     continuation stay for precover/finishpcallk (a yield) or precover (an
//     error). Only normal completion clears them and runs adjustresults.
//
// Error channel (asymmetric by design, mirroring the official):
//
//	(path 1, Lua err)  (errcodeOf(err), nil) — caught; StatusErrRun for a
//	                   run error, StatusErrErr for "error in error
//	                   handling" (the official luaD_pcall returns the
//	                   closeprotected status verbatim, ldo.c:987-990); the
//	                   object sits at funcIdx for the caller's finishpcall
//	                   pushvalue(-2)
//	(path 2, any err)  (0, err)             — passed through; status is
//	                   meaningless when err != nil (the official longjmp
//	                   leaves it unwritten). err is a *YieldError (suspension)
//	                   or a *Error (protected error, for precover) or a
//	                   Go-level failure.
//	(both, success)    (StatusOK, nil)
//
// The official api_checks (k == NULL || !isLua(L->ci) "cannot use continuations
// inside hooks", lapi.c:1046-1047; api_checknelems; checkresults) are debug
// asserts with no release counterpart; hooks are Phase 7/8 and the stack
// bounds are checked by Call/Precall, so they are not ported.
func (L *State) PcallK(funcIdx, nresults, errfuncSlot int, ctx KContext, k KFunction) (ThreadStatus, error) {
	if k == nil || !L.Yieldable() {
		// Path 1: luaD_pcall(L, f_call, &c, savestack(L, c.func), func)
		// (lapi.c:1063-1066) over f_call = luaD_callnoyield (lapi.c:1035-1038).
		// The errfunc is installed for the duration (luaD_pcall, ldo.c:980/992).
		savedErr := L.ErrfuncSlot()
		L.SetErrfunc(errfuncSlot)
		// CONF-001/B1: the official old_top is c.func — the protected
		// function's slot (lapi.c:1063-1066), NOT the entry top (function +
		// arguments): the callee's parameter slots sit below the entry top,
		// and a closure capturing a parameter must be closed at the
		// boundary (official closure.lua:126 — closing at the entry top
		// leaked exactly those upvalues). PcallAt(funcIdx) mirrors it.
		err := L.PcallAt(funcIdx, func() error { return L.CallNoYield(funcIdx, nresults) })
		L.SetErrfunc(savedErr)
		if luaErr, ok := asLuaError(err); ok {
			// luaD_seterrorobj(L, status, old_top) (ldo.c:91-109, called by
			// luaD_pcall at ldo.c:988): the error object moves to the call's
			// function slot, top one above it — where the caller's finishpcall
			// reads it back with pushvalue(-2).
			L.Set(funcIdx, luaErr.Value)
			if terr := L.SetTopUnfilled(funcIdx + 1); terr != nil {
				return 0, terr
			}
			L.adjustresults(nresults) // lapi.c:1081 — runs on the caught path too
			// luaD_pcall returns the status luaD_closeprotected produced
			// verbatim (ldo.c:987-990): LUA_ERRRUN for a run error,
			// LUA_ERRERR for the handler-recursion ceiling. errcodeOf
			// classifies the caught error the way the official longjmp
			// carries its code (the ErrErrHandling type is the errcode
			// channel — error.go).
			return errcodeOf(err), nil
		}
		if err != nil {
			return 0, err // Go-level failure: no official counterpart, propagate
		}
		L.adjustresults(nresults) // lapi.c:1081
		return StatusOK, nil
	}
	// Path 2: prepare the continuation (lapi.c:1068-1079). The call is already
	// protected by the enclosing resume, so no luaD_pcall wrapper runs here.
	ci := L.Ci()
	ci.K = k                        // ci->u.c.k = k (lapi.c:1069)
	ci.Ctx = ctx                    // ci->u.c.ctx = ctx (lapi.c:1070)
	ci.FuncIdx = funcIdx            // ci->u2.funcidx = savestack(L, c.func) (lapi.c:1072)
	ci.OldErrfunc = L.ErrfuncSlot() // ci->u.c.old_errfunc (lapi.c:1073)
	L.SetErrfunc(errfuncSlot)       // L->errfunc = func (lapi.c:1074)
	// setoah(ci->callstatus, L->allowhook) (lapi.c:1075) is the official's
	// hook-permission save; golua54 has no CIST_OAH bit — HookDispatch
	// restores allowHook through a defer on every path (callinfo.go), so
	// finishpcallk has no saved bit to restore (see its doc).
	ci.Status |= CistYpcall          // ci->callstatus |= CIST_YPCALL (lapi.c:1076)
	err := L.Call(funcIdx, nresults) // luaD_call(L, c.func, nresults) (lapi.c:1077)
	if err != nil {
		// The official luaD_call's throw (a yield) or the protected error's
		// longjmp both skip lapi.c:1078-1080 (the CIST_YPCALL clear and the
		// errfunc restore). YPCALL + k + errfunc stay set: precover finds the
		// frame (findpcall, ldo.c:780-787), stores the error (setcistrecst) and
		// unrolls into finishpcallk, which owns the cleanup. A *YieldError
		// passes through the same way — resume#2's unroll reaches this frame and
		// finishCcall runs k. A Go-level failure passes through too (the frame
		// chain an outer boundary restores owns the bits; documented divergence:
		// the official has no Go errors).
		return 0, err
	}
	ci.Status &^= CistYpcall    // ci->callstatus &= ~CIST_YPCALL (lapi.c:1078)
	L.SetErrfunc(ci.OldErrfunc) // L->errfunc = ci->u.c.old_errfunc (lapi.c:1079)
	L.adjustresults(nresults)   // lapi.c:1081
	return StatusOK, nil
}

// finishpcallk mirrors finishpcallk (ldo.c:701-718): the continuation runner
// for a CIST_YPCALL frame reached by finishCcall on a suspension or a caught
// error. The official comment (ldo.c:695-700) is the contract: "up to the call
// to 'luaF_close', the corresponding 'CallInfo' is not modified, so that this
// repeated run works like the first one" — CIST_RECST (golua54: CallInfo.RecvErr)
// "preserves the error status across these multiple runs, changing only if there
// is a new error".
//
//	RecvErr == nil  ->  the frame was interrupted by a yield: status LUA_YIELD,
//	                    no stack change (ldo.c:703-704).
//	RecvErr != nil  ->  a protected error is in flight: close the region with
//	                    the error (luaF_close, yy=1), place the error object at
//	                    the function slot (luaD_seterrorobj), status = the
//	                    error's errcode (errcodeOf — the official returns
//	                    getcistrecst verbatim, ldo.c:702/717: LUA_ERRERR for
//	                    the handler-recursion ceiling).
//
// Either way the CIST_YPCALL mark clears and the saved errfunc is restored
// (ldo.c:714-715). The allowhook saved-bit restore (ldo.c:707) has no
// golua54 counterpart (no CIST_OAH bit; HookDispatch restores allowhook
// through a defer on every path — callinfo.go), and the error branch runs
// luaD_shrinkstack like the official (ldo.c:710 — "restore stack size in
// case of overflow"); the yield arm does NOT shrink (the official's shrink
// sits in the error arm only, ldo.c:705-712).
func (L *State) finishpcallk(ci *CallInfo) (ThreadStatus, error) {
	status := StatusYield
	if ci.RecvErr != nil {
		// Full fidelity: RecvErr carries the in-flight error whole (the
		// official's recst carries the errcode, ldo.c:702); the object
		// carrier Close needs is extracted from it, and the errcode is read
		// HERE — before the clear below (the official reads recst at entry,
		// ldo.c:702, and clears it only after the close, ldo.c:711).
		luaErr, _ := asLuaError(ci.RecvErr)
		errcode := errcodeOf(ci.RecvErr)
		// luaF_close(L, func, status, 1) (ldo.c:708): close the protected
		// region's to-be-closed variables with the error in flight — yy=1
		// (COR-005): the method calls are yieldable, so a __close here may
		// suspend. The yield throws BEFORE recst is cleared: the official
		// keeps recst (and CIST_YPCALL) so resume#2 re-enters finishpcallk
		// and closes any still-pending methods (ldo.c:691-700 — "finishpcallk
		// will run again and close any still pending '__close' methods";
		// probes c08/p14 pin the re-entry). recst is cleared only after the
		// close succeeds (setcistrecst, ldo.c:711). A failing __close
		// replaces the error in flight and propagates to precover's retry
		// (luaD_closeprotected semantics) — the official longjmps here too;
		// unroll -> precover owns the retry.
		if err := L.Close(ci.FuncIdx, CloseOK, luaErr, true); err != nil {
			return 0, err
		}
		ci.RecvErr = nil // setcistrecst(ci, LUA_OK) (ldo.c:711) — AFTER the close
		// luaD_seterrorobj(L, status, func) (ldo.c:91-109): the error object
		// lands at the protected call's function slot, top one above it.
		L.Set(ci.FuncIdx, luaErr.Value)
		if err := L.SetTopUnfilled(ci.FuncIdx + 1); err != nil {
			return 0, err
		}
		// luaD_shrinkstack (ldo.c:710): restore the stack size in case of
		// overflow (error arm only — the yield arm above keeps the stack).
		L.shrinkStack()
		// The official returns getcistrecst(ci) — the ORIGINAL errcode
		// (ldo.c:717): LUA_ERRERR for a handler-recursion ceiling, not a
		// hardcoded LUA_ERRRUN.
		status = errcode
	}
	ci.Status &^= CistYpcall    // ci->callstatus &= ~CIST_YPCALL (ldo.c:714)
	L.SetErrfunc(ci.OldErrfunc) // L->errfunc = ci->u.c.old_errfunc (ldo.c:715)
	return status, nil
}

// finishCcall mirrors finishCcall (ldo.c:734-754): the continuation runner for
// a C frame reached by unroll after its callee suspended. Two shapes:
//
//   - CIST_CLSRET set (ldo.c:736-738): redo the poscall with the saved result
//     count (ci->u2.nres). The bit is NOT reset here — the official leaves it
//     for the next moveresults. The producer is lua_toclose's nresults encoding
//     (Phase 10 C API); the arm is reachable today only through a hand-built
//     frame and is unit-tested in that shape.
//   - otherwise (ldo.c:739-750): status starts LUA_YIELD; a CIST_YPCALL frame
//     runs finishpcallk (which may upgrade the status to the error status);
//     adjustresults(LUA_MULTRET) lifts the frame top; then the saved
//     continuation k runs with the status and replaces n with its result count.
//
// The official assert at ldo.c:740 (`k != NULL && yieldable(L)`) has no release
// counterpart. golua54 reaches this arm only through yieldable C calls; a C
// frame with no saved k is the lua_callk yieldable-call path (lapi.c:1015-1018,
// Phase 10 C API) and reports the loud boundary instead of guessing.
//
// The api_checknelems(L, n) at ldo.c:750 (the continuation left n results on
// the stack) is a debug assert; golua54's Poscall -> moveResults is
// bounds-checked, so a violation trips the ADR-0008 case (a) conversion.
func (L *State) finishCcall(ci *CallInfo) error {
	var n int
	if ci.Status&CistClsret != 0 {
		n = ci.Nres // ldo.c:737: redo the poscall; don't reset CIST_CLSRET
	} else {
		status := StatusYield // ldo.c:740
		if ci.K == nil {
			return &ErrUnimplemented{
				What: "C-frame continuation without saved k (lua_callk " +
					"yieldable-call path, Phase 10 C API)",
			}
		}
		if ci.Status&CistYpcall != 0 {
			st, err := L.finishpcallk(ci) // ldo.c:744
			if err != nil {
				return err
			}
			status = st
		}
		L.adjustresults(MultRet)           // ldo.c:748
		kn, err := ci.K(L, status, ci.Ctx) // n = (*ci->u.c.k)(L, status, ctx) (ldo.c:749)
		if err != nil {
			return err
		}
		n = kn
	}
	if err := L.Poscall(n); err != nil { // luaD_poscall(L, ci, n) (ldo.c:751)
		return err // the return hook threw: frame leaks to the boundary
	}
	return nil
}

// findpcall mirrors findpcall (ldo.c:780-787): walk the frame chain from the
// current frame down looking for a yieldable protected call (CIST_YPCALL).
// Returns the frame index, or -1 when the chain holds no recovery point (the
// error is then unrecoverable — COR-004 owns the dead marking, ldo.c:883-888).
//
// The chain is the official CallInfo.previous links; golua54 stores them as
// CallInfo.Prev frame indices. The walk stops at the base sentinel (frame 0,
// state.go NewState) exactly like the official's `ci != L->base_ci` test
// (ldo.c:782): the sentinel is never CIST_YPCALL, so it is the loop bound, not
// a visited frame. (The sentinel's own Prev field is the Go zero value 0 and is
// never read here.)
func (L *State) findpcall() int {
	for idx := L.ci; idx > 0; idx = L.frames[idx].Prev {
		if L.frames[idx].Status&CistYpcall != 0 {
			return idx
		}
	}
	return -1
}

// precover mirrors precover (ldo.c:850-858), called by lua_resume right after
// the worker's rawrunprotected (ldo.c:882 — "continue running after recoverable
// errors"): walk the chain to a yieldable protected call and recover there.
//
//	for each Lua error in flight:
//	    idx := findpcall()            // the nearest CIST_YPCALL frame
//	    if none: return err           // unrecoverable (COR-004 dead marking)
//	    L.ci = idx                    // ldo.c:853
//	    RecvErr = err                 // setcistrecst(ci, status) (ldo.c:854)
//	    err = rawrunprotected(unroll) // ldo.c:855 — retry from that frame
//
// The loop repeats while the error is still a Lua error: a retry may raise a
// NEW error (findpcall again, RecvErr replaced — "changing only if there is a
// new error", ldo.c:699) or a *YieldError (a __close that yields during
// finishpcallk's close — not a Lua error, so it passes through to lua_resume's
// classification, which reports the suspension). A Go-level failure likewise
// passes through (no official counterpart; documented divergence).
func (L *State) precover(err error) error {
	for {
		var luaErr *Error
		if !errors.As(err, &luaErr) {
			return err // a yield, a Go failure, or nil: not recoverable here
		}
		idx := L.findpcall()
		if idx < 0 {
			return err // no yieldable protected call: unrecoverable (COR-004)
		}
		L.ci = idx // ldo.c:853
		// setcistrecst(ci, status) (ldo.c:854) — full fidelity: the official
		// stores the true errcode; flattening to the inner *Error would lose
		// an ErrErrHandling's code for finishpcallk's return (ldo.c:702).
		L.frames[idx].RecvErr = err
		err = L.rawRunProtected(func() error { return L.unroll() }) // ldo.c:855
	}
}

// adjustresults mirrors adjustresults (lapi.h:26-28): when the requested result
// count is LUA_MULTRET, lift the current frame's top to the live stack top if
// the results grew past it. Called by lua_pcallk (lapi.c:1081) and finishCcall
// (ldo.c:748) so a MULTRET call's results are never truncated by a stale frame
// top.
func (L *State) adjustresults(nres int) {
	if nres <= MultRet {
		ci := L.Ci()
		if ci.Top < L.top {
			ci.Top = L.top
		}
	}
}
