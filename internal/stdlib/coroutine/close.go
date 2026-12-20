// Package coroutine mirrors the official coroutine library (lcorolib.c).
//
// COR-005 landed coroutine.close (luaB_close, lcorolib.c:170-189) and its
// dependencies — getco's argument check (lcorolib.c:21-25) and the cross-
// thread value move (runtime.XMove, lua_xmove lapi.c:128-141). COR-006
// (library.go) lands the rest of the mirror — create/resume/wrap/yield/
// status/running/isyieldable, the auxresume/auxwrap error branches, and the
// luaopen_coroutine registration surface (NewLib, lcorolib.c:206-209) —
// verifying lcorolib.c function by function against probe goldens captured
// from the official 5.4.9 reference.
package coroutine

import (
	"errors"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// CloseNative mirrors luaB_close (lcorolib.c:170-189): coroutine.close(co).
//
//	local status = auxstatus(L, co)      -- lcorolib.c:172
//	switch status:
//	  COS_DEAD, COS_YIELD:               -- lcorolib.c:174-186
//	    status = lua_closethread(co, L)
//	    if status == LUA_OK: push true; return 1
//	    else: push false; lua_xmove(co, L, 1); return 2   -- the message
//	  default (COS_NORM, COS_RUN):       -- lcorolib.c:187-188
//	    luaL_error(L, "cannot close a %s coroutine", statname[status])
//
// DEAD and SUSPENDED are the closable states. A FRESH coroutine (never
// resumed) is COS_YIELD via auxstatus's "initial state" branch (status OK,
// no frames, gettop > 0 — lcorolib.c:140-142), so it is closable (probe c03:
// true). A coroutine that died from an error carries its original status
// (ERRRUN/ERRERR) into the close pass, so close returns false + the ORIGINAL
// message and the __close methods see it as their err argument (probe p4b).
// COS_RUN (closing the running thread) and COS_NORM (running, observed from
// elsewhere) are errors — raised through the official luaL_error channel
// (Where(1) caller-frame decoration; probe c04 saw the bare shape because it
// raised across the pcall boundary, where Where(1) is "").
func CloseNative(L *runtime.State) (int, error) {
	co, err := getco(L, "coroutine.close")
	if err != nil {
		return 0, err
	}
	status := runtime.CoroutineStatus(L, co)
	switch status {
	case runtime.CosDead, runtime.CosSuspended:
		st, cerr := co.CloseThread(L)
		var luaErr *runtime.Error
		if cerr != nil && !errors.As(cerr, &luaErr) {
			// A Go-level close failure has no official counterpart (C has no
			// Go errors — registered): ride the error channel to the host.
			return 0, cerr
		}
		if st == runtime.StatusOK {
			if err := L.Push(value.Bool(true)); err != nil {
				return 0, err
			}
			return 1, nil
		}
		if err := L.Push(value.Bool(false)); err != nil {
			return 0, err
		}
		// lua_xmove(co, L, 1) (lcorolib.c:184): move the error message from
		// co's top — ResetThread's error branch placed it at stack[1].
		if err := L.XMove(co, 1); err != nil {
			return 0, err
		}
		return 2, nil
	default:
		// normal or running coroutine (lcorolib.c:187-188): the official
		// luaL_error — the Where(1) caller-frame decoration applies (a Lua
		// caller decorates "src:line: ", the pcall boundary leaves it bare;
		// probes c04/cor13).
		return 0, raiseError(L,
			"cannot close a "+runtime.CoStateName(status)+" coroutine")
	}
}

// getco mirrors getco (lcorolib.c:20-24) and its luaL_argexpected message
// chain: lua_tothread(L, 1) (lapi.c:462-465) -> non-thread ->
// luaL_typeerror -> "bad argument #1 to '<fn>' (thread expected, got <type>)"
// (lauxlib.h:136's macro arm -> lauxlib.c:194-205, via luaL_argerror). A
// MISSING argument reads as LUA_TNONE — "no value" (probe c10). The <fn> name
// is the official's dual channel (lauxlib.c:180-190): the A1 resolver seam
// answers lua_getinfo(L, "n") — the caller-resolved bare name, a local alias
// reporting the alias (luaF_getlocalname, lfunc.c:283-292; probe cor_probe2),
// a method call taking the arg-- / "on bad self" arm (probe cor9) — and the
// NULL arm takes the qualified fallback the official's pushglobalfuncname
// (lauxlib.c:79-100) produces through package.loaded ("coroutine.<fn>"; the
// `name` parameter).
func getco(L *runtime.State, name string) (*runtime.State, error) {
	v, ok := stackArg(L, 1) // argument 1, frame-relative (index2value)
	co, isThread := runtime.AsThread(v)
	if !ok || !isThread {
		return nil, typeError(L, 1, name, "thread")
	}
	return co, nil
}
